// Package authz authorizes every operation against the contract: the
// operation's x-permission (or its entity's, x-entity-permissions) and any
// x-also-permissions must be among the principal's current permissions,
// operations marked
// x-agent: false refuse agents and services, an agent acts within its
// autonomy level (ADR-0036),
// and a principal whose permissions break a segregation-of-duties rule may
// not use either permission of the rule (ADR-0010), and an operation
// marked x-step-up asks the person for a recent sign-in with a second
// factor (ADR-0031 As built, ADR-0052 §5). Company access depends on the
// resource and is checked by the handler with Companies.
package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Authorizer checks operations from the contract.
type Authorizer struct {
	ops map[string]api.Operation
	// StepUp is the deployment's rule for the operations marked x-step-up
	// (authn.CheckStepUp); the zero rule refuses them, as a server wired
	// without a window must not let them pass.
	StepUp authn.StepUp
	// Now is the clock a sign-in's age is judged by; nil: the wall clock.
	Now func() time.Time
}

// New uses the operations of the API contract; set StepUp before serving
// an operation marked x-step-up.
func New(ops map[string]api.Operation) *Authorizer { return &Authorizer{ops: ops} }

var errOutsideRequest = errors.New("authz: no transaction and principal in context")

// Permissions returns the principal's permissions today: through active roles
// and grants whose validity includes the current date.
func Permissions(ctx context.Context) (map[string]bool, error) {
	tx, ok := reqctx.TxFrom(ctx)
	p, ok2 := reqctx.PrincipalFrom(ctx)
	if !ok || !ok2 {
		return nil, errOutsideRequest
	}
	// CollectRows below returns the query's error.
	rows, _ := tx.Query(ctx, `SELECT DISTINCT rp.permission_code FROM `+roleGrants+` AND pr.principal_id = $1`, p.ID)
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("authz: permissions: %w", err)
	}
	own := Own(p.Kind)
	set := make(map[string]bool, len(codes)+len(own))
	for _, c := range slices.Concat(codes, own) {
		set[c] = true
	}
	return set, nil
}

// roleGrants is what principals hold through their roles today: their
// role assignments joined to their active roles' permissions, both valid
// on the database's date. The caller adds the principal (and permission)
// to its WHERE.
const roleGrants = `identity.principal_role pr
		JOIN identity.role r ON r.tenant_id = pr.tenant_id AND r.id = pr.role_id AND r.status = 'active'
		JOIN identity.role_permission rp ON rp.tenant_id = pr.tenant_id AND rp.role_id = pr.role_id
		WHERE current_date >= pr.valid_from AND (pr.valid_to IS NULL OR current_date < pr.valid_to)
		  AND current_date >= rp.valid_from AND (rp.valid_to IS NULL OR current_date < rp.valid_to)`

// everyonesOwn are the permissions every principal holds, person, agent or
// service, whatever its roles: reading who it is and the names of the
// principals on what it sees (ADR-0052 G2, G3). A role made later would
// lack a grant, and a principal without roles must still learn that it
// has none.
var everyonesOwn = []string{"identity.self.read"}

// personsOwn are the permissions every person holds besides, whatever
// their roles: acting on their own sign-in alone. Ending one's own session
// must not depend on a role an administrator remembered to grant (ADR-0052
// G9), and a person without roles must be able to sign out too.
var personsOwn = []string{"identity.session.end"}

// Own returns the permissions a principal of the kind holds whatever its
// roles (a new slice).
func Own(kind string) []string {
	if kind == reqctx.KindHuman {
		return slices.Concat(everyonesOwn, personsOwn)
	}
	return slices.Clone(everyonesOwn)
}

// IsOwn reports whether some principals hold the permission whatever their
// roles: a segregation-of-duties rule naming it would bar everyone holding
// the other.
func IsOwn(permission string) bool {
	return slices.Contains(everyonesOwn, permission) || slices.Contains(personsOwn, permission)
}

