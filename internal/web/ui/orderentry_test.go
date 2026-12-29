package ui

import (
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// orderEntryComponents are the lane orderentry's screens and their parts, with
// the variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func orderEntryComponents() map[string]templ.Component {
	out := map[string]templ.Component{
		"OrderEntryPage":           OrderEntryPage(signedIn(), orderEntryOf2(false)),
		"order entry refused":      orderEntryPage(orderEntryOf2(true)),
		"order entry edit":         orderEntryPage(orderEntryEditOf()),
		"order entry barred":       orderEntryPage(OrderEntryForm{Barred: true, Edit: true}),
		"order entry too long":     orderEntryPage(OrderEntryForm{TooLong: true, Edit: true, Number: "SO1", Back: SalesOrderPath("7")}),
		"order entry nowhere":      orderEntryPage(OrderEntryForm{}),
		"OrderEntryView":           OrderEntryView(orderEntryOf2(false)),
		"OrderEntrySuggestions":    OrderEntrySuggestions(OrderEntryLists{Customers: []Option{{Value: "BP1", Text: "BP1 Northwind"}}}),
		"order entry lines max":    orderEntryButtons(OrderEntryForm{Lines: make([]OrderEntryLine, MaxFormLines)}),
		"SalesPrices":              SalesPrices(signedIn(), salesPriceListOf()),
		"sales prices refused":     salesPricesPage(SalesPriceList{Refusal: &Refusal{Title: i18n.OrderEntryPricesRefused, Fallback: "No"}}),
		"sales prices invalid":     salesPricesPage(SalesPriceList{Invalid: true}),
		"sales prices empty":       salesPricesPage(SalesPriceList{}),
		"SalesPriceFormPage":       SalesPriceFormPage(signedIn(), salesPriceFormOf(false)),
		"sales price form refused": salesPriceFormPage(salesPriceFormOf(true)),
		"sales price form barred":  salesPriceFormPage(SalesPriceForm{Barred: true}),
		"sales price form nowhere": salesPriceFormPage(SalesPriceForm{}),
		"SalesPriceFormView":       SalesPriceFormView(salesPriceFormOf(false)),
	}
	maps.Copy(out, salesPickComponents()) // the forms with their pick lists (lookups_sales_test.go)
	return out
}

// orderEntryOf2 is a new order's form of two lines: as opened, or
// refused, with everything that can be wrong said.
func orderEntryOf2(refused bool) OrderEntryForm {
	f := OrderEntryForm{Action: NewSalesOrderPath, Back: SalesOrdersPath, CSRF: "t", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}},
		FilledFor: "c1", Suggest: OrderEntrySuggestionsFor("c1"),
		Values:   map[string]string{FieldOrderEntryCustomer: "BP1", FieldCurrency: "EUR", FieldOrderEntryDefault + FieldOrderEntryAccount: "400000"},
		Accounts: []Option{{Value: "400000", Text: "400000 Revenue"}},
		Lines: []OrderEntryLine{{No: 1, Values: map[string]string{FieldOrderEntryKey: "SERVICE", FieldOrderEntryDescription: "Consulting",
			FieldOrderEntryQuantity: "10", FieldOrderEntryUnit: "H"}}, {No: 2, Values: map[string]string{}, Focus: true}}}
	if refused {
		r := refusal()
		f.Local, f.Changed, f.Refusal, f.LinesError = "EUR", true, &r, i18n.OrderEntryLinesNeeded
		f.Errors = map[string]FormSaid{FieldOrderEntryCustomer: {Key: i18n.CustomerTypedUnknown}, FieldCurrency: {Code: "sales.other"}}
		f.Lines[0].Errors = map[string]i18n.Key{FieldOrderEntryQuantity: i18n.OrderEntryQuantityNeeded}
		f.Lines[0].Refused = []LineRefusal{{Field: i18n.OrderEntryPrice, Why: FormSaid{Key: i18n.OrderEntryProblemNoPrice}},
			{Why: FormSaid{Code: "sales.other"}}}
	}
	return f
}

