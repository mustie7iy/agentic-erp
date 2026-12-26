package web

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// salesStub is an order, its deliveries, changes, billing documents and
// customer's exposure, and a credit block worklist, answered by a stub
// in states the real API reaches only from much more of the product (a
// quotation, a plant, a reversed outbound delivery, a posted billing
// document, an item rejected and one removed). order is what the stub
// answers for the order; down names the one call that answers 503, ""
// for none; refuse the one that answers 403.
type salesStub struct {
	st            *stubbed
	down, refuse  atomic.Value
	mu            sync.Mutex
	order         gen.SalesOrder
	id, customer  uuid.UUID
	sentDelivery  atomic.Value
	deliveryError atomic.Value
	override      atomic.Value // a salesOverride: one call answered otherwise
}

// salesOverride answers the call key with h in place of the stub's.
type salesOverride struct {
	key string
	h   http.HandlerFunc
}

// salesDay is the stub's day.
var salesDay = time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

// qty is a quantity in a unit.
func qty(v, unit string) gen.Quantity { return gen.Quantity{Value: v, Unit: unit} }

// stubbedSalesOrder is an order in status with credit block: a quotation's
// with a plant and a requested day, an item of every kind of quantity,
// one rejected and one removed.
func stubbedSalesOrder(id, customer uuid.UUID, status, block string) gen.SalesOrder {
	o := gen.SalesOrder{ID: id, Version: 3, DocumentNumber: "SO1", LegalEntityID: uuid.New(), CompanyCode: "2000", CompanyName: "Acme GmbH", CustomerID: customer,
		CustomerNumber: "C1", CustomerName: "Contoso", QuotationID: gen.NewOptUUID(uuid.New()), QuotationNumber: gen.NewOptString("QT1"), OrderDate: salesDay,
		Currency: "EUR", PaymentTermCode: "NT30", NetAmount: eur("1200.00"), Status: status, RequestedDeliveryDate: gen.NewOptDate(salesDay),
		PlantID: gen.NewOptUUID(uuid.New()), PlantCode: gen.NewOptString("1000"), PlantName: gen.NewOptString("Hamburg"), Changes: 2, CreditBlock: block,
		// The API's own default: the customer is its bill-to party and its payer (V251).
		BillTo: gen.SalesOrderParty{PartnerID: customer, PartnerNumber: "C1", PartnerName: "Contoso"},
		Payer:  gen.SalesOrderParty{PartnerID: customer, PartnerNumber: "C1", PartnerName: "Contoso"},
		Items: []gen.SalesOrderItem{
			{ItemNo: 1, ItemKey: gen.NewOptString("SVC"), MaterialID: gen.NewOptUUID(uuid.New()), Description: "Consulting", Quantity: qty("10", "H"), UnitPrice: eur("120.00"), PriceUnit: 1,
				PriceSource: "manual", NetAmount: eur("1200.00"), AccountNumber: "400000", AccountName: "Revenue", DeliveredQuantity: qty("4", "H"),
				InDeliveryQuantity: qty("0", "H"), ConfirmedQuantity: gen.NewOptQuantity(qty("10", "H")), BilledQuantity: qty("2", "H"), ReturnedQuantity: qty("0", "H"),
				TaxCode: gen.NewOptString("A1")},
			{ItemNo: 2, Description: "Travel", Quantity: qty("1", "EA"), UnitPrice: eur("50.00"), PriceUnit: 10, NetAmount: eur("0.00"), DeliveredQuantity: qty("0", "EA"),
				InDeliveryQuantity: qty("0", "EA"), BilledQuantity: qty("0", "EA"), ReturnedQuantity: qty("0", "EA"), RejectedInChange: gen.NewOptInt32(2)},
			{ItemNo: 3, Description: "Gone", Quantity: qty("1", "EA"), UnitPrice: eur("1.00"), PriceUnit: 1, NetAmount: eur("0.00"), DeliveredQuantity: qty("0", "EA"),
				InDeliveryQuantity: qty("0", "EA"), BilledQuantity: qty("0", "EA"), ReturnedQuantity: qty("0", "EA"), RemovedInChange: gen.NewOptInt32(1)},
		}}
	switch {
	case status == "cancelled":
		o.CancellationReason, o.CancelledByName, o.CancelledAt = gen.NewOptString("Customer withdrew"), gen.NewOptString("Carla"), gen.NewOptDateTime(salesDay)
	case block == "released":
		o.CreditReleasedByName, o.CreditReleasedAt = gen.NewOptString("Dana"), gen.NewOptDateTime(salesDay)
	}
	return o
}

