// Package provisioning creates tenants: the one step the API cannot do for
// itself, because every request runs as a principal of an existing tenant
// (ADR-0003, ADR-0014). An operator provisions a tenant with its first
// administrator and its first configuration in one transaction; from then
// on the administrator manages the tenant through the API.
package provisioning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/configuration"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/platform/uow"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// AdministratorRole is the code of the role the first administrator holds:
// every permission, so that the tenant can be set up through the API.
const AdministratorRole = "tenant_admin"

// DocumentField is the request field that carries the first configuration,
// createTenant's configuration: its field errors, the document missing or
// failing validation, are named under it (REVIEW.md, API-consumer classes).
const DocumentField = "configuration"

// Administrator is the tenant's first person.
type Administrator struct {
	Subject     string // subject at the identity provider
	DisplayName string
	Email       *string
}

// Request describes the tenant to create.
type Request struct {
	Name          string
	Region        string // e.g. eu-west
	GroupCurrency string // ISO 4217
	Administrator Administrator
	Document      *config.Config // the first configuration, activated as version 1
	Operator      string         // who asked (the command's user, an operator token's subject), for the audit entry
	// IdentityProvider is the tenant's identity provider, registered with
	// the tenant; its administrator is bound to it (ADR-0031). Required in
	// production; without it, the administrator is bound to the cell's one
	// deployment issuer.
	IdentityProvider *identity.NewIdentityProvider
	Idempotency      *Idempotency // the request's Idempotency-Key, when it came through the control plane
}

// Idempotency is the Idempotency-Key of a provisioning request (04 §4.3).
// There is no tenant to store it under before the request runs, so the
// provisioner stores it with the tenant it creates, in the same
// transaction, under the control-plane prefix: a retry finds the tenant
// instead of creating a second one, and two concurrent requests with the
// same key create one.
type Idempotency struct {
	Key     string          // the client's key, without the prefix
	Request uow.Fingerprint // the request's method, URL and body, as the unit of work compares them (controlplane.readBody); Request.Hash is stored
	ActorID uuid.UUID       // the operator
}

// KeyPrefix marks control-plane idempotency keys in platform.idempotency_key.
const KeyPrefix = "control|"

// Result is what was created. It is the stored response of an idempotent
// provisioning request, so its fields are named for JSON.
type Result struct {
	TenantID             uuid.UUID            `json:"tenant_id"`
	AdministratorID      uuid.UUID            `json:"administrator_id"`
	AdministratorRoleID  uuid.UUID            `json:"administrator_role_id"`
	Roles                []string             `json:"roles"`          // roles the configuration's approval policies name, created empty
	LegalEntities        map[string]uuid.UUID `json:"legal_entities"` // the configuration's companies, by code, created active
	ConfigurationVersion int32                `json:"configuration_version"`
	IdentityProviderID   *uuid.UUID           `json:"identity_provider_id,omitempty"` // the tenant's registered identity provider, when the request named one
}

func init() {
	problem.RegisterConstraint("idempotency_key_control", func() *problem.Problem {
		p := problem.Conflict("request.idempotency_key_in_use", "A request with this Idempotency-Key is running or just completed; retry to get its result.")
		p.RetryAfter = 1
		return p
	})
}

// Provisioner provisions tenants in one database.
type Provisioner struct {
	Pool          *database.Pool
	AppRole       string              // erp_app: the role the tenant's own rows are written as
	Keys          *fieldcrypt.Keyring // gives the tenant its own data key; nil leaves it on the legacy key
	Configuration configuration.Dependencies
	// Issuers are the deployment's own tenant issuers (OIDC iss), trusted
	// for every tenant outside production. A request naming no identity
	// provider binds its administrator to the only one (ADR-0010); when
	// there are several it is refused, since it names no issuer.
	Issuers []string
	// Production requires the request to name the tenant's identity
	// provider, with an https issuer (ADR-0031).
	Production bool
	// Discover reads the provider's discovery document before it is
	// registered (authn.Providers.Probe); nil reads none.
	Discover func(ctx context.Context, issuer string) error
	// Claim claims the provider's issuer and audience for the tenant in the
	// global directory before the commit (directory.Sync.ClaimIssuer); nil
	// claims nothing (a single cell).
	Claim func(ctx context.Context, tenant, provider uuid.UUID, issuer, audience string) error
	Now   func() time.Time
	// Begin starts the transaction; nil means Pool.Begin. Tests replace it
	// to inject database failures.
	Begin database.BeginFunc
}

