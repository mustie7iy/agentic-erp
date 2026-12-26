package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// orderEntryStub is the API of a seller's tenant as a stub answers it:
// company 2000 (EUR) and 3000 (CAD), customer BP1, plant P100, material
// M-1 ("Bracket", in EA), revenue account 400000, a confirmed order of
// company 2000 with two items (the first priced from the records, the
// second entered), and what each write was sent.
type orderEntryStub struct {
	*stubbed
	company, other, order, customer, plant, material, account uuid.UUID
	sent                                                      map[string]string // the body of each write, by "METHOD /path"
}

// orderEntryPermissions are a sales clerk's.
var orderEntryPermissions = []string{permReadSalesOrders, permWriteSalesOrders, permOrderEntryPrices, permOrderEntryRecord, permReadMaterials,
	permReadCompanies, permReadAccounts, permReadSuppliers}

// stubSalesOrder is the stub's order in the status.
func (o orderEntryStub) stubSalesOrder(status string) gen.SalesOrder {
	at := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)
	qty := func(v string) gen.Quantity { return gen.Quantity{Value: v, Unit: "EA"} }
	item := func(no int32, key, price, source string) gen.SalesOrderItem {
		return gen.SalesOrderItem{ItemNo: no, ItemKey: gen.NewOptString(key), Description: "Item " + key, Quantity: qty("10"), UnitPrice: eur(price), PriceUnit: 1,
			PriceSource: source, Conditions: []gen.SalesCondition{}, NetAmount: eur("100.00"), AccountID: o.account, AccountNumber: "400000",
			AccountName: "Revenue", TaxCode: gen.NewOptString("V1"), DeliveredQuantity: qty("0"), InDeliveryQuantity: qty("0"), BilledQuantity: qty("0"),
			ReturnedQuantity: qty("0")}
	}
	first := item(1, "M-1", "10.00", "price_list")
	first.MaterialID = gen.NewOptUUID(o.material)
	removed := item(3, "OLD", "1.00", "manual")
	removed.RemovedInChange = gen.NewOptInt32(1)
	return gen.SalesOrder{ID: o.order, Version: 3, CreatedAt: at, CreatedBy: uuid.New(), UpdatedAt: at, DocumentNumber: "SO100001", LegalEntityID: o.company,
		CompanyCode: "2000", CompanyName: "Acme GmbH", CustomerID: o.customer, CustomerNumber: "BP1", CustomerName: "Northwind", OrderDate: at,
		Currency: "EUR", PaymentTermCode: "NT30", NetAmount: eur("200.00"), Status: status, CreditBlock: "none",
		BillTo:                gen.SalesOrderParty{PartnerID: o.customer, PartnerNumber: "BP1", PartnerName: "Northwind"},
		Payer:                 gen.SalesOrderParty{PartnerID: uuid.New(), PartnerNumber: "BP9", PartnerName: "Parent Corp"},
		RequestedDeliveryDate: gen.NewOptDate(at.AddDate(0, 0, 14)), Items: []gen.SalesOrderItem{first, item(2, "SERVICE", "10.00", "manual"), removed}}
}

// orderEntryUnitJSON is an org unit of company of a kind.
func orderEntryUnitJSON(id, company uuid.UUID, kind, code string) string {
	return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","legal_entity_id":%q,
		"kind":%q,"code":%q,"name":"Hamburg","status":"active"}`, id, uuid.New(), company, kind, code)
}

// newOrderEntryStub is the stub for a person holding the permissions.
func newOrderEntryStub(t *testing.T, permissions ...string) orderEntryStub {
	t.Helper()
	o := orderEntryStub{company: uuid.New(), other: uuid.New(), order: uuid.New(), customer: uuid.New(), plant: uuid.New(), material: uuid.New(),
		account: uuid.New(), sent: map[string]string{}}
	at := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	o.stubbed = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(permissions...)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(o.company, "2000", "Acme GmbH", "DE", "EUR")+`,`+
			companyJSON(o.other, "3000", "Maple Ltd", "CA", "CAD")+`]}`),
		"GET /v1/legal-entities/": func(w http.ResponseWriter, r *http.Request) {
			answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-03-10","time_zone":"Europe/Berlin"}`, strings.Split(r.URL.Path, "/")[3]))(w, r)
		},
		"GET /v1/accounts":          answer(200, `{"items":[`+reconciliationJSON(o.account, "400000", "none")+`]}`),
		"GET /v1/business-partners": answer(200, `{"items":[`+partnerJSON(o.customer, "BP1", "Northwind")+`]}`),
		"GET /v1/org-units":         answer(200, `{"items":[`+orderEntryUnitJSON(o.plant, o.company, "plant", "P100")+`]}`),
		"GET /v1/materials": answerOf(t, &gen.MaterialPage{Items: []gen.Material{{ID: o.material, Version: 1, CreatedAt: at, CreatedBy: uuid.New(), UpdatedAt: at,
			Number: "M-1", LegalEntityID: o.company, CompanyCode: "2000", Description: "Bracket", DescriptionLanguage: "en", DefaultLanguage: "en",
			Descriptions: []gen.MaterialDescription{}, BaseUnit: "EA", BaseUnitName: "Each", MaterialType: "service", MaterialGroup: "SRV", Status: "active",
			Plants: []gen.MaterialPlant{}, AlternativeUnits: []gen.MaterialUnit{}}}}),
		"GET /v1/units-of-measure": answer(200, `{"items":[{"code":"EA","name":"Each","standard":true,"retired":false},{"code":"OLD","name":"Old","standard":false,"retired":true}]}`),
		"GET /v1/sales-prices":     answer(200, `{"items":[]}`),
	}}
	o.gives(t, o.stubSalesOrder("confirmed"))
	draft := o.stubSalesOrder("draft")
	o.routes["POST /v1/sales-orders"] = o.records(answerOf(t, &draft), 201)
	o.routes["POST /v1/sales-orders/"] = o.records(o.routes["GET /v1/sales-orders/"], 200)
	o.routes["POST /v1/sales-prices"] = o.records(answer(201, fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,
		"updated_at":"2026-10-22T10:00:00Z","legal_entity_id":%q,"company_code":"2000","company_name":"Acme GmbH","item_key":"M-1","kind":"price",
		"valid_from":"2026-11-01","scale":[]}`, uuid.New(), uuid.New(), o.company)), 0)
	return o
}

// gives makes the stub's order so.
func (o orderEntryStub) gives(t *testing.T, so gen.SalesOrder) {
	t.Helper()
	body := answerOf(t, &so)
	o.routes["GET /v1/sales-orders/"] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"3"`)
		body(w, r)
	}
}

