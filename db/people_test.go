package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// People of a seeded tenant under a segregation-of-duties rule, shared by
// the migrations that add or copy such rules (000555's sign-off
// permission, 000576's customer sales data copies).

// asPerson is the request context of the tenant's person p on tx.
func asPerson(ctx context.Context, tx pgx.Tx, tenant, p uuid.UUID) context.Context {
	return reqctx.WithTx(reqctx.WithPrincipal(ctx, reqctx.Principal{ID: p, TenantID: tenant, Kind: reqctx.KindHuman}), tx)
}

// person is a person of a seeded tenant: its id, which its one role
// shares, the role's code and the permissions the role holds.
type person struct {
	id    uuid.UUID
	code  string
	holds []string
}

// seedPeopleUnderRule makes each person, active, with a role of its own
// holding its permissions since 30 days ago, and the tenant's
// segregation-of-duties rule on the pair (in canonical order) in force
// since then.
func seedPeopleUnderRule(t *testing.T, conn *pgx.Conn, tenant uuid.UUID, rule [2]string, people ...person) {
	t.Helper()
	ctx := t.Context()
	for _, p := range people {
		for _, s := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, $2, $3, $3, 'active', $1, $1)`,
				[]any{tenant, p.id, p.code}},
			{`INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
				SELECT $1, gen_random_uuid(), $2, code, current_date - 30, $1 FROM unnest($3::text[]) AS code`, []any{tenant, p.id, p.holds}},
			{`INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, status, created_by, updated_by)
				VALUES ($1, $2, 'human', 'https://idp.example.com', 'idp|' || $3, $3, 'active', $1, $1)`, []any{tenant, p.id, p.code}},
			{`INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by)
				VALUES ($1, gen_random_uuid(), $2, $2, current_date - 30, $1)`, []any{tenant, p.id}},
		} {
			if _, err := conn.Exec(ctx, s.sql, s.args...); err != nil {
				t.Fatalf("%s: %v", s.sql, err)
			}
		}
	}
	if _, err := conn.Exec(ctx, `INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, 'Seeded', current_date - 30, $1)`, tenant, rule[0], rule[1]); err != nil {
		t.Fatalf("rule %v: %v", rule, err)
	}
}
