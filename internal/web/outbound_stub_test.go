package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// outboundStub is a stub API holding five outbound deliveries (one not
// issued, partly picked, issued in part and blocked by trade compliance;
// one issued in full with its receipt confirmed; one closed short; one
// cancelled; one in a status the workspace does not know), the order
// they deliver, its company's org units and the stock there; perms are
// the person's permissions, down names the one call that answers 503 (""
// for none), created and acted answer the writes, counted in writes.
type outboundStub struct {
	st                        *stubbed
	perms, down               atomic.Value
	created, acted, orderRead atomic.Value
	stock, units              atomic.Value
	writes                    atomic.Int32
	last                      atomic.Value
	open, issued, short, gone uuid.UUID
	odd, fresh, sent, order   uuid.UUID
	company                   uuid.UUID
	plant, location, material uuid.UUID
}

// outboundPerms are every permission the outbound screens hide by.
var outboundPerms = []string{permReadShipping, permWriteShipping, permPostOutbound, permReleaseOutbound, permReadSalesOrders, permReadStock,
	permReadMaterials, permReadSuppliers, permWriteBilling, permReadCompanies}

// stubbedOutbound is a delivery of the order in the status.
func (os *outboundStub) delivery(id uuid.UUID, number, status, picking string) gen.OutboundDelivery {
	q := func(v string) gen.Quantity { return gen.Quantity{Value: v, Unit: "EA"} }
	return gen.OutboundDelivery{ID: id, Number: number, LegalEntityID: os.company, CompanyCode: "2000", FiscalYear: 2026, SalesOrderID: os.order,
		SalesOrderNumber: "SO1", CustomerID: os.order, CustomerNumber: "BP7", CustomerName: "Northwind", PlantID: os.plant, PlantCode: "P100",
		PlantName: "Toronto", StorageLocationID: os.location, StorageLocationCode: "SL01", StorageLocationName: "Main", Status: status,
		PickingStatus: picking, Version: 3, CreatedAt: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC),
		Items: []gen.OutboundDeliveryItem{{ItemNo: 1, OrderItemNo: 1, MaterialID: os.material, MaterialNumber: "MA1", Description: "Bracket",
			Quantity: q("10"), PickedQuantity: q("6"), OpenQuantity: q("8")}}}
}

// newOutboundStub is the stub behind a signed-in browser, and its CSRF
// token; the list has a next page, and every write answers 200 or 201
// until a test says otherwise.
func newOutboundStub(t *testing.T) (*outboundStub, *browser, string) {
	t.Helper()
	os := &outboundStub{open: uuid.New(), issued: uuid.New(), short: uuid.New(), gone: uuid.New(), odd: uuid.New(), fresh: uuid.New(), sent: uuid.New(), order: uuid.New(), company: uuid.New(),
		plant: uuid.New(), location: uuid.New(), material: uuid.New()}
	os.perms.Store(outboundPerms)
	os.down.Store("")
	os.last.Store("")
	docs := os.deliveries()
	open := docs[os.open.String()]
	createdJSON, err := open.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	os.created.Store(answer(201, string(createdJSON)))
	os.acted.Store(answerOf(t, open))
	os.orderRead.Store(answerOf(t, os.salesOrder(true)))
	os.stock.Store(answerOf(t, &gen.StockPage{Items: []gen.Stock{{MaterialID: os.material, MaterialNumber: "MA1", MaterialDescription: "Bracket",
		PlantID: os.plant, PlantCode: "P100", PlantName: "Toronto", StorageLocationID: os.location, StorageLocationCode: "SL01", StorageLocationName: "Main",
		LegalEntityID: os.company, CompanyCode: "2000", Quantity: qty("40", "EA"), QualityInspectionQuantity: qty("0", "EA"), BlockedQuantity: qty("0", "EA")}}}))
	os.units.Store(answerOf(t, os.orgUnits()))
	os.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	for key, h := range os.routes(t, docs) {
		os.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if os.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, os.st)
	return os, b, token
}