// orderEntryEditOf is an order's change, just saved: one item the order
// has, priced from the records and ticked to be removed, and a new line.
func orderEntryEditOf() OrderEntryForm {
	f := orderEntryOf2(false)
	f.Edit, f.Done, f.Number, f.ETag, f.Back, f.Customer = true, true, "SO100001", `"3"`, SalesOrderPath("7"), "BP1 Northwind"
	f.Net = &Money{Amount: "1500.00", Currency: "EUR"}
	f.Lines[0].ItemNo, f.Lines[0].Removed = "1", true
	f.Lines[0].Net, f.Lines[0].Source = &Money{Amount: "1500.00", Currency: "EUR"}, Label{Key: i18n.OrderEntrySourceList}
	return f
}

// salesPriceListOf is a page of three records: a customer's price per
// hundred, a price group's scaled discount and a general price.
func salesPriceListOf() SalesPriceList {
	return SalesPriceList{Companies: []Option{{Value: "c1", Text: "Acme"}}, ItemKey: "BRACKET", New: NewSalesPricePath, Created: true,
		More: SalesPricesFor(url.Values{FieldPage: {"n"}}),
		Rows: []SalesPriceRow{
			{ItemKey: "BRACKET", Company: "3000 Maple", Customer: PartyName{Number: "BP1", Name: "Northwind"}, Kind: Label{Key: i18n.OrderEntryKindPrice}, Unit: "EA",
				Price: &Money{Amount: "1175.00", Currency: "CAD"}, PriceUnit: 100, From: "2026-11-01", To: "2027-10-31"},
			{ItemKey: "BRACKET", Company: "3000 Maple", Group: "VIP Key accounts", Kind: Label{Raw: "discount_percent"}, Condition: "K007", Percent: "5",
				From: "2026-11-01", Scaled: true},
			{ItemKey: "SERVICE", Company: "3000 Maple", Kind: Label{Key: i18n.OrderEntryKindPrice}, Unit: "H", Price: &Money{Amount: "90.00", Currency: "CAD"},
				PriceUnit: 1, From: "2026-01-01"},
		}}
}

// salesPriceFormOf is the price form: as opened, or refused with what is
// wrong said, in the catalog's words and by the API's code.
func salesPriceFormOf(refused bool) SalesPriceForm {
	f := SalesPriceForm{CSRF: "t", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, FilledFor: "c1",
		Suggest: OrderEntrySuggestionsFor("c1"), Values: map[string]string{FieldOrderEntryKey: "SERVICE", FieldCurrency: "EUR"}}
	if refused {
		r := refusal()
		f.Refusal, f.Changed = &r, true
		f.Errors = map[string]FormSaid{FieldOrderEntryPrice: {Key: i18n.OrderEntryPriceNeeded}, FieldOrderEntryKey: {Code: "sales.other"}}
	}
	return f
}