// records answers a write as then, after keeping its body and its
// If-Match by its method and path; status other than 0 is the answer's
// in place of then's.
func (o orderEntryStub) records(then http.HandlerFunc, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test's own stub
		key := r.Method + " " + r.URL.Path
		o.sent[key] = string(body)
		o.sent[key+" If-Match"] = r.Header.Get("If-Match")
		if status != 0 && status != 200 {
			rec := &statusWriter{ResponseWriter: w, status: status}
			then(rec, r)
			return
		}
		then(w, r)
	}
}

// statusWriter writes its status in place of the one it is given.
type statusWriter struct {
	http.ResponseWriter
	status int
}

// WriteHeader writes the writer's own status.
func (w *statusWriter) WriteHeader(int) { w.ResponseWriter.WriteHeader(w.status) }

// sentJSON is the body the stub was sent by "METHOD /path", decoded.
func (o orderEntryStub) sentJSON(t *testing.T, key string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(o.sent[key]), &v); err != nil {
		t.Fatalf("%s: %v (%q)", key, err, o.sent[key])
	}
	return v
}

// orderEntrySent is a form as a browser sends it: the header's fields,
// and the lines, each field of each line with the order's item it is.
func orderEntrySent(token string, header map[string]string, lines ...map[string]string) url.Values {
	v := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldIfMatch: {`"3"`}}
	for k, val := range header {
		v.Set(k, val)
	}
	for _, l := range lines {
		for _, fd := range ui.OrderEntryLineFields {
			v.Add(fd.Name, l[fd.Name])
		}
		v.Add(ui.FieldOrderEntryItemNo, l[ui.FieldOrderEntryItemNo])
	}
	return v
}

// jsonAt is the value at the path of keys and indexes in v, nil for none.
func jsonAt(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any) // nil for no object: then nothing is at k
			v = m[k]
		case int:
			a, _ := v.([]any) // nil for no array
			if k >= len(a) {
				return nil
			}
			v = a[k]
		}
	}
	return v
}

// TestOrderEntryCreatesStubbed: a new order's form opens for the first
// company with its currency, three lines and its suggestions' address;
// sent with a material's line left without a price and a service's with
// one, the customer and the plant by their codes and the lines' defaults,
// the order the API is sent names their ids, the material's unit and no
// price for the first line; saved, the person goes to the order, or, to
// see its prices, to its change.
func TestOrderEntryCreatesStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, orderEntryPermissions...)
	_, b, token := stubStack(t, o.stubbed)
	p := b.get(ui.NewSalesOrderPath).page(t)
	v := formValues(p.form(ui.NewSalesOrderPath))
	if got := v.Get(ui.FieldCurrency); got != "EUR" {
		t.Errorf("the new form's currency: got %q, want EUR", got)
	}
	if got := len(v[ui.FieldOrderEntryQuantity]); got != orderEntryBlankLines {
		t.Errorf("the new form's lines: got %d, want %d", got, orderEntryBlankLines)
	}
	holds(t, "the new form", p.mainText(), "New sales order", "The company's currency is EUR.", "Leave the price empty")
	header := map[string]string{ui.FieldCompany: o.company.String(), ui.FieldFilledFor: o.company.String(), ui.FieldOrderEntryCustomer: "BP1",
		ui.FieldCurrency: "eur", ui.FieldOrderEntryPlant: "P100", ui.FieldOrderEntryRequested: "2026-04-01", ui.FieldOrderEntryTerm: "nt14",
		ui.FieldOrderEntryDefault + ui.FieldOrderEntryAccount: "400000", ui.FieldOrderEntryDefault + ui.FieldOrderEntryTaxCode: "v1"}
	material := map[string]string{ui.FieldOrderEntryMaterial: "M-1", ui.FieldOrderEntryQuantity: "5"}
	service := map[string]string{ui.FieldOrderEntryKey: "SERVICE", ui.FieldOrderEntryDescription: "Consulting", ui.FieldOrderEntryQuantity: "2",
		ui.FieldOrderEntryUnit: "h", ui.FieldOrderEntryPrice: "90.00", ui.FieldOrderEntryPriceUnit: "1"}
	r := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, material, map[string]string{}, service))
	if r.status != http.StatusSeeOther || r.location() != ui.SalesOrderPath(o.order.String()) {
		t.Fatalf("the order: got %d to %q, want the order's page: %s", r.status, r.location(), r.body)
	}
	sent := o.sentJSON(t, "POST /v1/sales-orders")
	for name, want := range map[string]any{"customer_id": o.customer.String(), "plant_id": o.plant.String(), "currency": "EUR", "payment_term_code": "NT14",
		"requested_delivery_date": "2026-04-01", "legal_entity_id": o.company.String()} {
		if got := sent[name]; got != want {
			t.Errorf("the order sent, %s: got %v, want %v", name, got, want)
		}
	}
	for _, c := range []struct {
		path []any
		want any
	}{{[]any{"items", 0, "material_id"}, o.material.String()}, {[]any{"items", 0, "unit_price"}, nil}, {[]any{"items", 0, "quantity", "unit"}, "EA"},
		{[]any{"items", 0, "description"}, "Bracket"}, {[]any{"items", 0, "account_id"}, o.account.String()}, {[]any{"items", 0, "tax_code"}, "V1"},
		{[]any{"items", 1, "unit_price", "amount"}, "90.00"}, {[]any{"items", 1, "unit_price", "currency"}, "EUR"}, {[]any{"items", 1, "price_unit"}, 1.0},
		{[]any{"items", 1, "item_key"}, "SERVICE"}, {[]any{"items", 1, "quantity", "unit"}, "H"}, {[]any{"items", 2}, nil}} {
		if got := jsonAt(sent, c.path...); got != c.want {
			t.Errorf("the order sent, %v: got %v, want %v", c.path, got, c.want)
		}
	}
	stay := orderEntrySent(token, header, service)
	stay.Set(ui.FieldOp, ui.OpStay)
	if r := b.do(http.MethodPost, ui.NewSalesOrderPath, stay); r.location() != ui.SalesOrderEditPath(o.order.String())+"?done=saved" {
		t.Errorf("saved to see its prices: got %d to %q, want the order's change", r.status, r.location())
	}
}

