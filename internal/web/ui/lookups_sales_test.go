package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The sales screens with their pick lists (ADR-0087; the roll-out's
// second wave, lane ls): drawn for the guard of typed fields
// (TestFixedFieldsArePickLists) and held field by field.

// The lists the samples read.
var (
	salesCurrencies = listedOf(LookupCurrency, ds.Entry{Code: "AED", Name: "UAE Dirham"}, ds.Entry{Code: "EUR", Name: "Euro"})
	salesUnits      = listedOf(LookupUnit, ds.Entry{Code: "EA", Name: "Each"}, ds.Entry{Code: "H", Name: "Hour"})
	salesTaxCodes   = listedOf(LookupOutputTaxCode, ds.Entry{Code: "S5", Name: "Standard rate"})
	salesRegions    = listedOf(LookupTaxJurisdiction, ds.Entry{Code: "AE-DU", Name: "AE-DU"})
	salesGroups     = listedOf(LookupPriceGroup, ds.Entry{Code: "02", Name: "Key accounts"}, ds.Entry{Code: "03", Name: "Retail"})
)

// orderEntryPicks are the order form's lists: read, or not readable.
func orderEntryPicks(read bool) OrderEntryPicks {
	if !read {
		return OrderEntryPicks{Customers: unreadOf(LookupCustomer), Materials: unreadOf(LookupMaterial), Accounts: unreadOf(LookupAccount),
			Currencies: unreadOf(LookupCurrency), Terms: unreadOf(LookupPaymentTerm), Blocks: unreadOf(LookupDeliveryBlock),
			Plants: unreadOf(LookupPlant), TaxCodes: unreadOf(LookupOutputTaxCode), Units: unreadOf(LookupUnit)}
	}
	return OrderEntryPicks{Customers: listedOf(LookupCustomer), Materials: listedOf(LookupMaterial), Accounts: listedOf(LookupAccount),
		Currencies: salesCurrencies, Terms: listedOf(LookupPaymentTerm, ds.Entry{Code: "NT30", Name: "30 days net"}),
		Blocks: listedOf(LookupDeliveryBlock, ds.Entry{Code: "CR", Name: "Credit check"}),
		Plants: listedOf(LookupPlant, ds.Entry{Code: "P100", Name: "Main plant"}), TaxCodes: salesTaxCodes, Units: salesUnits}
}

// orderEntryPicked is a new order's form with its lists, read or not.
func orderEntryPicked(read bool) OrderEntryForm {
	f := orderEntryOf2(false)
	f.Local, f.Picks = "EUR", orderEntryPicks(read)
	f.Values[FieldOrderEntryTerm], f.Values[FieldOrderEntryBlock], f.Values[FieldOrderEntryPlant] = "NT30", "CR", "P100"
	return f
}

// orderEntryEditPicked is an order's change with its lists.
func orderEntryEditPicked() OrderEntryForm {
	f := orderEntryEditOf()
	f.Picks, f.Company = orderEntryPicks(true), "c1"
	return f
}

// salesPricePicked is the price form with its lists, read or not.
func salesPricePicked(read bool) SalesPriceForm {
	f := salesPriceFormOf(false)
	f.Customers, f.Currencies, f.Units = listedOf(LookupCustomer), salesCurrencies, salesUnits
	if !read {
		f.Customers, f.Currencies, f.Units = unreadOf(LookupCustomer), unreadOf(LookupCurrency), unreadOf(LookupUnit)
	}
	return f
}

// quotationPicked is the quotation's form, or a revision's, with its
// lists, read or not.
func quotationPicked(revise, read bool) QuotationForm {
	f := quotationForm(revise)
	f.Lines[0].TaxCode, f.Lines[0].Jurisdiction, f.Company = "S5", "AE-DU", "c1"
	f.Picks = QuotationPicks{Customers: listedOf(LookupCustomer), Currencies: salesCurrencies, Accounts: listedOf(LookupAccount), Units: salesUnits,
		TaxCodes: salesTaxCodes, Regions: salesRegions}
	if !read {
		f.Picks = QuotationPicks{Customers: unreadOf(LookupCustomer), Currencies: unreadOf(LookupCurrency), Accounts: unreadOf(LookupAccount),
			Units: unreadOf(LookupUnit), TaxCodes: unreadOf(LookupOutputTaxCode), Regions: unreadOf(LookupTaxJurisdiction)}
	}
	return f
}

// priceChangePicked is the mass change's form with its lists.
func priceChangePicked() PriceBatchForm {
	return PriceBatchForm{CSRF: "c", Companies: []Option{{Value: "1", Text: "2000 Acme"}},
		Values: map[string]string{FieldPriceGroup: "02", FieldCurrency: "EUR", FieldPriceCondition: "PR00"},
		Picks: PriceChangePicks{Customers: listedOf(LookupCustomer), Groups: salesGroups, Currencies: salesCurrencies,
			Conditions: listedOf(LookupConditionType, ds.Entry{Code: "PR00", Name: "Price"})}}
}

// salesPickComponents are the sales forms drawn with their lists;
// orderEntryComponents takes them in.
func salesPickComponents() map[string]templ.Component {
	return map[string]templ.Component{
		"order entry picked":        orderEntryPage(orderEntryPicked(true)),
		"order entry unread":        orderEntryPage(orderEntryPicked(false)),
		"order entry edit picked":   orderEntryPage(orderEntryEditPicked()),
		"sales price form picked":   salesPriceFormPage(salesPricePicked(true)),
		"sales price form unread":   salesPriceFormPage(salesPricePicked(false)),
		"quotation form picked":     quotationFormPage(quotationPicked(false, true)),
		"quotation form unread":     quotationFormPage(quotationPicked(false, false)),
		"quotation revision picked": quotationFormPage(quotationPicked(true, true)),
		"price change picked":       priceBatchPage(priceChangePicked(), priceChangeHeader(), priceChangeAsk(priceChangePicked()), SalesPriceChangePath, "", ""),
		"sales data picked": salesDataPage(SalesDataForm{Number: "BP7", SalesDataID: "s1", Company: "2000 Acme", ETag: `"1"`, PriceGroup: "02",
			WasPriceGroup: "02", Partial: "allowed", WasPartial: "allowed", Groups: salesGroups}),
		"sales capture picked": salesCapturePage(SalesCaptureForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "a", Text: "1000"}}, Account: "400000",
			TaxCode: "S5", Location: "AE-DU", Accounts: listedOf(LookupAccount), TaxCodes: salesTaxCodes, Locations: salesRegions}),
		"returns receive picked": returnsReceiveForm(ReturnsReceiveForm{Action: "/r", CSRF: "c", Key: "k", Batches: listedOf(LookupBatch),
			Lines: []ReturnsReceiveLine{{No: 1, Description: "Bracket", Unit: "KG", Open: "1", Batch: "B1"}}}),
	}
}

