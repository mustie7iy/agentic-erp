package sales_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// taxed is a quotation's output tax and gross value as the API gives
// them, "none" for a quotation without them.
func taxed(t *testing.T, q map[string]any) string {
	t.Helper()
	if _, ok := q["tax_amount"]; !ok {
		if _, gross := q["gross_amount"]; gross {
			t.Errorf("gross_amount: got %v, want none without tax_amount", q["gross_amount"])
		}
		return "none"
	}
	return amount(t, q, "tax_amount") + " + net " + amount(t, q, "net_amount") + " = " + amount(t, q, "gross_amount")
}

// auditedTax is the audit detail's tax fields of the quotation's action,
// as JSON ("null" for a null), "-" for a field the detail does not have.
func (e env) auditedTax(t *testing.T, action, id string) string {
	t.Helper()
	var s string
	pgtest.Scan(t, `SELECT concat_ws(' / ', coalesce((detail->'tax_amount')::text, '-'), coalesce((detail->'tax_amount_before')::text, '-'))
		FROM audit.audit_event WHERE tenant_id = $1 AND action = $2 AND object_id = $3`, []any{e.Tenant.ID, action, id}, &s)
	return s
}

// TestQuotationTaxShown (V244; ADR-0067, As built V244): a quotation shows
// the output tax its items' codes give on its date, rounded as the
// company's tax settings say (per document by default), and its net value
// plus that tax; an item without a code bears none. A revision calculates
// it again over the items as they stand; the customer's answer leaves it.
// The audit records keep it, a revision's with the tax before.
func TestQuotationTaxShown(t *testing.T) {
	e := setup(t)
	// A1 is 19%: 2.5 KG at 10.01 is 25.03, its tax 4.7557, so 4.76; the
	// second item, 10.00, carries no code.
	created, _ := e.Must(201, "POST", "/v1/quotations", e.body(e.customer, far, e.item(line{quantity: "2.5", unit: "KG", price: "10.01", code: "A1"}),
		e.item(line{})), "")
	id := created["id"].(string)
	if got, want := taxed(t, created), "4.76 EUR + net 35.03 EUR = 39.79 EUR"; got != want {
		t.Errorf("tax as made: got %s, want %s", got, want)
	}
	read, _ := e.Must(200, "GET", "/v1/quotations/"+id, "", "")
	if got, want := taxed(t, read), "4.76 EUR + net 35.03 EUR = 39.79 EUR"; got != want {
		t.Errorf("tax read back: got %s, want %s", got, want)
	}
	if got, want := e.auditedTax(t, "sales.quotation.create", id), `{"amount": "4.76", "currency": "EUR"} / -`; got != want {
		t.Errorf("creation's audit: got %s, want %s", got, want)
	}
	// 5 KG at 10.01 is 50.05, its tax 9.5095, so 9.51.
	revised, _ := e.Must(200, "POST", revising(id), `{"items": [{"item_no": 1, "quantity": {"value": "5", "unit": "KG"}}]}`, `"1"`)
	if got, want := taxed(t, revised), "9.51 EUR + net 60.05 EUR = 69.56 EUR"; got != want {
		t.Errorf("tax revised: got %s, want %s", got, want)
	}
	if got, want := e.auditedTax(t, "sales.quotation.change", id), `{"amount": "9.51", "currency": "EUR"} / {"amount": "4.76", "currency": "EUR"}`; got != want {
		t.Errorf("revision's audit: got %s, want %s", got, want)
	}
	accepted, _ := e.Must(200, "POST", "/v1/quotations/"+id+":accept", "", `"2"`)
	if got, want := taxed(t, accepted), "9.51 EUR + net 60.05 EUR = 69.56 EUR"; got != want {
		t.Errorf("tax accepted: got %s, want %s", got, want)
	}
	untaxed, _ := e.Must(201, "POST", "/v1/quotations", e.body(e.customer, far, e.item(line{})), "")
	if got, want := taxed(t, untaxed), "0.00 EUR + net 10.00 EUR = 10.00 EUR"; got != want {
		t.Errorf("no tax code: got %s, want %s", got, want)
	}
}

// TestQuotationTaxBeforeV244: a quotation made before V244 shows no tax
// until a revision, even one that moves only its validity, calculates it;
// nor does one whose latest revision the previous version wrote during a
// rolling release, which left the tax at its revision before.
func TestQuotationTaxBeforeV244(t *testing.T) {
	e := setup(t)
	created, _ := e.Must(201, "POST", "/v1/quotations", e.body(e.customer, far, e.item(line{quantity: "3", code: "A1"})), "")
	id := created["id"].(string)
	// As the previous version left it: the rule of the customer's answer
	// keeps the tax, so the trigger is set aside for this one statement.
	pgtest.Exec(t, `DO $$ BEGIN SET LOCAL session_replication_role = replica; UPDATE sales.quotation SET tax_amount = NULL, tax_revision = NULL WHERE id = '`+id+`'; END $$`)
	read, _ := e.Must(200, "GET", "/v1/quotations/"+id, "", "")
	if got := taxed(t, read); got != "none" {
		t.Errorf("tax before V244: got %s, want none", got)
	}
	revised, _ := e.Must(200, "POST", revising(id), `{"valid_until": "2099-06-30"}`, `"1"`)
	if got, want := taxed(t, revised), "5.70 EUR + net 30.00 EUR = 35.70 EUR"; got != want {
		t.Errorf("tax once revised: got %s, want %s", got, want)
	}
	if got, want := e.auditedTax(t, "sales.quotation.change", id), `{"amount": "5.70", "currency": "EUR"} / null`; got != want {
		t.Errorf("revision's audit: got %s, want %s", got, want)
	}
	// The previous version's revision 3: the quotation's revision moves,
	// its tax stays at revision 2's.
	pgtest.Exec(t, `DO $$ BEGIN SET LOCAL session_replication_role = replica; UPDATE sales.quotation SET revision = 3 WHERE id = '`+id+`'; END $$`)
	read, _ = e.Must(200, "GET", "/v1/quotations/"+id, "", "")
	if got := taxed(t, read); got != "none" {
		t.Errorf("tax after the previous version's revision: got %s, want none", got)
	}
}

// TestQuotationTaxTooLarge: a quotation whose value with its tax is out of
// an amount's range is refused (422 sales.amount_too_large) and none is
// made; nor is one revised to it.
func TestQuotationTaxTooLarge(t *testing.T) {
	e := setup(t)
	// 90,000,000,000 at 1,000,000.00 is 9e18 minor units, in range; its 19% is not.
	huge := e.item(line{quantity: "90000000000", price: "1000000.00", code: "A1"})
	e.Problem(422, "sales.amount_too_large", "POST", "/v1/quotations", e.body(e.customer, far, huge), "")
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM sales.quotation WHERE tenant_id = $1`, []any{e.Tenant.ID}, &n)
	if n != 0 {
		t.Errorf("quotations: got %d, want none", n)
	}
	created, _ := e.Must(201, "POST", "/v1/quotations", e.body(e.customer, far, e.item(line{price: "1000000.00", code: "A1"})), "")
	id := created["id"].(string)
	e.Problem(422, "sales.amount_too_large", "POST", revising(id), `{"items": [{"item_no": 1, "quantity": {"value": "90000000000", "unit": "EA"}}]}`, `"1"`)
	got, _ := e.Must(200, "GET", "/v1/quotations/"+id, "", "")
	if s := taxed(t, got); s != "190000.00 EUR + net 1000000.00 EUR = 1190000.00 EUR" {
		t.Errorf("tax after the refusal: got %s, want the quotation's as made", s)
	}
}