// setOrder makes the stub answer the order in status with credit block.
func (ss *salesStub) setOrder(status, block string) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.order = stubbedSalesOrder(ss.id, ss.customer, status, block)
}

// salesStubRoutes are the stub's answers, each answering 503 when down
// names it and 403 when refuse does.
func (ss *salesStub) salesStubRoutes(t *testing.T, perms ...string) map[string]http.HandlerFunc {
	t.Helper()
	next := gen.NewOptString("n2")
	order := func(w http.ResponseWriter, r *http.Request) {
		ss.mu.Lock()
		o := ss.order
		ss.mu.Unlock()
		answerOf(t, &o)(w, r)
	}
	delivery := gen.SalesDelivery{ID: uuid.New(), DeliveryNo: 1, SalesOrderID: ss.id, SalesOrderNumber: "SO1", DeliveryDate: salesDay,
		OutboundDeliveryID: gen.NewOptUUID(ss.id), OutboundDeliveryNumber: gen.NewOptString("80000001"), MaterialDocumentID: gen.NewOptUUID(ss.customer),
		MaterialDocumentNumber: gen.NewOptString("4900000001"), ReversalDate: gen.NewOptDate(salesDay), ReversalMaterialDocumentID: gen.NewOptUUID(ss.id),
		ReversalMaterialDocumentNumber: gen.NewOptString("4900000002"),
		Items:                          []gen.SalesDeliveryItem{{ItemNo: 1, Description: "Consulting", Quantity: qty("4", "H")}}}
	billing := gen.BillingDocument{ID: uuid.New(), Version: 1, DocumentNumber: "BD1", SalesOrderID: ss.id, BillingDate: salesDay, Currency: "EUR", NetAmount: eur("240.00"),
		Status: "posted", CustomerInvoiceNumber: gen.NewOptString("INV1"), PaymentTermCode: "NT30"}
	change := gen.SalesOrderChange{ID: uuid.New(), ChangeNo: 2, SalesOrderID: ss.id, Version: 3, Reason: gen.NewOptString("Customer asked"),
		NetAmountBefore: eur("1000.00"), NetAmountAfter: eur("1200.00"), RequestedDeliveryDateBefore: gen.NewOptDate(salesDay.AddDate(0, 0, -7)), RequestedDeliveryDateAfter: gen.NewOptDate(salesDay),
		PaymentTermCodeBefore: gen.NewOptString("NT30"), PaymentTermCodeAfter: gen.NewOptString("NT60"), CreditBlockBefore: "none", CreditBlockAfter: "blocked",
		CreatedAt: salesDay, CreatedBy: uuid.New(), Items: []gen.SalesOrderChangeItem{{ItemNo: 1, Change: "split", QuantityBefore: qty("8", "H"),
			QuantityAfter: qty("10", "H"), UnitPriceBefore: eur("120.00"), UnitPriceAfter: eur("120.00"), PriceUnitBefore: 1, PriceUnitAfter: 1,
			NetAmountBefore: eur("960.00"), NetAmountAfter: eur("1200.00"), RejectionReason: gen.NewOptString("Too late")}}}
	exposure := gen.CreditExposure{Currency: "EUR", Day: salesDay, CustomerID: ss.customer, OpenItemCount: 2, OpenItems: eur("500.00"), OpenOrderCount: 1,
		OpenOrders: eur("800.00"), Exposure: eur("1300.00"), HasLimit: true, Limit: gen.NewOptMoney(eur("1000.00")), Available: gen.NewOptMoney(eur("-300.00"))}
	worklist := gen.CreditBlockWorklist{Currency: "EUR", Today: salesDay, TimeZone: "Europe/Berlin", NextPageToken: next,
		Items: []gen.CreditBlockedSalesOrder{{SalesOrderID: ss.id, DocumentNumber: "SO1", Version: 3, OrderDate: salesDay, CustomerID: ss.customer,
			CustomerNumber: "C1", CustomerName: "Contoso", GrossAmount: gen.NewOptMoney(gen.Money{Amount: "1428.00", Currency: "USD"}),
			CompanyGrossAmount: gen.NewOptMoney(eur("1300.00")), BlockedAt: salesDay, BlockedOn: salesDay, AgeDays: 3}}}
	id := ss.id.String()
	body, err := delivery.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	created := string(body)
	return map[string]http.HandlerFunc{
		"GET /v1/me":                                 answer(200, meJSON(perms...)),
		"GET /v1/legal-entities":                     answer(200, `{"items":[`+masterEntityJSON(uuid.New(), "2000", "active")+`]}`),
		"GET /v1/sales-orders":                       func(w http.ResponseWriter, r *http.Request) { ss.list(t, w, r, next) },
		"GET /v1/sales-orders/":                      order,
		"POST /v1/sales-orders/":                     order,
		"GET /v1/sales-orders/" + id + "/deliveries": answerOf(t, &gen.SalesDeliveryPage{Items: []gen.SalesDelivery{delivery}, NextPageToken: next}),
		"POST /v1/sales-orders/" + id + "/deliveries": func(w http.ResponseWriter, r *http.Request) {
			ss.sentDelivery.Store(r.URL.Path)
			if e, _ := ss.deliveryError.Load().(string); e != "" {
				answer(422, e)(w, r)
				return
			}
			answer(201, created)(w, r)
		},
		"GET /v1/sales-orders/" + id + "/changes": answerOf(t, &gen.SalesOrderChangePage{Items: []gen.SalesOrderChange{change}, NextPageToken: next}),
		"GET /v1/billing-documents":               answerOf(t, &gen.BillingDocumentPage{Items: []gen.BillingDocument{billing}, NextPageToken: next}),
		"GET /v1/credit-exposure":                 answerOf(t, &exposure),
		"GET /v1/credit-block-worklist":           answerOf(t, &worklist),
		"GET /v1/principal-names":                 answer(200, `{"items":[]}`),
	}
}

