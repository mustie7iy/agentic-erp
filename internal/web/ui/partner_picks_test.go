package ui

import (
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// dpRequestLists are the down payment request's pick lists as read.
func dpRequestLists() DPRequestLists {
	return DPRequestLists{Supplier: listedOf(LookupSupplier),
		Currency: listedOf(LookupCurrency, ds.Entry{Code: "CAD", Name: "Canadian Dollar"}, ds.Entry{Code: "EUR", Name: "Euro"}),
		TaxCodes: listedOf(LookupInputTaxCode, ds.Entry{Code: "P1", Name: "Input tax"})}
}

// partnerLists are a new partner's pick lists as read.
func partnerLists() PartnerLists {
	return PartnerLists{Accounts: listedOf(LookupAccount),
		Country:  listedOf(LookupCountry, ds.Entry{Code: "AE", Name: "United Arab Emirates"}, ds.Entry{Code: "CA", Name: "Canada"}),
		Language: listedOf(LookupLanguage, ds.Entry{Code: "en", Name: "English"}, ds.Entry{Code: "fr", Name: "French"}),
		Terms:    listedOf(LookupPaymentTerm, ds.Entry{Code: "N30", Name: "30 days net"}, ds.Entry{Code: "N60", Name: "60 days net"})}
}

// TestDPRequestPicks: the form that requests a down payment searches its
// supplier, lists the currencies with the one held chosen and the
// company's input tax codes, asked for again when the company changes;
// the purchase order, a document's number, is typed; a person who may
// not read a list types that field, which says so.
func TestDPRequestPicks(t *testing.T) {
	t.Parallel()
	f := DPRequestForm{DPRequestLists: dpRequestLists(), CSRF: "c", Key: "k", Values: map[string]string{FieldDPCurrency: "EUR", FieldDPTaxCode: "P1"}}
	page := drawn(t, NewDPRequest(signedIn(), f))
	wantControls(t, "the form", page, map[string][]string{
		"dprequest-supplier": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/supplier"`, `aria-required="true"`},
		"dprequest-currency": {`<select`, `data-erp-pick="list"`, `name="currency"`},
		"dprequest-tax":      {`<select`, `data-erp-pick="list"`, `hx-get="/lookups/input-tax-code"`, `hx-trigger="change from:#dprequest-company"`},
		"dprequest-order":    {`<input`, `name="purchase_order"`},
	})
	for _, want := range []string{`<option selected value="EUR">EUR Euro</option>`, `<option selected value="P1">P1 Input tax</option>`,
		`<option value="">None</option>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the form: got no %s", want)
		}
	}
	if got := field(t, page, "dprequest-order"); strings.Contains(got, ds.PickAttr) {
		t.Errorf("the purchase order: got %s, want it typed", got)
	}
	f.DPRequestLists = DPRequestLists{Supplier: unreadLookup(LookupSupplier), Currency: unreadLookup(LookupCurrency), TaxCodes: unreadLookup(LookupInputTaxCode)}
	typed := drawn(t, NewDPRequest(signedIn(), f))
	for _, id := range []string{"dprequest-supplier", "dprequest-currency", "dprequest-tax"} {
		if got := field(t, typed, id); !strings.Contains(got, `<input`) || !strings.Contains(got, `data-erp-pick="typed"`) || !strings.Contains(got, id+"-unread") {
			t.Errorf("lists not readable, %s: got %s, want a typed field described by the hint", id, got)
		}
	}
}

// TestProposeCurrencyPick: the currency of a payment run proposed is a
// search of the currencies, asked for as the person types (the list is
// not read with the page, which is at its six reads), optional as
// before: empty, the house bank's. Without the list it is typed.
func TestProposeCurrencyPick(t *testing.T) {
	t.Parallel()
	f := proposeForm(false)
	f.Currencies, f.Currency = listedOf(LookupCurrency), "EUR"
	wantControls(t, "the form", drawn(t, proposeFormView(f)), map[string][]string{
		"propose-currency":      {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/currency"`, `value="EUR"`, `list="propose-currency-list"`},
		"propose-currency-list": {`<datalist`},
	})
	f.Currencies = Lookup{}
	if got := field(t, drawn(t, proposeFormView(f)), "propose-currency"); !strings.Contains(got, `<input`) || !strings.Contains(got, `value="EUR"`) ||
		strings.Contains(got, ds.PickAttr) {
		t.Errorf("no list: got %s, want the currency typed", got)
	}
}

