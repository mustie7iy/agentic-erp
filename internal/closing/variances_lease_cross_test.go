package closing_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// withLeaseAccounts is withTemplate's document with company 2000's lease
// accounts in its chart and account determination (ADR-0073), so a lease
// can be activated and its run posts interest on 672000 and depreciation
// on 673000, both expenses.
func withLeaseAccounts(doc *config.Config) {
	withTemplate(doc)
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "160000", Name: "Right-of-use assets", Type: config.Asset},
		config.Account{Number: "260000", Name: "Lease liabilities", Type: config.Liability},
		config.Account{Number: "161000", Name: "Accumulated depreciation, right-of-use", Type: config.Asset},
		config.Account{Number: "672000", Name: "Lease interest", Type: config.Expense},
		config.Account{Number: "673000", Name: "Depreciation of right-of-use assets", Type: config.Expense})
	ad := &de.AccountDetermination
	ad.RightOfUseAsset, ad.LeaseLiability = "160000", "260000"
	ad.LeaseInterest, ad.RightOfUseDepreciation, ad.RightOfUseAccumulatedDepreciation = "672000", "673000", "161000"
}

// TestVariancesOfAnUploadedAccountPlan (V175 x V169 x V103's lease run,
// batch 114 F's cross check): a plan loaded from a planning tool's file
// with lines on the lease interest and depreciation accounts without a
// center, and one on a cost center, is the plan a close's variances
// against the plan read over the lines without a center: March's rows
// show the lease run's posted interest and depreciation beside the
// planned 500.00 and 800.00, the cost center's 999.00 left out.
func TestVariancesOfAnUploadedAccountPlan(t *testing.T) {
	e := fixture.NewWith(t, nil, withLeaseAccounts, append(append([]string{}, planPermissions...),
		"leases.contract.read", "leases.contract.write", "leases.contract.activate", "leases.run.post")...)
	center := e.CostCenterFrom(t, e.DE, "CC-LEASE", "2026-01-01", nil)
	contract, _ := e.Must(201, "POST", "/v1/lease-contracts", fmt.Sprintf(`{"legal_entity_id": %q, "lessor_id": %q, "commencement_date": "2026-03-01",
		"term_months": 12, "payment_amount": {"amount": "1000.00", "currency": "EUR"}, "payment_frequency": "monthly", "payment_timing": "arrears",
		"annual_discount_rate_percent": "6", "cost_center_id": %q}`, e.DE, e.Supplier, center), "")
	e.Must(200, "POST", "/v1/lease-contracts/"+apitest.String(t, contract, "id")+":activate", "", `"1"`)
	run, _ := e.Must(201, "POST", "/v1/lease-runs", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "fiscal_period": 3}`, e.DE), "")
	amount := func(m map[string]any, k string) string { return fmt.Sprint(m[k].(map[string]any)["amount"]) }
	interest, depreciation := amount(run, "interest_amount"), amount(run, "depreciation_amount")

	cat, _ := e.Must(201, "POST", "/v1/plan-categories", `{"code": "BUDGET", "name": "Budget 2026"}`, "")
	file := "fiscal_period,account,cost_center,profit_center,amount,currency\n3,672000,,,500.00,EUR\n3,673000,,,800.00,EUR\n" +
		"3,673000,CC-LEASE,,999.00,EUR\n"
	if code, b := e.UploadPlan(t, apitest.String(t, cat, "id"), e.DE, 2026, "lease-plan", file); code != 200 {
		t.Fatalf("upload: got %d %v, want 200", code, b)
	}
	activate(t, e.Tenant.ID, planBasis(config.PlanCentersAccount))
	got, _ := open(t, e.Client, e.DE, 3, "")
	_, rows := variances(t, e.Client, apitest.String(t, got, "id"), "basis=plan")
	var lines []string
	for _, r := range rows {
		lines = append(lines, strings.Join(strings.Fields(r)[:3], " "))
	}
	wantLines(t, "account, actual and plan", lines, []string{"672000 " + interest + " 500.00", "673000 " + depreciation + " 800.00"})
}