// list answers a page of the one order, with the query it was asked.
func (ss *salesStub) list(t *testing.T, w http.ResponseWriter, r *http.Request, next gen.OptString) {
	t.Helper()
	ss.mu.Lock()
	o := ss.order
	ss.mu.Unlock()
	answerOf(t, &gen.SalesOrderPage{Items: []gen.SalesOrder{o}, NextPageToken: next})(w, r)
}

// newSalesStub is the stub behind a signed-in browser who holds perms,
// and its CSRF token; the order is confirmed and blocked for credit.
func newSalesStub(t *testing.T, perms ...string) (*salesStub, *browser, string) {
	t.Helper()
	ss := &salesStub{id: uuid.New(), customer: uuid.New()}
	ss.down.Store("")
	ss.refuse.Store("")
	ss.deliveryError.Store("")
	ss.override.Store(salesOverride{})
	ss.setOrder("confirmed", "blocked")
	unavailable, forbidden := answer(503, problemJSON(503, "platform.unavailable")), answer(403, problemJSON(403, "auth.forbidden"))
	ss.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key, h := range ss.salesStubRoutes(t, perms...) {
		ss.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if ov := ss.override.Load().(salesOverride); ov.key == key {
				ov.h(w, r)
				return
			}
			switch key {
			case ss.down.Load():
				unavailable(w, r)
			case ss.refuse.Load():
				forbidden(w, r)
			default:
				h(w, r)
			}
		}
	}
	_, b, token := stubStack(t, ss.st)
	return ss, b, token
}

// salesEveryone are every permission the lane's pages hide by.
var salesEveryone = []string{permReadSalesOrders, permWriteSalesOrders, permConfirmSalesOrders, permReleaseSalesCredit, permConfirmDeliveries,
	permReadBilling, permWriteBilling, permReadCredit, permWriteCredit, permReadQuotations, permReadSuppliers, permReadCompanies,
	permReadShipping, permWriteShipping, permReadStock, permWriteRevenue}

