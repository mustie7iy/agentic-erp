package sales_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// withTaxDate is setup's configuration with company 2000's tax date rule
// r (V294) and an output code A3 whose rate starts on 2026-03-10.
func withTaxDate(r *config.TaxDateRule) func(*config.Config) {
	return func(doc *config.Config) {
		outputCodes(doc)
		de := doc.Company("2000")
		de.TaxSettings.TaxDate = r
		de.TaxCodes = append(de.TaxCodes, config.TaxCode{Code: "A3", Description: "Output tax A3", Direction: config.TaxOutput,
			Components: []config.TaxComponent{{Key: "vat", AccountKey: config.KeyOutput, Account: "230000",
				Rates: []config.TaxRate{{RatePercent: "19", ValidFrom: "2026-03-10"}}}}})
	}
}

// uaeRule and canadaRule are the two packs' rules (V294).
var (
	uaeRule = &config.TaxDateRule{Basis: config.TaxDateEarliestSupply, LateInvoice: &config.LateInvoice{WithinDays: 14},
		Source: "UAE Decree-Law Art. 25, 67(1)", PendingSignOff: true}
	canadaRule = &config.TaxDateRule{Basis: config.TaxDateInvoice, LateInvoice: &config.LateInvoice{ByEndOfMonthAfter: 1},
		Source: "Excise Tax Act s. 168"}
)

// billedOn is the JSON of a billing document of the order dated day.
func billedOn(order, day string) string { return bill(order, fmt.Sprintf(`, "billing_date": %q`, day)) }

// dating is the document's tax date, its supply date (- when absent) and
// its warnings' codes and last days.
func dating(t *testing.T, doc map[string]any) string {
	t.Helper()
	supply, ok := doc["supply_date"].(string)
	if !ok {
		supply = "-"
	}
	warnings, _ := doc["tax_date_warnings"].([]any)
	out := []string{fmt.Sprint(doc["tax_date"]), supply}
	for _, w := range warnings {
		m, _ := w.(map[string]any)
		out = append(out, fmt.Sprintf("%v by %v", m["code"], m["due_by"]))
	}
	return strings.Join(out, " ")
}

// reverseDelivery reverses a delivery recorded through the API on
// 2026-03-05, as shipping's goods issue reversal does (ReverseIssue):
// only a goods issue's delivery is reversed and shipping's goods issue
// posts today, so the delivery is made one with the triggers off, then
// reversed with the reversal trigger's effect, the quantity taken off the
// order's item, written in the same statement.
func reverseDelivery(t *testing.T, delivery string) {
	t.Helper()
	pgtest.Unguarded(t, `WITH d AS (
			UPDATE sales.delivery SET outbound_delivery_id = gen_random_uuid(), outbound_delivery_number = 'OD-'||left(id::text, 8),
				material_document_id = gen_random_uuid(), material_document_number = 'MD-'||left(id::text, 8)
			WHERE id = $1 RETURNING tenant_id, id, sales_order_id, created_by),
		r AS (
			INSERT INTO sales.delivery_reversal (tenant_id, delivery_id, sales_order_id, reversal_date, material_document_id, material_document_number, created_by)
			SELECT tenant_id, id, sales_order_id, '2026-03-05', gen_random_uuid(), 'MR-'||left(id::text, 8), created_by FROM d)
		UPDATE sales.sales_order_item t SET delivered_quantity = t.delivered_quantity - i.quantity
		FROM sales.delivery_item i JOIN d ON d.tenant_id = i.tenant_id AND d.id = i.delivery_id
		WHERE t.tenant_id = i.tenant_id AND t.sales_order_id = i.sales_order_id AND t.item_no = i.order_item_no`, delivery)
}

