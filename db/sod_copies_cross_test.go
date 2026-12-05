package db

import (
	"testing"

	"github.com/google/uuid"
)

// tenantRules are the tenant's segregation-of-duties rules, each as its
// pair from..to (days from today) and description, in order.
const tenantRules = `SELECT coalesce(string_agg(permission_a || '+' || permission_b || ' ' || (valid_from - current_date) || '..'
		|| coalesce((valid_to - current_date)::text, '') || ' ' || description, ', ' ORDER BY permission_a COLLATE "C", permission_b COLLATE "C"), '')
	FROM identity.sod_rule WHERE tenant_id = $1`

// TestSoDCopiesOfBothMigrations (batch 113F's integration: 000555 × 000576):
// on a database migrated from before 000555, a rule pairing
// grc.control.write with sales.price.write is copied by both: 000555
// puts grc.control.sign_off in the control write's place, 000576 puts
// sales.customer_sales_data.write in the price write's, its own and
// 000555's copy, so the pair is barred under each permission an
// operation checks, each rule once; a rule on neither copies nothing.
// 000576's up run again adds nothing.
func TestSoDCopiesOfBothMigrations(t *testing.T) {
	conn := emptyDatabase(t)
	ctx := t.Context()
	migrateBefore(t, conn, "000555_control_sign_off_permission")
	tenant, actor := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	for _, r := range [][3]string{{"grc.control.write", "sales.price.write", "Controls apart from prices"},
		{"payments.run.release", "sales.order.write", "Other"}} {
		if _, err := conn.Exec(ctx, `INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), $2, $3, $4, current_date - 30, $5)`, tenant, r[0], r[1], r[2], actor); err != nil {
			t.Fatalf("rule %s: %v", r[2], err)
		}
	}
	if _, err := migrate(ctx, conn, Migrations()); err != nil {
		t.Fatal(err)
	}
	const want = "grc.control.sign_off+sales.customer_sales_data.write 0.. Controls apart from prices, " +
		"grc.control.sign_off+sales.price.write 0.. Controls apart from prices, " +
		"grc.control.write+sales.customer_sales_data.write 0.. Controls apart from prices, " +
		"grc.control.write+sales.price.write -30.. Controls apart from prices, " +
		"payments.run.release+sales.order.write -30.. Other"
	var got string
	if err := conn.QueryRow(ctx, tenantRules, tenant).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("the rules after both copies: got %q, want %q", got, want)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, migrationNamed(t, "000576_customer_sales_data_sod_rules").Up); err != nil {
		t.Fatalf("000576's up again: %v", err)
	}
	if err := tx.QueryRow(ctx, tenantRules, tenant).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("the rules after 000576's up again: got %q, want %q", got, want)
	}
}
