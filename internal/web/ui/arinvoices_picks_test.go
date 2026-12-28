package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The customer invoice's form with its pick lists (ADR-0087; the roll-out
// to Finance, lane lf3): drawn for the guard of typed fields
// (TestFixedFieldsArePickLists) and held field by field.

// listedOf is a kind's list as a person who reads it is given it.
func listedOf(kind string, entries ...ds.Entry) Lookup {
	return Lookup{Kind: kind, Listed: true, Entries: entries}
}

// unreadOf is a kind's list as a person who may not read it is given it.
func unreadOf(kind string) Lookup { return Lookup{Kind: kind, Listed: true, Unread: true} }

// arInvoicePicked is the customer invoice's form with every list read.
func arInvoicePicked() ArInvoiceForm {
	f := arInvoiceForm(true)
	f.Accounts, f.Picks = nil, ArInvoicePicks{Customers: listedOf(LookupCustomer), Accounts: listedOf(LookupAccount),
		Currencies: listedOf(LookupCurrency, ds.Entry{Code: "AED", Name: "UAE Dirham"}, ds.Entry{Code: "EUR", Name: "Euro"}),
		Terms:      listedOf(LookupPaymentTerm, ds.Entry{Code: "NT30", Name: "30 days net"}),
		TaxCodes:   listedOf(LookupOutputTaxCode, ds.Entry{Code: "S5", Name: "Standard rate"}),
		Regions:    listedOf(LookupTaxJurisdiction, ds.Entry{Code: "AE-DU", Name: "AE-DU"}, ds.Entry{Code: "AE-AZ", Name: "AE-AZ"})}
	return f
}

// arInvoicePickComponents are the form, a draft's change and a credit
// memo's render drawn with their lists; arInvoiceComponents takes them in.
func arInvoicePickComponents() map[string]templ.Component {
	draft := arInvoicePicked()
	draft.Edit = &ArInvoiceDraft{Number: "CI100001", ETag: `"2"`, Company: "c1", CompanyName: "Acme"}
	return map[string]templ.Component{
		"arinvoice form picked":  arInvoiceFormPage(arInvoicePicked()),
		"arinvoice draft picked": arInvoiceFormPage(draft),
		"einvoice reason picked": ds.Group(arEInvoicePanel(ArEInvoicePanel{Render: &ArEInvoiceRenderForm{Action: "/customer-invoices/1/e-invoice", CSRF: "c",
			Key: "k", CreditNote: true, Reasons: listedOf(LookupCreditNoteReason)}})...),
	}
}

// holdsControls holds each control of the page, by its id, against what
// its opening tag is to contain.
func holdsControls(t *testing.T, name, page string, want map[string][]string) {
	t.Helper()
	for id, wants := range want {
		got := field(t, page, id)
		for _, w := range wants {
			if !strings.Contains(got, w) {
				t.Errorf("%s, %s: got %s, want %s in it", name, id, got, w)
			}
		}
	}
}

// TestArInvoiceFormPicks: no code of a known list is typed on the
// customer invoice's form: the customer and a line's account are
// searches of their lookups (the account's with the form's company), the
// currency, the payment term, a line's tax code and its region drop-downs
// of the entries read, a company's asked for again when the company
// changes; a draft's company never changes, so its lists are not asked
// for again; a credit note's reason is searched when its field is come
// to. A person who may not read a list types its field, which says so,
// the account with the chart's suggestions it had.
func TestArInvoiceFormPicks(t *testing.T) {
	c := arInvoicePickComponents()
	form := markup(t, c["arinvoice form picked"])
	holdsControls(t, "the form", form, map[string][]string{
		"arinvoice-customer": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/customer"`, `aria-required="true"`, `value="BP1"`},
		"arinvoice-currency": {`<select`, `data-erp-pick="list"`},
		"arinvoice-term":     {`<select`, `data-erp-pick="list"`},
		"arinvoice-line-1-line_account": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/account"`, `hx-include="#arinvoice-company"`,
			`list="arinvoice-line-1-line_account-list"`},
		"arinvoice-line-1-line_tax_code": {`<select`, `hx-get="/lookups/output-tax-code"`, `hx-trigger="change from:#arinvoice-company"`,
			`&#34;choose&#34;:&#34;optional&#34;`},
		"arinvoice-line-1-line_tax_jurisdiction": {`<select`, `hx-get="/lookups/tax-jurisdiction"`, `hx-include="#arinvoice-company"`},
	})
	for _, want := range []string{`<option selected value="EUR">EUR Euro</option>`, `<option selected value="NT30">NT30 30 days net</option>`,
		`<option selected value="S5">S5 Standard rate</option>`, `<option selected value="AE-DU">AE-DU</option>`} {
		if !strings.Contains(form, want) {
			t.Errorf("the form: got no %s, want what was chosen kept", want)
		}
	}
	if strings.Contains(field(t, form, "arinvoice-line-1-line_account"), `list="arinvoice-accounts"`) {
		t.Error("the form: got a line's account offering the chart's suggestions, want the search of the accounts' list alone")
	}
	draft := markup(t, c["arinvoice draft picked"])
	holdsControls(t, "a draft's change", draft, map[string][]string{
		"arinvoice-currency":            {`<select`, `data-erp-pick="list"`},
		"arinvoice-line-1-line_account": {`data-erp-pick="search"`, `hx-include="#arinvoice-form input[name=legal_entity_id]"`},
	})
	if got := field(t, draft, "arinvoice-line-1-line_tax_code"); strings.Contains(got, "hx-get") {
		t.Errorf("a draft's change: got %s, want a company that cannot change to ask for no list again", got)
	}
	holdsControls(t, "a credit note's reason", markup(t, c["einvoice reason picked"]), map[string][]string{
		"arinvoice-reason-code": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/credit-note-reason"`}})

	typed := arInvoiceForm(true)
	typed.Picks = ArInvoicePicks{Customers: unreadOf(LookupCustomer), Accounts: unreadOf(LookupAccount), Currencies: unreadOf(LookupCurrency),
		Terms: unreadOf(LookupPaymentTerm), TaxCodes: unreadOf(LookupOutputTaxCode), Regions: unreadOf(LookupTaxJurisdiction)}
	page := markup(t, arInvoiceFormPage(typed))
	for _, id := range []string{"arinvoice-customer", "arinvoice-currency", "arinvoice-term", "arinvoice-line-1-line_account",
		"arinvoice-line-1-line_tax_code", "arinvoice-line-1-line_tax_jurisdiction"} {
		if got := field(t, page, id); !strings.Contains(got, "<input") || !strings.Contains(got, `data-erp-pick="typed"`) {
			t.Errorf("lists not readable, %s: got %s, want a typed field that says so", id, got)
		}
	}
	if got := field(t, page, "arinvoice-line-1-line_account"); !strings.Contains(got, `list="arinvoice-accounts"`) {
		t.Errorf("lists not readable, a line's account: got %s, want the chart's suggestions kept", got)
	}
}