// TestOrderEntryCreateRefusedStubbed: a form that cannot go is said
// beside its fields with what was typed and sends nothing; codes nobody
// has, a customer named twice and lookups that fail are said on their
// fields; the API's refusal is said above the form and under the line it
// names; a line is added, the company chosen and a company switched
// without the form drawn for it; a person who may not write orders gets
// no form.
func TestOrderEntryCreateRefusedStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, orderEntryPermissions...)
	s, b, token := stubStack(t, o.stubbed)
	header := map[string]string{ui.FieldCompany: o.company.String(), ui.FieldFilledFor: o.company.String(), ui.FieldCurrency: "EUR"}
	r := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header))
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("an empty form: got %d, want 422", r.status)
	}
	holds(t, "an empty form", r.page(t).mainText(), "Enter the customer.", "Enter at least one line.")
	bad := map[string]string{ui.FieldOrderEntryKey: strings.Repeat("k", 41), ui.FieldOrderEntryDescription: strings.Repeat("d", 201),
		ui.FieldOrderEntryQuantity: "x", ui.FieldOrderEntryUnit: "e a", ui.FieldOrderEntryPriceUnit: "0", ui.FieldOrderEntryTaxCode: strings.Repeat("T", 21)}
	alone := map[string]string{ui.FieldOrderEntryKey: "K", ui.FieldOrderEntryPriceUnit: "2"}
	wrongHeader := map[string]string{ui.FieldCompany: o.company.String(), ui.FieldFilledFor: o.company.String(), ui.FieldOrderEntryCustomer: "BP1",
		ui.FieldCurrency: "EURO", ui.FieldOrderEntryTerm: "NOT A TERM", ui.FieldOrderEntryRequested: "soon"}
	r = b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, wrongHeader, bad, alone, map[string]string{ui.FieldOrderEntryPrice: "abc",
		ui.FieldOrderEntryQuantity: "1"}))
	holds(t, "a form of wrong shapes", r.page(t).mainText(), "Payment terms are a code", "A price unit goes with a price.", "An item key has at most 40", "A tax code has at most 20", "Enter the quantity.",
		"Enter a whole number of at least 1.", "Enter the unit, such as EA.", "Enter a description, or a material.")
	if len(o.sent) != 0 {
		t.Errorf("a form that cannot go: sent %v", o.sent)
	}
	line := map[string]string{ui.FieldOrderEntryMaterial: "NONE", ui.FieldOrderEntryQuantity: "1", ui.FieldOrderEntryAccount: "999999"}
	o.routes["GET /v1/materials"] = answer(200, `{"items":[]}`)
	o.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	header[ui.FieldOrderEntryCustomer], header[ui.FieldOrderEntryPlant] = "NOBODY", "P999"
	r = b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, line))
	holds(t, "codes nobody has", r.page(t).mainText(), "No customer has this number or a name that begins so.", "The company has no plant with this code.",
		"No material has this number.")
	o.routes["GET /v1/business-partners"] = answer(200, `{"items":[`+partnerJSON(uuid.New(), "BP2", "North")+`,`+partnerJSON(uuid.New(), "BP3", "Northe")+`]}`)
	o.routes["GET /v1/materials"] = answer(500, problemJSON(500, "platform.internal"))
	o.routes["GET /v1/org-units"] = answer(403, problemJSON(403, "auth.forbidden"))
	header[ui.FieldOrderEntryCustomer] = "North"
	r = b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, line))
	holds(t, "lookups that fail", r.page(t).mainText(), "Several customers' names begin so")
	if !strings.Contains(s.logs.String(), "a list of a form could not be read") || strings.Contains(s.logs.String(), "Stubbed") {
		t.Error("a lookup's failure: want it logged by its operation, status and code, without the answer")
	}
	o.routes["GET /v1/business-partners"] = answer(500, problemJSON(500, "platform.internal"))
	r = b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, line))
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("a customer's lookup that fails: got %d, want 422", r.status)
	}
	if len(o.sent) != 0 {
		t.Errorf("codes not known: sent %v", o.sent)
	}
	testOrderEntryAPIRefusal(t, o, b, token)
	testOrderEntryFormOps(t, o, b, token)
}

