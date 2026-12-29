package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The sales forms with their pick lists (ADR-0087; the roll-out's second
// wave, lane ls): each drawn with its lists and sent under the lookup's
// permissions alone, what its lists do not hold said on its field with
// nothing sent. The typed forms of a person who may not read the lists
// are held by the screens' own tests, which sign in without the
// lookup's permissions.

// salesPickPerms are a sales clerk's who reads no record the forms name:
// orders and prices written, the companies read, and the lookup's two
// permissions.
var salesPickPerms = []string{permReadSalesOrders, permWriteSalesOrders, permOrderEntryPrices, permOrderEntryRecord, permReadCompanies,
	permLookupCodes, permLookupParties}

// salesPickLists serves the order entry's stub the pick lists of its
// records: customer BP1 and the payer BP9, plant P100, material M-1 and
// M-0 (an entry without an id), account 400000, the units EA and H.
func salesPickLists(t *testing.T, o orderEntryStub) (payer uuid.UUID) {
	t.Helper()
	payer = uuid.New()
	servePickLists(t, o.stubbed, map[string][]gen.LookupEntry{
		"customer":        {picked("BP1", "Northwind", o.customer), picked("BP9", "Parent Corp", payer)},
		"plant":           {picked("P100", "Hamburg", o.plant)},
		"material":        {picked("M-1", "Bracket", o.material), entry("M-0", "No id")},
		"account":         {picked("400000", "Revenue", o.account)},
		"unit_of_measure": {entry("EA", "Each"), entry("H", "Hour")},
		"price_group":     {entry("RETAIL", "Retail"), {Code: "OLD", Name: "Old group", Inactive: gen.NewOptBool(true)}},
	})
	return payer
}

// salesOwnReads refuses the records' own reads, counted.
func salesOwnReads(o orderEntryStub) func() int32 {
	calls := refusing(o.stubbed, "GET /v1/business-partners", "GET /v1/accounts", "GET /v1/materials", "GET /v1/org-units", "GET /v1/units-of-measure")
	return calls.Load
}

// salesOrderPicked is a new order as its form sends it picked: the
// header's codes and two lines, a material's and a service's.
func salesOrderPicked(o orderEntryStub) (header map[string]string, lines []map[string]string) {
	header = map[string]string{ui.FieldCompany: o.company.String(), ui.FieldFilledFor: o.company.String(), ui.FieldOrderEntryCustomer: "BP1",
		ui.FieldOrderEntryBillTo: "BP1", ui.FieldOrderEntryPayer: "BP9", ui.FieldCurrency: "EUR", ui.FieldOrderEntryPlant: "P100",
		ui.FieldOrderEntryTerm: "NT30", ui.FieldOrderEntryBlock: "CREDIT", ui.FieldOrderEntryDefault + ui.FieldOrderEntryAccount: "400000",
		ui.FieldOrderEntryDefault + ui.FieldOrderEntryTaxCode: "A1"}
	return header, []map[string]string{
		{ui.FieldOrderEntryMaterial: "M-1", ui.FieldOrderEntryQuantity: "5", ui.FieldOrderEntryUnit: "EA"},
		{ui.FieldOrderEntryKey: "SERVICE", ui.FieldOrderEntryDescription: "Consulting", ui.FieldOrderEntryQuantity: "2", ui.FieldOrderEntryUnit: "H",
			ui.FieldOrderEntryPrice: "90.00", ui.FieldOrderEntryPriceUnit: "1"}}
}

// TestOrderEntryPickLists: on the sales order's form no code of a known
// list is typed from memory. A person who holds the lookup's permissions
// and no read of the partners, the materials, the accounts or the plants
// sends the order: each code picked is found through the API's lookup,
// the material's description is its entry's name, and none of the
// records is read. A customer and a plant named by their ids are taken
// as they are. What a list does not hold, and a material's entry without
// an id, is said on its field, and nothing is sent.
func TestOrderEntryPickLists(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, salesPickPerms...)
	payer := salesPickLists(t, o)
	own := salesOwnReads(o)
	_, b, token := stubStack(t, o.stubbed)

	r := b.get(ui.NewSalesOrderPath)
	status(t, "the form", r, http.StatusOK)
	controls(t, "the form", r.body, map[string][]string{
		"orderentry-customer":             {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/customer"`, `hx-include="#orderentry-company"`},
		"orderentry-payer":                {`data-erp-pick="search"`, `hx-get="/lookups/customer"`},
		"orderentry-currency":             {`<select`, `data-erp-pick="list"`},
		"orderentry-term":                 {`<select`, `data-erp-pick="list"`},
		"orderentry-block":                {`<select`, `data-erp-pick="list"`},
		"orderentry-plant":                {`<select`, `data-erp-pick="list"`},
		"orderentry-default_item_account": {`data-erp-pick="search"`, `hx-get="/lookups/account"`},
		"line-1-item_material":            {`data-erp-pick="search"`, `hx-get="/lookups/material"`},
		"line-1-item_unit":                {`data-erp-pick="search"`, `list="orderentry-unit-list"`},
		"line-1-item_key":                 {`data-erp-pick="search"`, `hx-get="/lookups/item-key"`, `hx-include="#orderentry-company"`},
	})
	holds(t, "the lists", r.body, `<option selected value="EUR">EUR Euro</option>`, `<option value="NT30">NT30 30 days net</option>`,
		`<option value="CREDIT">CREDIT Credit check</option>`, `<option value="P100">P100 Hamburg</option>`, `<option value="A1">A1 Output tax</option>`)
	if strings.Contains(r.body, ui.OrderEntrySuggestionsPath) {
		t.Error("the form: got the typed form's suggestions asked for, want the pick lists alone")
	}

	header, lines := salesOrderPicked(o)
	r = b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, lines...))
	if r.status != http.StatusSeeOther {
		t.Fatalf("sent with what was picked: got %d, want the order made: %s", r.status, r.page(t).mainText())
	}
	sent := o.sentJSON(t, "POST /v1/sales-orders")
	for _, c := range []struct {
		path []any
		want any
	}{{[]any{"customer_id"}, o.customer.String()}, {[]any{"plant_id"}, o.plant.String()}, {[]any{"payment_term_code"}, "NT30"},
		{[]any{"delivery_block_code"}, "CREDIT"}, {[]any{"items", 0, "material_id"}, o.material.String()}, {[]any{"items", 0, "description"}, "Bracket"},
		{[]any{"items", 0, "account_id"}, o.account.String()}, {[]any{"items", 0, "tax_code"}, "A1"}, {[]any{"items", 1, "quantity", "unit"}, "H"}} {
		if got := jsonAt(sent, c.path...); got != c.want {
			t.Errorf("the order sent, %v: got %v, want %v", c.path, got, c.want)
		}
	}
	if raw := o.sent["POST /v1/sales-orders"]; !strings.Contains(raw, payer.String()) {
		t.Errorf("the order sent: got %s, want the payer picked %s in it", raw, payer)
	}
	header[ui.FieldOrderEntryCustomer], header[ui.FieldOrderEntryPlant] = o.customer.String(), o.plant.String()
	status(t, "a customer and a plant named by their ids", b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, lines...)), http.StatusSeeOther)
	if n := own(); n != 0 {
		t.Errorf("got the records read %d times, want none: the lookup finds what was picked", n)
	}

	delete(o.sent, "POST /v1/sales-orders")
	for name, tc := range map[string]struct {
		field, value string
		line         int
	}{
		"a customer the list does not hold":      {ui.FieldOrderEntryCustomer, "BP7", -1},
		"a bill-to party the list does not hold": {ui.FieldOrderEntryBillTo, "BP7", -1},
		"a plant the list does not hold":         {ui.FieldOrderEntryPlant, "P9", -1},
		"terms the list does not hold":           {ui.FieldOrderEntryTerm, "ZZ", -1},
		"a block the list does not hold":         {ui.FieldOrderEntryBlock, "ZZ", -1},
		"a currency the list does not hold":      {ui.FieldCurrency, "XXX", -1},
		"a material the list does not hold":      {ui.FieldOrderEntryMaterial, "M-9", 0},
		"a material's entry without an id":       {ui.FieldOrderEntryMaterial, "M-0", 0},
		"an account the list does not hold":      {ui.FieldOrderEntryAccount, "499999", 1},
		"a unit the list does not hold":          {ui.FieldOrderEntryUnit, "XX", 1},
		"a tax code the list does not hold":      {ui.FieldOrderEntryTaxCode, "ZZ", 1},
		"an item key the list does not hold":     {ui.FieldOrderEntryKey, "NO-SUCH-KEY", 1},
	} {
		header, lines := salesOrderPicked(o)
		if tc.line < 0 {
			header[tc.field] = tc.value
		} else {
			lines[tc.line][tc.field] = tc.value
		}
		r := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, lines...))
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), notListed)
	}
	if raw, sent := o.sent["POST /v1/sales-orders"]; sent {
		t.Errorf("a field that is wrong: got %s sent, want nothing sent", raw)
	}
}