// TestSalesOrdersStubbed: the lane's pages with the rarer answers: lists
// with a next page asked for by the API's token, the customer a link
// chose named by its orders; an order blocked for credit with its
// customer's exposure over the limit, a reversed delivery, a posted
// billing document, items rejected and removed; a change of a kind the
// workspace does not know; the worklist's gross values in two
// currencies.
func TestSalesOrdersStubbed(t *testing.T) {
	ss, b, _ := newSalesStub(t, salesEveryone...)
	path := salesOrderPath(ss.id)
	for name, tc := range map[string]struct {
		path  string
		wants []string
	}{
		"the orders": {"/sales-orders?page=n1&customer_id=" + ss.customer.String(), []string{"SO1", "Contoso C1", "Blocked for credit", "Customer Contoso",
			`href="/sales-orders?customer_id=` + ss.customer.String() + `&amp;page=n2"`, `href="/sales-orders/new"`}},
		"the order": {path, []string{"Sales order", "Blocked for credit", "QT1", "1000 Hamburg", "The payer's credit exposure", "Over the limit", "(300.00) EUR",
			"80000001", "Reversed", `href="/outbound-deliveries/` + ss.id.String() + `"`, `href="/stock-movements/` + ss.customer.String() + `"`,
			`href="/stock-movements/` + ss.id.String() + `"`, "BD1", "INV1", "Rejected", "Removed", "per 10 EA", `href="/customers/` + ss.customer.String() + `/credit-limit"`,
			`action="` + path + `/release-credit"`, `action="` + path + `/reject-credit"`, `action="` + path + `/cancel"`, `href="` + path + `/edit"`,
			`href="` + path + `?page=n2"`, `href="/billing?order=` + ss.id.String() + `"`}},
		"the changes": {path + "/changes?page=n1", []string{"Change 2, version 3", "Customer asked", "2026-11-13", "NT30 to NT60", "split", "Too late",
			`href="` + path + `/changes?page=n2"`}},
		"the worklist": {"/credit-blocks?customer_id=" + ss.customer.String(), []string{"Europe/Berlin", "1,428.00 USD", "1,300.00 EUR", "3 days",
			"Customer Contoso", `href="/customers/` + ss.customer.String() + `/credit-limit"`, "page=n2"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.get(tc.path)
			status(t, name, r, http.StatusOK)
			p := r.page(t)
			for _, want := range tc.wants {
				if !strings.Contains(p.mainText(), want) && !strings.Contains(p.raw, want) {
					t.Errorf("got no %q in %s", want, p.mainText())
				}
			}
		})
	}
}

// TestSalesOrderStates: an order's actions, links and notices follow
// its state and the person's permissions: a draft is confirmed or
// cancelled; a confirmed order, its block released, is delivered,
// billed and cancelled; a cancelled one says who cancelled it and takes
// nothing; a person who may only read is offered nothing.
func TestSalesOrderStates(t *testing.T) {
	ss, b, _ := newSalesStub(t, salesEveryone...)
	path := salesOrderPath(ss.id)
	for name, tc := range map[string]struct {
		status, block string
		wants, lacks  []string
	}{
		"a draft": {"draft", "none", []string{`action="` + path + `/confirm"`, `action="` + path + `/cancel"`},
			[]string{`/deliveries"`, "/billing/new", "/outbound-deliveries/new", "/revenue-contracts/new", "credit exposure"}},
		"released": {"confirmed", "released", []string{"The credit block is released", "Dana", `action="` + path + `/deliveries"`, "/billing/new?order=",
			`href="/outbound-deliveries/new?order=` + ss.id.String() + `"`, `href="/revenue-contracts/new?order=` + ss.id.String() + `"`,
			`name="item_no" type="hidden" value="1"`, `name="item_no" type="hidden" value="2"`}, []string{`action="` + path + `/confirm"`, `name="item_no" type="hidden" value="3"`}},
		"cancelled": {"cancelled", "none", []string{"The order is cancelled", "Customer withdrew", "Carla"}, []string{`action="` + path, path + "/edit",
			"/revenue-contracts/new"}},
	} {
		t.Run(name, func(t *testing.T) {
			ss.setOrder(tc.status, tc.block)
			p := b.get(path).page(t)
			for _, want := range tc.wants {
				if !strings.Contains(p.raw, want) {
					t.Errorf("got no %q in %s", want, p.mainText())
				}
			}
			for _, lack := range tc.lacks {
				if strings.Contains(p.raw, lack) {
					t.Errorf("got %q, want none", lack)
				}
			}
		})
	}
	ss.setOrder("confirmed", "blocked")
	rs, reader, _ := newSalesStub(t, permReadSalesOrders)
	if p := reader.get(salesOrderPath(rs.id)).page(t); strings.Contains(p.raw, `action="`+salesOrderPath(rs.id)) || strings.Contains(p.raw, "credit exposure") || strings.Contains(p.raw, "/customers/") {
		t.Errorf("a person who may only read: got a form, the exposure or a customer's link in %s", p.mainText())
	}
	if p := reader.get(salesOrderPath(rs.id)).page(t); strings.Contains(p.raw, "/outbound-deliveries/") || strings.Contains(p.raw, "/stock-movements/") {
		t.Errorf("a person who may only read orders: got a link to a delivery or a material document in %s", p.mainText())
	}
	if p := reader.get(salesOrderPath(rs.id)).page(t); strings.Contains(p.raw, "/revenue-contracts/") {
		t.Errorf("a person who may only read orders: got the revenue contract's form in %s", p.mainText())
	}
}

