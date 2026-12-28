package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The collector's and the receivables' record forms with their pick
// lists (ADR-0087; the roll-out to Finance, lane lf3).

// collPicked is a kind's form with every list read, its customer chosen
// where the kind chooses it first and chosen is set.
func collPicked(kind string, chosen bool) CollForm {
	f := collFormsOf(kind)["fresh"]
	f.Values[FieldOutcome], f.Values[FieldCollPaymentMethod], f.Values[FieldCollTaxCode] = "reached", "T", "S5"
	f.Outcomes, f.Picks = nil, CollPicks{Customers: listedOf(LookupCustomer),
		Outcomes:   listedOf(LookupContactOutcome, ds.Entry{Code: "reached", Name: "Reached"}, ds.Entry{Code: "promised", Name: "Promised"}),
		Currencies: listedOf(LookupCurrency, ds.Entry{Code: "EUR", Name: "Euro"}, ds.Entry{Code: "USD", Name: "US Dollar"}),
		TaxCodes:   listedOf(LookupOutputTaxCode, ds.Entry{Code: "S5", Name: "Standard rate"}),
		Regions:    listedOf(LookupTaxJurisdiction, ds.Entry{Code: "AE-DU", Name: "AE-DU"}),
		Methods:    listedOf(LookupPaymentMethod, ds.Entry{Code: "T", Name: "Bank transfer"}, ds.Entry{Code: "C", Name: "Cheque"})}
	if chosen {
		f.Customer, f.CustomerID = &PartyName{Number: "BP1", Name: "Southwind"}, "u1"
	}
	return f
}

// collPickComponents are the forms drawn with their lists;
// scrcollComponents takes them in.
func collPickComponents() map[string]templ.Component {
	out := map[string]templ.Component{"coll choose picked": collFormPage(collPicked(CollRefunds, false)),
		"coll refund picked": collFormPage(collPicked(CollRefunds, true))}
	for _, kind := range []string{CollCollectors, CollContacts, CollDownPayments, CollRequestRefund} {
		out["coll form picked "+kind] = collFormPage(collPicked(kind, false))
	}
	return out
}

// TestCollFormPicks: the customer of a record's form is a search of the
// customers' lookup, where it is chosen first too; a contact's outcome,
// a down payment's currency, tax code and region and a refund's payment
// method are drop-downs of the entries read, a company's asked for again
// when the company changes, and not where the company was chosen with
// the customer. A person who may not read the outcomes types one, with
// the usual ones suggested as before.
func TestCollFormPicks(t *testing.T) {
	c := collPickComponents()
	search := []string{`<input`, `data-erp-pick="search"`, `hx-get="/lookups/customer"`}
	for name, want := range map[string]map[string][]string{
		"coll choose picked":                 {"coll-choose-customer": search},
		"coll form picked " + CollCollectors: {"coll-customer": search},
		"coll form picked " + CollContacts:   {"coll-customer": search, "coll-outcome": {`<select`, `data-erp-pick="list"`, `aria-required="true"`}},
		"coll form picked " + CollDownPayments: {
			"coll-currency":     {`<select`, `data-erp-pick="list"`},
			"coll-tax-code":     {`<select`, `hx-get="/lookups/output-tax-code"`, `hx-trigger="change from:#coll-company"`},
			"coll-jurisdiction": {`<select`, `hx-get="/lookups/tax-jurisdiction"`, `hx-include="#coll-company"`},
		},
		"coll form picked " + CollRequestRefund: {"coll-payment-method": {`<select`, `hx-get="/lookups/payment-method"`, `hx-include="#coll-company"`}},
		"coll refund picked":                    {"coll-payment-method": {`<select`, `data-erp-pick="list"`}},
	} {
		holdsControls(t, name, markup(t, c[name]), want)
	}
	if got := field(t, markup(t, c["coll refund picked"]), "coll-payment-method"); strings.Contains(got, "hx-get") {
		t.Errorf("a refund's payment method: got %s, want a company that cannot change to ask for no list again", got)
	}
	contact := markup(t, c["coll form picked "+CollContacts])
	for _, want := range []string{`<option selected value="reached">reached Reached</option>`, `<option value="promised">promised Promised</option>`} {
		if !strings.Contains(contact, want) {
			t.Errorf("a contact's outcome: got no %s", want)
		}
	}
	typed := collFormsOf(CollContacts)["fresh"]
	typed.Picks = CollPicks{Customers: unreadOf(LookupCustomer), Outcomes: unreadOf(LookupContactOutcome)}
	if got := field(t, markup(t, collFormPage(typed)), "coll-outcome"); !strings.Contains(got, `data-erp-pick="typed"`) ||
		!strings.Contains(got, `list="coll-outcomes"`) || !strings.Contains(got, "coll-outcome-unread") {
		t.Errorf("the outcomes not readable: got %s, want the outcome typed with the usual ones suggested, described by the hint", got)
	}
}