// orderEntryHTML renders c in the test's locale.
func orderEntryHTML(t *testing.T, c templ.Component) string {
	t.Helper()
	var b strings.Builder
	if err := c.Render(locale(t), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestOrderEntryForm: the form posts its key, a change its ETag and each
// line's item; a line just added is focused and a new order's
// suggestions are asked for; the save is the form's first button; what
// is wrong is said beside its field, a refusal the catalog does not
// explain with its code; a change shows the API's net values, its items'
// fixed fields read-only and a removed item ticked; a page that holds no
// form holds none.
func TestOrderEntryForm(t *testing.T) {
	fresh := orderEntryHTML(t, orderEntryPage(orderEntryOf2(false)))
	for _, want := range []string{`name="idempotency_key" type="hidden" value="k"`, `name="filled_for" type="hidden" value="c1"`,
		`name="item_no" type="hidden" value=""`, `hx-get="/sales-orders/new/suggestions?legal_entity_id=c1"`, `list="orderentry-materials"`,
		`name="default_item_account"`, "Leave the price empty", `autofocus`} {
		if !strings.Contains(fresh, want) {
			t.Errorf("a new order's form: no %s", want)
		}
	}
	if strings.Contains(fresh, `name="if_match"`) || strings.Contains(fresh, `name="reason"`) {
		t.Error("a new order's form: sends an If-Match or a reason")
	}
	if save, add := strings.Index(fresh, `id="orderentry-save"`), strings.Index(fresh, `id="orderentry-add"`); save < 0 || add < save {
		t.Errorf("the buttons: the save at %d, the add at %d, want the save first", save, add)
	}
	refused := orderEntryHTML(t, orderEntryPage(orderEntryOf2(true)))
	for _, want := range []string{"No customer has this number or a name that begins so.", "Refused by the ERP (sales.other).", "Enter the quantity.", "Price: No price is recorded",
		"This line: Refused by the ERP (sales.other).", "Enter at least one line.", "The company was changed", "The company&#39;s currency is EUR."} {
		if !strings.Contains(refused, want) {
			t.Errorf("a refused form: no %q", want)
		}
	}
	edit := orderEntryHTML(t, orderEntryPage(orderEntryEditOf()))
	for _, want := range []string{`name="if_match" type="hidden" value="&#34;3&#34;"`, `name="item_no" type="hidden" value="1"`, "SO100001", "BP1 Northwind",
		"Net value as last saved", "1,500.00", "price from the price records", "The order was saved.", "readonly", "checked", `name="reason"`, "Item 1"} {
		if !strings.Contains(edit, want) {
			t.Errorf("an order's change: no %s", want)
		}
	}
	if strings.Contains(edit, `name="legal_entity_id"`) || strings.Contains(edit, `name="filled_for"`) || strings.Contains(edit, `name="customer"`) {
		t.Error("an order's change: offers a company or a customer")
	}
	for name, f := range map[string]OrderEntryForm{"barred": {Barred: true}, "too long": {TooLong: true, Edit: true}, "no company": {}} {
		if got := orderEntryHTML(t, orderEntryPage(f)); strings.Contains(got, `id="orderentry"`) {
			t.Errorf("%s: the page holds the form", name)
		}
	}
	if got := orderEntryHTML(t, orderEntryButtons(OrderEntryForm{Lines: make([]OrderEntryLine, MaxFormLines)})); strings.Contains(got, "orderentry-add") {
		t.Error("a full form: offers another line")
	}
	if got := OrderEntryLabel("quantity.unit"); got != i18n.OrderEntryUnit {
		t.Errorf("OrderEntryLabel(quantity.unit): got %q, want the unit's", got)
	}
	if got := OrderEntryLabel("nothing"); got != "" {
		t.Errorf("OrderEntryLabel(nothing): got %q, want none", got)
	}
}

// TestSalesPrices: the list says whom each record is for, a price per
// its quantity and unit, a discount's percent, its scale and its days;
// the new price's way and the notice of one recorded; the form posts its
// key and the company it was filled for, and a person who may not record
// prices gets no form.
func TestSalesPrices(t *testing.T) {
	list := orderEntryHTML(t, salesPricesPage(salesPriceListOf()))
	for _, want := range []string{`translate="no">BP1</bdi></small>`, "Northwind", "Price group", "VIP Key accounts", "Every customer", "1,175.00", "5 %", "Scaled", "K007", "2027-10-31",
		`href="/sales-prices/new"`, "The price was recorded.", `href="/sales-prices?page=n"`, "discount_percent"} {
		if !strings.Contains(list, want) {
			t.Errorf("the prices: no %q", want)
		}
	}
	form := orderEntryHTML(t, salesPriceFormPage(salesPriceFormOf(false)))
	for _, want := range []string{`name="idempotency_key" type="hidden" value="k"`, `name="filled_for" type="hidden" value="c1"`, `list="orderentry-customers"`,
		`hx-get="/sales-orders/new/suggestions?legal_entity_id=c1"`} {
		if !strings.Contains(form, want) {
			t.Errorf("the price form: no %s", want)
		}
	}
	barred := orderEntryHTML(t, salesPriceFormPage(SalesPriceForm{Barred: true}))
	if strings.Contains(barred, `id="orderentry-price"`) || !strings.Contains(barred, "sales.price.write") {
		t.Error("a person who may not record prices: the page holds the form, or does not say why")
	}
}
