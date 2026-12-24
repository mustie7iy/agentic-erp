package leases_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestBatch142LeasesErased (batch 142's cross check, erase_tenant over
// V093, V105 and V102): a tenant holding a reassessed contract (its
// modification, schedule version 2) and a contract whose payment the
// lease run posted (its payment posting, the run's payment counts) is
// erased, nothing of them left.
func TestBatch142LeasesErased(t *testing.T) {
	e := setup(t)
	id := e.active(t, office)
	e.byRun(t, office)
	e.Must(201, "POST", runs, e.runBody(2026, 1), "")
	e.modify(t, id, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-03-01",
		"payment_amount": map[string]any{"amount": "1100.00", "currency": "EUR"}, "reason": "Market rent review from March."})
	var erased map[string]int64
	pgtest.Scan(t, `SELECT platform.erase_tenant($1)`, []any{e.Tenant.ID}, &erased)
	for _, table := range []string{"leases.modification", "leases.payment_posting", "leases.run", "leases.contract"} {
		if erased[table] < 1 {
			t.Errorf("%s erased: got %d rows, want at least 1 (counts %v)", table, erased[table], erased)
		}
		var left int
		pgtest.Scan(t, `SELECT count(*) FROM `+table+` WHERE tenant_id = $1`, []any{e.Tenant.ID}, &left)
		if left != 0 {
			t.Errorf("%s left: got %d rows, want 0", table, left)
		}
	}
}