// testOrderEntryAPIRefusal: the API's refusal of a new order is said
// above the form, beside the header's field and under the line it names,
// with what was typed; a lookup the person may not do is said so.
func testOrderEntryAPIRefusal(t *testing.T, o orderEntryStub, b *browser, token string) {
	t.Helper()
	o.routes["GET /v1/business-partners"] = answer(200, `{"items":[`+partnerJSON(o.customer, "BP1", "Northwind")+`]}`)
	o.routes["GET /v1/materials"] = answer(403, problemJSON(403, "auth.forbidden"))
	header := map[string]string{ui.FieldCompany: o.company.String(), ui.FieldFilledFor: o.company.String(), ui.FieldOrderEntryCustomer: "BP1",
		ui.FieldCurrency: "EUR"}
	material := map[string]string{ui.FieldOrderEntryMaterial: "M-1", ui.FieldOrderEntryQuantity: "1", ui.FieldOrderEntryAccount: "400000"}
	r := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, material))
	holds(t, "a material the person may not look up", r.page(t).mainText(), "may not")
	service := map[string]string{ui.FieldOrderEntryKey: "SERVICE", ui.FieldOrderEntryDescription: "Consulting", ui.FieldOrderEntryQuantity: "2",
		ui.FieldOrderEntryUnit: "H", ui.FieldOrderEntryAccount: o.account.String()}
	o.routes["POST /v1/sales-orders"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"sales.no_price",
		"errors":[{"field":"items[0].unit_price","code":"sales.no_price","message":"none"},{"field":"customer_id","code":"x","message":"x"},
		{"field":"items[0]","code":"x","message":"x"},{"field":"items[7].quantity","code":"x","message":"x"}]}`)
	r = b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, service))
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("the API's refusal: got %d, want 422", r.status)
	}
	holds(t, "the API's refusal", r.page(t).mainText(), "The order was not saved", "Price: No price is recorded for this item", "This line: No price")
	if v := formValues(r.page(t).form(ui.NewSalesOrderPath)); v.Get(ui.FieldOrderEntryDescription) != "Consulting" {
		t.Errorf("the refused form: got description %q, want what was typed", v.Get(ui.FieldOrderEntryDescription))
	}
	o.routes["POST /v1/sales-orders"] = answer(500, problemJSON(500, "platform.internal"))
	if r := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, service)); r.status != http.StatusServiceUnavailable {
		t.Errorf("the API down: got %d, want 503", r.status)
	}
}

// testOrderEntryFormOps: a line is added, focused; the company chosen
// with htmx draws the form alone, its currency the company's; a company
// switched without it is drawn for the company and not sent; a form
// that is not the page's is refused; the company unchosen is said.
func testOrderEntryFormOps(t *testing.T, o orderEntryStub, b *browser, token string) {
	t.Helper()
	header := map[string]string{ui.FieldCompany: o.company.String(), ui.FieldFilledFor: o.company.String(), ui.FieldCurrency: "EUR",
		ui.FieldOp: ui.OpAdd}
	r := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, map[string]string{ui.FieldOrderEntryQuantity: "1"}))
	if v := formValues(r.page(t).form(ui.NewSalesOrderPath)); r.status != http.StatusOK || len(v[ui.FieldOrderEntryQuantity]) != 2 {
		t.Errorf("a line added: got %d with %d lines, want 200 with 2", r.status, len(v[ui.FieldOrderEntryQuantity]))
	}
	header[ui.FieldOp], header[ui.FieldCompany] = ui.OpCompany, o.other.String()
	r = b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header), "HX-Request", "true")
	if !strings.Contains(r.body, `value="CAD"`) || strings.Contains(r.body, "<main") {
		t.Errorf("the company chosen with htmx: want the form alone in CAD: %s", r.body)
	}
	header[ui.FieldOp] = ""
	r = b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header))
	if r.status != http.StatusUnprocessableEntity || !strings.Contains(r.page(t).mainText(), "The company was changed") {
		t.Errorf("a company switched: got %d, want 422 saying so", r.status)
	}
	header[ui.FieldCompany], header[ui.FieldFilledFor] = "", ""
	r = b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header))
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("no company: got %d, want 422", r.status)
	}
	if r := b.do(http.MethodPost, ui.NewSalesOrderPath, url.Values{"csrf_token": {token}}); r.status != http.StatusBadRequest {
		t.Errorf("a form without its key: got %d, want 400", r.status)
	}
	o.routes["GET /v1/legal-entities"] = answer(500, problemJSON(500, "platform.internal"))
	holds(t, "no company to sell in", b.get(ui.NewSalesOrderPath).page(t).mainText(), "There is no company you may sell in.")
}

// TestOrderEntryBarredStubbed: a person who may not write orders or
// record prices gets 403 and no form, on GET and on POST, and nothing is
// sent; the suggestions are none for them.
func TestOrderEntryBarredStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, permReadSalesOrders, permOrderEntryPrices, permReadCompanies, permReadSuppliers)
	_, b, token := stubStack(t, o.stubbed)
	sent := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}}
	for _, path := range []string{ui.NewSalesOrderPath, ui.SalesOrderEditPath(o.order.String()), ui.NewSalesPricePath} {
		for _, r := range []response{b.get(path), b.do(http.MethodPost, path, sent)} {
			if r.status != http.StatusForbidden || strings.Contains(r.body, `id="orderentry`) {
				t.Errorf("%s barred: got %d, want 403 and no form", path, r.status)
			}
		}
	}
	if len(o.sent) != 0 {
		t.Errorf("barred: sent %v", o.sent)
	}
	if r := b.get(ui.OrderEntrySuggestionsFor(o.company.String())); strings.Contains(r.body, "BP1") {
		t.Error("the suggestions of a person who may not write: want none")
	}
	holds(t, "the prices of a person who may not record one", b.get(ui.SalesPricesPath).page(t).mainText(), "Sales prices")
	if strings.Contains(b.get(ui.SalesPricesPath).body, `href="/sales-prices/new"`) {
		t.Error("the prices of a person who may not record one: offers a new price")
	}
}

// TestOrderEntrySuggestionsStubbed: the suggestions are the company's
// customers, materials, units in use and plants; a list that cannot be
// read is none, logged.
func TestOrderEntrySuggestionsStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, orderEntryPermissions...)
	s, b, _ := stubStack(t, o.stubbed)
	r := b.get(ui.OrderEntrySuggestionsFor(o.company.String()))
	holds(t, "the suggestions", r.body, `value="BP1"`, `value="M-1"`, `value="EA"`, `value="P100"`)
	if strings.Contains(r.body, `value="OLD"`) {
		t.Error("the suggestions: offer a retired unit")
	}
	for _, path := range []string{"GET /v1/business-partners", "GET /v1/materials", "GET /v1/units-of-measure"} {
		o.routes[path] = answer(500, problemJSON(500, "platform.internal"))
	}
	if r := b.get(ui.OrderEntrySuggestionsFor(o.company.String())); strings.Contains(r.body, `value="BP1"`) || r.status != http.StatusOK {
		t.Errorf("suggestions that cannot be read: got %d, want 200 and none", r.status)
	}
	if strings.Count(s.logs.String(), "a list of a form could not be read") < 3 {
		t.Error("suggestions that cannot be read: want each logged")
	}
}