// TestBillingTaxDate: a billing document's tax date is the company's rule's
// (V294 acceptance; ADR-0067 As built V294). Under the UAE's rule it is the
// earlier of the billing date and the first delivery of what it bills,
// taken first in, first billed, and a billing date more than 14 days after
// that delivery is warned of, never refused; the customer invoice it posts
// as, its entry and its tax items carry that date. Canada's rule keeps the
// billing date and warns after the end of the month following the
// delivery's; without a rule the billing date is the tax date.
func TestBillingTaxDate(t *testing.T) {
	t.Run("the UAE's rule", func(t *testing.T) {
		e := setupWith(t, withTaxDate(uaeRule))
		id, _ := e.confirmed(t, e.item(line{quantity: "3", code: "A1"}), e.item(line{quantity: "1", account: e.other}))
		e.Must(201, "POST", deliveries(id), delivered("2026-03-02", "1 1 EA"), "")
		e.Must(201, "POST", deliveries(id), delivered("2026-03-12", "1 2 EA", "2 1 EA"), "")
		first, _ := e.Must(201, "POST", billings, billedOn(id, "2026-03-20"), "")
		if got := dating(t, first); got != "2026-03-02 2026-03-02 invoice_late by 2026-03-16" {
			t.Errorf("the first document's dating: got %s, want 2026-03-02 2026-03-02 invoice_late by 2026-03-16", got)
		}
		w := first["tax_date_warnings"].([]any)[0].(map[string]any)
		fields(t, w, map[string]any{"supply_date": "2026-03-02", "source": "UAE Decree-Law Art. 25, 67(1)", "pending_sign_off": true})
		if m, _ := w["message"].(string); !strings.Contains(m, "after 2026-03-16") || !strings.Contains(m, "not yet confirmed by the tax specialist") {
			t.Errorf("the warning's message: got %q, want the last day and the pending sign-off", m)
		}
		doc := first["id"].(string)
		posted, _ := e.Must(200, "POST", posting(doc), `{"posting_date": "2026-03-20"}`, `"1"`)
		invoice, _ := e.Must(200, "GET", "/v1/customer-invoices/"+posted["customer_invoice_id"].(string), "", "")
		if got := fmt.Sprintf("%v %v", invoice["invoice_date"], invoice["tax_date"]); got != "2026-03-20 2026-03-02" {
			t.Errorf("the customer invoice's invoice and tax date: got %s, want 2026-03-20 2026-03-02", got)
		}
		var dates string
		pgtest.Scan(t, `SELECT j.tax_date::text || ' ' || (SELECT string_agg(DISTINCT i.tax_date::text, ',') FROM ledger.tax_item i
				WHERE i.tenant_id = j.tenant_id AND i.journal_entry_id = j.id)
			FROM ledger.journal_entry j WHERE j.tenant_id = $1 AND j.id = $2`, []any{e.Tenant.ID, posted["journal_entry_id"]}, &dates)
		if dates != "2026-03-02 2026-03-02" {
			t.Errorf("the entry's tax date and its tax items': got %s, want 2026-03-02 2026-03-02", dates)
		}
	})
	t.Run("first in, first billed", func(t *testing.T) {
		e := setupWith(t, withTaxDate(uaeRule))
		id, _ := e.confirmed(t, e.item(line{quantity: "3"}))
		e.Must(201, "POST", deliveries(id), delivered("2026-03-02", "1 1 EA"), "")
		first, _ := e.Must(201, "POST", billings, billedOn(id, "2026-03-05"), "")
		e.Must(201, "POST", deliveries(id), delivered("2026-03-10", "1 2 EA"), "")
		second, _ := e.Must(201, "POST", billings, billedOn(id, "2026-03-11"), "")
		if got := dating(t, first) + " / " + dating(t, second); got != "2026-03-02 2026-03-02 / 2026-03-10 2026-03-10" {
			t.Errorf("the two documents' dating: got %s, want 2026-03-02 2026-03-02 / 2026-03-10 2026-03-10, each its own delivery's, on time", got)
		}
	})
	t.Run("a reversed delivery supplies nothing", func(t *testing.T) {
		e := setupWith(t, withTaxDate(uaeRule))
		id, _ := e.confirmed(t, e.item(line{quantity: "2"}))
		reversed, _ := e.Must(201, "POST", deliveries(id), delivered("2026-03-01", "1 1 EA"), "")
		reverseDelivery(t, reversed["id"].(string))
		e.Must(201, "POST", deliveries(id), delivered("2026-03-10", "1 1 EA"), "")
		got, _ := e.Must(201, "POST", billings, billedOn(id, "2026-03-11"), "")
		if d := dating(t, got); d != "2026-03-10 2026-03-10" {
			t.Errorf("dating: got %s, want 2026-03-10 2026-03-10, the delivery that stands, not the reversed one of 2026-03-01", d)
		}
	})
	t.Run("billed again after a cancellation", func(t *testing.T) {
		e := setupWith(t, withTaxDate(uaeRule))
		id, _ := e.confirmed(t, e.item(line{quantity: "2"}))
		e.Must(201, "POST", deliveries(id), delivered("2026-03-02", "1 1 EA"), "")
		first, tag := e.Must(201, "POST", billings, billedOn(id, "2026-03-05"), "")
		e.Must(200, "POST", cancelBilling(first["id"].(string)), `{"reason": "Billed too early"}`, tag)
		e.Must(201, "POST", deliveries(id), delivered("2026-03-10", "1 1 EA"), "")
		again, _ := e.Must(201, "POST", billings, billedOn(id, "2026-03-11"), "")
		if d := dating(t, again); d != "2026-03-02 2026-03-02" {
			t.Errorf("dating: got %s, want 2026-03-02 2026-03-02, the cancelled document's delivery billed again first", d)
		}
	})
	t.Run("a billing date before the delivery", func(t *testing.T) {
		e := setupWith(t, withTaxDate(uaeRule))
		id, _ := e.confirmed(t, e.item(line{}))
		e.Must(201, "POST", deliveries(id), delivered("2026-03-12", "1 1 EA"), "")
		got, _ := e.Must(201, "POST", billings, billedOn(id, "2026-03-10"), "")
		if d := dating(t, got); d != "2026-03-10 2026-03-12" {
			t.Errorf("dating: got %s, want 2026-03-10 2026-03-12, the billing date and no warning", d)
		}
	})
	t.Run("billed as ordered, nothing delivered", func(t *testing.T) {
		e := setupWith(t, withTaxDate(uaeRule))
		id, _ := e.confirmed(t, e.service())
		got, _ := e.Must(201, "POST", billings, billedOn(id, "2026-03-10"), "")
		if d := dating(t, got); d != "2026-03-10 -" {
			t.Errorf("dating: got %s, want 2026-03-10 -, the billing date and no supply", d)
		}
	})
	t.Run("a code without a rate on the tax date", func(t *testing.T) {
		e := setupWith(t, withTaxDate(uaeRule))
		id, _ := e.confirmed(t, e.item(line{code: "A3"}))
		e.Must(201, "POST", deliveries(id), delivered("2026-03-02", "1 1 EA"), "")
		got := e.Problem(422, "sales.order_item_not_billable", "POST", billings, billedOn(id, "2026-03-12"), "")
		if d, _ := got["detail"].(string); !strings.Contains(d, "cannot be billed on 2026-03-02") || !strings.Contains(d, "tax code A3") {
			t.Errorf("detail: got %q, want item 1 not billable on its tax date 2026-03-02 for A3", d)
		}
	})
	t.Run("Canada's rule", func(t *testing.T) {
		e := setupWith(t, withTaxDate(canadaRule))
		id, _ := e.confirmed(t, e.item(line{quantity: "2"}))
		e.Must(201, "POST", deliveries(id), delivered("2026-01-31", "1 1 EA"), "")
		late, _ := e.Must(201, "POST", billings, billedOn(id, "2026-03-01"), "")
		e.Must(201, "POST", deliveries(id), delivered("2026-03-02", "1 1 EA"), "")
		onTime, _ := e.Must(201, "POST", billings, billedOn(id, "2026-04-30"), "")
		if got := dating(t, late) + " / " + dating(t, onTime); got != "2026-03-01 2026-01-31 invoice_late by 2026-02-28 / 2026-04-30 2026-03-02" {
			t.Errorf("dating: got %s, want 2026-03-01 2026-01-31 invoice_late by 2026-02-28 / 2026-04-30 2026-03-02", got)
		}
		if w := late["tax_date_warnings"].([]any)[0].(map[string]any); w["pending_sign_off"] != false {
			t.Errorf("pending_sign_off: got %v, want false", w["pending_sign_off"])
		}
	})
	t.Run("a rule that warns of nothing", func(t *testing.T) {
		e := setupWith(t, withTaxDate(&config.TaxDateRule{Basis: config.TaxDateEarliestSupply, Source: "Art. 25"}))
		id, _ := e.confirmed(t, e.item(line{}))
		e.Must(201, "POST", deliveries(id), delivered("2026-01-02", "1 1 EA"), "")
		got, _ := e.Must(201, "POST", billings, billedOn(id, "2026-03-10"), "")
		if d := dating(t, got); d != "2026-01-02 2026-01-02" {
			t.Errorf("dating: got %s, want 2026-01-02 2026-01-02, the supply's date and no warning", d)
		}
	})
	t.Run("no rule", func(t *testing.T) {
		e := setup(t)
		id, _ := e.confirmed(t, e.item(line{}))
		e.Must(201, "POST", deliveries(id), delivered("2026-01-02", "1 1 EA"), "")
		got, _ := e.Must(201, "POST", billings, billedOn(id, "2026-03-10"), "")
		if d := dating(t, got); d != "2026-03-10 2026-01-02" {
			t.Errorf("dating: got %s, want 2026-03-10 2026-01-02, the billing date and no warning", d)
		}
	})
}