// adminIssuer is the issuer the first administrator is bound to: the
// request's identity provider's, probed first, or else, outside
// production, the cell's one deployment issuer.
func (p *Provisioner) adminIssuer(ctx context.Context, req Request) (string, error) {
	in := req.IdentityProvider
	switch {
	case in == nil && p.Production:
		return "", problem.Unprocessable("provisioning.identity_provider_required",
			"In production a tenant is provisioned with its identity provider (identity_provider).",
			problem.FieldError{Field: "identity_provider", Code: "required", Message: "the tenant's identity provider"})
	case in == nil:
		return p.issuer()
	}
	if err := identity.ValidateProvider(*in); err != nil { // before the issuer is fetched
		return "", err
	}
	if p.Production {
		if err := identity.ProductionIssuer(in.Issuer); err != nil {
			return "", err
		}
	}
	if p.Discover != nil {
		if err := p.Discover(ctx, in.Issuer); err != nil {
			return "", identity.ProviderUnreachable(err)
		}
	}
	return in.Issuer, nil
}

// issuer is the one tenant issuer the first administrator is bound to. No
// issuer at all is a wiring mistake (a cell always trusts at least one), so
// it fails closed as a server error rather than blaming the cell's
// configuration; several is the documented 422.
func (p *Provisioner) issuer() (string, error) {
	switch {
	case len(p.Issuers) == 0:
		return "", errors.New("provisioning: no tenant issuer was wired into the provisioner; refusing to create an administrator bound to no identity provider")
	case len(p.Issuers) > 1:
		return "", problem.Unprocessable("provisioning.issuer_ambiguous",
			"This cell trusts several identity providers, and a provisioning request cannot name the administrator's yet; provision in a cell that trusts one.")
	}
	return p.Issuers[0], nil
}

func (p *Provisioner) begin(ctx context.Context, s database.Scope) (pgx.Tx, error) {
	return database.BeginOr(ctx, p.Pool, p.Begin, s)
}

func (p *Provisioner) now() time.Time {
	return clock.Now(p.Now)
}

func invalid(field, msg string) error {
	return problem.Unprocessable("tenancy.invalid_tenant", "The tenant request is invalid.", problem.FieldError{Field: field, Code: "invalid", Message: msg})
}

func (r Request) check() error {
	switch {
	case strings.TrimSpace(r.Name) == "":
		return invalid("name", "required")
	case r.Region == "":
		return invalid("region", "required, e.g. eu-west")
	case len(r.GroupCurrency) != 3:
		return invalid("group_currency", "an ISO 4217 code")
	case r.Administrator.Subject == "":
		return invalid("administrator.subject", "the administrator's subject at the identity provider is required")
	case strings.TrimSpace(r.Administrator.DisplayName) == "":
		return invalid("administrator.display_name", "required")
	case r.Document == nil:
		return invalid(DocumentField, "the first configuration is required")
	}
	return nil
}