// deliveries are the stub's deliveries by id.
func (os *outboundStub) deliveries() map[string]*gen.OutboundDelivery {
	day := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	doc := uuid.New()
	open := os.delivery(os.open, "OD1", "created", "partly_picked")
	open.TradeCompliance = gen.NewOptOutboundDeliveryTradeCompliance(gen.OutboundDeliveryTradeCompliance{Status: "blocked", ReasonCode: gen.NewOptString("SPL")})
	open.PartialGoodsIssues = []gen.OutboundDeliveryPartialIssue{{GoodsIssueNo: 1, GoodsIssueDate: day, MaterialDocumentID: doc, MaterialDocumentNumber: "4900000001",
		CostOfGoodsSold: eur("4.00"), Items: []gen.OutboundDeliveryPartialIssueItem{{ItemNo: 1, Quantity: gen.Quantity{Value: "2", Unit: "EA"}, Cost: eur("2.00")},
			{ItemNo: 2, Quantity: gen.Quantity{Value: "1.5", Unit: "KG"}, Cost: eur("2.00")}}}}
	issued := os.delivery(os.issued, "OD2", "goods_issued", "picked")
	issued.GoodsIssueDate, issued.MaterialDocumentID, issued.MaterialDocumentNumber = gen.NewOptDate(day), gen.NewOptUUID(doc), gen.NewOptString("4900000002")
	issued.CostOfGoodsSold, issued.Items[0].Cost = gen.NewOptMoney(eur("20.00")), gen.NewOptMoney(eur("20.00"))
	issued.TradeCompliance = gen.NewOptOutboundDeliveryTradeCompliance(gen.OutboundDeliveryTradeCompliance{Status: "released",
		ReleasedByName: gen.NewOptString("Carla"), ReleasedAt: gen.NewOptDateTime(day)})
	issued.ProofOfDelivery = gen.NewOptOutboundDeliveryProofOfDelivery(gen.OutboundDeliveryProofOfDelivery{ReceivedDate: day, SignedBy: gen.NewOptString("Dana"),
		RecordedAt: day, RecordedByName: "Carla", Items: []gen.OutboundDeliveryProofOfDeliveryItem{{ItemNo: 1, IssuedQuantity: gen.Quantity{Value: "10", Unit: "EA"},
			ReceivedQuantity: gen.Quantity{Value: "9", Unit: "EA"}, DifferenceQuantity: gen.Quantity{Value: "1", Unit: "EA"},
			DifferenceReason: gen.NewOptString("damaged")}, {ItemNo: 2, IssuedQuantity: gen.Quantity{Value: "1", Unit: "EA"},
			ReceivedQuantity: gen.Quantity{Value: "1", Unit: "EA"}, DifferenceQuantity: gen.Quantity{Value: "0", Unit: "EA"}}}})
	short := os.delivery(os.short, "OD3", "closed_short", "picked")
	short.ClosedShortDate, short.ShortfallReasonCode = gen.NewOptDate(day), gen.NewOptString("DAMAGED")
	short.ShortfallReason, short.ShortfallNote = gen.NewOptString("Damaged in the warehouse"), gen.NewOptString("Two cracked")
	short.PartialGoodsIssues = []gen.OutboundDeliveryPartialIssue{{GoodsIssueNo: 1, GoodsIssueDate: day, MaterialDocumentID: doc,
		MaterialDocumentNumber: "4900000003", CostOfGoodsSold: eur("4.00"), ReversalDate: gen.NewOptDate(day), ReversalMaterialDocumentID: gen.NewOptUUID(doc),
		ReversalMaterialDocumentNumber: gen.NewOptString("4900000004")}}
	gone := os.delivery(os.gone, "OD4", "cancelled", "not_picked")
	gone.CancelledDate, gone.CancellationReason = gen.NewOptDate(day), gen.NewOptString("Customer withdrew")
	gone.GoodsIssueReversalDate = gen.NewOptDate(day)
	odd := os.delivery(os.odd, "OD5", "in_transit", "staged")
	fresh := os.delivery(os.fresh, "OD6", "created", "not_picked")
	sent := os.delivery(os.sent, "OD7", "goods_issued", "picked")
	return map[string]*gen.OutboundDelivery{os.open.String(): &open, os.issued.String(): &issued, os.short.String(): &short, os.gone.String(): &gone,
		os.odd.String(): &odd, os.fresh.String(): &fresh, os.sent.String(): &sent}
}

