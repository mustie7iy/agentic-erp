package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestControlSignOffPermission (T98e, migration 000555; ADR-0078 §14 and
// As built; product owner, 2026-12-01): signing a control off has its own
// permission, no approval one, and on a fresh database no role holds it.
func TestControlSignOffPermission(t *testing.T) {
	need(t)
	var approval bool
	var roles int
	if err := testDB.QueryRow(context.Background(), `SELECT is_approval, (SELECT count(*) FROM identity.role_permission WHERE permission_code = p.code)
		FROM ref.permission p WHERE code = 'grc.control.sign_off'`).Scan(&approval, &roles); err != nil {
		t.Fatal(err)
	}
	if approval {
		t.Error("grc.control.sign_off is an approval permission, want one that is not")
	}
	if roles != 0 {
		t.Errorf("roles holding grc.control.sign_off on a fresh database: got %d, want 0", roles)
	}
}

// signOffGrants are the tenants' grants of grc.control.sign_off, each as
// tenant/role from..to (days from today) and who made it, in order.
const signOffGrants = `SELECT coalesce(string_agg(t.n || '/' || r.code || ' ' || (rp.valid_from - current_date) || '..'
		|| coalesce((rp.valid_to - current_date)::text, '') || ' ' || CASE WHEN rp.created_by = $2 THEN 'actor' ELSE 'tenant' END, ', '
		ORDER BY t.n, r.code), '')
	FROM identity.role_permission rp JOIN identity.role r ON r.tenant_id = rp.tenant_id AND r.id = rp.role_id
	JOIN unnest($1::uuid[]) WITH ORDINALITY AS t(id, n) ON t.id = rp.tenant_id
	WHERE rp.permission_code = 'grc.control.sign_off'`

// TestControlSignOffPermissionExpand (migration 000555): the expand step
// gives grc.control.sign_off to every role holding grc.control.write today
// or from a later day, in every tenant, for the same days from today at
// the earliest and in the name of whoever made the write's grant, so no
// owner who signs today loses it; a grant ended today or before, and the
// library's other permissions, give nothing. Each segregation-of-duties
// rule naming the write in force today or from a later day is copied with
// the new permission in the write's place, so whoever it bars from signing
// today stays barred (copiedSignOffRules). Its down removes the
// permission, its grants and the rules naming it, and leaves the write.
func TestControlSignOffPermissionExpand(t *testing.T) {
	conn := emptyDatabase(t)
	ctx := t.Context()
	migrateBefore(t, conn, "000555_control_sign_off_permission")
	tenants, actor := []uuid.UUID{id(), id()}, id()
	const role = `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, $2, $3, $3, 'active', $4, $4)`
	const grant = `INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, valid_to, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, current_date + $4::int, current_date + $5::int, $6)`
	never := (*int)(nil)
	days := func(n int) *int { return &n }
	for _, g := range []struct {
		tenant         uuid.UUID
		code, perm     string
		from           int
		to             *int
		createdByActor bool
	}{
		{tenants[0], "compliance", "grc.control.write", -30, never, true},
		{tenants[0], "auditors", "grc.control.write", -30, days(20), false},
		{tenants[0], "former", "grc.control.write", -30, days(0), true},
		{tenants[0], "long_gone", "grc.control.write", -30, days(-1), true},
		{tenants[0], "next_month", "grc.control.write", 10, never, true},
		{tenants[0], "testers", "grc.control.test", -30, never, true},
		{tenants[0], "readers", "grc.control.read", -30, never, true},
		{tenants[1], "compliance", "grc.control.write", -5, never, true},
	} {
		roleID := id()
		if _, err := conn.Exec(ctx, role, g.tenant, roleID, g.code, actor); err != nil {
			t.Fatalf("role %s: %v", g.code, err)
		}
		by := actor
		if !g.createdByActor {
			by = g.tenant
		}
		if _, err := conn.Exec(ctx, grant, g.tenant, roleID, g.perm, g.from, g.to, by); err != nil {
			t.Fatalf("grant %s to %s: %v", g.perm, g.code, err)
		}
	}
	seedWriteRules(t, conn, tenants, actor)
	var before string
	if err := conn.QueryRow(ctx, signOffGrants, tenants, actor).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if before != "" {
		t.Errorf("the sign-off's grants before the migration: got %q, want none", before)
	}
	if _, err := migrate(ctx, conn, Migrations()); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := conn.QueryRow(ctx, signOffGrants, tenants, actor).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "1/auditors 0..20 tenant, 1/compliance 0.. actor, 1/next_month 10.. actor, 2/compliance 0.. actor"; got != want {
		t.Errorf("the grants given: got %q, want %q", got, want)
	}
	if err := conn.QueryRow(ctx, signOffRules, tenants, actor).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "1/grc.control.read+grc.control.sign_off 0..20 tenant Readers apart from the library, " +
		"1/grc.control.sign_off+payments.run.release 0.. actor Controls apart from releases, " +
		"1/grc.control.sign_off+tenancy.org.manage 10.. actor Controls apart from the organisation, " +
		"2/grc.control.sign_off+payments.run.release 0.. actor Controls apart from releases"; got != want {
		t.Errorf("the rules copied: got %q, want %q", got, want)
	}
	signOffPermissionDown(t, conn, tenants[0], actor)
}

// signOffRules are the tenants' segregation-of-duties rules naming
// grc.control.sign_off, each as tenant/pair from..to (days from today),
// who made it and its description, in order.
const signOffRules = `SELECT coalesce(string_agg(t.n || '/' || r.permission_a || '+' || r.permission_b || ' ' || (r.valid_from - current_date) || '..'
		|| coalesce((r.valid_to - current_date)::text, '') || ' ' || CASE WHEN r.created_by = $2 THEN 'actor' ELSE 'tenant' END || ' ' || r.description,
		', ' ORDER BY t.n, r.permission_a, r.permission_b), '')
	FROM identity.sod_rule r JOIN unnest($1::uuid[]) WITH ORDINALITY AS t(id, n) ON t.id = r.tenant_id
	WHERE 'grc.control.sign_off' IN (r.permission_a, r.permission_b)`

// seedWriteRules makes the tenants' segregation-of-duties rules before
// 000555: on the write, with it first or second in the pair, in force,
// from a later day or ended today, and a rule on another permission.
func seedWriteRules(t *testing.T, conn *pgx.Conn, tenants []uuid.UUID, actor uuid.UUID) {
	t.Helper()
	const rule = `INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, valid_to, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, $4, current_date + $5::int, current_date + $6::int, $7)`
	never := (*int)(nil)
	days := func(n int) *int { return &n }
	for _, r := range []struct {
		tenant          uuid.UUID
		a, b, about     string
		from            int
		to              *int
		createdByTenant bool
	}{
		{tenants[0], "grc.control.write", "payments.run.release", "Controls apart from releases", -30, never, false},
		{tenants[0], "grc.control.read", "grc.control.write", "Readers apart from the library", -30, days(20), true},
		{tenants[0], "grc.control.write", "tenancy.org.manage", "Controls apart from the organisation", 10, never, false},
		{tenants[0], "grc.control.write", "identity.access.manage", "Controls apart from access, ended", -30, days(0), false},
		{tenants[0], "grc.control.test", "payments.run.release", "Tests apart from releases", -30, never, false},
		{tenants[1], "grc.control.write", "payments.run.release", "Controls apart from releases", -5, never, false},
	} {
		by := actor
		if r.createdByTenant {
			by = r.tenant
		}
		if _, err := conn.Exec(t.Context(), rule, r.tenant, r.a, r.b, r.about, r.from, r.to, by); err != nil {
			t.Fatalf("rule %s: %v", r.about, err)
		}
	}
}

// signOffPermissionDown runs 000555's down after a rule naming the new
// permission was made, and checks that the permission, its grants and the
// rule are gone and that the write's grants stay.
func signOffPermissionDown(t *testing.T, conn *pgx.Conn, tenant, actor uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	// The new permission on either side of a rule (permission_a < permission_b).
	if _, err := tx.Exec(ctx, `INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), 'grc.control.sign_off', 'grc.control.write', 'Owners apart from the library', current_date, $2),
		($1, gen_random_uuid(), 'grc.control.sign_off', 'grc.risk.read', 'Owners apart from risks', current_date, $2)`,
		tenant, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, migrationNamed(t, "000555_control_sign_off_permission").Down); err != nil {
		t.Fatalf("down: %v", err)
	}
	for _, c := range []struct {
		what, sql string
		want      int
	}{
		{"grants", `SELECT count(*) FROM identity.role_permission WHERE permission_code = 'grc.control.sign_off'`, 0},
		{"rules", `SELECT count(*) FROM identity.sod_rule WHERE 'grc.control.sign_off' IN (permission_a, permission_b)`, 0},
		{"permissions", `SELECT count(*) FROM ref.permission WHERE code = 'grc.control.sign_off'`, 0},
		{"the write's grants", `SELECT count(*) FROM identity.role_permission WHERE permission_code = 'grc.control.write'`, 6},
	} {
		t.Run(c.what, func(t *testing.T) {
			var n int
			if err := tx.QueryRow(ctx, c.sql).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != c.want {
				t.Errorf("%s after the down: got %d, want %d", c.what, n, c.want)
			}
		})
	}
}

// TestControlSignOffBarredAfterTheExpand (migration 000555; batch 107F's
// cross check of T98e with the segregation-of-duties check): a person
// whose role holds grc.control.write and payments.run.release, barred
// from the write by a tenant's rule on the pair before the migration, is
// barred from grc.control.sign_off by the same check after it
// (authz.Require and authz.Effective, as Authorize judges an operation),
// while a person holding the write alone may sign.
func TestControlSignOffBarredAfterTheExpand(t *testing.T) {
	conn := emptyDatabase(t)
	ctx := t.Context()
	migrateBefore(t, conn, "000555_control_sign_off_permission")
	tenant, barred, free := id(), id(), id()
	for _, s := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, $2, $3, $3, 'active', $1, $1)`,
			[]any{tenant, barred, "treasury"}},
		{`INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, $2, $3, $3, 'active', $1, $1)`,
			[]any{tenant, free, "compliance"}},
		{`INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), $2, 'grc.control.write', current_date - 30, $1), ($1, gen_random_uuid(), $2, 'payments.run.release', current_date - 30, $1),
			($1, gen_random_uuid(), $3, 'grc.control.write', current_date - 30, $1)`, []any{tenant, barred, free}},
		{`INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, status, created_by, updated_by)
			VALUES ($1, $2, 'human', 'https://idp.example.com', 'idp|p', 'P', 'active', $1, $1)`,
			[]any{tenant, barred}},
		{`INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, status, created_by, updated_by)
			VALUES ($1, $2, 'human', 'https://idp.example.com', 'idp|q', 'Q', 'active', $1, $1)`,
			[]any{tenant, free}},
		{`INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), $2, $2, current_date - 30, $1), ($1, gen_random_uuid(), $3, $3, current_date - 30, $1)`,
			[]any{tenant, barred, free}},
		{`INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), 'grc.control.write', 'payments.run.release', 'Controls apart from releases', current_date - 30, $1)`,
			[]any{tenant}},
	} {
		if _, err := conn.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatalf("%s: %v", s.sql, err)
		}
	}
	if _, err := migrate(ctx, conn, Migrations()); err != nil {
		t.Fatal(err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	as := func(p uuid.UUID) context.Context {
		return reqctx.WithTx(reqctx.WithPrincipal(ctx, reqctx.Principal{ID: p, TenantID: tenant, Kind: reqctx.KindHuman}), tx)
	}
	var pr *problem.Problem
	if err := authz.Require(as(barred), "grc.control.sign_off"); !errors.As(err, &pr) || pr.Code != "identity.sod_conflict" {
		t.Errorf("the barred person's sign-off: got %v, want identity.sod_conflict", err)
	}
	_, held, err := authz.Effective(as(barred))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(held, " "), "grc.control.sign_off grc.control.write payments.run.release"; got != want {
		t.Errorf("the barred person's permissions barred: got %s, want %s", got, want)
	}
	if err := authz.Require(as(free), "grc.control.sign_off"); err != nil {
		t.Errorf("the free person's sign-off: got %v, want it allowed", err)
	}
}
