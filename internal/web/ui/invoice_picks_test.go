package ui

import (
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// listed is a kind's list as read, with the entries.
func listed(kind string, entries ...ds.Entry) Lookup {
	return Lookup{Kind: kind, Listed: true, Entries: entries}
}

// newInvoiceLists are the new invoice's pick lists as read.
func newInvoiceLists() NewInvoiceLists {
	return NewInvoiceLists{Supplier: listed(LookupSupplier), Accounts: listed(LookupAccount), Centers: listed(LookupCostCenter),
		Currency: listed(LookupCurrency, ds.Entry{Code: "CAD", Name: "Canadian Dollar"}, ds.Entry{Code: "EUR", Name: "Euro"}),
		Units:    listed(LookupUnit, ds.Entry{Code: "EA", Name: "Each"}, ds.Entry{Code: "KG", Name: "Kilogram"}),
		TaxCodes: listed(LookupInputTaxCode, ds.Entry{Code: "P1", Name: "Input tax"})}
}

// invoiceLists are the pick lists of an invoice's change as read.
func invoiceLists() InvoiceLists {
	return InvoiceLists{Company: "c1", Accounts: listed(LookupAccount), Centers: listed(LookupCostCenter), Profit: listed(LookupProfitCenter),
		Units:    listed(LookupUnit, ds.Entry{Code: "EA", Name: "Each"}, ds.Entry{Code: "KG", Name: "Kilogram"}),
		TaxCodes: listed(LookupInputTaxCode, ds.Entry{Code: "P1", Name: "Input tax"})}
}

// unreadLists are the kinds' lists for a person who may not read them.
func unreadLookup(kind string) Lookup { return Lookup{Kind: kind, Listed: true, Unread: true} }

// TestNewInvoicePicks: the form that enters a supplier's invoice names
// no code from memory (product owner 2026-12-27, ADR-0087): its supplier
// is a search of the suppliers, its account and cost center searches of
// the company chosen, its currency and unit drop-downs, its tax code a
// drop-down of the company's input tax codes asked for again when the
// company changes. A person who may not read a list types that field,
// which says so, and the fields no list is behind stay as they were.
func TestNewInvoicePicks(t *testing.T) {
	t.Parallel()
	f := NewInvoiceForm{NewInvoiceLists: newInvoiceLists(), CSRF: "c", Key: "k",
		Values: map[string]string{FieldNewInvCurrency: "EUR", FieldNewInvUnit: "KG", FieldNewInvSupplier: "BP1", FieldNewInvAccount: "6000"}}
	page := drawn(t, NewInvoice(signedIn(), f))
	wantControls(t, "the form", page, map[string][]string{
		"newinvoice-supplier":         {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/supplier"`, `value="BP1"`, `aria-required="true"`},
		"newinvoice-currency":         {`<select`, `data-erp-pick="list"`, `name="currency"`},
		"newinvoice-item_unit":        {`<select`, `data-erp-pick="list"`, `name="item_unit"`},
		"newinvoice-item_tax_code":    {`<select`, `data-erp-pick="list"`, `hx-get="/lookups/input-tax-code"`, `hx-trigger="change from:#newinvoice-company"`},
		"newinvoice-item_account":     {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/account"`, `hx-include="#newinvoice-company"`, `value="6000"`},
		"newinvoice-item_cost_center": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/cost-center"`, `hx-include="#newinvoice-company"`},
	})
	for _, want := range []string{`<option selected value="EUR">EUR Euro</option>`, `<option selected value="KG">KG Kilogram</option>`,
		`<option value="P1">P1 Input tax</option>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the form: got no %s", want)
		}
	}
	for _, id := range []string{"newinvoice-supplier_reference", "newinvoice-gross", "newinvoice-item_quantity"} {
		if got := field(t, page, id); strings.Contains(got, ds.PickAttr) {
			t.Errorf("%s: got %s, want no pick list", id, got)
		}
	}
	f.NewInvoiceLists = NewInvoiceLists{Supplier: unreadLookup(LookupSupplier), Accounts: unreadLookup(LookupAccount), Centers: unreadLookup(LookupCostCenter),
		Currency: unreadLookup(LookupCurrency), Units: unreadLookup(LookupUnit), TaxCodes: unreadLookup(LookupInputTaxCode)}
	typed := drawn(t, NewInvoice(signedIn(), f))
	for _, name := range []string{FieldNewInvSupplier, FieldNewInvCurrency, FieldNewInvUnit, FieldNewInvTaxCode, FieldNewInvAccount, FieldNewInvCenter} {
		got := field(t, typed, "newinvoice-"+name)
		if !strings.Contains(got, `<input`) || !strings.Contains(got, `data-erp-pick="typed"`) || strings.Contains(got, "hx-get") ||
			!strings.Contains(got, "newinvoice-"+name+"-unread") {
			t.Errorf("lists not readable, %s: got %s, want a typed field described by the hint", name, got)
		}
	}
}

// TestInvoiceEditPicks: a parked invoice's change offers each line's
// unit and tax code as drop-downs, what the line holds chosen (a code the
// list does not hold kept as it is), and its account, cost center and
// profit center as searches of the invoice's company, named in the
// lookup's address since no field of the form names it. The order's item
// number, a document's reference, stays typed. A person who may not read
// the lists types the codes as before.
func TestInvoiceEditPicks(t *testing.T) {
	t.Parallel()
	f := invoiceForm(false)
	f.InvoiceLists, f.HasOrder = invoiceLists(), true
	f.Items = []ItemInput{{No: 1, From: 1, OrderItem: "10", Unit: "KG", TaxCode: "P1", Account: "6000", CostCenter: "SALES", ProfitCenter: "PC1"},
		{No: 2, Unit: "BOX", TaxCode: "A9"}}
	page := drawn(t, invoiceEditPage(f))
	wantControls(t, "the form", page, map[string][]string{
		"item-1-item_unit":          {`<select`, `data-erp-pick="list"`},
		"item-1-item_tax_code":      {`<select`, `data-erp-pick="list"`},
		"item-1-item_account":       {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/account?legal_entity_id=c1"`, `value="6000"`, `list="item-1-item_account-list"`},
		"item-1-item_cost_center":   {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/cost-center?legal_entity_id=c1"`, `value="SALES"`},
		"item-1-item_profit_center": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/profit-center?legal_entity_id=c1"`, `value="PC1"`},
		"item-2-item_account":       {`list="item-2-item_account-list"`},
		"item-1-item_order_item":    {`<input`, `value="10"`},
	})
	if got := field(t, page, "item-1-item_order_item"); strings.Contains(got, ds.PickAttr) {
		t.Errorf("the order's item: got %s, want it typed, no pick list", got)
	}
	for _, want := range []string{`<option selected value="KG">KG Kilogram</option>`, `<option selected value="P1">P1 Input tax</option>`,
		`<option selected value="BOX">BOX</option>`, `<option selected value="A9">A9</option>`, `<option value="">None</option>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the form: got no %s", want)
		}
	}
	if strings.Contains(page, "hx-include") {
		t.Error("the form: got a search that includes a company's field, want the company in the lookup's address: the form has no such field")
	}
	f.InvoiceLists = InvoiceLists{Company: "c1", Accounts: unreadLookup(LookupAccount), Centers: unreadLookup(LookupCostCenter),
		Profit: unreadLookup(LookupProfitCenter), Units: unreadLookup(LookupUnit), TaxCodes: unreadLookup(LookupInputTaxCode)}
	typed := drawn(t, invoiceEditPage(f))
	for _, name := range []string{FieldItemUnit, FieldItemTaxCode, FieldItemAccount, FieldItemCostCenter, FieldItemProfit} {
		got := field(t, typed, "item-1-"+name)
		if !strings.Contains(got, `<input`) || !strings.Contains(got, `data-erp-pick="typed"`) || strings.Contains(got, "hx-get") {
			t.Errorf("lists not readable, %s: got %s, want a typed field", name, got)
		}
	}
	if !strings.Contains(typed, `value="6000"`) || !strings.Contains(typed, `value="KG"`) {
		t.Error("lists not readable: got the line's codes lost, want them typed as they are")
	}
}