// TestOrderEntryChangeStubbed: an order's change shows its items that
// stand by their codes with the API's net values; sent with an item's
// quantity changed, another removed, a line added, the requested date
// cleared, the terms changed and a reason, the change the API is sent at
// the form's ETag holds those and nothing else; an item left as shown is
// not sent.
func TestOrderEntryChangeStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, orderEntryPermissions...)
	_, b, token := stubStack(t, o.stubbed)
	edit := ui.SalesOrderEditPath(o.order.String())
	p := b.get(edit + "?done=saved").page(t)
	holds(t, "the change's form", p.mainText(), "Change the order", "SO100001", "BP1 Northwind", "Net value as last saved", "200.00",
		"price from the price records", "price entered", "The order was saved.")
	v := formValues(p.form(edit))
	if got := v[ui.FieldOrderEntryItemNo]; len(got) != 2 || got[0] != "1" || got[1] != "2" {
		t.Errorf("the change's lines: got items %v, want 1 and 2 (3 is removed)", got)
	}
	if got := v[ui.FieldOrderEntryMaterial]; len(got) != 2 || got[0] != "M-1" {
		t.Errorf("the material's line: got %v, want M-1", got)
	}
	first := map[string]string{ui.FieldOrderEntryItemNo: "1", ui.FieldOrderEntryQuantity: "12", ui.FieldOrderEntryPrice: "10.00", ui.FieldOrderEntryPriceUnit: "1"}
	second := map[string]string{ui.FieldOrderEntryItemNo: "2", ui.FieldOrderEntryQuantity: "10", ui.FieldOrderEntryPrice: "10.00", ui.FieldOrderEntryPriceUnit: "1"}
	added := map[string]string{ui.FieldOrderEntryKey: "EXTRA", ui.FieldOrderEntryDescription: "Extra", ui.FieldOrderEntryQuantity: "1",
		ui.FieldOrderEntryUnit: "EA", ui.FieldOrderEntryAccount: "400000"}
	header := map[string]string{ui.FieldOrderEntryTerm: "NT14", ui.FieldOrderEntryReason: "Customer asked", ui.FieldLineRemove: "2"}
	r := b.do(http.MethodPost, edit, orderEntrySent(token, header, first, second, added))
	if r.status != http.StatusSeeOther || r.location() != ui.SalesOrderPath(o.order.String()) {
		t.Fatalf("the change: got %d to %q, want the order: %s", r.status, r.location(), r.body)
	}
	key := "POST /v1/sales-orders/" + o.order.String() + ":change"
	sent := o.sentJSON(t, key)
	for _, c := range []struct {
		path []any
		want any
	}{{[]any{"items", 0, "item_no"}, 1.0}, {[]any{"items", 0, "quantity", "value"}, "12"}, {[]any{"items", 0, "quantity", "unit"}, "EA"},
		{[]any{"items", 0, "unit_price"}, nil}, {[]any{"items", 1}, nil}, {[]any{"removed_items", 0}, 2.0}, {[]any{"new_items", 0, "item_key"}, "EXTRA"},
		{[]any{"new_items", 0, "unit_price"}, nil}, {[]any{"payment_term_code"}, "NT14"}, {[]any{"reason"}, "Customer asked"}} {
		if got := jsonAt(sent, c.path...); got != c.want {
			t.Errorf("the change sent, %v: got %v, want %v", c.path, got, c.want)
		}
	}
	if got, ok := sent["requested_delivery_date"]; !ok || got != nil {
		t.Errorf("the requested date cleared: got %v (sent %v), want null", got, ok)
	}
	if got := o.sent[key+" If-Match"]; got != `"3"` {
		t.Errorf("the change's If-Match: got %q, want the form's", got)
	}
	priced := map[string]string{ui.FieldOrderEntryItemNo: "2", ui.FieldOrderEntryQuantity: "10", ui.FieldOrderEntryPrice: "11.00"}
	day := map[string]string{ui.FieldOrderEntryRequested: "2026-12-24", ui.FieldOp: ui.OpStay}
	if r := b.do(http.MethodPost, edit, orderEntrySent(token, day, first, priced)); r.location() != edit+"?done=saved" {
		t.Errorf("saved to see its prices: got %d to %q", r.status, r.location())
	}
	sent = o.sentJSON(t, key)
	for _, c := range []struct {
		path []any
		want any
	}{{[]any{"requested_delivery_date"}, "2026-12-24"}, {[]any{"items", 1, "unit_price", "amount"}, "11.00"}, {[]any{"items", 1, "price_unit"}, nil},
		{[]any{"payment_term_code"}, nil}, {[]any{"new_items"}, nil}} {
		if got := jsonAt(sent, c.path...); got != c.want {
			t.Errorf("the second change sent, %v: got %v, want %v", c.path, got, c.want)
		}
	}
}

