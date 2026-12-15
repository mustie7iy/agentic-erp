package identity

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A tenant's administrator binds the tenant's people to its identity
// providers (ADR-0031 As built (idpbind); product owner, 2026-12-15), as
// an operator does on the control plane, with BindPrincipal's own rules
// and three more, since whoever binds a person decides who signs in as
// them: a person only (agents and services stay the operators'), never
// oneself, and never a person holding access the administrator does not
// hold (no one signs in as someone with more access through the binding).
// Removing a binding clears the subject and issuer, so no token signs in
// as the person until they are bound again.

// ActiveProvider is an active identity provider as the tenant's people
// see it: its id and issuer, nothing else of the registration.
type ActiveProvider struct {
	ID        uuid.UUID
	Issuer    string
	CreatedAt time.Time
}

// ActiveProviderSort orders the tenant's active providers: oldest first.
var ActiveProviderSort = pagination.Sort{Default: "created_at", Fields: []pagination.Field{{Name: "created_at", Column: "created_at", Type: "timestamptz"}}}

// ListActiveProviders lists one page of the tenant's active identity
// providers.
func ListActiveProviders(ctx context.Context, tx pgx.Tx, ks *pagination.Keyset) ([]ActiveProvider, error) {
	q, args := ks.SQL(`SELECT id, issuer, created_at FROM identity.identity_provider WHERE status = 'active'`, nil)
	rows, _ := tx.Query(ctx, q, args...)
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ActiveProvider, error) {
		var p ActiveProvider
		return p, r.Scan(&p.ID, &p.Issuer, &p.CreatedAt)
	})
	if err != nil {
		return nil, fmt.Errorf("identity: list active identity providers: %w", err)
	}
	return ps, nil
}

// BindPerson binds the person id to the tenant's active provider with
// subject there for the request's principal, guarded by ifMatch, and
// records it: BindPrincipal under the binding's three rules, checked on the
// person's row as BindPrincipal holds it.
func BindPerson(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, providerID uuid.UUID, subject string) (Principal, error) {
	tx, actor, err := reqctx.Request(ctx)
	if err != nil {
		return Principal{}, err
	}
	guarded := func(version int32) error {
		if err := ifMatch(version); err != nil {
			return err
		}
		return mayBind(ctx, tx, actor.ID, id)
	}
	_, event, entry, err := BindPrincipal(ctx, tx, actor.ID, id, guarded, providerID, subject)
	if err != nil {
		return Principal{}, err
	}
	p, err := getPrincipal(ctx, tx, id, false)
	if err != nil {
		return Principal{}, err
	}
	return p, audit.Record(ctx, entry.Action, entry.ObjectType, id, entry.Detail, event)
}