// salesOrder is the order the deliveries deliver: of the plant, or of no
// plant.
func (os *outboundStub) salesOrder(planted bool) *gen.SalesOrder {
	o := stubbedSalesOrder(os.order, uuid.New(), "confirmed", "none")
	o.LegalEntityID, o.CustomerNumber, o.CustomerName = os.company, "BP7", "Northwind"
	o.PlantID, o.PlantCode, o.PlantName = gen.OptUUID{}, gen.OptString{}, gen.OptString{}
	if planted {
		o.PlantID, o.PlantCode, o.PlantName = gen.NewOptUUID(os.plant), gen.NewOptString("P100"), gen.NewOptString("Toronto")
	}
	bracket := &o.Items[0]
	bracket.MaterialID, bracket.Description, bracket.Quantity, bracket.InDeliveryQuantity = gen.NewOptUUID(os.material), "Bracket", qty("10", "EA"), qty("2", "EA")
	bracket.DeliveredQuantity = qty("0", "EA")
	o.Items[1].Description, o.Items[1].RejectedInChange = "Installation", gen.OptInt32{}
	o.Items[2].MaterialID, o.Items[2].Description = gen.NewOptUUID(os.material), "Removed"
	return &o
}

// orgUnits are the company's units: the plant with two active storage
// locations and an inactive one, and another plant with one.
func (os *outboundStub) orgUnits() *gen.OrgUnitPage {
	other := uuid.New()
	unit := func(id uuid.UUID, kind, code, status string, parent uuid.UUID) gen.OrgUnit {
		u := gen.OrgUnit{ID: id, Version: 1, LegalEntityID: os.company, Kind: kind, Code: code, Name: "Unit " + code, Status: status}
		if parent != uuid.Nil {
			u.ParentID = gen.NewOptUUID(parent)
		}
		return u
	}
	return &gen.OrgUnitPage{Items: []gen.OrgUnit{unit(os.plant, "plant", "P100", "active", uuid.Nil), unit(other, "plant", "P200", "active", uuid.Nil),
		unit(os.location, "storage_location", "SL01", "active", os.plant), unit(uuid.New(), "storage_location", "SL02", "active", os.plant),
		unit(uuid.New(), "storage_location", "SL09", "inactive", os.plant), unit(uuid.New(), "storage_location", "SL51", "active", other)}}
}

// routes are the stub's answers by route.
func (os *outboundStub) routes(t *testing.T, docs map[string]*gen.OutboundDelivery) map[string]http.HandlerFunc {
	t.Helper()
	page := []gen.OutboundDelivery{*docs[os.open.String()], *docs[os.issued.String()], *docs[os.odd.String()]}
	write := func(v *atomic.Value) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			os.writes.Add(1)
			os.last.Store(r.URL.Path)
			v.Load().(http.HandlerFunc)(w, r)
		}
	}
	return map[string]http.HandlerFunc{
		"GET /v1/me": func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(os.perms.Load().([]string)...))(w, r) },
		"GET /v1/outbound-deliveries": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("number") == "REFUSED" {
				answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
				return
			}
			answerOf(t, &gen.OutboundDeliveryPage{Items: page, NextPageToken: gen.NewOptString("n2")})(w, r)
		},
		"GET /v1/outbound-deliveries/": func(w http.ResponseWriter, r *http.Request) {
			d, ok := docs[strings.TrimPrefix(r.URL.Path, "/v1/outbound-deliveries/")]
			if !ok {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			answerOf(t, d)(w, r)
		},
		"POST /v1/outbound-deliveries":  write(&os.created),
		"POST /v1/outbound-deliveries/": write(&os.acted),
		"GET /v1/sales-orders": func(w http.ResponseWriter, r *http.Request) {
			items := []gen.SalesOrder{}
			if r.URL.Query().Get("document_number") == "SO1" {
				items = append(items, *os.salesOrder(true))
			}
			answerOf(t, &gen.SalesOrderPage{Items: items})(w, r)
		},
		"GET /v1/sales-orders/": func(w http.ResponseWriter, r *http.Request) { os.orderRead.Load().(http.HandlerFunc)(w, r) },
		"GET /v1/org-units":     func(w http.ResponseWriter, r *http.Request) { os.units.Load().(http.HandlerFunc)(w, r) },
		"GET /v1/stock":         func(w http.ResponseWriter, r *http.Request) { os.stock.Load().(http.HandlerFunc)(w, r) },
	}
}

// outboundCase is a page asked for and what it must show.
type outboundCase struct {
	path  string
	code  int
	wants []string
}

// checkOutbound gets each case's page and checks its status and texts.
func checkOutbound(t *testing.T, b *browser, cases map[string]outboundCase) {
	t.Helper()
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := b.get(tc.path)
			status(t, name, r, tc.code)
			p := r.page(t)
			for _, want := range tc.wants {
				if !strings.Contains(p.mainText(), want) && !strings.Contains(p.raw, want) {
					t.Errorf("got no %q in %s", want, p.mainText())
				}
			}
		})
	}
}