// TestOrderEntryChangeRefusedStubbed: a change whose price was cleared, an
// item the order no longer has and a new line of wrong shapes are said
// and not sent; the API's refusal (a change meanwhile) is said with what
// was typed and the form's ETag kept; a line is added; a cancelled order
// leads to its page, an order no one has is not found, one the API
// refuses is said, and one too long for the form gets none.
func TestOrderEntryChangeRefusedStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, orderEntryPermissions...)
	_, b, token := stubStack(t, o.stubbed)
	id := o.order.String()
	edit := ui.SalesOrderEditPath(id)
	cleared := map[string]string{ui.FieldOrderEntryItemNo: "1", ui.FieldOrderEntryQuantity: "", ui.FieldOrderEntryPrice: ""}
	gone := map[string]string{ui.FieldOrderEntryItemNo: "9", ui.FieldOrderEntryQuantity: "1"}
	r := b.do(http.MethodPost, edit, orderEntrySent(token, map[string]string{ui.FieldOrderEntryReason: strings.Repeat("r", 501)}, cleared, gone,
		map[string]string{ui.FieldOrderEntryQuantity: "1"}))
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("a change of wrong shapes: got %d, want 422", r.status)
	}
	holds(t, "a change of wrong shapes", r.page(t).mainText(), "type the new price", "A reason has at most 500", "The order no longer has this item.", "Enter the quantity.",
		"Enter a description, or a material.")
	if len(o.sent) != 0 {
		t.Errorf("a change that cannot go: sent %v", o.sent)
	}
	o.routes["POST /v1/sales-orders/"] = answer(412, `{"type":"about:blank","title":"Stubbed","status":412,"code":"request.version_mismatch",
		"errors":[{"field":"items[0].quantity.value","code":"x","message":"x"},{"field":"new_items[0]","code":"x","message":"x"},
		{"field":"requested_delivery_date","code":"x","message":"x"}]}`)
	first := map[string]string{ui.FieldOrderEntryItemNo: "1", ui.FieldOrderEntryQuantity: "11", ui.FieldOrderEntryPrice: "10.00", ui.FieldOrderEntryPriceUnit: "1"}
	added := map[string]string{ui.FieldOrderEntryKey: "EXTRA", ui.FieldOrderEntryDescription: "Extra", ui.FieldOrderEntryQuantity: "1",
		ui.FieldOrderEntryUnit: "EA", ui.FieldOrderEntryAccount: "400000"}
	sent := orderEntrySent(token, nil, first, added)
	sent.Set(ui.FieldIfMatch, `"2"`)
	r = b.do(http.MethodPost, edit, sent)
	if r.status != http.StatusPreconditionFailed {
		t.Errorf("a change meanwhile: got %d, want 412", r.status)
	}
	p := r.page(t)
	holds(t, "a change meanwhile", p.mainText(), "Someone changed the order meanwhile", "Quantity: Someone changed", "This line: Someone changed")
	if v := formValues(p.form(edit)); v.Get(ui.FieldIfMatch) != `"2"` || v[ui.FieldOrderEntryQuantity][0] != "11" {
		t.Errorf("the refused change: got If-Match %q and quantity %q, want the form's", v.Get(ui.FieldIfMatch), v[ui.FieldOrderEntryQuantity][0])
	}
	sent.Set(ui.FieldOp, ui.OpAdd)
	if v := formValues(b.do(http.MethodPost, edit, sent).page(t).form(edit)); len(v[ui.FieldOrderEntryQuantity]) != 3 {
		t.Errorf("a line added to a change: got %d lines, want 3", len(v[ui.FieldOrderEntryQuantity]))
	}
	o.routes["POST /v1/sales-orders/"] = answer(500, problemJSON(500, "platform.internal"))
	if r := b.do(http.MethodPost, edit, orderEntrySent(token, nil, first)); r.status != http.StatusServiceUnavailable {
		t.Errorf("the API down: got %d, want 503", r.status)
	}
	if r := b.do(http.MethodPost, edit, url.Values{"csrf_token": {token}}); r.status != http.StatusBadRequest {
		t.Errorf("a change without its key: got %d, want 400", r.status)
	}
	testOrderEntryOpen(t, o, b)
}

// testOrderEntryOpen: a cancelled order leads to its page, an address
// that is no order is not found, an order the API refuses is said, an
// order too long for the form gets none.
func testOrderEntryOpen(t *testing.T, o orderEntryStub, b *browser) {
	t.Helper()
	id := o.order.String()
	edit := ui.SalesOrderEditPath(id)
	o.gives(t, o.stubSalesOrder("cancelled"))
	if r := b.get(edit); r.status != http.StatusSeeOther || r.location() != ui.SalesOrderPath(id) {
		t.Errorf("a cancelled order: got %d to %q, want its page", r.status, r.location())
	}
	if r := b.get(ui.SalesOrderEditPath("not-an-id")); r.status != http.StatusNotFound {
		t.Errorf("no id: got %d, want 404", r.status)
	}
	o.routes["GET /v1/sales-orders/"] = answer(404, problemJSON(404, "request.not_found"))
	if r := b.get(edit); r.status != http.StatusNotFound {
		t.Errorf("no such order: got %d, want 404", r.status)
	}
	o.routes["GET /v1/sales-orders/"] = answer(403, problemJSON(403, "auth.forbidden"))
	if r := b.get(edit); r.status != http.StatusForbidden || !strings.Contains(r.page(t).mainText(), "The order could not be opened") {
		t.Errorf("an order refused: got %d, want 403 saying so", r.status)
	}
	o.routes["GET /v1/sales-orders/"] = answer(500, problemJSON(500, "platform.internal"))
	if r := b.get(edit); r.status != http.StatusServiceUnavailable {
		t.Errorf("the API down: got %d, want 503", r.status)
	}
	long := o.stubSalesOrder("draft")
	for len(long.Items) <= ui.MaxFormLines+1 {
		extra := long.Items[1]
		extra.ItemNo = int32(len(long.Items) + 1)
		long.Items = append(long.Items, extra)
	}
	o.gives(t, long)
	r := b.get(edit)
	if r.status != http.StatusOK || strings.Contains(r.body, `id="orderentry"`) || !strings.Contains(r.page(t).mainText(), "Too many items") {
		t.Errorf("an order too long: got %d, want the page saying so without a form", r.status)
	}
}