// TestOrderEntryPickedMaterialRead: a person who reads the materials'
// list and the materials too gets, on a line that names a material
// alone, its base unit and description from the material; a material the
// list holds and the materials' read does not find is taken from its
// entry.
func TestOrderEntryPickedMaterialRead(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, append([]string{permReadMaterials}, salesPickPerms...)...)
	salesPickLists(t, o)
	other := uuid.New()
	servePickLists(t, o.stubbed, map[string][]gen.LookupEntry{
		"customer": {picked("BP1", "Northwind", o.customer)}, "account": {picked("400000", "Revenue", o.account)},
		"material": {picked("M-1", "Bracket", o.material), picked("M-2", "Washer", other)}})
	read := o.routes["GET /v1/materials"]
	o.routes["GET /v1/materials"] = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("number") != "M-1" {
			answerOf(t, &gen.MaterialPage{Items: []gen.Material{}})(w, r)
			return
		}
		read(w, r)
	}
	_, b, token := stubStack(t, o.stubbed)
	header := map[string]string{ui.FieldCompany: o.company.String(), ui.FieldFilledFor: o.company.String(), ui.FieldOrderEntryCustomer: "BP1",
		ui.FieldCurrency: "EUR", ui.FieldOrderEntryDefault + ui.FieldOrderEntryAccount: "400000"}
	r := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header,
		map[string]string{ui.FieldOrderEntryMaterial: "M-1", ui.FieldOrderEntryQuantity: "5"},
		map[string]string{ui.FieldOrderEntryMaterial: "M-2", ui.FieldOrderEntryQuantity: "1", ui.FieldOrderEntryUnit: "EA"}))
	if r.status != http.StatusSeeOther {
		t.Fatalf("the order: got %d, want it made: %s", r.status, r.page(t).mainText())
	}
	sent := o.sentJSON(t, "POST /v1/sales-orders")
	for _, c := range []struct {
		path []any
		want any
	}{{[]any{"items", 0, "quantity", "unit"}, "EA"}, {[]any{"items", 0, "description"}, "Bracket"}, {[]any{"items", 1, "material_id"}, other.String()},
		{[]any{"items", 1, "description"}, "Washer"}} {
		if got := jsonAt(sent, c.path...); got != c.want {
			t.Errorf("the order sent, %v: got %v, want %v", c.path, got, c.want)
		}
	}
}