// TestSalesOrderFromStock: an order is delivered from stock when it is
// confirmed, neither blocked for credit nor complete, and an item that
// stands is of a material the availability check confirmed, or of any
// material on an order without a plant.
func TestSalesOrderFromStock(t *testing.T) {
	t.Parallel()
	material := gen.NewOptUUID(uuid.New())
	confirmed := gen.NewOptQuantity(qty("1", "EA"))
	for name, tc := range map[string]struct {
		order gen.SalesOrder
		want  bool
	}{
		"a checked material": {gen.SalesOrder{Status: "confirmed", PlantID: gen.NewOptUUID(uuid.New()),
			Items: []gen.SalesOrderItem{{MaterialID: material, ConfirmedQuantity: confirmed}}}, true},
		"no plant": {gen.SalesOrder{Status: "confirmed", Items: []gen.SalesOrderItem{{MaterialID: material}}}, true},
		"not checked": {gen.SalesOrder{Status: "confirmed", PlantID: gen.NewOptUUID(uuid.New()),
			Items: []gen.SalesOrderItem{{MaterialID: material}}}, false},
		"free text": {gen.SalesOrder{Status: "confirmed", Items: []gen.SalesOrderItem{{Description: "Consulting"}}}, false},
		"removed":   {gen.SalesOrder{Status: "confirmed", Items: []gen.SalesOrderItem{{MaterialID: material, RemovedInChange: gen.NewOptInt32(1)}}}, false},
		"complete":  {gen.SalesOrder{Status: "confirmed", Complete: true, Items: []gen.SalesOrderItem{{MaterialID: material}}}, false},
		"blocked":   {gen.SalesOrder{Status: "confirmed", CreditBlock: "blocked", Items: []gen.SalesOrderItem{{MaterialID: material}}}, false},
		"a draft":   {gen.SalesOrder{Status: "draft", Items: []gen.SalesOrderItem{{MaterialID: material}}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := salesOrderFromStock(tc.order); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// TestSalesOrderActionsStubbed: each action redirects to the order's
// page saying it is done; a cancellation or rejection without a reason
// stays on the page without calling the API; the API's refusal is
// explained on the page rendered again.
func TestSalesOrderActionsStubbed(t *testing.T) {
	ss, b, token := newSalesStub(t, salesEveryone...)
	path := salesOrderPath(ss.id)
	form := func(reason string) url.Values {
		return url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}, "comment": {reason}}
	}
	for verb, done := range salesOrderDoneOf {
		t.Run(verb, func(t *testing.T) {
			r := b.do(http.MethodPost, path+"/"+verb, form("A reason"))
			status(t, verb, r, http.StatusSeeOther)
			if got, want := r.location(), path+"?done="+done; got != want {
				t.Errorf("location: got %q, want %q", got, want)
			}
		})
	}
	for _, verb := range []string{"cancel", "reject-credit"} {
		r := b.do(http.MethodPost, path+"/"+verb, form(" "))
		status(t, verb+" without a reason", r, http.StatusUnprocessableEntity)
		holds(t, verb+" without a reason", r.page(t).mainText(), "Enter the reason.")
	}
	ss.override.Store(salesOverride{"POST /v1/sales-orders/", answer(409, problemJSON(409, "sales.order_not_credit_blocked"))})
	r := b.do(http.MethodPost, path+"/release-credit", form(""))
	status(t, "a release refused", r, http.StatusConflict)
	holds(t, "a release refused", r.page(t).mainText(), "The order was not changed", "is not blocked for credit (any more)")
}

// TestSalesDeliveryStubbed: a delivery is checked before the API is
// called (a date, a quantity of at least one item, each a quantity), sent
// with each item's number and unit, and the API's refusal marks the
// line it names.
func TestSalesDeliveryStubbed(t *testing.T) {
	ss, b, token := newSalesStub(t, salesEveryone...)
	ss.setOrder("confirmed", "none")
	path := salesOrderPath(ss.id) + "/deliveries"
	form := func(date string, items, units, quantities []string) url.Values {
		return url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "date": {date}, "item_no": items, "unit": units, "quantity": quantities}
	}
	two := []string{"1", "2"}
	units := []string{"H", "EA"}
	for name, tc := range map[string]struct {
		form url.Values
		want string
	}{
		"no date":          {form("", two, units, []string{"1", ""}), "Enter a date as year-month-day"},
		"nothing typed":    {form("2026-11-20", two, units, []string{"", " "}), "Type the quantity delivered of at least one item."},
		"a quantity wrong": {form("2026-11-20", two, units, []string{"1,5", "0.000"}), "Type a quantity more than zero"},
		"not the form":     {form("2026-11-20", []string{"x"}, units, []string{"1"}), "Type the quantity delivered of at least one item."},
		"lines short":      {form("2026-11-20", two, units[:1], []string{"1"}), "Type the quantity delivered of at least one item."},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.do(http.MethodPost, path, tc.form)
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.want)
			if got := ss.sentDelivery.Load(); got != nil {
				t.Errorf("the API: got a delivery sent, want none")
			}
		})
	}
	r := b.do(http.MethodPost, path, form("2026-11-20", two, units, []string{"4", ""}))
	status(t, "a delivery", r, http.StatusSeeOther)
	if got, want := r.location(), salesOrderPath(ss.id)+"?done=delivered"; got != want {
		t.Errorf("location: got %q, want %q", got, want)
	}
	for code, want := range map[string]string{"sales.exceeds_open_quantity": "more than the item's open quantity", "sales.other": "This item was refused"} {
		ss.deliveryError.Store(`{"type":"about:blank","title":"Stubbed","status":422,"code":"` + code + `","errors":[{"field":"items[0].quantity.value","code":"` +
			code + `","message":"x"},{"field":"other","code":"x","message":"x"}]}`)
		r = b.do(http.MethodPost, path, form("2026-11-20", two, units, []string{"", "7"}))
		status(t, code, r, http.StatusUnprocessableEntity)
		holds(t, code, r.page(t).mainText(), "The delivery was not confirmed", want)
	}
}