// TestSalesPricesStubbed: the list asks the API for its filters and
// shows the records, a discount's percent and the next page; filters of
// the wrong shape are said with 400 and ask nothing; the API's refusal is
// said with its status.
func TestSalesPricesStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, orderEntryPermissions...)
	_, b, _ := stubStack(t, o.stubbed)
	o.routes["GET /v1/sales-prices"] = answer(200, fmt.Sprintf(`{"items":[
		{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","legal_entity_id":%q,"company_code":"2000",
		"company_name":"Acme GmbH","item_key":"M-1","customer_id":%q,"customer_number":"BP1","customer_name":"Northwind","kind":"price","unit":"EA",
		"unit_price":{"amount":"1175.00","currency":"EUR"},"price_unit":100,"valid_from":"2026-11-01","valid_to":"2027-10-31","scale":[]},
		{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","legal_entity_id":%q,"company_code":"2000",
		"company_name":"Acme GmbH","item_key":"M-1","price_group":"VIP","price_group_name":"Key accounts","kind":"discount_percent","condition_type":"K007",
		"percent":"5","valid_from":"2026-11-01","scale":[{"level":1,"from_quantity":{"value":"10","unit":"EA"},"percent":"6"}],"scale_basis":"quantity"}],"next_page_token":"n2"}`,
		uuid.New(), uuid.New(), o.company, o.customer, uuid.New(), uuid.New(), o.company))
	q := url.Values{ui.FieldCompany: {o.company.String()}, ui.FieldOrderEntryKey: {"M-1"}, ui.FieldOrderEntryValidOn: {"2026-11-15"}, ui.FieldOrderEntryDone: {"saved"}}
	p := b.get(ui.SalesPricesFor(q)).page(t)
	holds(t, "the prices", p.mainText(), "Northwind BP1", "1,175.00", "2027-10-31", "VIP Key accounts", "Discount", "5 %", "Scaled", "The price was recorded.")
	asked := o.queries[len(o.queries)-1]
	for name, want := range map[string]string{"legal_entity_id": o.company.String(), "item_key": "M-1", "valid_on": "2026-11-15", "page_size": "25"} {
		if got := asked.Get(name); got != want {
			t.Errorf("the prices asked, %s: got %q, want %q", name, got, want)
		}
	}
	if next := p.nextPage(); !strings.Contains(next, "page=n2") || !strings.Contains(next, "item_key=M-1") {
		t.Errorf("the next page: got %q, want the token with the filters", next)
	}
	for _, bad := range []string{"?legal_entity_id=nope", "?valid_on=soon", "?item_key=" + strings.Repeat("k", 41)} {
		if r := b.get(ui.SalesPricesPath + bad); r.status != http.StatusBadRequest {
			t.Errorf("filters %s: got %d, want 400", bad, r.status)
		}
	}
	o.routes["GET /v1/sales-prices"] = answer(403, problemJSON(403, "auth.forbidden"))
	if r := b.get(ui.SalesPricesPath); r.status != http.StatusForbidden || !strings.Contains(r.page(t).mainText(), "The prices could not be listed") {
		t.Errorf("the prices refused: got %d, want 403 saying so", r.status)
	}
	o.routes["GET /v1/sales-prices"] = answer(500, problemJSON(500, "platform.internal"))
	if r := b.get(ui.SalesPricesPath + "?page=x"); r.status != http.StatusServiceUnavailable {
		t.Errorf("the API down: got %d, want 503", r.status)
	}
}

