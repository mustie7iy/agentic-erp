package receivables_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestDownPaymentInExposureAndDunning (batch 112F's integration, V005 ×
// credit and collections; ADR-0063 As built V005): a received advance is
// the customer's credit in its credit exposure, the special item as
// booked, net of the VAT the receipt charged, until a clearing turns it
// into the ordinary credit of the part cleared, tax included; a dunning
// run duns the overdue invoice and never the advance, a credit (ADR-0063:
// dunning proposes debit items only).
func TestDownPaymentInExposureAndDunning(t *testing.T) {
	e := advanceEnv(t, &advanceRule, func(c *config.Company) {
		c.Dunning.Levels = []config.DunningLevel{{Level: 1, DaysOverdue: 5}}
	})
	e.Tenant.Grant(t, "credit.limit.read", e.Tenant.Human)
	e.Tenant.Grant(t, "collections.dunning.run", e.Tenant.Human)
	dp := e.received(t, e.requested(t, e.advance("10500.00", "S5", "AE-DU")), e.receipt(t, 1050000, "2026-03-20").ID)
	exposure := func() string {
		t.Helper()
		got, _ := e.Must(200, "GET", fmt.Sprintf("/v1/credit-exposure?legal_entity_id=%s&customer_id=%s", e.le, e.customer), "", "")
		return fmt.Sprintf("%v items, %s", got["open_item_count"], amount(t, got, "open_items"))
	}
	if got, want := exposure(), "1 items, -10000.00 AED"; got != want {
		t.Errorf("the exposure with the advance received: got %s, want %s", got, want)
	}
	invoice := e.invoiced(t, "2026-03-24", e.item("20000.00", "S5", "AE-DU"))
	if got, want := exposure(), "2 items, 11000.00 AED"; got != want {
		t.Errorf("the exposure with the invoice: got %s, want %s", got, want)
	}
	run, _ := e.Must(201, "POST", "/v1/dunning-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-12-31"}`, e.le), "")
	if got, want := fmt.Sprintf("%v notices, %v items, %s", run["notice_count"], run["item_count"], amount(t, run, "overdue_amount")),
		"1 notices, 1 items, 21000.00 AED"; got != want {
		t.Errorf("the dunning run: got %s, want %s: the invoice dunned, the advance not", got, want)
	}
	e.clear(t, dp, invoice, "")
	if got, want := exposure(), "2 items, 10500.00 AED"; got != want {
		t.Errorf("the exposure with the advance cleared: got %s, want %s, the invoice less what the customer paid", got, want)
	}
}

// TestDownPaymentOfZeroRatedAndExemptSupplies (batch 112F's integration,
// V005 × V022/V029): an advance of a customer whose supplies are exports
// (zero-rated, Z0) or exempt (E0) is requested on that code with no VAT;
// cleared against the final invoice it takes back its base and no tax,
// so the return counts the supply's base once, and the invoice's own tax,
// none, is what its e-invoice renders (IBT-110 from the invoice, which a
// clearing does not change; the prepaid amount, IBT-113, is not rendered:
// ADR-0063 As built V005's gaps).
func TestDownPaymentOfZeroRatedAndExemptSupplies(t *testing.T) {
	for code, box := range map[string]string{"Z0": "4_amount", "E0": "5_amount"} {
		t.Run(code, func(t *testing.T) {
			e := advanceEnv(t, &advanceRule, nil)
			dp := e.requested(t, e.advance("10000.00", code, ""))
			if got := amount(t, dp, "tax_amount"); got != "0.00 AED" {
				t.Errorf("the advance's tax: got %s, want 0.00 AED", got)
			}
			dp = e.received(t, dp, e.receipt(t, 1000000, "2026-03-20").ID)
			if got, want := e.vat201(t, box), box+"=10000.00"; got != want {
				t.Errorf("the return with the advance received: got %s, want %s", got, want)
			}
			invoice := e.invoiced(t, "2026-03-24", e.item("20000.00", code, ""))
			cleared := e.clear(t, dp, invoice, "")
			c := clearing(cleared, 0)
			if got, want := fmt.Sprintf("%v %s %s", cleared["status"], amount(t, c, "amount"), amount(t, c, "tax_amount")), "cleared 10000.00 AED 0.00 AED"; got != want {
				t.Errorf("the clearing: got %s, want %s", got, want)
			}
			if got, want := e.vat201(t, box), box+"=20000.00"; got != want {
				t.Errorf("the return with the advance cleared: got %s, want %s, the supply's base once", got, want)
			}
			if got := amount(t, invoice, "tax_amount"); got != "0.00 AED" {
				t.Errorf("the invoice's tax, its e-invoice's: got %s, want 0.00 AED", got)
			}
		})
	}
}

// TestDownPaymentOnTheAccountStatement (batch 112F's integration, V005 ×
// T75p): the customer's account statement shows a received advance as the
// special item A it is booked as (net of the VAT the receipt charged, as
// the exposure reads it), open until the clearing, which closes it with
// its own special line and leaves the ordinary credit of the part cleared,
// tax included; the closing balance is what TestDownPaymentInExposureAndDunning's
// exposure reads at each step (-10,000.00, then the invoice less what the
// customer paid, 10,500.00), and every statement adds up (balanced).
func TestDownPaymentOnTheAccountStatement(t *testing.T) {
	e := advanceEnv(t, &advanceRule, nil)
	statement := func(to string) (balances, lines string) {
		t.Helper()
		got, _ := e.Must(200, "GET", fmt.Sprintf("/v1/customer-account-statement?legal_entity_id=%s&customer_id=%s&from=2026-03-01&to=%s",
			e.le, e.customer, to), "", "")
		balanced(t, got)
		var b strings.Builder
		for _, l := range items(t, got) {
			fmt.Fprintf(&b, "%v %v %v %s open %v; ", l["posting_date"], l["document_type"], l["special_gl"], amount(t, l, "amount"), l["open"])
		}
		return statementBalances(t, got), b.String()
	}
	dp := e.received(t, e.requested(t, e.advance("10500.00", "S5", "AE-DU")), e.receipt(t, 1050000, "2026-03-20").ID)
	balances, lines := statement("2026-03-22")
	if want := "AED 0.00 0.00 -10000.00 -10000.00 (lc 0.00 0.00 -10000.00 -10000.00) 1; "; balances != want {
		t.Errorf("the balances with the advance received: got %s, want %s", balances, want)
	}
	if want := "2026-03-21 DZ A -10000.00 AED open true; "; lines != want {
		t.Errorf("the lines with the advance received: got %s, want %s, the special item open", lines, want)
	}
	e.clear(t, dp, e.invoiced(t, "2026-03-24", e.item("20000.00", "S5", "AE-DU")), "")
	balances, lines = statement("2026-03-31")
	if want := "AED 0.00 31000.00 -20500.00 10500.00 (lc 0.00 31000.00 -20500.00 10500.00) 4; "; balances != want {
		t.Errorf("the balances with the advance cleared: got %s, want %s", balances, want)
	}
	if want := "2026-03-21 DZ A -10000.00 AED open false; 2026-03-24 DR <nil> 21000.00 AED open true; " +
		"2026-03-25 AB A 10000.00 AED open false; 2026-03-25 AB <nil> -10500.00 AED open true; "; lines != want {
		t.Errorf("the lines with the advance cleared: got %s, want %s: the special pair closed, the invoice and the clearing's credit open", lines, want)
	}
}