// TestNewPartnerPicks: a new supplier's and a new customer's form list
// the countries (the partner's a must, the bank's none by default), the
// languages and the payment terms, what was sent chosen, and search the
// reconciliation account in the company chosen; each tax
// number's line lists the countries and the schemes of its own. A partner's change, which holds no
// lists, types its codes as before, and so does a person who may not
// read a list, the field saying so.
func TestNewPartnerPicks(t *testing.T) {
	t.Parallel()
	f := SupplierForm{PartnerLists: partnerLists(), CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme FZE", Selected: true}},
		TaxNumbers: taxNumbersView(),
		Values:     map[string]string{FieldSupplierCountry: "CA", FieldSupplierLanguage: "fr", FieldSupplierTerm: "N60", FieldSupplierAccount: "160000"}}
	pages := map[string]string{"the supplier's": drawn(t, newSupplierPage(f)), "the customer's": drawn(t, newCustomerPage(CustomerForm{SupplierForm: f}))}
	for name, page := range pages {
		wantControls(t, name, page, map[string][]string{
			"supplier-country_code":           {`<select`, `data-erp-pick="list"`, `aria-required="true"`},
			"supplier-language":               {`<select`, `data-erp-pick="list"`},
			"supplier-payment_term_code":      {`<select`, `data-erp-pick="list"`},
			"supplier-reconciliation_account": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/account"`, `hx-include="#supplier-legal_entity_id"`, `value="160000"`},
			"supplier-tax_country-1":          {`<select`, `data-erp-pick="list"`},
			"supplier-tax_scheme-1":           {`<select`, `data-erp-pick="list"`, `hx-get="/lookups/tax-number-scheme`, `#supplier-tax_country-1`},
		})
		for _, want := range []string{`<option selected value="CA">CA Canada</option>`, `<option selected value="fr">fr French</option>`,
			`<option selected value="N60">N60 60 days net</option>`, `<option selected value="CA_QST">CA_QST QST number</option>`} {
			if !strings.Contains(page, want) {
				t.Errorf("%s: got no %s", name, want)
			}
		}
	}
	if got := field(t, pages["the supplier's"], "supplier-bank_country_code"); !strings.Contains(got, `<select`) || !strings.Contains(got, `data-erp-pick="list"`) {
		t.Errorf("the bank's country: got %s, want a drop-down", got)
	}
	f.PartnerLists = PartnerLists{Country: listedOf(LookupCountry, ds.Entry{Code: "CA", Name: "Canada"}), Language: listedOf(LookupLanguage),
		Terms: unreadLookup(LookupPaymentTerm), Accounts: unreadLookup(LookupAccount)}
	typed := drawn(t, newSupplierPage(f))
	for _, name := range []string{FieldSupplierTerm, FieldSupplierAccount} {
		got := field(t, typed, supplierFieldID(name))
		if !strings.Contains(got, `<input`) || !strings.Contains(got, `data-erp-pick="typed"`) || !strings.Contains(got, supplierFieldID(name)+"-unread") {
			t.Errorf("lists not readable, %s: got %s, want a typed field described by the hint", name, got)
		}
	}
	// A partner's change forms hold the lists the workspace ships: the
	// language an optional drop-down with the partner's chosen, a new
	// account's country a required one.
	shipped := PartnerLists{Country: listedOf(LookupCountry, ds.Entry{Code: "AE", Name: "United Arab Emirates"}, ds.Entry{Code: "CA", Name: "Canada"}),
		Language: listedOf(LookupLanguage, ds.Entry{Code: "en", Name: "English"}, ds.Entry{Code: "fr", Name: "French"})}
	change := drawn(t, MasterDataChange(signedIn(), PartnerChangeForm{Number: "BP7", Partner: "p1", SupplierForm: SupplierForm{PartnerLists: shipped,
		CSRF: "c", Key: "k", Values: map[string]string{FieldSupplierLanguage: "fr"}}}))
	if got := field(t, change, "supplier-language"); !strings.Contains(got, `<select`) || !strings.Contains(got, `data-erp-pick="list"`) {
		t.Errorf("a partner's change: got %s, want the language a drop-down", got)
	}
	for _, want := range []string{`<option selected value="fr">fr French</option>`, `<option value="">None</option>`} {
		if !strings.Contains(change, want) {
			t.Errorf("a partner's change: got no %s in the page", want)
		}
	}
	account := drawn(t, NewBankAccount(signedIn(), PartnerChangeForm{Number: "BP7", Partner: "p1", SupplierForm: SupplierForm{PartnerLists: shipped,
		CSRF: "c", Key: "k", Values: map[string]string{}}}))
	if got := field(t, account, "supplier-bank_country_code"); !strings.Contains(got, `<select`) || !strings.Contains(got, `aria-required="true"`) {
		t.Errorf("a new account: got %s, want the bank's country a required drop-down", got)
	}
	for _, want := range []string{`<option selected value="">Choose</option>`, `<option value="AE">AE United Arab Emirates</option>`} {
		if !strings.Contains(account, want) {
			t.Errorf("a new account: got no %s in the page", want)
		}
	}
}