// TestOrderEntryChangePickLists: an order's change keeps the terms its
// order has, whatever the list holds today, and holds terms chosen anew
// to the list; a new line's account is searched in the order's company,
// named in the lookup's address, and found through the lookup.
func TestOrderEntryChangePickLists(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, salesPickPerms...)
	salesPickLists(t, o)
	servePickLists(t, o.stubbed, map[string][]gen.LookupEntry{"account": {picked("400000", "Revenue", o.account)},
		"payment_term": {entry("NT60", "60 days net")}, "unit_of_measure": {entry("EA", "Each")}})
	own := salesOwnReads(o)
	_, b, token := stubStack(t, o.stubbed)
	edit := ui.SalesOrderEditPath(o.order.String())
	r := b.get(edit)
	status(t, "the change's form", r, http.StatusOK)
	controls(t, "the change's form", r.body, map[string][]string{"orderentry-term": {`<select`, `data-erp-pick="list"`}})
	holds(t, "the change's form", r.body, `hx-get="/lookups/account?legal_entity_id=`+o.company.String()+`"`)
	first := map[string]string{ui.FieldOrderEntryItemNo: "1", ui.FieldOrderEntryQuantity: "12", ui.FieldOrderEntryPrice: "10.00", ui.FieldOrderEntryPriceUnit: "1"}
	added := map[string]string{ui.FieldOrderEntryKey: "EXTRA", ui.FieldOrderEntryDescription: "Extra", ui.FieldOrderEntryQuantity: "1",
		ui.FieldOrderEntryUnit: "EA", ui.FieldOrderEntryAccount: "400000"}
	key := "POST /v1/sales-orders/" + o.order.String() + ":change"
	for name, tc := range map[string]struct {
		term string
		want int
	}{"the order's own terms": {"NT30", http.StatusSeeOther}, "terms of the list": {"NT60", http.StatusSeeOther},
		"terms the list does not hold": {"NT14", http.StatusUnprocessableEntity}} {
		delete(o.sent, key)
		r := b.do(http.MethodPost, edit, orderEntrySent(token, map[string]string{ui.FieldOrderEntryTerm: tc.term, ui.FieldOrderEntryReason: "Asked"}, first, added))
		status(t, name, r, tc.want)
		_, sent := o.sent[key]
		if sent != (tc.want == http.StatusSeeOther) {
			t.Errorf("%s: got the change sent %v, want %v", name, sent, !sent)
		}
		if sent {
			if got := jsonAt(o.sentJSON(t, key), "new_items", 0, "account_id"); got != o.account.String() {
				t.Errorf("%s: got the new item's account %v, want the one picked %s", name, got, o.account)
			}
		} else {
			holds(t, name, r.page(t).mainText(), notListed)
		}
	}
	if n := own(); n != 0 {
		t.Errorf("got the records read %d times, want none", n)
	}
}