// TestSalesComponentsTakeThePicks: the samples drawn with their lists
// are among the components the guard of typed fields reads.
func TestSalesComponentsTakeThePicks(t *testing.T) {
	all := components()
	for name := range salesPickComponents() {
		if _, ok := all[name]; !ok {
			t.Errorf("%s: got no such component, want it drawn for the guard", name)
		}
	}
}

// searches holds each control to be a search of the lookup's kind.
func searches(t *testing.T, name, page string, kinds map[string]string) {
	t.Helper()
	for id, kind := range kinds {
		holdsControls(t, name, page, map[string][]string{id: {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/` + kind}})
	}
}

// lists holds each control to be a drop-down.
func lists(t *testing.T, name, page string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		holdsControls(t, name, page, map[string][]string{id: {`<select`, `data-erp-pick="list"`}})
	}
}

// typedControls holds each control to be the typed field of a person who
// may not read its list, which says so.
func typedControls(t *testing.T, name, page string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		holdsControls(t, name, page, map[string][]string{id: {`<input`, `data-erp-pick="typed"`}})
	}
}

// TestOrderEntryFormPicks: no code of a known list is typed on the sales
// order's form. The customer, the bill-to party, the payer, a material
// and an account are searches of their lookups, the customers' and the
// accounts' with the form's company; the currency, the payment terms,
// the delivery block, the plant and the default tax code are drop-downs
// of the entries read, which keep what was chosen; a line's unit and tax
// code offer the lists drawn once with the form; the item key stays
// typed. The suggestions of the typed form are not asked for. A change's
// new line searches its accounts in the order's company, named in the
// lookup's address, and an item the order has stays read-only. A person
// who may not read the lists types every field, with the suggestions it
// had, and each says so.
func TestOrderEntryFormPicks(t *testing.T) {
	page := markup(t, orderEntryPage(orderEntryPicked(true)))
	searches(t, "a new order", page, map[string]string{"orderentry-customer": "customer", "orderentry-bill-to": "customer", "orderentry-payer": "customer",
		"orderentry-default_item_account": "account", "line-2-item_material": "material", "line-2-item_account": "account"})
	lists(t, "a new order", page, "orderentry-currency", "orderentry-term", "orderentry-block", "orderentry-plant", "orderentry-default_item_tax_code")
	holdsControls(t, "a new order", page, map[string][]string{
		"orderentry-customer":  {`hx-include="#orderentry-company"`, `value="BP1"`},
		"line-2-item_account":  {`hx-include="#orderentry-company"`},
		"line-2-item_unit":     {`<input`, `data-erp-pick="search"`, `list="orderentry-unit-list"`},
		"line-2-item_tax_code": {`<input`, `data-erp-pick="search"`, `list="orderentry-tax-list"`},
	})
	for _, want := range []string{`<option selected value="EUR">EUR Euro</option>`, `<option selected value="NT30">NT30 30 days net</option>`,
		`<option selected value="CR">CR Credit check</option>`, `<option selected value="P100">P100 Main plant</option>`,
		`id="orderentry-unit-list"`, `id="orderentry-tax-list"`, "The company&#39;s currency is EUR."} {
		if !strings.Contains(page, want) {
			t.Errorf("a new order: got no %s in the page", want)
		}
	}
	for _, unwanted := range []string{OrderEntrySuggestionsPath, `list="orderentry-customers"`, `list="orderentry-plants"`, `list="orderentry-accounts"`,
		"Three letters, such as EUR."} {
		if strings.Contains(page, unwanted) {
			t.Errorf("a new order: got %s in the page, want the pick lists alone", unwanted)
		}
	}
	if got := field(t, page, "line-2-item_key"); strings.Contains(got, ds.PickAttr) {
		t.Errorf("the item key: got %s, want a typed field: a key is the company's own or a material's number", got)
	}

	edit := markup(t, orderEntryPage(orderEntryEditPicked()))
	lists(t, "a change", edit, "orderentry-term", "orderentry-block")
	holdsControls(t, "a change", edit, map[string][]string{
		"line-2-item_account": {`data-erp-pick="search"`, `hx-get="/lookups/account?legal_entity_id=c1"`},
		"line-1-item_account": {`readonly`}})
	if got := field(t, edit, "line-1-item_account"); strings.Contains(got, ds.PickAttr) {
		t.Errorf("an item the order has: got %s, want its account read-only, no pick list", got)
	}

	typed := markup(t, orderEntryPage(orderEntryPicked(false)))
	typedControls(t, "lists not readable", typed, "orderentry-customer", "orderentry-bill-to", "orderentry-payer", "orderentry-currency", "orderentry-term",
		"orderentry-block", "orderentry-plant", "orderentry-default_item_account", "orderentry-default_item_tax_code",
		"line-2-item_material", "line-2-item_unit", "line-2-item_account", "line-2-item_tax_code")
	holdsControls(t, "lists not readable", typed, map[string][]string{"orderentry-customer": {`list="orderentry-customers"`},
		"orderentry-plant": {`list="orderentry-plants"`}, "line-2-item_material": {`list="orderentry-materials"`},
		"line-2-item_unit": {`list="orderentry-units"`}, "line-2-item_account": {`list="orderentry-accounts"`}})
	if !strings.Contains(typed, OrderEntrySuggestionsPath) || strings.Contains(typed, `id="orderentry-unit-list"`) {
		t.Error("lists not readable: got no suggestions asked for or the units' list drawn, want the typed form's suggestions alone")
	}
}

// TestSalesPriceFormPicks: the price form searches its customer within
// the company and chooses its currency and unit from their lists; the
// item key stays typed, with the materials' suggestions. A person who
// may not read the lists types each field.
func TestSalesPriceFormPicks(t *testing.T) {
	page := markup(t, salesPriceFormPage(salesPricePicked(true)))
	searches(t, "the price form", page, map[string]string{"price-customer": "customer"})
	lists(t, "the price form", page, "price-currency", "price-unit")
	holdsControls(t, "the price form", page, map[string][]string{"price-customer": {`hx-include="#price-company"`},
		"price-key": {`list="orderentry-materials"`}})
	if got := field(t, page, "price-key"); strings.Contains(got, ds.PickAttr) || !strings.Contains(page, `<option selected value="EUR">EUR Euro</option>`) {
		t.Errorf("the price form: got the item key %s, want it typed and the currency held chosen", got)
	}
	typed := markup(t, salesPriceFormPage(salesPricePicked(false)))
	typedControls(t, "lists not readable", typed, "price-customer", "price-currency", "price-unit")
	holdsControls(t, "lists not readable", typed, map[string][]string{"price-customer": {`list="orderentry-customers"`}, "price-unit": {`list="orderentry-units"`}})
}

// TestQuotationFormPicks: the quotation's form searches its customer and
// each item's account with the company, chooses its currency, an item's
// tax code and its jurisdiction from the company's lists (asked for
// again when the company changes) and offers every item's unit the one
// list of units; the item key stays typed. A revision's company never
// changes: its lists are not asked for again, and its account is
// searched in the quotation's company. A person who may not read the
// lists types each field, the customer and the account with the
// suggestions they had.
func TestQuotationFormPicks(t *testing.T) {
	page := markup(t, quotationFormPage(quotationPicked(false, true)))
	searches(t, "a new quotation", page, map[string]string{"quotation-customer": "customer", "quotation-line-1-item_account": "account"})
	lists(t, "a new quotation", page, "quotation-currency", "quotation-line-1-item_tax_code", "quotation-line-1-item_tax_jurisdiction")
	holdsControls(t, "a new quotation", page, map[string][]string{
		"quotation-customer":                     {`hx-include="#quotation-company"`},
		"quotation-line-1-item_account":          {`hx-include="#quotation-company"`},
		"quotation-line-1-item_unit":             {`data-erp-pick="search"`, `list="quotation-units"`},
		"quotation-line-1-item_tax_code":         {`hx-get="/lookups/output-tax-code"`, `hx-trigger="change from:#quotation-company"`},
		"quotation-line-1-item_tax_jurisdiction": {`hx-get="/lookups/tax-jurisdiction"`},
	})
	for _, want := range []string{`id="quotation-units"`, `<option selected value="S5">S5 Standard rate</option>`,
		`<option selected value="AE-DU">AE-DU</option>`} {
		if !strings.Contains(page, want) {
			t.Errorf("a new quotation: got no %s in the page", want)
		}
	}
	if got := field(t, page, "quotation-line-1-item_key"); strings.Contains(got, ds.PickAttr) || strings.Contains(page, `list="quotation-accounts"`) ||
		strings.Contains(page, `list="quotation-customers"`) {
		t.Errorf("a new quotation: got the item key %s or the typed form's suggestions offered, want the key typed and the pick lists alone", got)
	}
	revision := markup(t, quotationFormPage(quotationPicked(true, true)))
	holdsControls(t, "a revision", revision, map[string][]string{
		"quotation-line-1-item_account": {`data-erp-pick="search"`, `hx-get="/lookups/account?legal_entity_id=c1"`}})
	if got := field(t, revision, "quotation-line-1-item_tax_code"); !strings.Contains(got, "<select") || strings.Contains(got, "hx-get") {
		t.Errorf("a revision: got %s, want a drop-down that asks for no list again: its company cannot change", got)
	}
	typed := markup(t, quotationFormPage(quotationPicked(false, false)))
	typedControls(t, "lists not readable", typed, "quotation-customer", "quotation-currency", "quotation-line-1-item_unit",
		"quotation-line-1-item_account", "quotation-line-1-item_tax_code", "quotation-line-1-item_tax_jurisdiction")
	holdsControls(t, "lists not readable", typed, map[string][]string{"quotation-customer": {`list="quotation-customers"`},
		"quotation-line-1-item_account": {`list="quotation-accounts"`}})
	if strings.Contains(typed, `id="quotation-units"`) {
		t.Error("lists not readable: got the units' list drawn, want none")
	}
}

// TestSalesSmallFormPicks: the mass price change chooses its condition
// type, price group and currency from their lists and searches its
// customer within the company; a customer's sales data choose their
// price group; a captured order searches its account in the company and
// chooses its tax code and jurisdiction from the company's lists; a
// returns receipt searches its batch, and types its serial numbers.
func TestSalesSmallFormPicks(t *testing.T) {
	c := salesPickComponents()
	change := markup(t, c["price change picked"])
	lists(t, "the mass change", change, "price-change-condition", "price-change-group", "price-change-currency")
	searches(t, "the mass change", change, map[string]string{"price-change-customer": "customer"})
	holdsControls(t, "the mass change", change, map[string][]string{"price-change-customer": {`hx-include="#price-change-company"`}})
	for _, want := range []string{`<option selected value="PR00">PR00 Price</option>`, `<option selected value="02">02 Key accounts</option>`} {
		if !strings.Contains(change, want) {
			t.Errorf("the mass change: got no %s, want what was chosen kept", want)
		}
	}
	data := markup(t, c["sales data picked"])
	lists(t, "the sales data", data, "sales-data-group")
	if !strings.Contains(data, `<option selected value="02">02 Key accounts</option>`) || strings.Contains(data, "at most 10 characters") {
		t.Error("the sales data: got no group held chosen or the hint of a typed code, want the drop-down alone")
	}
	capture := markup(t, c["sales capture picked"])
	searches(t, "a capture", capture, map[string]string{"sales-capture-account": "account"})
	lists(t, "a capture", capture, "sales-capture-tax", "sales-capture-location")
	holdsControls(t, "a capture", capture, map[string][]string{"sales-capture-account": {`hx-include="#sales-capture-company"`},
		"sales-capture-tax": {`hx-get="/lookups/output-tax-code"`, `hx-trigger="change from:#sales-capture-company"`}})
	receipt := markup(t, c["returns receive picked"])
	searches(t, "a receipt", receipt, map[string]string{"returns-receive-batch-0": "batch"})
	if got := field(t, receipt, "returns-receive-serials-0"); strings.Contains(got, ds.PickAttr) {
		t.Errorf("a receipt's serial numbers: got %s, want them typed: several to a field", got)
	}
}
