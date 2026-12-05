package receivables_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// exposure reads the customer's credit exposure in the company as "items,
// open items, exposure".
func (e discountEnv) exposure(t *testing.T) string {
	t.Helper()
	got, _ := e.Must(200, "GET", fmt.Sprintf("/v1/credit-exposure?legal_entity_id=%s&customer_id=%s", e.le, e.customer), "", "")
	return fmt.Sprintf("%v items, %s, exposure %s", got["open_item_count"], amount(t, got, "open_items"), amount(t, got, "exposure"))
}

// TestDownPaymentInExposureAndDunning (batch 112F's integration, V005 ×
// credit and collections; ADR-0063 As built V005, A011): a received
// advance is the customer's credit in its credit exposure at the gross
// amount received, 10,500.00, its special item booked net of the VAT the
// receipt charged with that VAT, until a clearing turns it into the
// ordinary credit of the part cleared, tax included; a dunning run duns
// the overdue invoice and never the advance, a credit (ADR-0063: dunning
// proposes debit items only).
func TestDownPaymentInExposureAndDunning(t *testing.T) {
	e := advanceEnv(t, &advanceRule, func(c *config.Company) {
		c.Dunning.Levels = []config.DunningLevel{{Level: 1, DaysOverdue: 5}}
	})
	e.Tenant.Grant(t, "credit.limit.read", e.Tenant.Human)
	e.Tenant.Grant(t, "collections.dunning.run", e.Tenant.Human)
	dp := e.received(t, e.requested(t, e.advance("10500.00", "S5", "AE-DU")), e.receipt(t, 1050000, "2026-03-20").ID)
	if got, want := e.exposure(t), "1 items, -10500.00 AED, exposure -10500.00 AED"; got != want {
		t.Errorf("the exposure with the advance received: got %s, want %s", got, want)
	}
	invoice := e.invoiced(t, "2026-03-24", e.item("20000.00", "S5", "AE-DU"))
	if got, want := e.exposure(t), "2 items, 10500.00 AED, exposure 10500.00 AED"; got != want {
		t.Errorf("the exposure with the invoice: got %s, want %s", got, want)
	}
	run, _ := e.Must(201, "POST", "/v1/dunning-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-12-31"}`, e.le), "")
	if got, want := fmt.Sprintf("%v notices, %v items, %s", run["notice_count"], run["item_count"], amount(t, run, "overdue_amount")),
		"1 notices, 1 items, 21000.00 AED"; got != want {
		t.Errorf("the dunning run: got %s, want %s: the invoice dunned, the advance not", got, want)
	}
	e.clear(t, dp, invoice, "")
	if got, want := e.exposure(t), "2 items, 10500.00 AED, exposure 10500.00 AED"; got != want {
		t.Errorf("the exposure with the advance cleared: got %s, want %s, the invoice less what the customer paid", got, want)
	}
}

// TestDownPaymentExposureAtGross (A011, the product owner's rule of
// 2026-12-05; ADR-0063 As built A011): the credit exposure counts a
// received advance at the gross amount received, base and the VAT its
// receipt charged, at every step of its life: AED 10,500.00 with 500.00 of
// VAT received is a credit of 10,500.00 (not the 10,000.00 its special
// item is booked at); a clearing in part leaves the special item's rest
// with the VAT left of it beside the ordinary credit of the part cleared,
// so the exposure does not move; cleared whole it is what it was before
// this rule; a clearing reversed gives the special item its VAT back; the
// receipt reversed leaves the invoice alone. An advance on which no VAT is
// charged at receipt (a country whose rule charges none, Canada's deposit;
// or a zero-rated supply) counts at its base, its gross; one in US
// dollars counts at the dirhams its receipt was booked at, as an invoice
// in US dollars counts.
func TestDownPaymentExposureAtGross(t *testing.T) {
	e := advanceEnv(t, &advanceRule, nil)
	e.Tenant.Grant(t, "credit.limit.read", e.Tenant.Human)
	var dp, invoice map[string]any
	version := func() string { return fmt.Sprintf(`"%v"`, dp["version"]) }
	for _, s := range []struct {
		name string
		do   func(t *testing.T)
		want string
	}{
		{"requested", func(t *testing.T) { dp = e.requested(t, e.advance("10500.00", "S5", "AE-DU")) }, "0 items, 0.00 AED, exposure 0.00 AED"},
		{"received", func(t *testing.T) { dp = e.received(t, dp, e.receipt(t, 1050000, "2026-03-20").ID) },
			"1 items, -10500.00 AED, exposure -10500.00 AED"},
		{"the final invoice posted", func(t *testing.T) { invoice = e.invoiced(t, "2026-03-24", e.item("20000.00", "S5", "AE-DU")) },
			"2 items, 10500.00 AED, exposure 10500.00 AED"},
		{"cleared in part: 4,200.00 with 200.00 of VAT", func(t *testing.T) {
			dp = e.clear(t, dp, invoice, `, "amount": {"amount": "4200.00", "currency": "AED"}`)
		}, "3 items, 10500.00 AED, exposure 10500.00 AED"},
		{"cleared whole: the rest, 6,300.00 with 300.00", func(t *testing.T) { dp = e.clear(t, dp, invoice, "") },
			"3 items, 10500.00 AED, exposure 10500.00 AED"},
		{"the last clearing reversed", func(t *testing.T) {
			dp, _ = e.Must(200, "POST", fmt.Sprintf("/v1/customer-down-payments/%s:reverseClearing", dp["id"]), "", version())
		}, "3 items, 10500.00 AED, exposure 10500.00 AED"},
		{"the first clearing reversed", func(t *testing.T) {
			dp, _ = e.Must(200, "POST", fmt.Sprintf("/v1/customer-down-payments/%s:reverseClearing", dp["id"]), "", version())
		}, "2 items, 10500.00 AED, exposure 10500.00 AED"},
		{"the receipt reversed", func(t *testing.T) {
			dp, _ = e.Must(200, "POST", fmt.Sprintf("/v1/customer-down-payments/%s:reverse", dp["id"]), `{"reason": "paid to the wrong company"}`, version())
		}, "1 items, 21000.00 AED, exposure 21000.00 AED"},
	} {
		t.Run(s.name, func(t *testing.T) {
			s.do(t)
			if got := e.exposure(t); got != s.want {
				t.Errorf("got %s, want %s", got, s.want)
			}
		})
	}
	for name, c := range map[string]struct {
		rule         *config.DownPaymentTax
		amount, code string
		want         string
	}{
		"no VAT charged at receipt": {nil, "10000.00", "", "1 items, -10000.00 AED, exposure -10000.00 AED"},
		"zero-rated":                {&advanceRule, "10000.00", "Z0", "1 items, -10000.00 AED, exposure -10000.00 AED"},
	} {
		t.Run(name, func(t *testing.T) {
			e := advanceEnv(t, c.rule, nil)
			e.Tenant.Grant(t, "credit.limit.read", e.Tenant.Human)
			e.received(t, e.requested(t, e.advance(c.amount, c.code, "")), e.receipt(t, 1000000, "2026-03-20").ID)
			if got := e.exposure(t); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	t.Run("in US dollars", func(t *testing.T) {
		e := advanceEnv(t, &advanceRule, nil)
		e.Tenant.Grant(t, "credit.limit.read", e.Tenant.Human)
		pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
			VALUES ($1, gen_random_uuid(), 'average', 'USD', 'AED', '2026-01-01', 3.6725, 'test', $2)`, e.Tenant.ID, e.Tenant.Human.ID)
		usd := e
		usd.currency = "USD"
		dp := usd.received(t, usd.requested(t, usd.advance("1050.00", "S5", "AE-DU")), e.receiptIn(t, 105000, "USD", "2026-03-20").ID)
		if got, want := e.exposure(t), "1 items, -3856.13 AED, exposure -3856.13 AED"; got != want {
			t.Errorf("received: got %s, want %s: USD 1,050.00 at 3.6725 as booked", got, want)
		}
		usd.clear(t, dp, usd.invoiced(t, "2026-03-24", usd.item("2000.00", "S5", "AE-DU")), `, "amount": {"amount": "420.00", "currency": "USD"}`)
		if got, want := e.exposure(t), "3 items, 3856.12 AED, exposure 3856.12 AED"; got != want {
			t.Errorf("cleared in part: got %s, want %s: the invoice's USD 2,100.00 at 3.6725 less the advance as booked", got, want)
		}
	})
}