// TestSalesPricePickLists: the price form searches its customer and
// chooses its currency and its unit; sent under the lookup's permissions
// alone, the customer is found through the lookup in the company; what
// the lists do not hold is said and not sent.
func TestSalesPricePickLists(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, salesPickPerms...)
	salesPickLists(t, o)
	own := salesOwnReads(o)
	_, b, token := stubStack(t, o.stubbed)
	r := b.get(ui.NewSalesPricePath)
	status(t, "the form", r, http.StatusOK)
	controls(t, "the form", r.body, map[string][]string{
		"price-customer": {`data-erp-pick="search"`, `hx-get="/lookups/customer"`, `hx-include="#price-company"`},
		"price-currency": {`<select`, `data-erp-pick="list"`}, "price-unit": {`<select`, `data-erp-pick="list"`}})
	form := func(change map[string]string) url.Values {
		out := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldCompany: {o.company.String()},
			ui.FieldFilledFor: {o.company.String()}, ui.FieldOrderEntryKey: {"M-1"}, ui.FieldOrderEntryCustomer: {"BP1"}, ui.FieldOrderEntryUnit: {"EA"},
			ui.FieldOrderEntryPrice: {"1175.00"}, ui.FieldCurrency: {"EUR"}, ui.FieldOrderEntryPriceUnit: {"100"}, ui.FieldOrderEntryFrom: {"2026-11-01"}}
		for k, v := range change {
			out.Set(k, v)
		}
		return out
	}
	status(t, "sent with what was picked", b.do(http.MethodPost, ui.NewSalesPricePath, form(nil)), http.StatusSeeOther)
	if got := jsonAt(o.sentJSON(t, "POST /v1/sales-prices"), "customer_id"); got != o.customer.String() {
		t.Errorf("the price sent: got customer %v, want the one picked %s", got, o.customer)
	}
	delete(o.sent, "POST /v1/sales-prices")
	for name, change := range map[string]map[string]string{
		"a customer the list does not hold": {ui.FieldOrderEntryCustomer: "BP7"},
		"a unit the list does not hold":     {ui.FieldOrderEntryUnit: "XX"},
		"a currency the list does not hold": {ui.FieldCurrency: "XXX"},
	} {
		r := b.do(http.MethodPost, ui.NewSalesPricePath, form(change))
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), notListed)
	}
	if raw, sent := o.sent["POST /v1/sales-prices"]; sent || own() != 0 {
		t.Errorf("a field that is wrong: got %q sent and the records read %d times, want neither", raw, own())
	}
}

// TestPriceChangePickLists: the mass change chooses its condition type,
// its price group and its currency from their lists and searches its
// customer in the company. They say which records change, so a group no
// longer chosen anew still previews; what no list holds is said on its
// field, and nothing is previewed.
func TestPriceChangePickLists(t *testing.T) {
	t.Parallel()
	o, _ := newPriceBatchStub(t, salesPickPerms...)
	salesPickLists(t, o)
	own := salesOwnReads(o)
	_, b, _ := stubStack(t, o.stubbed)
	ask := func(change map[string]string) string {
		v := url.Values{ui.FieldPriceAsked: {"1"}, ui.FieldCompany: {o.company.String()}, ui.FieldOrderEntryFrom: {"2027-01-01"},
			ui.FieldOrderEntryCustomer: {"BP1"}, ui.FieldPriceGroup: {"RETAIL"}, ui.FieldPriceCondition: {"PR00"}, ui.FieldPricePercent: {"3.5"},
			ui.FieldCurrency: {"EUR"}, ui.FieldPriceReason: {"Price increase"}}
		for k, val := range change {
			v.Set(k, val)
		}
		return ui.SalesPriceChangePath + "?" + v.Encode()
	}
	r := b.get(ui.SalesPriceChangePath)
	controls(t, "the form", r.body, map[string][]string{
		"price-change-condition": {`<select`, `data-erp-pick="list"`}, "price-change-group": {`<select`, `data-erp-pick="list"`},
		"price-change-currency": {`<select`, `data-erp-pick="list"`},
		"price-change-customer": {`data-erp-pick="search"`, `hx-get="/lookups/customer"`, `hx-include="#price-change-company"`}})
	holds(t, "the preview", b.get(ask(nil)).page(t).mainText(), "What would be recorded")
	sent := o.sentJSON(t, "POST /v1/sales-price-changes/preview")
	for name, want := range map[string]any{"customer_id": o.customer.String(), "price_group": "RETAIL", "condition_type": "PR00", "currency": "EUR"} {
		if got := sent[name]; got != want {
			t.Errorf("the change previewed, %s: got %v, want %v", name, got, want)
		}
	}
	holds(t, "a group no longer chosen anew", b.get(ask(map[string]string{ui.FieldPriceGroup: "OLD"})).page(t).mainText(), "What would be recorded")
	delete(o.sent, "POST /v1/sales-price-changes/preview")
	for name, change := range map[string]map[string]string{
		"a condition type the list does not hold": {ui.FieldPriceCondition: "ZZ"},
		"a group the list does not hold":          {ui.FieldPriceGroup: "ZZ"},
		"a currency the list does not hold":       {ui.FieldCurrency: "XXX"},
		"a customer the list does not hold":       {ui.FieldOrderEntryCustomer: "BP7"},
	} {
		holds(t, name, b.get(ask(change)).page(t).mainText(), notListed)
	}
	if raw, sent := o.sent["POST /v1/sales-price-changes/preview"]; sent || own() != 0 {
		t.Errorf("a field that is wrong: got %q previewed and the records read %d times, want neither", raw, own())
	}
}