// Provision creates the tenant, its administrator holding AdministratorRole
// with every permission, the roles the configuration names, an active legal
// entity per company of the configuration, and the configuration as
// version 1, all in one transaction. The tenant row is
// written as the connection's own role, the rest as AppRole acting as the
// administrator, so the audit trail starts with the administrator.
func (p *Provisioner) Provision(ctx context.Context, req Request) (Result, error) {
	if err := req.check(); err != nil {
		return Result{}, err
	}
	issuer, err := p.adminIssuer(ctx, req)
	if err != nil {
		return Result{}, err
	}
	res := Result{TenantID: uuid.Must(uuid.NewV7()), AdministratorID: uuid.Must(uuid.NewV7())}
	tx, err := p.begin(ctx, database.Scope{TenantID: res.TenantID})
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if err := p.createTenant(ctx, tx, req, res); err != nil {
		return Result{}, err
	}
	principal := reqctx.Principal{ID: res.AdministratorID, Kind: identity.Human, TenantID: res.TenantID}
	if err := uow.Act(ctx, tx, principal, p.Now, func(ctx context.Context) error {
		return p.populate(ctx, tx, issuer, req, &res)
	}); err != nil {
		return Result{}, err
	}
	if err := p.recordIdempotency(ctx, tx, req.Idempotency, res); err != nil {
		return Result{}, err
	}
	if err := p.claim(ctx, req, res); err != nil {
		return Result{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Result{}, fmt.Errorf("provisioning: commit: %w", err)
	}
	return res, nil
}

// populate creates, as the administrator, the tenant's keys, administrator,
// roles, legal entities and first configuration, with the events and the
// audit entry of the provisioning.
func (p *Provisioner) populate(ctx context.Context, tx pgx.Tx, issuer string, req Request, res *Result) error {
	if p.Keys != nil {
		if err := p.Keys.Provision(ctx, tx, res.TenantID); err != nil {
			return err
		}
	}
	if err := createAdministrator(ctx, tx, issuer, req, res); err != nil {
		return err
	}
	if err := p.registerProvider(ctx, tx, req, res); err != nil {
		return err
	}
	if err := partner.SeedTaxNumberSchemes(ctx, tx, res.TenantID, res.AdministratorID); err != nil {
		return err
	}
	if err := createRolesAndEntities(ctx, req, res); err != nil {
		return err
	}
	doc, _ := json.Marshal(req.Document) // Config holds only JSON-safe types
	version, err := configuration.Bootstrap(ctx, p.Configuration, doc, DocumentField)
	if err != nil {
		return err
	}
	res.ConfigurationVersion = version
	if _, err := outbox.Add(ctx, outbox.Event{Context: "tenancy", Name: "tenant_status_changed", AggregateType: "tenancy.tenant", AggregateID: res.TenantID,
		Payload: map[string]any{"tenant_id": res.TenantID, "previous_status": "provisioning", "status": "active"}}); err != nil {
		return err
	}
	// Add fails only without an audit buffer, and uow.Act gave ctx one.
	_ = audit.Add(ctx, audit.Entry{Action: "tenancy.tenant.provision", ObjectType: "tenancy.tenant", ObjectID: res.TenantID, Outcome: "succeeded",
		Detail: map[string]any{"name": req.Name, "region": req.Region, "group_currency": req.GroupCurrency, "administrator_id": res.AdministratorID,
			"operator": req.Operator}})
	return nil
}

// registerProvider registers the request's identity provider as the
// administrator, published and audited; its issuer is claimed last
// (claim).
func (p *Provisioner) registerProvider(ctx context.Context, tx pgx.Tx, req Request, res *Result) error {
	if req.IdentityProvider == nil {
		return nil
	}
	prov, err := identity.RegisterIdentityProvider(ctx, tx, res.AdministratorID, *req.IdentityProvider)
	if err != nil {
		return err
	}
	res.IdentityProviderID = &prov.ID
	if _, err := outbox.Add(ctx, identity.RegisteredEvent(prov)); err != nil {
		return err
	}
	entry := identity.ProviderEntry("register", prov)
	entry.Outcome, entry.Detail["operator"] = "succeeded", req.Operator
	_ = audit.Add(ctx, entry) // uow.Act gave ctx a buffer, so Add cannot fail
	return nil
}

// claim claims the registered provider's issuer in the global directory,
// the last step before the commit: a sync round leaves a claim alone for
// directory.ClaimGrace only, so the provisioning's long work (roles,
// configuration) runs before it, not after.
func (p *Provisioner) claim(ctx context.Context, req Request, res Result) error {
	if p.Claim == nil || res.IdentityProviderID == nil {
		return nil
	}
	return p.Claim(ctx, res.TenantID, *res.IdentityProviderID, req.IdentityProvider.Issuer, req.IdentityProvider.Audience)
}

// createTenant writes the tenant row as the connection's own role, then
// becomes AppRole for the rest (uow.Act makes it act as the administrator).
func (p *Provisioner) createTenant(ctx context.Context, tx pgx.Tx, req Request, res Result) error {
	if err := tenancy.CreateTenant(ctx, tx, tenancy.NewTenant{ID: res.TenantID, Name: strings.TrimSpace(req.Name), Region: req.Region,
		GroupCurrency: strings.ToUpper(req.GroupCurrency)}); err != nil {
		return fmt.Errorf("provisioning: tenant: %w", problem.From(err))
	}
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{p.AppRole}.Sanitize()); err != nil {
		return fmt.Errorf("provisioning: tenant %s: set role %s: %w", res.TenantID, p.AppRole, err)
	}
	return nil
}