// TestSalesOrdersRefusedStubbed: each read the API refuses is explained
// where it would have been, the order's own read on a page of its own
// (not found as such); a filter that is no id is the list's own error;
// the worklist without the companies to choose from says so.
func TestSalesOrdersRefusedStubbed(t *testing.T) {
	ss, b, _ := newSalesStub(t, salesEveryone...)
	path := salesOrderPath(ss.id)
	for name, tc := range map[string]struct {
		refuse, path string
		status       int
		want         string
	}{
		"the list":        {"GET /v1/sales-orders", "/sales-orders", http.StatusForbidden, "The sales orders could not be shown"},
		"a filter":        {"", "/sales-orders?customer_id=x", http.StatusBadRequest, "A filter in the address is not valid"},
		"the order":       {"GET /v1/sales-orders/", path, http.StatusForbidden, "The sales order could not be shown"},
		"the deliveries":  {"GET /v1/sales-orders/" + ss.id.String() + "/deliveries", path, http.StatusOK, "The deliveries could not be shown"},
		"the billing":     {"GET /v1/billing-documents", path, http.StatusOK, "The billing documents could not be shown"},
		"the exposure":    {"GET /v1/credit-exposure", path, http.StatusOK, "The customer's exposure could not be shown"},
		"the changes":     {"GET /v1/sales-orders/" + ss.id.String() + "/changes", path + "/changes", http.StatusForbidden, "The order's changes could not be shown"},
		"the worklist":    {"GET /v1/credit-block-worklist", "/credit-blocks", http.StatusForbidden, "The credit blocks could not be shown"},
		"a worklist id":   {"", "/credit-blocks?legal_entity_id=x", http.StatusBadRequest, "A filter in the address is not valid"},
		"no companies":    {"GET /v1/legal-entities", "/credit-blocks", http.StatusOK, "No company to show"},
		"an order no id":  {"", "/sales-orders/x", http.StatusNotFound, ""},
		"changes no id":   {"", "/sales-orders/x/changes", http.StatusNotFound, ""},
		"a changes order": {"GET /v1/sales-orders/", path + "/changes", http.StatusForbidden, "The sales order could not be shown"},
	} {
		t.Run(name, func(t *testing.T) {
			ss.refuse.Store(tc.refuse)
			defer ss.refuse.Store("")
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
		})
	}
	ss.override.Store(salesOverride{"GET /v1/sales-orders/", answer(404, problemJSON(404, "request.not_found"))})
	status(t, "an order not found", b.get(path), http.StatusNotFound)
}