// quotationPickStub is the quotations' stub of a person who holds the
// lookup's permissions and no read of the partners or the accounts, with
// the lists its forms pick from; own counts those records' reads.
func quotationPickStub(t *testing.T) (qs *quotationStub, b *browser, token string, customer, account uuid.UUID, own func() int32) {
	t.Helper()
	qs, b, token = newQuotationStub(t, permReadQuotations, permWriteQuotations, permReadCompanies, permLookupCodes, permLookupParties)
	customer, account = uuid.New(), uuid.New()
	servePickLists(t, qs.st, map[string][]gen.LookupEntry{"customer": {picked("BP1", "Northwind", customer)},
		"account": {picked("400000", "Revenue", account)}, "output_tax_code": {entry("S5", "Standard rate")},
		"unit_of_measure": {entry("EA", "Each"), entry("H", "Hour")}})
	calls := refusing(qs.st, "GET /v1/business-partners", "GET /v1/accounts")
	return qs, b, token, customer, account, calls.Load
}

// TestQuotationFormPickLists: on the quotation's form no code of a known
// list is typed from memory. A person who holds the lookup's permissions
// and no read of the partners or the accounts sends the quotation: the
// customer and the account picked are found through the API's lookup.
// What the lists do not hold is said on its field, and nothing is sent.
func TestQuotationFormPickLists(t *testing.T) {
	t.Parallel()
	qs, b, token, customer, account, own := quotationPickStub(t)
	company := qs.company.String()
	var got sentCall
	qs.answers["POST create"] = receive(&got, 201, mustJSON(t, ptr(stubbedQuotation(qs.open, "open"))))
	r := b.get("/quotations/new?" + ui.FieldCompany + "=" + company)
	status(t, "the form", r, http.StatusOK)
	controls(t, "the form", r.body, map[string][]string{
		"quotation-customer":                     {`data-erp-pick="search"`, `hx-get="/lookups/customer"`, `hx-include="#quotation-company"`},
		"quotation-currency":                     {`<select`, `data-erp-pick="list"`},
		"quotation-line-1-item_unit":             {`data-erp-pick="search"`, `list="quotation-units"`},
		"quotation-line-1-item_account":          {`data-erp-pick="search"`, `hx-get="/lookups/account"`, `hx-include="#quotation-company"`},
		"quotation-line-1-item_tax_code":         {`<select`, `hx-get="/lookups/output-tax-code"`},
		"quotation-line-1-item_tax_jurisdiction": {`<select`, `hx-get="/lookups/tax-jurisdiction"`},
		"quotation-line-1-item_key":              {`data-erp-pick="search"`, `hx-get="/lookups/item-key"`, `hx-include="#quotation-company"`},
	})
	holds(t, "the lists", r.body, `<option value="S5">S5 Standard rate</option>`, `<option value="AE-DU">AE-DU</option>`)
	if strings.Contains(r.body, `list="quotation-customers"`) || strings.Contains(r.body, `list="quotation-accounts"`) {
		t.Error("the form: got the typed form's suggestions, want the pick lists alone")
	}
	sent := b.do(http.MethodPost, "/quotations/new", quotationLineForm(token, company, url.Values{"item_key": {"bracket-m8"}}))
	if sent.status != http.StatusSeeOther {
		t.Fatalf("sent with what was picked: got %d, want the quotation made: %s", sent.status, sent.page(t).mainText())
	}
	for _, want := range []string{`"customer_id":"` + customer.String() + `"`, `"account_id":"` + account.String() + `"`, `"tax_code":"S5"`, `"currency":"EUR"`,
		`"item_key":"BRACKET-M8"`} { // the key as the list spells it
		if !strings.Contains(got.body, want) {
			t.Errorf("sent: got %s, want %s in it", got.body, want)
		}
	}
	got = sentCall{}
	for name, tc := range map[string]struct{ field, value string }{
		"a customer the list does not hold":     {"customer", "BP7"},
		"a currency the list does not hold":     {"currency", "XXX"},
		"an account the list does not hold":     {"item_account", "499999"},
		"a unit the list does not hold":         {"item_unit", "XX"},
		"a tax code the list does not hold":     {"item_tax_code", "ZZ"},
		"a jurisdiction the list does not hold": {"item_tax_jurisdiction", "AE-AZ"},
		"an item key the list does not hold":    {"item_key", "NO-SUCH-KEY"},
	} {
		r := b.do(http.MethodPost, "/quotations/new", quotationLineForm(token, company, url.Values{tc.field: {tc.value}}))
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), notListed)
	}
	// A key that is wrong already (too long) is said so once, and not looked up.
	long := b.do(http.MethodPost, "/quotations/new", quotationLineForm(token, company, url.Values{"item_key": {strings.Repeat("K", maxItemKey+1)}}))
	status(t, "an item key too long", long, http.StatusUnprocessableEntity)
	if strings.Contains(long.page(t).mainText(), notListed) {
		t.Error("an item key too long: got it held to the list as well, want its own error alone")
	}
	if got.body != "" || own() != 0 {
		t.Errorf("a field that is wrong: got %q sent and the records read %d times, want neither", got.body, own())
	}
}