// TestSalesPriceFormStubbed: the form opens for the first company with
// its currency and day; sent with a customer by number, the price the
// API is sent holds the ids and the typed values, and the person goes to
// the item key's prices; wrong shapes and an unknown customer are said
// and not sent; the API's refusal is said beside the fields it names; the
// company chosen and switched are drawn for it.
func TestSalesPriceFormStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, orderEntryPermissions...)
	_, b, token := stubStack(t, o.stubbed)
	v := formValues(b.get(ui.NewSalesPricePath).page(t).form(ui.NewSalesPricePath))
	if v.Get(ui.FieldCurrency) != "EUR" || v.Get(ui.FieldOrderEntryFrom) != "2026-03-10" || v.Get(ui.FieldFilledFor) != o.company.String() {
		t.Errorf("the new price's form: got %v, want company 2000's currency and day", v)
	}
	form := func(values map[string]string) url.Values {
		out := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldCompany: {o.company.String()},
			ui.FieldFilledFor: {o.company.String()}}
		for k, val := range values {
			out.Set(k, val)
		}
		return out
	}
	good := map[string]string{ui.FieldOrderEntryKey: "M-1", ui.FieldOrderEntryCustomer: "BP1", ui.FieldOrderEntryUnit: "ea", ui.FieldOrderEntryPrice: "1175.00",
		ui.FieldCurrency: "eur", ui.FieldOrderEntryPriceUnit: "100", ui.FieldOrderEntryFrom: "2026-11-01", ui.FieldOrderEntryTo: "2027-10-31"}
	r := b.do(http.MethodPost, ui.NewSalesPricePath, form(good))
	if r.status != http.StatusSeeOther || !strings.Contains(r.location(), "item_key=M-1") || !strings.Contains(r.location(), "done=saved") {
		t.Fatalf("the price: got %d to %q, want the item key's prices", r.status, r.location())
	}
	sent := o.sentJSON(t, "POST /v1/sales-prices")
	for _, c := range []struct {
		path []any
		want any
	}{{[]any{"customer_id"}, o.customer.String()}, {[]any{"unit"}, "EA"}, {[]any{"unit_price", "amount"}, "1175.00"}, {[]any{"unit_price", "currency"}, "EUR"},
		{[]any{"price_unit"}, 100.0}, {[]any{"valid_from"}, "2026-11-01"}, {[]any{"valid_to"}, "2027-10-31"}, {[]any{"item_key"}, "M-1"}} {
		if got := jsonAt(sent, c.path...); got != c.want {
			t.Errorf("the price sent, %v: got %v, want %v", c.path, got, c.want)
		}
	}
	delete(o.sent, "POST /v1/sales-prices")
	delete(o.sent, "POST /v1/sales-prices If-Match")
	r = b.do(http.MethodPost, ui.NewSalesPricePath, form(map[string]string{ui.FieldOrderEntryKey: strings.Repeat("k", 41), ui.FieldOrderEntryPriceUnit: "x",
		ui.FieldOrderEntryTo: "soon", ui.FieldCompany: "nope", ui.FieldFilledFor: ""}))
	holds(t, "a price of wrong shapes", r.page(t).mainText(), "Enter the unit, such as EA.", "Enter the price", "Enter a whole number", "three capital letters", "An item key has at most 40")
	r = b.do(http.MethodPost, ui.NewSalesPricePath, form(map[string]string{ui.FieldOrderEntryUnit: "EA", ui.FieldOrderEntryPrice: "1", ui.FieldCurrency: "EUR",
		ui.FieldOrderEntryFrom: "2026-11-01"}))
	holds(t, "a price without its key", r.page(t).mainText(), "Enter the item key.")
	o.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	r = b.do(http.MethodPost, ui.NewSalesPricePath, form(good))
	holds(t, "an unknown customer", r.page(t).mainText(), "No customer has this number or a name that begins so.")
	if len(o.sent) != 0 {
		t.Errorf("a price that cannot go: sent %v", o.sent)
	}
	delete(good, ui.FieldOrderEntryCustomer)
	o.routes["POST /v1/sales-prices"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"sales.invalid_validity",
		"errors":[{"field":"valid_to","code":"sales.invalid_validity","message":"x"},{"field":"other","code":"x","message":"x"}]}`)
	r = b.do(http.MethodPost, ui.NewSalesPricePath, form(good))
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("the API's refusal: got %d, want 422", r.status)
	}
	holds(t, "the API's refusal", r.page(t).mainText(), "The price was not recorded", "The last day is before the first.")
	o.routes["POST /v1/sales-prices"] = answer(500, problemJSON(500, "platform.internal"))
	if r := b.do(http.MethodPost, ui.NewSalesPricePath, form(good)); r.status != http.StatusServiceUnavailable {
		t.Errorf("the API down: got %d, want 503", r.status)
	}
	chosen := form(map[string]string{ui.FieldOp: ui.OpCompany, ui.FieldCompany: o.other.String(), ui.FieldCurrency: "EUR"})
	if r := b.do(http.MethodPost, ui.NewSalesPricePath, chosen, "HX-Request", "true"); !strings.Contains(r.body, `value="CAD"`) || strings.Contains(r.body, "<main") {
		t.Errorf("the company chosen with htmx: want the form alone in CAD: %s", r.body)
	}
	chosen.Set(ui.FieldOp, "")
	if r := b.do(http.MethodPost, ui.NewSalesPricePath, chosen); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, "The company was changed") {
		t.Errorf("a company switched: got %d, want 422 saying so", r.status)
	}
	if r := b.do(http.MethodPost, ui.NewSalesPricePath, url.Values{"csrf_token": {token}}); r.status != http.StatusBadRequest {
		t.Errorf("a form without its key: got %d, want 400", r.status)
	}
	o.routes["GET /v1/legal-entities"] = answer(500, problemJSON(500, "platform.internal"))
	holds(t, "no company to price in", b.get(ui.NewSalesPricePath).page(t).mainText(), "There is no company you may sell in.")
}

// TestOrderEntryEdgesStubbed: a customer and a plant typed as ids are
// sent as typed, a new line ticked for removal is left out; a company
// nobody knows is not filled for; a person who may not read plants is
// suggested none; the suggestions and the prices of a person the
// API cannot name are not drawn.
func TestOrderEntryEdgesStubbed(t *testing.T) {
	t.Parallel()
	o := newOrderEntryStub(t, orderEntryPermissions...)
	_, b, token := stubStack(t, o.stubbed)
	header := map[string]string{ui.FieldCompany: o.company.String(), ui.FieldFilledFor: o.company.String(), ui.FieldOrderEntryCustomer: o.customer.String(),
		ui.FieldCurrency: "EUR", ui.FieldOrderEntryPlant: o.plant.String(), ui.FieldOrderEntryDefault + ui.FieldOrderEntryAccount: "400000"}
	service := map[string]string{ui.FieldOrderEntryKey: "SERVICE", ui.FieldOrderEntryDescription: "Consulting", ui.FieldOrderEntryQuantity: "2",
		ui.FieldOrderEntryUnit: "EA"}
	sent := orderEntrySent(token, header, service, map[string]string{ui.FieldOrderEntryKey: "GONE", ui.FieldOrderEntryQuantity: "1"})
	sent.Add(ui.FieldLineRemove, "2")
	if r := b.do(http.MethodPost, ui.NewSalesOrderPath, sent); r.status != http.StatusSeeOther {
		t.Fatalf("ids typed: got %d, want 303: %s", r.status, r.body)
	}
	order := o.sentJSON(t, "POST /v1/sales-orders")
	if got := jsonAt(order, "customer_id"); got != o.customer.String() {
		t.Errorf("the customer typed as its id: got %v, want it sent", got)
	}
	if got := jsonAt(order, "plant_id"); got != o.plant.String() {
		t.Errorf("the plant typed as its id: got %v, want it sent", got)
	}
	if got := jsonAt(order, "items", 1); got != nil {
		t.Errorf("a new line ticked for removal: got %v sent, want it left out", got)
	}
	delete(o.sent, "POST /v1/sales-orders")
	delete(o.sent, "POST /v1/sales-orders If-Match")
	header[ui.FieldCompany] = uuid.NewString()
	if r := b.do(http.MethodPost, ui.NewSalesOrderPath, orderEntrySent(token, header, service)); r.status == http.StatusSeeOther {
		t.Errorf("a company nobody knows: got %d, want the form again", r.status)
	}
	if len(o.sent) != 0 {
		t.Errorf("a company nobody knows: sent %v", o.sent)
	}

	plain := newOrderEntryStub(t, permReadSalesOrders, permWriteSalesOrders, permReadMaterials, permReadAccounts, permReadSuppliers)
	_, pb, _ := stubStack(t, plain.stubbed)
	if r := pb.get(ui.OrderEntrySuggestionsFor(plain.company.String())); strings.Contains(r.body, `value="P100"`) || !strings.Contains(r.body, `value="M-1"`) {
		t.Errorf("the suggestions of a person who may not read plants: want the materials and no plant: %s", r.body)
	}

	o.routes["GET /v1/me"] = answer(500, problemJSON(500, "platform.internal"))
	for _, path := range []string{ui.OrderEntrySuggestionsFor(o.company.String()), ui.SalesPricesPath} {
		if r := b.get(path); r.status != http.StatusServiceUnavailable {
			t.Errorf("%s without the person: got %d, want 503", path, r.status)
		}
	}
}

// TestOrderEntryTakesTooManyCodes: a code left unlooked-up because the
// form held too many is said beside its field; a field a form sent fewer
// of than lines is empty on the lines past its last.
func TestOrderEntryTakesTooManyCodes(t *testing.T) {
	t.Parallel()
	if got := orderEntryNth([]string{"a"}, 1); got != "" {
		t.Errorf("a value the form did not send: got %q, want none", got)
	}
	l := orderEntryLine{v: map[string]string{ui.FieldOrderEntryMaterial: "C"}}
	l.take(ui.FieldOrderEntryMaterial, map[string]found{"C": {err: i18n.EntryTooManyCodes}})
	if got := l.errs[ui.FieldOrderEntryMaterial]; got != i18n.OrderEntryTooManyCodes {
		t.Errorf("too many codes: got %q, want %q", got, i18n.OrderEntryTooManyCodes)
	}
}
