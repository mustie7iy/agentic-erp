package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Expenses paid in another currency (ADR-0074 As built V115; lane scrfin)
// from a stub behind the real sign-in.

// paidExpenseJSON is an entered report of the company whose first line
// was paid in dirhams and converted by the API, and whose second was paid
// in the company's currency.
func paidExpenseJSON(id, company uuid.UUID) string {
	u := uuid.NewString
	return fmt.Sprintf(`{%s,"document_number":"ER100002","legal_entity_id":%q,"company_code":"3000","company_name":"Maple","employee_id":%q,
		"employee_number":"BP100061","employee_name":"Sam Sales","report_date":"2026-12-01","gross_amount":%s,"tax_amount":%s,"net_amount":%s,
		"status":"entered","submitted_by_employee":false,"lines":[
		{"line_no":1,"expense_date":"2026-11-24","supply_country":"CA","supply_date":"2026-11-24","warnings":[],"expense_type":"TRAVEL","account_id":%q,"account_number":"6410","account_name":"Travel","amount":%s,
		"paid_amount":{"amount":"1000.00","currency":"AED"},"exchange_rate":"0.37","tax_amount":%s,"net_amount":%s},
		{"line_no":2,"expense_date":"2026-11-24","supply_country":"CA","supply_date":"2026-11-24","warnings":[],"expense_type":"TRAVEL","account_id":%q,"account_number":"6410","account_name":"Travel","amount":%s,
		"tax_amount":%s,"net_amount":%s}]}`,
		stubAudit(id, 1), company, u(), cad("400.00"), cad("0.00"), cad("400.00"), u(), cad("370.00"), cad("0.00"), cad("370.00"), u(), cad("30.00"),
		cad("0.00"), cad("30.00"))
}

// TestExpensesPaidInAnotherCurrencyStubbed (V115): a report's page shows
// what a line was paid in its currency, the rate and the converted amount
// as the API gives them, and no such columns for a report paid in the
// company's currency; the form sends each line in the currency typed on
// it, the report's when it names none; a code that is none is said at the
// line and nothing is sent; the API's refusal of a line's currency or
// amount stands at that field in the API's words with what was typed
// kept, its other words under the line.
func TestExpensesPaidInAnotherCurrencyStubbed(t *testing.T) {
	c := newPayablesStub(payablesEverything...)
	_, b, token := stubStack(t, c.st)
	plain := b.get(ui.ExpensePath(c.report.String())).page(t).mainText()
	if strings.Contains(plain, "Exchange rate") {
		t.Errorf("a report paid in the company's currency: got %q, want no rate column", plain)
	}
	c.st.routes["GET /v1/expense-reports/"] = answer(200, paidExpenseJSON(c.report, c.company))
	holds(t, "a line paid in dirhams", b.get(ui.ExpensePath(c.report.String())).page(t).mainText(), "Paid Exchange rate Gross amount",
		"1,000.00 AED 0.37 370.00 CAD", "30.00 CAD", "400.00 CAD")

	v := formValues(b.get(ui.NewExpensePath).page(t).form(ui.NewExpensePath))
	form := func(currencies ...string) url.Values {
		return url.Values{"csrf_token": {token}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)}, ui.FieldCompany: {c.company.String()},
			ui.FieldExpEmployee: {"BP100001"}, ui.FieldExpCurrency: {"CAD"}, ui.FieldExpLineDate: {"2026-11-24", "2026-11-24"},
			ui.FieldExpLineType: {"TRAVEL", "TRAVEL"}, ui.FieldExpLineAmount: {"1000.00", "30.00"}, ui.FieldExpLineCurrency: currencies,
			ui.FieldExpLineTax: {"", ""}, ui.FieldExpLineCenter: {"", ""}, ui.FieldExpLineText: {"Hotel", "Taxi"}}
	}
	var got sentCall
	c.st.routes["POST /v1/expense-reports"] = receive(&got, 201, paidExpenseJSON(c.report, c.company))
	r := b.do(http.MethodPost, ui.NewExpensePath, form("aed", ""))
	if r.status != http.StatusSeeOther {
		t.Fatalf("the report: got %d (%s)", r.status, r.body)
	}
	for _, want := range []string{`"amount":{"amount":"1000.00","currency":"AED"}`, `"amount":{"amount":"30.00","currency":"CAD"}`} {
		if !strings.Contains(got.body, want) {
			t.Errorf("the report: got %s, want %s", got.body, want)
		}
	}
	got = sentCall{}
	r = b.do(http.MethodPost, ui.NewExpensePath, form("dirhams", ""))
	status(t, "a currency that is no code", r, http.StatusUnprocessableEntity)
	holds(t, "a currency that is no code", r.page(t).mainText(), "three-letter ISO code")
	if got.body != "" || field(r.page(t).form(ui.NewExpensePath), ui.FieldIdempotency) != v.Get(ui.FieldIdempotency) {
		t.Error("a currency that is no code: got the report sent or another key, want neither")
	}

	c.st.routes["POST /v1/expense-reports"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"ledger.no_exchange_rate","errors":[`+
		`{"field":"lines[0].amount.currency","code":"invalid","message":"No average exchange rate from SEK on 2026-11-24."},`+
		`{"field":"lines[0].amount.amount","code":"invalid","message":"The amount is out of range."},`+
		`{"field":"lines[1].expense_type","code":"invalid","message":"TRAVEL is no expense type."},`+
		`{"field":"lines[7].amount.currency","code":"invalid","message":"far"},{"field":"lines[x].amount.amount","code":"invalid","message":"odd"},`+
		`{"field":"amount.currency","code":"invalid","message":"other"}]}`)
	r = b.do(http.MethodPost, ui.NewExpensePath, form("SEK", ""))
	status(t, "no rate", r, http.StatusUnprocessableEntity)
	p := r.page(t)
	holds(t, "no rate", p.mainText(), "The expense report was not entered", "No average exchange rate from SEK on 2026-11-24.", "The amount is out of range.",
		"TRAVEL is no expense type.")
	for _, not := range []string{"far", "odd", "other"} {
		if strings.Contains(p.mainText(), " "+not+" ") {
			t.Errorf("no rate: got %q of a line the form does not hold", not)
		}
	}
	kept := formValues(p.form(ui.NewExpensePath))
	if got := kept[ui.FieldExpLineCurrency]; len(got) != 2 || got[0] != "SEK" || kept[ui.FieldExpLineAmount][0] != "1000.00" {
		t.Errorf("no rate: got currencies %v and amounts %v, want what was typed kept", got, kept[ui.FieldExpLineAmount])
	}
	for _, id := range []string{"expense-line-1-" + ui.FieldExpLineCurrency, "expense-line-1-" + ui.FieldExpLineAmount} {
		if n := byID(p, id); n == nil || attrOf(n, "aria-invalid") != "true" {
			t.Errorf("no rate: field %s is not marked wrong, want the API's words at it", id)
		}
	}
	if n := byID(p, "expense-line-2-"+ui.FieldExpLineCurrency); n == nil || attrOf(n, "aria-invalid") == "true" {
		t.Error("no rate: the second line's currency is marked wrong, want the first's alone")
	}
}