// TestAdvanceTaxFailures: what the customer's advances hold of their VAT
// is read in a unit of work, and every database failure of the read, the
// down payments' or the tax left of one cleared in part, fails it.
func TestAdvanceTaxFailures(t *testing.T) {
	e := advanceEnv(t, &advanceRule, nil)
	h := endpoints(t)
	if _, err := h.AdvanceTax(context.Background(), e.le, e.customer); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	dp := e.received(t, e.requested(t, e.advance("10500.00", "S5", "AE-DU")), e.receipt(t, 1050000, "2026-03-20").ID)
	e.clear(t, dp, e.invoiced(t, "2026-03-24", e.item("20000.00", "S5", "AE-DU")), `, "amount": {"amount": "4200.00", "currency": "AED"}`)
	var got string
	if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		tax, err := h.AdvanceTax(ctx, e.le, e.customer)
		for ref, left := range tax {
			got += fmt.Sprintf("line %d: %d", ref.LineNo, left)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if want := "line 2: 30000"; got != want {
		t.Errorf("the tax left, by the special item open: got %s, want %s", got, want)
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "the advances' tax", func(ctx context.Context) error {
		_, err := h.AdvanceTax(ctx, e.le, e.customer)
		return err
	})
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
// special item A it is booked as, net of the VAT the receipt charged,
// open until the clearing, which closes it with its own special line and
// leaves the ordinary credit of the part cleared, tax included; every
// statement adds up (balanced). The closing balance is the customer's
// items as booked: -10,000.00 with the advance received, where the credit
// exposure counts the gross amount received, -10,500.00 (ADR-0063 As
// built A011), and the same as the exposure once the advance is cleared,
// the invoice less what the customer paid, 10,500.00
// (TestDownPaymentInExposureAndDunning).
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