// TestQuotationRevisionPickLists: a revision's new item searches its
// account in the quotation's company, named in the lookup's address, and
// is sent with the account the lookup found; a unit its list does not
// hold is said on the item.
func TestQuotationRevisionPickLists(t *testing.T) {
	t.Parallel()
	qs, b, token, _, account, own := quotationPickStub(t)
	var got sentCall
	qs.answers["POST change"] = receive(&got, 200, mustJSON(t, ptr(stubbedQuotation(qs.open, "open"))))
	path := quotationPath(qs.open) + "/revise"
	base := func(extra url.Values) url.Values {
		form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"3"`}, "valid_until": {"2026-12-31"},
			"revised_quantity_1": {"150"}, "revised_quantity_2": {"120"}, "comment": {"More brackets"}, "item_description": {"Installation"},
			"item_quantity": {"2"}, "item_unit": {"H"}, "item_account": {"400000"}}
		for k, v := range extra {
			form[k] = v
		}
		return form
	}
	r := b.do(http.MethodPost, path, base(url.Values{"op": {"add"}}))
	status(t, "a new item added", r, http.StatusOK)
	holds(t, "a new item added", r.body, `hx-get="/lookups/account?legal_entity_id=`, `list="quotation-units"`)
	if strings.Contains(r.body, `list="quotation-accounts"`) {
		t.Error("a new item added: got the chart's suggestions, want the accounts' search alone")
	}
	r = b.do(http.MethodPost, path, base(url.Values{"item_unit": {"XX"}}))
	status(t, "a unit the list does not hold", r, http.StatusUnprocessableEntity)
	holds(t, "a unit the list does not hold", r.page(t).mainText(), notListed)
	if got.body != "" {
		t.Errorf("a unit the list does not hold: got %s sent, want nothing sent", got.body)
	}
	status(t, "revised", b.do(http.MethodPost, path, base(nil)), http.StatusSeeOther)
	if !strings.Contains(got.body, `"account_id":"`+account.String()+`"`) || own() != 0 {
		t.Errorf("revised: got %s sent and the records read %d times, want the account picked %s and no read", got.body, own(), account)
	}
}

// TestSalesCapturePickLists: a captured order's form searches the
// revenue account in the company and chooses the tax code and the
// jurisdiction from the company's lists; sent under the lookup's
// permissions alone, the account is found through the lookup and the
// accounts are not read; what a list does not hold is said on its field.
func TestSalesCapturePickLists(t *testing.T) {
	t.Parallel()
	up, order, op, company, account := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pdf := "%PDF-1.7\n% the customer's purchase order\n"
	var got sentCall
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(permReadSalesOrders, permWriteSalesOrders, permCaptureSalesOrders, permReadCompanies, permLookupCodes,
			permLookupParties)),
		"GET /v1/legal-entities":       answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"POST /v1/sales-order-uploads": answer(201, salesUploadJSON(up, 1<<20, "")),
		"PUT /v1/uploads/":             answer(204, ""),
		"POST /v1/sales-orders:capture": receive(&got, 202, operationJSON(op, "sales.capture", "succeeded",
			fmt.Sprintf("%q", "/v1/sales-orders/"+order.String()), "")),
	}}
	servePickLists(t, st, map[string][]gen.LookupEntry{"account": {picked("400000", "Revenue", account)}})
	own := refusing(st, "GET /v1/accounts")
	_, b := captureStub(t, st)
	r := b.get(ui.SalesCapturePath)
	status(t, "the form", r, http.StatusOK)
	controls(t, "the form", r.body, map[string][]string{
		"sales-capture-account":  {`data-erp-pick="search"`, `hx-get="/lookups/account"`, `hx-include="#sales-capture-company"`},
		"sales-capture-tax":      {`<select`, `hx-get="/lookups/output-tax-code"`},
		"sales-capture-location": {`<select`, `hx-get="/lookups/tax-jurisdiction"`}})
	holds(t, "the only company's lists", r.body, `<option value="A1">A1 Output tax</option>`, `<option value="AE-DU">AE-DU</option>`)
	right := func(change map[string]string) map[string]string {
		out := map[string]string{ui.FieldCompany: company.String(), ui.FieldCaptureAccount: "400000", ui.FieldCaptureTaxCode: "A1",
			ui.FieldCaptureTaxLocation: "AE-DU"}
		for k, v := range change {
			out[k] = v
		}
		return out
	}
	status(t, "captured", stubbedSalesCapture(b, right(nil), pdf), http.StatusSeeOther)
	if !strings.Contains(got.body, account.String()) {
		t.Errorf("captured: got %s sent, want the account picked %s in it", got.body, account)
	}
	got = sentCall{}
	for name, change := range map[string]map[string]string{
		"an account the list does not hold":     {ui.FieldCaptureAccount: "499999"},
		"a tax code the list does not hold":     {ui.FieldCaptureTaxCode: "ZZ"},
		"a jurisdiction the list does not hold": {ui.FieldCaptureTaxLocation: "AE-AZ"},
	} {
		r := stubbedSalesCapture(b, right(change), pdf)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), notListed)
	}
	if got.body != "" || own.Load() != 0 {
		t.Errorf("a field that is wrong: got %q sent and the accounts read %d times, want neither", got.body, own.Load())
	}
}