// Effective splits the principal's permissions as Authorize decides them
// (getCurrentPrincipal, ADR-0052 G2): those it may use now, and those it
// holds but may not use, as it holds both permissions of a
// segregation-of-duties rule in force. Both are sorted.
func Effective(ctx context.Context) (usable, barred []string, err error) {
	set, err := Permissions(ctx)
	if err != nil {
		return nil, nil, err
	}
	tx, _ := reqctx.TxFrom(ctx) // Permissions found it
	// CollectRows below returns the query's error.
	rows, _ := tx.Query(ctx, `SELECT permission_a, permission_b FROM identity.sod_rule
		WHERE current_date >= valid_from AND (valid_to IS NULL OR current_date < valid_to)`)
	pairs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) ([2]string, error) {
		var p [2]string
		return p, r.Scan(&p[0], &p[1])
	})
	if err != nil {
		return nil, nil, fmt.Errorf("authz: sod rules: %w", err)
	}
	bar := map[string]bool{}
	for _, p := range pairs {
		if set[p[0]] && set[p[1]] {
			bar[p[0]], bar[p[1]] = true, true
		}
	}
	for c := range set {
		if bar[c] {
			barred = append(barred, c)
		} else {
			usable = append(usable, c)
		}
	}
	slices.Sort(usable)
	slices.Sort(barred)
	return usable, barred, nil
}

// Require checks permissions beyond the operation's own (for example the
// approval permission of an object type) as Authorize checks the
// operation's: each must be held, the first missing in the order given is
// 403 identity.permission_missing, and one a segregation-of-duties rule in
// force bars is 403 identity.sod_conflict (ADR-0010 As built 2026-11-02).
// People, agents and services are held to it alike, as Authorize holds them.
func Require(ctx context.Context, permissions ...string) error {
	tx, ok := reqctx.TxFrom(ctx)
	if !ok {
		return errOutsideRequest
	}
	return holdsAll(ctx, tx, permissions)
}

// MayUse reports whether the principal may use the permission, as
// Authorize decides it: held, and not barred by a segregation-of-duties
// rule in force. It is for a step a missing permission skips rather than
// refuses, and for what a response embeds only for a caller who may read
// it (04 §4.4: an expansion never crosses permissions), where a 403 would
// refuse the whole request.
func MayUse(ctx context.Context, permission string) (bool, error) {
	set, err := Permissions(ctx)
	if err != nil || !set[permission] {
		return false, err
	}
	tx, _ := reqctx.TxFrom(ctx) // Permissions found it
	other, err := barredBy(ctx, tx, permission, set)
	if err != nil {
		return false, err // fails closed: an unread rule may bar it
	}
	return other == "", nil
}

// Expansions is expand without the expansion name when the principal may
// not use permission (MayUse), the one reading what it embeds requires (04 §4.4):
// the resource is answered without the copy rather than refused. The
// permissions are read only when name was asked for, so a page checks
// once for all its items.
func Expansions(ctx context.Context, expand []string, name, permission string) ([]string, error) {
	if !slices.Contains(expand, name) {
		return expand, nil
	}
	may, err := MayUse(ctx, permission)
	if err != nil || may {
		return expand, err
	}
	return slices.DeleteFunc(slices.Clone(expand), func(s string) bool { return s == name }), nil
}

// Authorize checks the operation's agent rule, permissions, the
// segregation-of-duties rules that involve them and, for an operation
// marked x-step-up, the person's recent sign-in with a second factor.
func (a *Authorizer) Authorize(ctx context.Context, operationID string) error {
	return a.AuthorizeEntity(ctx, operationID, "")
}

// AuthorizeEntity is Authorize for an operation whose permission depends on
// its {entity} path parameter (x-entity-permissions): the permission is the
// entity's, and an entity the operation does not list is 404, as nothing is
// served for it. entity is ignored by an operation with x-permission.
func (a *Authorizer) AuthorizeEntity(ctx context.Context, operationID, entity string) error {
	op, ok := a.ops[operationID]
	if !ok {
		return fmt.Errorf("authz: operation %q is not in the contract", operationID)
	}
	p, ok := reqctx.PrincipalFrom(ctx)
	tx, ok2 := reqctx.TxFrom(ctx)
	if !ok || !ok2 {
		return errOutsideRequest
	}
	// A step-up is a person's: the contract's parser refuses x-step-up
	// without x-agent: false, and an agent or a service is refused here
	// even so, as it signs in to no provider.
	if (!op.AgentAllowed || op.StepUp) && p.Kind != reqctx.KindHuman {
		return problem.Forbidden("identity.agent_not_allowed", "Only a person may perform this operation.")
	}
	if p.Kind == reqctx.KindAgent {
		if err := withinAutonomy(ctx, tx, p.ID, op); err != nil {
			return err
		}
	}
	permission := op.Permission
	if op.EntityPermissions != nil {
		if permission = op.EntityPermissions[entity]; permission == "" {
			return problem.NotFound("Nothing is served for this entity.")
		}
	}
	// An operation with x-entity-permissions has no x-also-permissions:
	// the contract's parser refuses the two together.
	if err := holdsAll(ctx, tx, append([]string{permission}, op.AlsoPermissions...)); err != nil || !op.StepUp {
		return err
	}
	return a.steppedUp(ctx)
}