// TestOutboundStubbed: the list with a next page, a filter that is not an
// id refused before the API is asked, an order typed by its number found
// or not; each delivery's page in its status with the actions it takes,
// the stock beside a delivery not issued, and its links; a reader who
// may change nothing is told so.
func TestOutboundStubbed(t *testing.T) {
	os, b, _ := newOutboundStub(t)
	order, open := os.order.String(), outboundPath(os.open)
	checkOutbound(t, b, map[string]outboundCase{
		"the list": {"/outbound-deliveries?page=n1", http.StatusOK, []string{"OD1", "Northwind", "SO1", "P100", "SL01", "Not issued", "Partly picked",
			"in_transit", `href="/outbound-deliveries?page=n2"`, `href="` + open + `"`, `href="/outbound-deliveries/new"`}},
		"an order's":      {"/outbound-deliveries?order=" + order, http.StatusOK, []string{"Open the sales order", `href="/sales-orders/` + order + `"`}},
		"an order number": {"/outbound-deliveries?order_number=SO1&status=created&number=OD1", http.StatusOK, []string{`href="/sales-orders/` + order + `"`}},
		"no such order":   {"/outbound-deliveries?order_number=SO9", http.StatusOK, []string{"No sales order of that number"}},
		"a filter":        {"/outbound-deliveries?legal_entity_id=x", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"refused":         {"/outbound-deliveries?number=REFUSED", http.StatusForbidden, []string{"The outbound deliveries cannot be shown", "identity.permission_missing"}},
		"open": {open + "?done=created", http.StatusOK, []string{"The outbound delivery was created.", "Outbound delivery OD1", "40", "Blocked", "SPL",
			"Record picking", "Post goods issue", "Release the block", "Close short", "Reverse partial goods issue 1", "4900000001", "Issued Cost of goods sold 1 2026-11-21 4900000001 Item 1: 2 EA ; Item 2: 1.5 KG 4.00 EUR",
			`href="/outbound-deliveries/` + os.open.String() + `/partial"`, `href="/materials/` + os.material.String() + `"`, `href="/billing/new?order=` + order + `"`}},
		"issued": {outboundPath(os.issued), http.StatusOK, []string{"Goods issued", "4900000002", "20.00", "Carla", "Dana", "Damaged", "Record the receipt",
			`href="/customers/`, `href="/stock-movements/`}},
		"short":      {outboundPath(os.short), http.StatusOK, []string{"Closed short", "DAMAGED", "Damaged in the warehouse", "Two cracked", "4900000004"}},
		"reversible": {outboundPath(os.sent), http.StatusOK, []string{"Reverse the goods issue", "Record the receipt"}},
		"cancelled":  {outboundPath(os.gone), http.StatusOK, []string{"Cancelled", "Customer withdrew"}},
		"odd":        {outboundPath(os.odd), http.StatusOK, []string{"in_transit", "staged"}},
		"not found":  {outboundPath(uuid.New()), http.StatusNotFound, nil},
		"no id":      {"/outbound-deliveries/x", http.StatusNotFound, nil},
	})
	if p := b.get(outboundPath(os.issued)).page(t); strings.Contains(p.raw, "/reverse\"") {
		t.Error("a delivery whose receipt is confirmed: got its reversal offered, want none")
	}
	for _, id := range []uuid.UUID{os.gone, os.odd} {
		if p := b.get(outboundPath(id)).page(t); strings.Contains(p.raw, `action="/outbound-deliveries/`) {
			t.Errorf("delivery %s: got a form offered, want none", id)
		}
	}
	os.stock.Store(answer(503, problemJSON(503, "platform.unavailable")))
	holds(t, "the stock unread", b.get(open).page(t).mainText(), "The stock at the storage location could not be read just now.")
	os.perms.Store([]string{permReadShipping})
	p := b.get(open).page(t)
	holds(t, "a reader's delivery", p.mainText(), "You may read outbound deliveries but not change them.")
	if strings.Contains(p.raw, `href="/sales-orders/`) || strings.Contains(p.raw, `href="/materials/`) ||
		strings.Contains(p.raw, `action="/outbound-deliveries/`) {
		t.Errorf("a reader's delivery: got a link or a form they may not use in %s", p.mainText())
	}
	if l := b.get("/outbound-deliveries?order_number=SO1").page(t); !strings.Contains(l.mainText(), "No sales order of that number") {
		t.Error("a reader who may not read orders: got the list of an order typed, want it not found")
	}
}

// TestOutboundFormStubbed: the form asks for an order's number and opens
// the form of the order found; it shows the order's items of a material
// with the order's plant's active locations, the only one chosen and
// its stock beside; an order without a plant offers every plant's; a
// stock button draws the form again with the stock, sending nothing; an
// order that is no id is refused, one not found is not found, one the
// API refuses said in its place; a person who may not read orders is
// told so; one who may not deliver gets no form, nothing read and
// nothing sent.
func TestOutboundFormStubbed(t *testing.T) {
	os, b, token := newOutboundStub(t)
	form := "/outbound-deliveries/new?order=" + os.order.String()
	if r := b.get("/outbound-deliveries/new?order_number=SO1"); r.status != http.StatusSeeOther || r.location() != form {
		t.Errorf("an order's number: got %d to %q, want 303 to its form", r.status, r.location())
	}
	located := fmt.Sprintf("%s&location=%s/%s", form, os.plant, os.location)
	checkOutbound(t, b, map[string]outboundCase{
		"ask":       {"/outbound-deliveries/new", http.StatusOK, []string{"Which sales order?", "Open the order's form"}},
		"not found": {"/outbound-deliveries/new?order_number=SO9", http.StatusOK, []string{"No confirmed sales order you may see has this number."}},
		"the form":  {form, http.StatusOK, []string{"Deliver a sales order from stock", "SO1", "BP7 Northwind", "P100 / SL01 Unit SL01", "P100 / SL02", "Bracket", "Create the delivery"}},
		"located":   {located, http.StatusOK, []string{"In stock there", "40"}},
		"invalid":   {"/outbound-deliveries/new?order=x", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
	})
	if p := b.get(form).page(t); strings.Contains(p.raw, "SL09") || strings.Contains(p.raw, "SL51") || strings.Contains(p.raw, "Installation") || strings.Contains(p.raw, "Removed") {
		t.Errorf("the form: got an inactive location, another plant's or an item not of a material in %s", p.mainText())
	}
	os.orderRead.Store(answerOf(t, os.salesOrder(false)))
	holds(t, "an order of no plant", b.get(form).page(t).raw, "P200 / SL51", "Any plant of its company")
	units := os.orgUnits().Items
	os.units.Store(answerOf(t, &gen.OrgUnitPage{Items: []gen.OrgUnit{units[0], units[2]}}))
	holds(t, "the only location", b.get(form).page(t).raw, "selected", "In stock there")
	os.orderRead.Store(answerOf(t, os.salesOrder(true)))
	os.stock.Store(answer(503, problemJSON(503, "platform.unavailable")))
	sent := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "order": {os.order.String()}, "op": {"stock"},
		"location": {os.plant.String() + "/" + os.location.String()}, "item_no": {"1"}, "unit": {"EA"}, "quantity": {"3"}}
	stock := b.do(http.MethodPost, "/outbound-deliveries/new", sent)
	status(t, "the stock asked for", stock, http.StatusOK)
	holds(t, "the stock asked for", stock.page(t).raw, "The stock at the storage location could not be read just now.", `value="3"`)
	os.units.Store(answer(503, problemJSON(503, "platform.unavailable")))
	holds(t, "no locations", b.get(form).page(t).mainText(), "This could not be looked up just now.")
	os.orderRead.Store(answer(404, problemJSON(404, "request.not_found")))
	status(t, "an order not found", b.get(form), http.StatusNotFound)
	os.orderRead.Store(answer(403, problemJSON(403, "identity.permission_missing")))
	refused := b.get(form)
	status(t, "an order refused", refused, http.StatusForbidden)
	holds(t, "an order refused", refused.page(t).mainText(), "The sales order cannot be shown")

	os.perms.Store([]string{permReadShipping, permWriteShipping})
	holds(t, "a clerk who may not read orders", b.get(form).page(t).mainText(), "You cannot read sales orders")
	os.perms.Store([]string{permReadShipping})
	barred := b.get(form)
	status(t, "barred", barred, http.StatusForbidden)
	holds(t, "barred", barred.page(t).mainText(), "You cannot create outbound deliveries")
	delete(sent, "op")
	status(t, "barred, sent", b.do(http.MethodPost, "/outbound-deliveries/new", sent), http.StatusForbidden)
	if n := os.writes.Load(); n != 0 {
		t.Errorf("barred: got %d writes, want none", n)
	}
}

// outboundWriteCase is a form sent and what follows: the status, texts on
// the page and whether the API was called.
type outboundWriteCase struct {
	r     func() response
	code  int
	wants []string
	sent  bool
}

// checkOutboundWrites sends each case's form and checks what follows.
func checkOutboundWrites(t *testing.T, os *outboundStub, cases map[string]outboundWriteCase) {
	t.Helper()
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			was := os.writes.Load()
			r := tc.r()
			status(t, name, r, tc.code)
			if tc.wants != nil {
				holds(t, name, r.page(t).raw, tc.wants...)
			}
			if sent := os.writes.Load() != was; sent != tc.sent {
				t.Errorf("sent to the API: got %v, want %v", sent, tc.sent)
			}
		})
	}
}

