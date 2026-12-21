package payments_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestLeasePaymentInABankRun (batch 142's cross check, V102 x V011): the
// lease run posts a contract's March payment as the lessor's open item
// (KR, terms LEASE, net 0), which fixes no payment method; in a run for
// one house bank, the refund naming payment method T is left out with
// fixed_method_in_bank_run while the lessor's item is paid as any
// supplier item, 1,000.00 in one payment of its own items. Then the
// tenant is erased (erase_tenant over V102's and V011's tables): no
// payment posting, refund or refund exclusion is left.
func TestLeasePaymentInABankRun(t *testing.T) {
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
			CustomerReconciliation: true})
		for i, y := range fixture.Years() {
			first := int64(1 + i*100000) // a range may not repeat another year's numbers (config.RangeRepeats)
			doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "customer_refund", FiscalYear: y, Prefix: "RF",
				First: first, Last: first + 99999})
		}
		fixture.LeaseAccounts(doc, true)
	}, append(append([]string{}, perms...), "receivables.refund.request", "receivables.invoice.read", "leases.contract.read", "leases.contract.write",
		"leases.contract.activate", "leases.run.post")...)
	day := time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC)
	e := setupIn(t, f, func(cfg *app.Config) { cfg.Now = func() time.Time { return day } })
	pgtest.Exec(t, `INSERT INTO payments.payment_method (tenant_id, legal_entity_id, code, description, is_active, run_order, created_by, updated_by)
		VALUES ($1, $2, 'T', 'Transfer', true, 1, $3, $3)`, e.Tenant.ID, e.DE, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO payments.bank_ranking (tenant_id, legal_entity_id, method, currency, house_banks, created_by, updated_by)
		VALUES ($1, $2, 'T', 'EUR', '{MAIN}', $3, $3)`, e.Tenant.ID, e.DE, e.Tenant.Human.ID)
	e.bankAccount(t, e.Supplier, "DE75512108001245126199", "Lessor", "2026-01-01", "", "create")

	center := e.CostCenterFrom(t, e.DE, "CC-LEASE", "2026-01-01", nil)
	contract, _ := e.Must(201, "POST", "/v1/lease-contracts", fmt.Sprintf(`{"legal_entity_id": %q, "lessor_id": %q, "commencement_date": "2026-03-01",
		"term_months": 12, "payment_amount": {"amount": "1000.00", "currency": "EUR"}, "payment_frequency": "monthly", "payment_timing": "advance",
		"annual_discount_rate_percent": "6", "cost_center_id": %q, "payment_posting": "run"}`, e.DE, e.Supplier, center), "")
	e.Must(200, "POST", "/v1/lease-contracts/"+id(contract)+":activate", "", `"1"`)
	leaseRun, _ := e.Must(201, "POST", "/v1/lease-runs", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "fiscal_period": 3}`, e.DE), "")
	if got := leaseRun["payment_count"]; got != float64(1) {
		t.Fatalf("the lease run's payments: got %v, want March's", got)
	}

	c := e.customer(t, "BP80000005")
	e.bankAccount(t, c, "DE89370400440532013000", "Customer Five", "2026-01-01", "", "create")
	named := e.requestRefund(t, c, `, "payment_method": "T"`, e.customerCredit(t, c, "25.00"))
	bank := e.run(t, "2026-03-31", "2026-03-31")
	if got := e.refundExclusions(t, bank)[named["document_number"].(string)]; got != "fixed_method_in_bank_run 25.00" {
		t.Errorf("the refund naming T in a bank run: got %q, want it left out with fixed_method_in_bank_run 25.00", got)
	}
	lessor := byKind(e.payments(t, bank))[e.Supplier.String()+" items"]
	if lessor == nil {
		t.Fatal("the lessor's payment: got none, want the lease item paid")
	}
	if got := lessor["amount"].(map[string]any)["amount"]; got != "1000.00" {
		t.Errorf("the lessor's payment: got %v, want 1000.00, the lease run's item", got)
	}
	if got := len(lessor["items"].([]any)); got != 1 {
		t.Errorf("the lessor's payment items: got %d, want the lease run's one", got)
	}
	var erased map[string]int64
	pgtest.Scan(t, `SELECT platform.erase_tenant($1)`, []any{e.Tenant.ID}, &erased)
	for _, table := range []string{"leases.payment_posting", "receivables.customer_refund", "payments.refund_exclusion"} {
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