// steppedUp asks the person for a recent sign-in with a second factor
// (authn.CheckStepUp; ADR-0031 As built, product owner 2026-12-15) and
// records how they signed in on the operation's audit entries (ADR-0011).
// It comes after the permissions, so that only a person who may perform
// the operation is sent to sign in again, and before the handler, so that
// a refusal changes nothing. Work in the process acting as a person has
// no token, shows no sign-in and is refused.
func (a *Authorizer) steppedUp(ctx context.Context) error {
	c, _ := reqctx.ClaimsFrom(ctx) // none: work in the process, which CheckStepUp refuses as never signed in
	if err := authn.CheckStepUp(c, a.StepUp, clock.Now(a.Now)); err != nil {
		return err
	}
	facts := map[string]any{"auth_time": c.AuthTime.UTC().Format(time.RFC3339)}
	if c.ACR != "" {
		facts["acr"] = c.ACR
	}
	if len(c.AMR) > 0 {
		facts["amr"] = c.AMR
	}
	return audit.Authenticated(ctx, facts)
}

// holdsAll refuses the operation unless the principal holds every one of
// the permissions, each free of a segregation-of-duties conflict.
func holdsAll(ctx context.Context, tx pgx.Tx, permissions []string) error {
	set, err := Permissions(ctx)
	if err != nil {
		return err
	}
	for _, permission := range permissions {
		if !set[permission] {
			return problem.Forbidden("identity.permission_missing", "This action requires the permission "+permission+".")
		}
	}
	for _, permission := range permissions {
		if err := checkSoD(ctx, tx, permission, set); err != nil {
			return err
		}
	}
	return nil
}

// withinAutonomy refuses an agent an operation above its autonomy level,
// read from its profile; an agent without one is at level 0.
func withinAutonomy(ctx context.Context, tx pgx.Tx, agent uuid.UUID, op api.Operation) error {
	need := op.Level()
	if need == api.LevelReads {
		return nil
	}
	return atLevel(ctx, tx, agent, need, "the operation")
}

// RequireWrites refuses an agent below level 2 a part of an operation that
// does more than propose, though the operation itself proposes (creating
// an order from a requisition reserves the requisition, ADR-0036); what
// names the part. People and services are not asked; an agent at level 0
// never gets this far (its operation is refused first), and level 3 passes
// as 2.
func RequireWrites(ctx context.Context, what string) error {
	tx, ok := reqctx.TxFrom(ctx)
	p, ok2 := reqctx.PrincipalFrom(ctx)
	if !ok || !ok2 {
		return errOutsideRequest
	}
	if p.Kind != reqctx.KindAgent {
		return nil
	}
	return atLevel(ctx, tx, p.ID, api.LevelWrites, what)
}