// createAdministrator creates the administrator and AdministratorRole with
// every permission, and assigns the role to the administrator.
func createAdministrator(ctx context.Context, tx pgx.Tx, issuer string, req Request, res *Result) error {
	admin := identity.FirstAdministrator{TenantID: res.TenantID, ID: res.AdministratorID, Issuer: issuer, Subject: req.Administrator.Subject,
		DisplayName: strings.TrimSpace(req.Administrator.DisplayName), Email: req.Administrator.Email}
	if err := identity.CreateFirstAdministrator(ctx, tx, admin); err != nil {
		return fmt.Errorf("provisioning: administrator: %w", problem.From(err))
	}
	description := "The tenant's administrators: every permission, granted at provisioning."
	role, err := identity.CreateRole(ctx, AdministratorRole, "Tenant administrator", &description)
	if err != nil {
		return err
	}
	res.AdministratorRoleID = role.ID
	if err := identity.GrantEveryPermission(ctx, tx, admin, role.ID); err != nil {
		return fmt.Errorf("provisioning: %w", err)
	}
	if _, err := identity.AssignRole(ctx, res.AdministratorID, role.ID, nil, nil); err != nil {
		return err
	}
	return nil
}

// createRolesAndEntities creates the roles the configuration names and an
// active legal entity per company of the configuration.
func createRolesAndEntities(ctx context.Context, req Request, res *Result) error {
	for _, name := range req.Document.RoleNames() {
		if _, err := identity.CreateRole(ctx, name, name, nil); err != nil {
			return err
		}
		res.Roles = append(res.Roles, name)
	}
	res.LegalEntities = map[string]uuid.UUID{}
	for _, co := range req.Document.Companies {
		le, err := tenancy.CreateLegalEntity(ctx, tenancy.NewLegalEntity{Code: co.Code, Name: co.Name, CountryCode: co.Country, LocalCurrency: co.Currency,
			FiscalCalendarID: uuid.Must(uuid.NewV7())})
		if err != nil {
			return err
		}
		if _, err := tenancy.ActivateLegalEntity(ctx, le.ID); err != nil {
			return err
		}
		res.LegalEntities[co.Code] = le.ID
	}
	return nil
}

// recordIdempotency stores the result under the request's Idempotency-Key,
// when it has one, so that a retried request gets the same answer.
func (p *Provisioner) recordIdempotency(ctx context.Context, tx pgx.Tx, k *Idempotency, res Result) error {
	if k != nil {
		body, _ := json.Marshal(res) // ids, strings and a map of ids
		if _, err := tx.Exec(ctx, `INSERT INTO platform.idempotency_key (tenant_id, key, principal_id, request_hash, status, response_code, response_body, expires_at)
			VALUES ($1, $2, $3, $4, 'completed', 201, $5, $6)`, res.TenantID, KeyPrefix+k.Key, k.ActorID, k.Request.Hash, body, p.now().Add(uow.Retention)); err != nil {
			return problem.From(err)
		}
	}
	return nil
}
