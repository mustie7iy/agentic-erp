package receivables_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// TestDownPaymentUnderReverseCharge (batch 113F's integration, V005 ×
// A004; ADR-0049 As built A004): a down payment under the reverse-charge
// supply code DRS is refused naming its tax code, whether the company
// taxes an advance at receipt or has no rule, since how an advance under
// the domestic reverse charge is taxed is not confirmed; a down payment
// under S5 is requested and received as before, its VAT included, and the
// credit exposure, which counts it at the gross amount received (A011),
// is the same after the refusal as before it.
func TestDownPaymentUnderReverseCharge(t *testing.T) {
	withDRS := func(c *config.Company) { c.TaxCodes = append(c.TaxCodes, fixture.ReverseChargeSupply("230000")) }
	for name, rule := range map[string]*config.DownPaymentTax{"taxed at receipt": &advanceRule, "no rule": nil} {
		t.Run(name, func(t *testing.T) {
			e := advanceEnv(t, rule, withDRS)
			e.Tenant.Grant(t, "credit.limit.read", e.Tenant.Human)
			dp := e.requested(t, e.advance("10500.00", "S5", "AE-DU"))
			if got, want := amount(t, dp, "tax_amount"), "500.00 AED"; got != want {
				t.Errorf("the S5 down payment's tax_amount: got %s, want %s", got, want)
			}
			e.received(t, dp, e.receipt(t, 1050000, "2026-03-20").ID)
			before := e.exposure(t)
			if want := "1 items, -10500.00 AED, exposure -10500.00 AED"; before != want {
				t.Errorf("the exposure with the S5 advance received: got %s, want %s", before, want)
			}
			p := e.Problem(422, "receivables.down_payment_reverse_charge", "POST", "/v1/customer-down-payments", e.advance("10500.00", "DRS", ""), "")
			if got, want := field(p), "tax_code"; got != want {
				t.Errorf("field: got %s, want %s", got, want)
			}
			if got := e.exposure(t); got != before {
				t.Errorf("the exposure after the refusal: got %s, want %s", got, before)
			}
		})
	}
}
