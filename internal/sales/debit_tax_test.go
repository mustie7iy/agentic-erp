package sales_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestDebitTaxDates (V302b acceptance): under memo rules a debit memo
// request against a billing document names its invoice, takes its tax
// at the rate of the date the rules say (the original supply's, or its
// own document date) and reports it in the month it posts in; a debit
// naming no billing document, a new supply, takes its own date and names
// no original supply; one dated before the supply, and one or a credit
// choosing its tax taxed in a jurisdiction the rules leave to a person,
// are refused.
func TestDebitTaxDates(t *testing.T) {
	for _, c := range []struct {
		name     string
		rateDate string
	}{{config.RateDateOriginalSupply, "original"}, {config.RateDatePaidOrDue, "own"}} {
		t.Run(c.name, func(t *testing.T) {
			e := memoSetupWith(t, func(m *config.MemoTax) { m.IncreaseRateDate = c.name })
			_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
			billing, _ := e.Must(200, "GET", billings+"/"+doc, "", "")
			id := e.approvedRequest(t, debitByAmount(doc, "Price increase agreed after delivery", "1 40.00"))["id"].(string)
			posted, _ := e.Must(200, "POST", creditPosting(id), "", `"2"`)
			day := posted["posting_date"].(string) // the company's date today, not before the supply
			rate := day
			if c.rateDate == "original" {
				rate = billing["posting_date"].(string)
			}
			fields(t, posted, map[string]any{"original_supply_date": billing["posting_date"], "tax_rate_date": rate, "document_date": day,
				"tax_reporting_period": day[:7], "tax_document_deadline": plusDays(t, posted["request_date"], 14)})
			memo := e.creditMemoOf(t, posted)
			if memo["reference_invoice_id"] != billing["customer_invoice_id"] {
				t.Errorf("reference invoice: got %v, want the billing document's %v", memo["reference_invoice_id"], billing["customer_invoice_id"])
			}
			if a := amount(t, memo, "tax_amount"); a != "7.60 EUR" {
				t.Errorf("the debit memo's tax: got %s, want 19 percent of 40.00", a)
			}
		})
	}
	t.Run("dated before the supply", func(t *testing.T) {
		e := memoSetup(t)
		_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
		id := e.approvedRequest(t, debitByAmount(doc, "Price increase", "1 4.00"))["id"].(string)
		if f := field(e.Problem(422, "sales.debit_before_supply", "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)); f != "posting_date" {
			t.Errorf("field: got %v, want posting_date", f)
		}
	})
	t.Run("left to a person", func(t *testing.T) {
		e := memoSetupWith(t, func(m *config.MemoTax) { m.PriceReduction = config.PriceReductionOptional })
		_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "AL", jurisdiction: "DE-BY"})}, "1 3 EA")
		for _, body := range []string{debitByAmount(doc, "Price increase", "1 4.00"),
			strings.Replace(byAmount(doc, "Price reduced", "1 4.00"), `"items"`, `"credit_tax": "without_tax", "items"`, 1)} {
			id := e.approvedRequest(t, body)["id"].(string)
			e.Problem(409, "sales.memo_tax_manual_review", "POST", creditPosting(id), "", `"2"`)
		}
	})
	t.Run("a new supply", func(t *testing.T) {
		e := memoSetup(t)
		created, _ := e.Must(201, "POST", creditRequests, e.goodwill("debit_memo", "20.00", `, "account_id": "`+e.revenue.String()+`", "tax_code": "A1"`), "")
		id := created["id"].(string)
		e.Must(200, "POST", creditRequests+"/"+id+":release", "", `"1"`)
		posted, _ := e.Must(200, "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)
		fields(t, posted, map[string]any{"tax_rate_date": "2026-03-12", "tax_reporting_period": "2026-03"})
		if v, ok := posted["original_supply_date"]; ok {
			t.Errorf("original supply date: got %v, want none for a new supply", v)
		}
		if v, ok := e.creditMemoOf(t, posted)["reference_invoice_id"]; ok {
			t.Errorf("reference invoice: got %v, want none for a new supply", v)
		}
	})
}

// plusDays is the date of the JSON date d plus n days.
func plusDays(t *testing.T, d any, n int) string {
	t.Helper()
	day, err := time.Parse(time.DateOnly, d.(string))
	if err != nil {
		t.Fatalf("date %v: %v", d, err)
	}
	return day.AddDate(0, 0, n).Format(time.DateOnly)
}
