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

// csdRules are the tenants' segregation-of-duties rules naming a customer
// sales data permission, each as tenant/pair from..to (days from today),
// who made it and its description, in order.
const csdRules = `SELECT coalesce(string_agg(t.n || '/' || r.permission_a || '+' || r.permission_b || ' ' || (r.valid_from - current_date) || '..'
		|| coalesce((r.valid_to - current_date)::text, '') || ' ' || CASE WHEN r.created_by = $2 THEN 'actor' ELSE 'tenant' END || ' ' || r.description,
		', ' ORDER BY t.n, r.permission_a COLLATE "C", r.permission_b COLLATE "C"), '')
	FROM identity.sod_rule r JOIN unnest($1::uuid[]) WITH ORDINALITY AS t(id, n) ON t.id = r.tenant_id
	WHERE r.permission_a LIKE 'sales.customer_sales_data.%' OR r.permission_b LIKE 'sales.customer_sales_data.%'`

// TestCustomerSalesDataSoDRules (migration 000576): each rule naming
// sales.price.read or .write in force today or from a later day is copied
// with the customer sales data permission in that one's place, in every
// tenant, for the same days from today at the earliest, with its
// description and in its maker's name; a rule naming both is copied for
// each; an ended rule, a rule pairing a price permission with a customer
// sales data one and rules on other permissions give nothing; a copy
// whose pair the tenant already has a rule on for some of its days is not
// added. A second up adds nothing, and the down removes the copies alone.
func TestCustomerSalesDataSoDRules(t *testing.T) {
	conn := emptyDatabase(t)
	ctx := t.Context()
	migrateBefore(t, conn, "000576_customer_sales_data_sod_rules")
	tenants, actor := []uuid.UUID{id(), id()}, id()
	seedPriceRules(t, conn, tenants, actor)
	if _, err := migrate(ctx, conn, Migrations()); err != nil {
		t.Fatal(err)
	}
	const want = "1/identity.access.manage+sales.customer_sales_data.write 0..20 actor C, " +
		"1/payments.run.release+sales.customer_sales_data.read -5..5 actor Own, " +
		"1/payments.run.release+sales.customer_sales_data.write 0.. actor A, " +
		"1/sales.customer_sales_data.read+sales.price.write 0.. actor E, " +
		"1/sales.customer_sales_data.read+tenancy.org.manage 10.. tenant B, " +
		"1/sales.customer_sales_data.write+sales.price.read -10.. actor G, " +
		"1/sales.customer_sales_data.write+sales.price.write -10.. actor F, " +
		"2/payments.run.release+sales.customer_sales_data.write 0.. actor A"
	if got := csdRulesOf(t, conn, tenants, actor); got != want {
		t.Errorf("the rules after the up: got %q, want %q", got, want)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, migrationNamed(t, "000576_customer_sales_data_sod_rules").Up); err != nil {
		t.Fatalf("the up again: %v", err)
	}
	if got := csdRulesOf(t, tx, tenants, actor); got != want {
		t.Errorf("the rules after a second up: got %q, want %q", got, want)
	}
	if _, err := tx.Exec(ctx, migrationNamed(t, "000576_customer_sales_data_sod_rules").Down); err != nil {
		t.Fatalf("down: %v", err)
	}
	const own = "1/payments.run.release+sales.customer_sales_data.read -5..5 actor Own, " +
		"1/sales.customer_sales_data.write+sales.price.read -10.. actor G, " +
		"1/sales.customer_sales_data.write+sales.price.write -10.. actor F"
	if got := csdRulesOf(t, tx, tenants, actor); got != own {
		t.Errorf("the rules after the down: got %q, want the tenant's own %q", got, own)
	}
	var sources int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM identity.sod_rule
		WHERE permission_a NOT LIKE 'sales.customer_sales_data.%' AND permission_b NOT LIKE 'sales.customer_sales_data.%'`).Scan(&sources); err != nil {
		t.Fatal(err)
	}
	if sources != 8 {
		t.Errorf("the other rules after the down: got %d, want the 8 seeded", sources)
	}
}

// csdRulesOf reads csdRules on q.
func csdRulesOf(t *testing.T, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, tenants []uuid.UUID, actor uuid.UUID) string {
	t.Helper()
	var got string
	if err := q.QueryRow(t.Context(), csdRules, tenants, actor).Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

// seedPriceRules makes the tenants' rules before 000576 and after 000394:
// on a price permission first or second in the pair, in force, from a
// later day, ending later or ended today; on both price permissions; on a
// price and a customer sales data permission (F, G: G also has the pair
// E's copy would take); a tenant's own rule on a copy's pair (Own, beside
// D); and a rule on other permissions (H).
func seedPriceRules(t *testing.T, conn *pgx.Conn, tenants []uuid.UUID, actor uuid.UUID) {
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
		{tenants[0], "payments.run.release", "sales.price.write", "A", -30, never, false},
		{tenants[0], "sales.price.read", "tenancy.org.manage", "B", 10, never, true},
		{tenants[0], "identity.access.manage", "sales.price.write", "C", -30, days(20), false},
		{tenants[0], "sales.order.write", "sales.price.write", "Ended", -30, days(0), false},
		{tenants[0], "payments.run.release", "sales.price.read", "D", -30, never, false},
		{tenants[0], "payments.run.release", "sales.customer_sales_data.read", "Own", -5, days(5), false},
		{tenants[0], "sales.price.read", "sales.price.write", "E", -30, never, false},
		{tenants[0], "sales.customer_sales_data.write", "sales.price.write", "F", -10, never, false},
		{tenants[0], "sales.customer_sales_data.write", "sales.price.read", "G", -10, never, false},
		{tenants[0], "payments.run.release", "sales.order.write", "H", -30, never, false},
		{tenants[1], "payments.run.release", "sales.price.write", "A", -5, never, false},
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

// TestCustomerSalesDataBarredAfterTheCopy (migration 000576; A006): a
// person whose role holds sales.price.write and payments.run.release, and
// sales.customer_sales_data.write as 000394 copied it, may set up
// customers' sales data before the migration although a tenant's rule
// bars the pair, and after it is barred from the write by the same check
// (authz.Require and authz.Effective, as Authorize judges an operation),
// keeping every grant; a person holding the price write and the customer
// sales data write alone may still set them up.
func TestCustomerSalesDataBarredAfterTheCopy(t *testing.T) {
	conn := emptyDatabase(t)
	ctx := t.Context()
	migrateBefore(t, conn, "000576_customer_sales_data_sod_rules")
	tenant, barred, free := id(), id(), id()
	seedPeopleUnderRule(t, conn, tenant, [2]string{"payments.run.release", "sales.price.write"},
		person{barred, "pricing_and_treasury", []string{"sales.price.write", "sales.customer_sales_data.write", "payments.run.release"}},
		person{free, "pricing", []string{"sales.price.write", "sales.customer_sales_data.write"}})
	if err := requireCustomerSalesDataWrite(t, conn, tenant, barred); err != nil {
		t.Errorf("the barred person's write before the copy: got %v, want it allowed (the gap 000576 closes)", err)
	}
	if _, err := migrate(ctx, conn, Migrations()); err != nil {
		t.Fatal(err)
	}
	var pr *problem.Problem
	if err := requireCustomerSalesDataWrite(t, conn, tenant, barred); !errors.As(err, &pr) || pr.Code != "identity.sod_conflict" {
		t.Errorf("the barred person's write: got %v, want identity.sod_conflict", err)
	}
	if err := requireCustomerSalesDataWrite(t, conn, tenant, free); err != nil {
		t.Errorf("the free person's write: got %v, want it allowed", err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	usable, held, err := authz.Effective(asPerson(ctx, tx, tenant, barred))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(held, " "), "payments.run.release sales.customer_sales_data.write sales.price.write"; got != want {
		t.Errorf("the barred person's permissions barred: got %s, want %s", got, want)
	}
	if got, want := strings.Join(usable, " "), "identity.self.read identity.session.end"; got != want {
		t.Errorf("the barred person's permissions usable: got %s, want %s", got, want)
	}
}

// asPerson is the request context of the tenant's person p on tx.
func asPerson(ctx context.Context, tx pgx.Tx, tenant, p uuid.UUID) context.Context {
	return reqctx.WithTx(reqctx.WithPrincipal(ctx, reqctx.Principal{ID: p, TenantID: tenant, Kind: reqctx.KindHuman}), tx)
}

// requireCustomerSalesDataWrite is authz.Require of the customer sales
// data write for the tenant's person p, in a transaction of its own.
func requireCustomerSalesDataWrite(t *testing.T, conn *pgx.Conn, tenant, p uuid.UUID) error {
	t.Helper()
	ctx := t.Context()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	return authz.Require(asPerson(ctx, tx, tenant, p), "sales.customer_sales_data.write")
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