// TestSalesDataPickLists: a customer's sales data choose their price
// group from the groups' list; a group chosen anew that the list does
// not hold is said and not sent, and the group the sales data already
// hold is not judged again when the delivery rule alone changes.
func TestSalesDataPickLists(t *testing.T) {
	t.Parallel()
	id, first, second := uuid.New(), uuid.New(), uuid.New()
	data := gen.CustomerSalesData{ID: uuid.New(), Version: 4, CreatedAt: stubDay, CreatedBy: id, UpdatedAt: stubDay, LegalEntityID: first, CompanyCode: "2000",
		CompanyName: "Acme GmbH", CustomerID: id, CustomerNumber: "C0001", CustomerName: "Northwind", PriceGroup: gen.NewOptString("LEGACY"),
		PartialDelivery: "complete_item"}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                               answer(200, meJSON(append([]string{permWriteSalesData, permLookupCodes}, customerPerms...)...)),
		"GET /v1/legal-entities":                   answer(200, stubCompanyJSON(first)),
		"GET /v1/business-partners/" + id.String(): answer(200, customerJSON(id, first, second)),
		"GET /v1/credit-limits":                    answerOf(t, &gen.CustomerCreditLimitPage{}),
		"GET /v1/customer-sales-data":              answerOf(t, &gen.CustomerSalesDataPage{Items: []gen.CustomerSalesData{data}}),
		"GET /v1/credit-exposure":                  answerOf(t, ptr(stubExposure(id, first, false))),
	}}
	servePickLists(t, st, nil)
	var got sentCall
	st.routes["PATCH /v1/customer-sales-data/"+data.ID.String()] = receive(&got, 200, mustJSON(t, &data))
	_, b, token := stubStack(t, st)
	setUp := ui.CustomerSalesDataPath(id.String(), "")
	f := b.get(ui.CustomerSalesDataPath(id.String(), first.String()))
	status(t, "the change", f, http.StatusOK)
	controls(t, "the change", f.body, map[string][]string{"sales-data-group": {`<select`, `data-erp-pick="list"`}})
	holds(t, "the groups", f.body, `<option value="RETAIL">RETAIL Retail</option>`, `value="LEGACY"`)
	v := formValues(f.page(t).form(setUp))
	v.Set("csrf_token", token)
	v.Set(ui.FieldPartialDelivery, "allowed")
	status(t, "the rule alone changed", b.do(http.MethodPost, setUp, v), http.StatusSeeOther)
	if got.body != `{"partial_delivery":"allowed"}` {
		t.Errorf("the rule alone changed: got %s, want the rule alone, the group it has not judged again", got.body)
	}
	v.Set(ui.FieldPriceGroup, "WHOLESALE")
	status(t, "a group of the list", b.do(http.MethodPost, setUp, v), http.StatusSeeOther)
	got = sentCall{}
	v.Set(ui.FieldPriceGroup, "ZZ")
	r := b.do(http.MethodPost, setUp, v)
	status(t, "a group the list does not hold", r, http.StatusUnprocessableEntity)
	holds(t, "a group the list does not hold", r.page(t).mainText(), notListed)
	if got.body != "" {
		t.Errorf("a group the list does not hold: got %s sent, want nothing sent", got.body)
	}
}