// TestSalesOrdersUnavailable: an API that cannot answer makes each page
// unavailable, never half a page, and each action too: who the person
// is, or the page's own reads.
func TestSalesOrdersUnavailable(t *testing.T) {
	ss, b, token := newSalesStub(t, salesEveryone...)
	path, id := salesOrderPath(ss.id), ss.id.String()
	form := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}, "comment": {"A reason"}, "date": {"2026-11-20"},
		"item_no": {"1"}, "unit": {"H"}, "quantity": {"1"}}
	const me, order = "GET /v1/me", "GET /v1/sales-orders/"
	for name, tc := range map[string]struct{ down, method, path string }{
		"the list: who am I":     {me, http.MethodGet, "/sales-orders"},
		"the list":               {"GET /v1/sales-orders", http.MethodGet, "/sales-orders"},
		"the order: who am I":    {me, http.MethodGet, path},
		"the order":              {order, http.MethodGet, path},
		"the deliveries":         {order + id + "/deliveries", http.MethodGet, path},
		"the billing":            {"GET /v1/billing-documents", http.MethodGet, path},
		"the exposure":           {"GET /v1/credit-exposure", http.MethodGet, path},
		"the changes: who am I":  {me, http.MethodGet, path + "/changes"},
		"the changes":            {order + id + "/changes", http.MethodGet, path + "/changes"},
		"an action: who am I":    {me, http.MethodPost, path + "/release-credit"},
		"an action":              {"POST /v1/sales-orders/", http.MethodPost, path + "/release-credit"},
		"a delivery: who am I":   {me, http.MethodPost, path + "/deliveries"},
		"a delivery":             {"POST /v1/sales-orders/" + id + "/deliveries", http.MethodPost, path + "/deliveries"},
		"the worklist: who am I": {me, http.MethodGet, "/credit-blocks"},
		"the worklist":           {"GET /v1/credit-block-worklist", http.MethodGet, "/credit-blocks"},
	} {
		t.Run(name, func(t *testing.T) {
			ss.down.Store(tc.down)
			defer ss.down.Store("")
			r := b.get(tc.path)
			if tc.method == http.MethodPost {
				r = b.do(tc.method, tc.path, form)
			}
			status(t, name, r, http.StatusServiceUnavailable)
		})
	}
	for name, tc := range map[string]struct {
		path string
		form url.Values
		want int
	}{
		"an action without its key":     {path + "/cancel", url.Values{"csrf_token": {token}}, http.StatusBadRequest},
		"an action without its version": {path + "/cancel", url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}, http.StatusBadRequest},
		"a delivery without its key":    {path + "/deliveries", url.Values{"csrf_token": {token}}, http.StatusBadRequest},
		"an action of no order":         {"/sales-orders/x/cancel", form, http.StatusNotFound},
		"a delivery of no order":        {"/sales-orders/x/deliveries", form, http.StatusNotFound},
	} {
		status(t, name, b.do(http.MethodPost, tc.path, tc.form), tc.want)
	}
}