// Level is agent's autonomy level, read from its profile in tx; an agent
// without one is at level 0.
func Level(ctx context.Context, tx pgx.Tx, agent uuid.UUID) (int32, error) {
	var level int32
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT autonomy_level FROM identity.agent_profile WHERE principal_id = $1), 0)`, agent).Scan(&level); err != nil {
		return 0, fmt.Errorf("authz: autonomy level: %w", err)
	}
	return level, nil
}

// atLevel refuses an agent whose level is below need.
func atLevel(ctx context.Context, tx pgx.Tx, agent uuid.UUID, need int, what string) error {
	level, err := Level(ctx, tx, agent)
	if err != nil {
		return err
	}
	if int(level) < need {
		return problem.Forbidden("identity.autonomy_insufficient",
			fmt.Sprintf("This agent's autonomy level is %d; %s needs %d (an administrator raises it in the agent's profile).", level, what, need))
	}
	return nil
}

// checkSoD refuses a permission while the principal also holds the other
// permission of a rule in force today. The identity context refuses grants
// that would create such a conflict; this check covers conflicts that exist
// anyway (rules introduced while grants were already in place, or grants
// made outside the API).
func checkSoD(ctx context.Context, tx pgx.Tx, permission string, held map[string]bool) error {
	other, err := barredBy(ctx, tx, permission, held)
	if err != nil || other == "" {
		return err
	}
	return problem.Forbidden("identity.sod_conflict",
		"Segregation of duties: you hold both "+permission+" and "+other+", so you may use neither until one is removed.")
}

// barredBy is the held permission a segregation-of-duties rule in force
// pairs with permission, which bars both; "" when none does.
func barredBy(ctx context.Context, tx pgx.Tx, permission string, held map[string]bool) (string, error) {
	// CollectRows below returns the query's error.
	rows, _ := tx.Query(ctx, `SELECT CASE WHEN permission_a = $1 THEN permission_b ELSE permission_a END
		FROM identity.sod_rule
		WHERE (permission_a = $1 OR permission_b = $1)
		  AND current_date >= valid_from AND (valid_to IS NULL OR current_date < valid_to)`, permission)
	others, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", fmt.Errorf("authz: sod rules: %w", err)
	}
	for _, other := range others {
		if held[other] {
			return other, nil
		}
	}
	return "", nil
}

// Access is the set of legal entities a principal may act in today.
type Access struct {
	All bool        // all_companies: every legal entity, present and future
	IDs []uuid.UUID // otherwise, the legal entities of current company access grants
}

// Allows reports whether the legal entity is accessible.
func (a Access) Allows(legalEntity uuid.UUID) bool {
	if a.All {
		return true
	}
	for _, id := range a.IDs {
		if id == legalEntity {
			return true
		}
	}
	return false
}

// Visible finishes reading one company-scoped row by id, given the read's
// error and the row's legal entity. No row, or a row in a legal entity
// outside access, is notFound: the caller cannot tell the two apart, so ids
// of other companies cannot be probed (04-api-design §4.9). Any other read
// error comes back wrapped with the formatted context, as errs.Wrapf does;
// nil means the row is there and the caller may see it.
func Visible(err error, access Access, legalEntity uuid.UUID, notFound error, format string, args ...any) error {
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !access.Allows(legalEntity)) {
		return notFound
	}
	return errs.Wrapf(err, format, args...)
}

// Assignability is whether a principal may be handed work of a company,
// and if not, which rule keeps it from it.
type Assignability int

// Assignable: the principal may be assigned the work. NotActivePerson: it
// is an agent, a service, blocked, deprovisioned or not the tenant's.
// NoCompanyAccess: it is an active person who may not act in the company.
// LacksPermission: it is an active person of the company who may not use
// the permission the work needs (AssignableWith).
const (
	Assignable Assignability = iota
	NotActivePerson
	NoCompanyAccess
	LacksPermission
)

// AssignableTo judges a principal as the assignee of work of a company,
// read in the request's transaction: work is people's, so an active
// person of the tenant who may act in the company, or one would be
// handed work they cannot see (a close task, ADR-0058 §6 and the product
// owner, 2026-11-04; a dispute case, ADR-0065 As built T86a).
func AssignableTo(ctx context.Context, principal, legalEntity uuid.UUID) (Assignability, error) {
	tx, ok := reqctx.TxFrom(ctx)
	if !ok {
		return 0, errOutsideRequest
	}
	var person bool
	err := tx.QueryRow(ctx, `SELECT kind = 'human' AND status = 'active' FROM identity.principal WHERE id = $1`, principal).Scan(&person)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !person) {
		return NotActivePerson, nil
	}
	if err != nil {
		return 0, fmt.Errorf("authz: principal %s: %w", principal, err)
	}
	access, err := CompaniesOf(ctx, principal)
	if err != nil {
		return 0, err
	}
	if !access.Allows(legalEntity) {
		return NoCompanyAccess, nil
	}
	return Assignable, nil
}

// AssignableWith judges a principal as the assignee of work of a company
// that needs a permission (a customer's collector, ADR-0065 As built
// T76j): AssignableTo's rule, and the person may use the permission as
// Authorize decides it for their own requests (Holders).
func AssignableWith(ctx context.Context, principal, legalEntity uuid.UUID, permission string) (Assignability, error) {
	a, err := AssignableTo(ctx, principal, legalEntity)
	if err != nil || a != Assignable {
		return a, err
	}
	may, err := Holders(ctx, []uuid.UUID{principal}, legalEntity, permission)
	if err != nil {
		return 0, err
	}
	if !may[principal] {
		return LacksPermission, nil
	}
	return Assignable, nil
}

// Unassignable is how a context refuses a principal who may not be handed
// its work that needs a permission (a customer's collector, an expense
// report's employee): its problem code and detail, and the request field
// that names the principal.
type Unassignable struct {
	Code, Detail, Field string
}

// Refusal answers a judgement of AssignableWith: nil when the principal is
// Assignable, else a 422 with u's code and detail whose field error says
// which rule the principal fails, naming the company by its code and the
// permission the work needs.
func (u Unassignable) Refusal(a Assignability, company, permission string) error {
	var want string
	switch a {
	case Assignable:
		return nil
	case NoCompanyAccess:
		want = "a person with access to company " + company
	case LacksPermission:
		want = "a person who may use " + permission
	default:
		want = "an active person of the tenant"
	}
	return problem.Unprocessable(u.Code, u.Detail, problem.FieldError{Field: u.Field, Code: "invalid", Message: want})
}

// Holders reports, in one read in the request's transaction, which of the
// principals AssignableWith would judge Assignable now: active persons of
// the tenant who may act in the company and hold the permission, through
// a role or as their own (Own), barred by no segregation-of-duties rule
// in force (MayUse's rule). Work assigned earlier reads with it whether
// its assignee still may do it. The others are absent.
func Holders(ctx context.Context, principals []uuid.UUID, legalEntity uuid.UUID, permission string) (map[uuid.UUID]bool, error) {
	tx, ok := reqctx.TxFrom(ctx)
	if !ok {
		return nil, errOutsideRequest
	}
	own := Own(reqctx.KindHuman)
	// CollectRows below returns the query's error.
	rows, _ := tx.Query(ctx, `SELECT p.id FROM identity.principal p
		WHERE p.id = ANY($1) AND p.kind = 'human' AND p.status = 'active'
		  AND (p.all_companies OR EXISTS (SELECT FROM identity.company_access ca WHERE ca.tenant_id = p.tenant_id AND ca.principal_id = p.id
		    AND ca.legal_entity_id = $2 AND current_date >= ca.valid_from AND (ca.valid_to IS NULL OR current_date < ca.valid_to)))
		  AND ($3 = ANY($4) OR EXISTS (SELECT FROM `+roleGrants+` AND pr.principal_id = p.id AND rp.permission_code = $3))
		  AND NOT EXISTS (SELECT FROM identity.sod_rule s, LATERAL (SELECT CASE WHEN s.permission_a = $3 THEN s.permission_b ELSE s.permission_a END) o(code)
		    WHERE (s.permission_a = $3 OR s.permission_b = $3) AND current_date >= s.valid_from AND (s.valid_to IS NULL OR current_date < s.valid_to)
		      AND (o.code = ANY($4) OR EXISTS (SELECT FROM `+roleGrants+` AND pr.principal_id = p.id AND rp.permission_code = o.code)))
		ORDER BY p.id`, principals, legalEntity, permission, own)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("authz: holders of %s in company %s: %w", permission, legalEntity, err)
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// Companies returns the principal's legal entity access. Contexts filter
// every read and write of company-scoped resources with it, and answer 404
// for resources outside it, so ids cannot be probed (04-api-design §4.9).
//
// A system principal (an in-process job, never a token holder) acting for
// the companies of its work (ActingFor) has that access.
func Companies(ctx context.Context) (Access, error) {
	p, ok := reqctx.PrincipalFrom(ctx)
	if !ok {
		return Access{}, errOutsideRequest
	}
	if a, ok := ctx.Value(actingForKey{}).(Access); ok && p.Kind == reqctx.KindSystem {
		return a, nil
	}
	return CompaniesOf(ctx, p.ID)
}

type actingForKey struct{}

// ActingFor gives a system principal the companies of the work it does,
// for Companies to answer (ADR-0061 §4: an e-invoice fetch acts for the
// company a document is addressed to when it enters it); the principal of
// any other kind keeps its own access.
func ActingFor(ctx context.Context, companies ...uuid.UUID) context.Context {
	return context.WithValue(ctx, actingForKey{}, Access{IDs: companies})
}

// CompaniesOf returns the legal entity access of a principal of the tenant,
// read in the request's transaction: a context that hands work to another
// person checks that person may act in the work's company (a close task's
// assignee, ADR-0058 §6). Access is judged on the database's date, as the
// principal's own requests judge it.
func CompaniesOf(ctx context.Context, principal uuid.UUID) (Access, error) {
	tx, ok := reqctx.TxFrom(ctx)
	if !ok {
		return Access{}, errOutsideRequest
	}
	var a Access
	err := tx.QueryRow(ctx, `SELECT p.all_companies, coalesce(array_agg(ca.legal_entity_id) FILTER (WHERE ca.id IS NOT NULL), '{}')
		FROM identity.principal p
		LEFT JOIN identity.company_access ca ON ca.tenant_id = p.tenant_id AND ca.principal_id = p.id
		  AND current_date >= ca.valid_from AND (ca.valid_to IS NULL OR current_date < ca.valid_to)
		WHERE p.id = $1
		GROUP BY p.all_companies`, principal).Scan(&a.All, &a.IDs)
	if err != nil {
		return Access{}, fmt.Errorf("authz: company access of %s: %w", principal, err)
	}
	return a, nil
}