// outboundSender sends forms with the token, a fresh key and the
// delivery's version, and what each case adds.
func outboundSender(b *browser, token string) func(path string, v url.Values) response {
	return func(path string, v url.Values) response {
		form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"3"`}}
		for k, vs := range v {
			form[k] = vs
		}
		return b.do(http.MethodPost, path, form)
	}
}

// TestOutboundActionsStubbed: every action done leads back to the
// delivery, which says so; what each form sends is checked before the API
// is asked; a refusal is explained on the page with what was typed and
// the lines it names marked.
func TestOutboundActionsStubbed(t *testing.T) {
	os, b, token := newOutboundStub(t)
	send, doc, fresh, issued := outboundSender(b, token), outboundPath(os.open), outboundPath(os.fresh), outboundPath(os.issued)
	lines := url.Values{"item_no": {"1"}, "unit": {"EA"}, "quantity": {"4"}}
	for verb, v := range map[string]url.Values{"pick": lines, "goods-issue": nil, "reverse": nil, "reverse-partial": {"goods_issue_no": {"1"}},
		"close-short": {"reason_code": {"DAMAGED"}, "comment": {"Two cracked"}}, "cancel": {"comment": {"Withdrawn"}}, "release": nil,
		"proof-of-delivery": {"date": {"2026-11-22"}, "signed_by": {"Dana"}, "item_no": {"1"}, "unit": {"EA"}, "quantity": {"9"}, "damaged": {"1", "x"}}} {
		if r := send(doc+"/"+verb, v); r.status != http.StatusSeeOther || r.location() != doc+"?done="+outboundDoneOf[verb] {
			t.Errorf("%s: got %d to %q, want 303 to the delivery", verb, r.status, r.location())
		}
	}
	if r := send(doc+"/close-short", nil); r.status != http.StatusSeeOther {
		t.Errorf("closed short with no reason: got %d, want 303", r.status)
	}
	for _, done := range []string{"picked", "issued", "partial", "reversed", "partial-reversed", "closed", "cancelled", "released", "proof"} {
		if p := b.get(doc + "?done=" + done).page(t); !strings.Contains(p.mainText(), "was") {
			t.Errorf("done %s: got no notice in %s", done, p.mainText())
		}
	}
	os.acted.Store(answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"shipping.exceeds_delivery_quantity",
		"errors":[{"field":"items[0].quantity","code":"shipping.exceeds_delivery_quantity","message":"x"},{"field":"items[1].quantity","code":"x","message":"y"}]}`))
	two := url.Values{"item_no": {"1", "2"}, "unit": {"EA", "EA"}, "quantity": {"40", "1"}}
	checkOutboundWrites(t, os, map[string]outboundWriteCase{
		"picked too much": {func() response { return send(doc+"/pick", two) }, http.StatusUnprocessableEntity,
			[]string{"The outbound delivery was not changed", "More than the item&#39;s delivery quantity.", `value="40"`}, true},
		"a quantity": {func() response {
			return send(doc+"/pick", url.Values{"item_no": {"1"}, "unit": {"EA"}, "quantity": {"x"}})
		}, http.StatusUnprocessableEntity, []string{"Type a quantity"}, false},
		"nothing typed": {func() response {
			return send(doc+"/pick", url.Values{"item_no": {"1"}, "unit": {"EA"}, "quantity": {""}})
		}, http.StatusUnprocessableEntity, []string{"at least one item"}, false},
		"lines broken": {func() response { return send(doc+"/pick", url.Values{"item_no": {"x"}}) }, http.StatusUnprocessableEntity, []string{"could not be read from the form"}, false},
		"no reason":    {func() response { return send(fresh+"/cancel", nil) }, http.StatusUnprocessableEntity, []string{"Enter the reason."}, false},
		"a code":       {func() response { return send(doc+"/close-short", url.Values{"reason_code": {"bad code"}}) }, http.StatusUnprocessableEntity, []string{"Type 1 to 10 capitals"}, false},
		"a long note": {func() response { return send(doc+"/close-short", url.Values{"comment": {strings.Repeat("x", 2001)}}) },
			http.StatusUnprocessableEntity, nil, false},
		"a receipt's day": {func() response { return send(issued+"/proof-of-delivery", url.Values{"date": {"x"}}) }, http.StatusUnprocessableEntity, []string{"Enter a date"}, false},
		"who signed": {func() response {
			return send(issued+"/proof-of-delivery", url.Values{"date": {"2026-11-22"}, "signed_by": {strings.Repeat("x", 81)}})
		}, http.StatusUnprocessableEntity, []string{"at most 80"}, false},
		"damaged with no quantity": {func() response {
			return send(issued+"/proof-of-delivery", url.Values{"date": {"2026-11-22"}, "item_no": {"1"}, "unit": {"EA"}, "quantity": {""}, "damaged": {"1"}})
		}, http.StatusUnprocessableEntity, []string{"Type the quantity received of a damaged item"}, false},
		"no partial issue": {func() response { return send(doc+"/reverse-partial", nil) }, http.StatusBadRequest, nil, false},
		"refused":          {func() response { return send(fresh+"/cancel", url.Values{"comment": {"Withdrawn"}}) }, http.StatusUnprocessableEntity, []string{"Withdrawn"}, true},
		"no version":       {func() response { return send(doc+"/cancel", url.Values{"if_match": {""}}) }, http.StatusBadRequest, nil, false},
		"no id":            {func() response { return send("/outbound-deliveries/x/cancel", nil) }, http.StatusNotFound, nil, false},
	})
}