// UnbindPerson removes the person's binding for the request's principal,
// guarded by ifMatch, under the binding's rules, and records it with the
// reason.
func UnbindPerson(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (Principal, error) {
	tx, actor, err := reqctx.Request(ctx)
	if err != nil {
		return Principal{}, err
	}
	p, err := getPrincipal(ctx, tx, id, true)
	if err != nil {
		return Principal{}, err
	}
	if err := ifMatch(p.Version); err != nil {
		return Principal{}, err
	}
	if err := mayBind(ctx, tx, actor.ID, id); err != nil {
		return Principal{}, err
	}
	if p.ExternalSubject == nil {
		return Principal{}, problem.Conflict("identity.not_bound", "The person is bound to no identity provider.")
	}
	if _, err := tx.Exec(ctx, `UPDATE identity.principal SET external_issuer = NULL, external_subject = NULL, version = version + 1, updated_by = $2
		WHERE id = $1`, id, actor.ID); err != nil {
		return Principal{}, fmt.Errorf("identity: unbind principal %s: %w", id, err)
	}
	updated, err := getPrincipal(ctx, tx, id, false)
	if err != nil {
		return Principal{}, err
	}
	return updated, audit.Record(ctx, "identity.principal.unbind", "identity.principal", id,
		map[string]any{"reason": reason, "previous_issuer": p.ExternalIssuer, "previous_subject": p.ExternalSubject},
		outbox.Event{Context: "identity", Name: "principal_unbound", AggregateType: "identity.principal", AggregateID: id,
			Payload: map[string]any{"principal_id": id, "previous_issuer": p.ExternalIssuer}})
}

// mayBind refuses a binding the actor may not change: their own, an
// agent's or a service's, that of a person who decides approvals, or that
// of a person holding access the actor may not use. The caller holds the
// person's row (FOR UPDATE), so no role or company is given to them before
// the binding commits; a permission given meanwhile to one of their roles
// is not seen, as authorization reads the actor's permissions once per
// request.
func mayBind(ctx context.Context, tx pgx.Tx, actor, id uuid.UUID) error {
	if actor == id {
		return problem.Conflict("identity.cannot_bind_self", "You cannot change how you sign in yourself; another administrator must.")
	}
	var kind string
	var approver, exceeds bool
	if err := tx.QueryRow(ctx, `SELECT kind, `+decidesApprovals+`, `+exceedsAccess+` FROM identity.principal t WHERE t.id = $2`, actor, id).
		Scan(&kind, &approver, &exceeds); err != nil {
		return fmt.Errorf("identity: access of principal %s against %s: %w", id, actor, err)
	}
	if kind != Human {
		return problem.Unprocessable("identity.not_a_person", "Only a person's binding is changed here; an operator binds agents and services.")
	}
	if approver {
		return problem.Forbidden("identity.bind_approver",
			"The person decides approvals: only an operator changes how they sign in, so no administrator can act as a second approver of their own requests.")
	}
	if exceeds {
		return problem.Forbidden("identity.bind_exceeds_access",
			"The person holds access you may not use (a permission, every company or a company you may not act in): only someone who may use all of it may change how they sign in.")
	}
	return nil
}

// targetGrant is the permissions the person t holds through any of their
// roles, active or not, valid today or later.
const targetGrant = `identity.principal_role pr
		JOIN identity.role_permission rp ON rp.tenant_id = pr.tenant_id AND rp.role_id = pr.role_id
		WHERE pr.principal_id = t.id AND (pr.valid_to IS NULL OR pr.valid_to > current_date) AND (rp.valid_to IS NULL OR rp.valid_to > current_date)`

// decidesApprovals is whether the person t holds, today or later, a
// permission that decides approvals (ref.permission.is_approval): binding
// such a person to a subject the actor controls would let one person be
// both requester and approver (ADR-0031 As built (idpbind)).
const decidesApprovals = `EXISTS (SELECT FROM ` + targetGrant + `
		  AND EXISTS (SELECT FROM ref.permission p WHERE p.code = rp.permission_code AND p.is_approval))`

// actorHolds is whether the actor ($1) holds today, through an active
// role, the permission named by the expression code, as authorization
// reads it.
func actorHolds(code string) string {
	return `EXISTS (SELECT FROM identity.principal_role apr
			JOIN identity.role ar ON ar.tenant_id = apr.tenant_id AND ar.id = apr.role_id AND ar.status = 'active'
			JOIN identity.role_permission arp ON arp.tenant_id = apr.tenant_id AND arp.role_id = apr.role_id
			WHERE apr.principal_id = $1 AND arp.permission_code = ` + code + `
			  AND current_date >= apr.valid_from AND (apr.valid_to IS NULL OR current_date < apr.valid_to)
			  AND current_date >= arp.valid_from AND (arp.valid_to IS NULL OR current_date < arp.valid_to))`
}

// exceedsAccess is whether the person t ($2) holds access the actor ($1)
// may not use: a permission through any of their roles, active or not,
// valid today or later, that the actor does not hold today through an
// active role, or holds but may not use, a segregation-of-duties rule in
// force pairing it with another the actor holds (as authorization refuses
// both); every company while the actor does not; or a company, valid
// today or later, the actor may not act in today.
var exceedsAccess = `(EXISTS (SELECT FROM ` + targetGrant + `
		  AND (NOT ` + actorHolds("rp.permission_code") + `
			OR EXISTS (SELECT FROM identity.sod_rule s
				WHERE (s.permission_a = rp.permission_code OR s.permission_b = rp.permission_code)
				  AND current_date >= s.valid_from AND (s.valid_to IS NULL OR current_date < s.valid_to)
				  AND ` + actorHolds("CASE WHEN s.permission_a = rp.permission_code THEN s.permission_b ELSE s.permission_a END") + `)))
	OR (NOT (SELECT a.all_companies FROM identity.principal a WHERE a.id = $1) AND (t.all_companies OR EXISTS (SELECT FROM identity.company_access ca
		WHERE ca.principal_id = t.id AND (ca.valid_to IS NULL OR ca.valid_to > current_date)
		  AND NOT EXISTS (SELECT FROM identity.company_access aca WHERE aca.principal_id = $1 AND aca.legal_entity_id = ca.legal_entity_id
			AND current_date >= aca.valid_from AND (aca.valid_to IS NULL OR current_date < aca.valid_to))))))`