// TestReturnsReceiptBatchPicked: a returns receipt searches its batch in
// the batch numbers' list; a batch the list does not hold is said on its
// line and nothing is sent, and one it holds is sent as picked.
func TestReturnsReceiptBatchPicked(t *testing.T) {
	t.Parallel()
	rs, b, token := newReturnsStub(t, append([]string{permLookupCodes}, returnsPerms...)...)
	servePickLists(t, rs.st, nil)
	holds(t, "the receipt's form", b.get(rs.confirmedPath).body, `data-erp-pick="search"`, `hx-get="/lookups/batch"`)
	var got sentCall
	rs.st.routes["POST /v1/returns-orders/"+rs.confirmed.String()+"/receipts"] = receive(&got, 201, `{"id":"`+rs.receipt.String()+
		`","receipt_no":3,"returns_order_id":"`+rs.confirmed.String()+`","returns_order_number":"RO2","receipt_date":"2026-11-21","items":[],
		"created_at":"2026-11-21T00:00:00Z","created_by":"`+rs.receipt.String()+`"}`)
	form := func(batch string) url.Values {
		return url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldDate: {"2026-11-21"}, ui.FieldRetItem: {"1"},
			ui.FieldRetUnit: {"KG"}, ui.FieldRetQuantity: {"0.5"}, ui.FieldRetLocation: {rs.location.String()}, ui.FieldRetBatch: {batch}, ui.FieldRetSerials: {""},
			ui.FieldRetDelivery: {rs.delivery.String()}}
	}
	r := b.do(http.MethodPost, rs.confirmedPath+"/"+ui.ReturnsReceipts, form("B-2026-09"))
	status(t, "a batch the list does not hold", r, http.StatusUnprocessableEntity)
	holds(t, "a batch the list does not hold", r.page(t).mainText(), notListed)
	if got.body != "" {
		t.Errorf("a batch the list does not hold: got %s sent, want nothing sent", got.body)
	}
	status(t, "no batch named", b.do(http.MethodPost, rs.confirmedPath+"/"+ui.ReturnsReceipts, form("")), http.StatusSeeOther)
	status(t, "a batch of the list", b.do(http.MethodPost, rs.confirmedPath+"/"+ui.ReturnsReceipts, form("B-2026-01")), http.StatusSeeOther)
	if !strings.Contains(got.body, `"batch_number":"B-2026-01"`) {
		t.Errorf("a batch of the list: got %s sent, want the batch picked", got.body)
	}
}

// TestCodesListedWithinTheBound: the codes a form's lines send are each
// read once and within the form's bound of lookups; past it a code is
// left to the API.
func TestCodesListedWithinTheBound(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	s, _, _ := stubStack(t, c.st)
	m := me{permissions: map[string]bool{permLookupCodes: true}}
	lk := &lookups{left: 2}
	ctx := WithToken(context.Background(), "the person's") // the stub asks for none
	why := s.srv.codesListed(ctx, m, ui.LookupUnit, uuid.Nil, lk, []string{"EA", "", "EA", "XX", "KG"})
	if len(why) != 2 || why["EA"] != "" || why["XX"] != i18n.DSPickNotListed || lk.left != 0 {
		t.Errorf("got %v with %d lookups left, want EA listed, XX not, KG left to the API and none left", why, lk.left)
	}
}