// TestOutboundPartialStubbed: the partial goods issue's form lists the
// delivery's items with what is picked of them; sent, it leads to the
// delivery; refused, it is drawn again with the lines named marked; a
// delivery not open has no form, and a person who may not post goods
// issues is told so with nothing read or sent.
func TestOutboundPartialStubbed(t *testing.T) {
	os, b, token := newOutboundStub(t)
	send, form := outboundSender(b, token), ui.OutboundPartialPath(os.open.String())
	checkOutbound(t, b, map[string]outboundCase{
		"the form":  {form, http.StatusOK, []string{"Partial goods issue", "OD1", "Bracket", "Post partial goods issue"}},
		"not open":  {ui.OutboundPartialPath(os.issued.String()), http.StatusOK, []string{"Nothing to issue in part"}},
		"not found": {ui.OutboundPartialPath(uuid.NewString()), http.StatusNotFound, nil},
		"not an id": {"/outbound-deliveries/x/partial", http.StatusNotFound, nil},
	})
	if r := send(form, url.Values{"item_no": {"1"}, "unit": {"EA"}, "quantity": {"2"}}); r.status != http.StatusSeeOther || r.location() != outboundPath(os.open)+"?done=partial" {
		t.Errorf("issued in part: got %d to %q, want 303 to the delivery", r.status, r.location())
	}
	os.acted.Store(answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"shipping.exceeds_picked_quantity",
		"errors":[{"field":"items[0].quantity","code":"shipping.exceeds_picked_quantity","message":"x"}]}`))
	checkOutboundWrites(t, os, map[string]outboundWriteCase{
		"too much": {func() response { return send(form, url.Values{"item_no": {"1"}, "unit": {"EA"}, "quantity": {"7"}}) }, http.StatusUnprocessableEntity,
			[]string{"The partial goods issue was not posted", "More than is picked of the item", `value="7"`}, true},
		"none typed": {func() response { return send(form, url.Values{"item_no": {"1"}, "unit": {"EA"}, "quantity": {""}}) }, http.StatusUnprocessableEntity,
			[]string{"Type the quantity to issue of at least one item."}, false},
		"no version": {func() response { return send(form, url.Values{"if_match": {""}}) }, http.StatusBadRequest, nil, false},
		"no id":      {func() response { return send("/outbound-deliveries/x/partial", nil) }, http.StatusNotFound, nil, false},
	})
	os.perms.Store([]string{permReadShipping, permWriteShipping})
	barred := b.get(form)
	status(t, "barred", barred, http.StatusForbidden)
	holds(t, "barred", barred.page(t).mainText(), "You cannot post goods issues")
	checkOutboundWrites(t, os, map[string]outboundWriteCase{
		"barred, sent": {func() response { return send(form, url.Values{"item_no": {"1"}, "unit": {"EA"}, "quantity": {"2"}}) }, http.StatusForbidden, nil, false},
	})
}

// TestOutboundCreateStubbed: a delivery created leads to its page; the
// API's refusal is explained on the form with the items it names marked
// and what was typed; a location not chosen, a quantity that is not one,
// a form without its order or key are refused before the API is asked.
func TestOutboundCreateStubbed(t *testing.T) {
	os, b, token := newOutboundStub(t)
	create := func(v url.Values) response {
		form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "order": {os.order.String()},
			"location": {os.plant.String() + "/" + os.location.String()}}
		for k, vs := range v {
			form[k] = vs
		}
		return b.do(http.MethodPost, "/outbound-deliveries/new", form)
	}
	if r := create(url.Values{"item_no": {"1"}, "unit": {"EA"}, "quantity": {"2"}}); r.status != http.StatusSeeOther ||
		r.location() != outboundPath(os.open)+"?done=created" {
		t.Errorf("created: got %d to %q, want 303 to the delivery", r.status, r.location())
	}
	os.created.Store(answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"sales.exceeds_open_quantity",
		"errors":[{"field":"items[0].quantity","code":"sales.exceeds_open_quantity","message":"x"}]}`))
	checkOutboundWrites(t, os, map[string]outboundWriteCase{
		"too much": {func() response { return create(url.Values{"item_no": {"1"}, "unit": {"EA"}, "quantity": {"99"}}) }, http.StatusUnprocessableEntity,
			[]string{"The delivery was not created", "More than is open of the item", `value="99"`}, true},
		"no location": {func() response { return create(url.Values{"location": {""}}) }, http.StatusUnprocessableEntity,
			[]string{"Choose the storage location it ships from."}, false},
		"a quantity": {func() response { return create(url.Values{"item_no": {"1"}, "unit": {"EA"}, "quantity": {"-1"}}) }, http.StatusUnprocessableEntity,
			[]string{"Type a quantity"}, false},
		"no order": {func() response { return create(url.Values{"order": {"x"}}) }, http.StatusBadRequest, nil, false},
		"no key":   {func() response { return create(url.Values{"idempotency_key": {""}}) }, http.StatusBadRequest, nil, false},
	})
}

// TestOutboundUnavailable: an API that cannot answer makes each outbound
// page unavailable, never half a page, and each write too.
func TestOutboundUnavailable(t *testing.T) {
	os, b, token := newOutboundStub(t)
	doc, form, partial := outboundPath(os.open), "/outbound-deliveries/new?order="+os.order.String(), ui.OutboundPartialPath(os.open.String())
	sent := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}, "comment": {"A reason"}, "order": {os.order.String()},
		"location": {os.plant.String() + "/" + os.location.String()}, "item_no": {"1"}, "unit": {"EA"}, "quantity": {"2"}}
	const me, list, one, order, create, change = "GET /v1/me", "GET /v1/outbound-deliveries", "GET /v1/outbound-deliveries/", "GET /v1/sales-orders/",
		"POST /v1/outbound-deliveries", "POST /v1/outbound-deliveries/"
	for name, tc := range map[string]struct{ down, method, path string }{
		"the list: who am I":     {me, http.MethodGet, "/outbound-deliveries"},
		"the list":               {list, http.MethodGet, "/outbound-deliveries"},
		"a delivery: who am I":   {me, http.MethodGet, doc},
		"a delivery":             {one, http.MethodGet, doc},
		"the form: who am I":     {me, http.MethodGet, form},
		"the form's order":       {order, http.MethodGet, form},
		"the partial: who am I":  {me, http.MethodGet, partial},
		"the partial":            {one, http.MethodGet, partial},
		"a creation: who am I":   {me, http.MethodPost, "/outbound-deliveries/new"},
		"a creation":             {create, http.MethodPost, "/outbound-deliveries/new"},
		"a cancellation: who":    {me, http.MethodPost, doc + "/cancel"},
		"a cancellation":         {change, http.MethodPost, doc + "/cancel"},
		"a partial issue: who":   {me, http.MethodPost, partial},
		"a partial issue":        {change, http.MethodPost, partial},
		"a cancellation refused": {one, http.MethodPost, doc + "/cancel"},
	} {
		t.Run(name, func(t *testing.T) {
			os.down.Store(tc.down)
			defer os.down.Store("")
			if name == "a cancellation refused" {
				os.acted.Store(answer(409, problemJSON(409, "shipping.cancelled")))
			}
			var r response
			if tc.method == http.MethodPost {
				r = b.do(tc.method, tc.path, sent)
			} else {
				r = b.get(tc.path)
			}
			status(t, name, r, http.StatusServiceUnavailable)
		})
	}
}
