package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// stockOrderJSON is a stock transport order of two items from P100 to
// P200 in the status (change: what a case changes of it).
func stockOrderJSON(t *testing.T, id uuid.UUID, status string, change func(*gen.StockTransportOrder)) string {
	t.Helper()
	at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	item := func(no int32, number, qty string) gen.StockTransportOrderItem {
		return gen.StockTransportOrderItem{ItemNo: no, MaterialID: uuid.New(), MaterialNumber: number, MaterialDescription: "Bracket",
			Quantity: gen.Quantity{Value: qty, Unit: "BOX"}, BaseQuantity: gen.Quantity{Value: qty + "0", Unit: "EA"},
			InTransitQuantity: gen.Quantity{Value: "0", Unit: "EA"}, SupplyingStorageLocationID: uuid.New(), SupplyingStorageLocationCode: "P100S",
			SupplyingStorageLocationName: "Main store", ReceivingStorageLocationID: uuid.New(), ReceivingStorageLocationCode: "P200S",
			ReceivingStorageLocationName: "Other store"}
	}
	o := gen.StockTransportOrder{ID: id, Number: "ST100001", LegalEntityID: uuid.New(), CompanyCode: "2000", FiscalYear: 2026, OrderDate: at,
		SupplyingPlantID: uuid.New(), SupplyingPlantCode: "P100", SupplyingPlantName: "Hamburg", ReceivingPlantID: uuid.New(), ReceivingPlantCode: "P200",
		ReceivingPlantName: "Berlin", Status: status, Items: []gen.StockTransportOrderItem{item(1, "MA1", "2"), item(2, "MA2", "5")}, Version: 3, CreatedAt: at,
		CreatedBy: uuid.New(), UpdatedAt: at, UpdatedBy: uuid.New()}
	if change != nil {
		change(&o)
	}
	b, err := json.Marshal(&o)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var stockOrderPermissions = []string{permReadStockOrders, permWriteStockOrders, permPostStockOrders, permReadCompanies, permReadMaterials, permReadStock}

// stockOrderStub is the movement stub's plants and material with three
// stock transport orders: open, in transit and received.
func stockOrderStub(t *testing.T, permissions ...string) (st *stubbed, open, transit, received uuid.UUID) {
	t.Helper()
	o := newMovementStub(t, permissions...)
	open, transit, received = uuid.New(), uuid.New(), uuid.New()
	issued := func(so *gen.StockTransportOrder) {
		so.IssueDocumentID, so.IssueDocumentNumber, so.IssueDate = gen.NewOptUUID(uuid.New()), gen.NewOptString("4900000001"), gen.NewOptDate(so.OrderDate)
	}
	receivedToo := func(so *gen.StockTransportOrder) {
		issued(so)
		so.ReceiptDocumentID, so.ReceiptDocumentNumber, so.ReceiptDate = gen.NewOptUUID(uuid.New()), gen.NewOptString("5000000001"), gen.NewOptDate(so.OrderDate)
	}
	at := "/v1/stock-transport-orders"
	o.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+companyJSON(o.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`)
	o.routes["GET "+at] = answer(200, `{"items":[`+stockOrderJSON(t, open, "open", nil)+`,`+stockOrderJSON(t, transit, "in_transit", issued)+`,`+
		stockOrderJSON(t, received, "held", receivedToo)+`],"next_page_token":"s2"}`)
	o.routes["GET "+at+"/"+open.String()] = answer(200, stockOrderJSON(t, open, "open", nil))
	o.routes["GET "+at+"/"+transit.String()] = answer(200, stockOrderJSON(t, transit, "in_transit", issued))
	o.routes["GET "+at+"/"+received.String()] = answer(200, stockOrderJSON(t, received, "received", receivedToo))
	return &stubbed{routes: o.routes}, open, transit, received
}

// TestStockOrdersStubbed: the list of a company and a status with a next
// page and the new order offered by its permission; an order's page with
// its items, the API's quantities and its material documents, and the
// decisions its status offers a person by their permissions; every
// refusal.
func TestStockOrdersStubbed(t *testing.T) {
	t.Parallel()
	st, open, transit, received := stockOrderStub(t, stockOrderPermissions...)
	_, b, _ := stubStack(t, st)
	p := b.get(ui.StockOrdersPath + "?status=open&page=s1").page(t)
	holds(t, "the list", p.mainText(), "Stock transport orders", "ST100001 2000 2026-03-01 P100 Hamburg P200 Berlin 2 Open", "In transit", "held",
		"New stock transport order")
	links := linksOf(p)
	for _, want := range []string{stockOrderPath(open), ui.NewStockOrderPath, ui.StockOrdersPath + "?page=s2&status=open", ui.StockOrdersPath + "?status=in_transit"} {
		if !links[want] {
			t.Errorf("link %q: not on the list: %v", want, links)
		}
	}
	var asked bool
	for _, q := range st.queries {
		asked = asked || q.Get("status") == "open" && q.Get("page_token") == "s1"
	}
	if !asked {
		t.Errorf("the list asked: got %v, want the open orders, page s1", st.queries)
	}
	status(t, "a company that is no id", b.get(ui.StockOrdersPath+"?legal_entity_id=x"), http.StatusBadRequest)

	doc := b.get(stockOrderPath(open) + "?done=created").page(t)
	holds(t, "an open order", doc.mainText(), "Stock transport order ST100001 Open", "The order is created.", "Supplying plant P100 Hamburg",
		"Receiving plant P200 Berlin", "Goods issue None", "1 MA1 Bracket 2 BOX 20 EA 0 EA P100S Main store P200S Other store", "Post the goods issue",
		"Item 2 (MA2), number 1", "More serial numbers", "Cancel the order")
	for _, verb := range []string{ui.StockOrderIssue, ui.StockOrderCancel} {
		if v := formValues(doc.form(stockOrderPath(open) + "/" + verb)); v.Get("if_match") != `"3"` || v.Get("idempotency_key") == "" {
			t.Errorf("%s: got %v, want the order's version and a key", verb, v)
		}
	}
	moving := b.get(stockOrderPath(transit) + "?done=" + ui.StockOrderIssue)
	holds(t, "an order in transit", moving.page(t).mainText(), "In transit", "The goods issue is posted: the stock is in transit.", "Goods issue 4900000001 2026-03-01",
		"Post the goods receipt")
	if strings.Contains(moving.body, "stockorder-cancel") || strings.Contains(moving.body, "stockorder-goods-issue-button") {
		t.Error("an order in transit: got its cancellation or its goods issue offered, want its receipt alone")
	}
	done := b.get(stockOrderPath(received))
	holds(t, "an order received", done.page(t).mainText(), "Received", "Goods receipt 5000000001 2026-03-01")
	if strings.Contains(done.body, `<form action="`+ui.StockOrdersPath) {
		t.Error("an order received: got a decision offered, want none")
	}

	st.routes["GET /v1/me"] = answer(200, meJSON(permReadStockOrders))
	reader := b.get(stockOrderPath(open))
	if strings.Contains(reader.body, "stockorder-goods-issue") || strings.Contains(reader.body, ui.MovementsPath+"/") || linksOf(b.get(ui.StockOrdersPath).page(t))[ui.NewStockOrderPath] {
		t.Error("a reader: got a decision, a document's link or the new order offered, want none")
	}
	st.routes["GET /v1/stock-transport-orders"] = answer(403, problemJSON(403, "identity.permission_missing"))
	status(t, "the list refused", b.get(ui.StockOrdersPath), http.StatusForbidden)
	status(t, "an order refused", b.get(stockOrderPath(uuid.New())), http.StatusForbidden)
	st.routes["GET /v1/stock-transport-orders"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such order", b.get(stockOrderPath(uuid.New())), http.StatusNotFound)
	st.routes["GET /v1/stock-transport-orders"] = rfqUnavailable
	status(t, "the list unavailable", b.get(ui.StockOrdersPath), http.StatusServiceUnavailable)
	status(t, "an order that is no id", b.get(ui.StockOrdersPath+"/x"), http.StatusNotFound)
	st.routes["GET /v1/me"] = rfqUnavailable
	for _, path := range []string{ui.StockOrdersPath, stockOrderPath(open), ui.NewStockOrderPath} {
		status(t, "who am I at "+path, b.get(path), http.StatusServiceUnavailable)
	}
}

// TestStockOrderDecisionsStubbed: a goods issue and a goods receipt are
// sent at the order's version with the form's key, naming only the items
// a batch or serial numbers were typed for (none: no body); the
// cancellation likewise without a body; the API's refusals are said on
// the order's page with what was typed kept.
func TestStockOrderDecisionsStubbed(t *testing.T) {
	t.Parallel()
	st, open, transit, _ := stockOrderStub(t, stockOrderPermissions...)
	var sent sentCall
	at := "/v1/stock-transport-orders/"
	for route, id := range map[string]uuid.UUID{":postGoodsIssue": open, ":cancel": open, ":postGoodsReceipt": transit} {
		st.routes["POST "+at+id.String()+route] = receive(&sent, 200, stockOrderJSON(t, id, "in_transit", nil))
	}
	_, b, token := stubStack(t, st)
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"3"`}, "item_no": {"1", "2"}, "batch_number": {"", " B-7 "},
			"serial_numbers_1": {""}, "serial_numbers_2": {"S1", " s2 ", "", "S3"}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	named := `{"items":[{"item_no":2,"batch_number":"B-7","serial_numbers":["S1","S2","S3"]}]}`
	for name, tc := range map[string]struct {
		id         uuid.UUID
		verb, body string
		change     url.Values
	}{
		"an issue":             {open, ui.StockOrderIssue, named, nil},
		"an issue of no batch": {open, ui.StockOrderIssue, "", url.Values{"batch_number": {"", ""}, "serial_numbers_2": {""}}},
		"an item no number":    {open, ui.StockOrderIssue, "", url.Values{"item_no": {"x", "2"}, "batch_number": {"B-1"}}},
		"a receipt":            {transit, ui.StockOrderReceipt, named, nil},
		"a cancellation":       {open, ui.StockOrderCancel, "", url.Values{"item_no": nil}},
	} {
		sent = sentCall{}
		r := b.do(http.MethodPost, stockOrderPath(tc.id)+"/"+tc.verb, form(tc.change))
		if r.status != http.StatusSeeOther || r.location() != stockOrderPath(tc.id)+"?done="+tc.verb {
			t.Fatalf("%s: got %d to %q, want the order's page saying so", name, r.status, r.location())
		}
		if want := (sentCall{`"3"`, key, tc.body}); sent != want {
			t.Errorf("%s: sent %+v, want %+v", name, sent, want)
		}
	}
	holds(t, "received", b.get(stockOrderPath(transit)+"?done="+ui.StockOrderReceipt).page(t).mainText(), "The goods receipt is posted: the order is received.")
	holds(t, "cancelled", b.get(stockOrderPath(open)+"?done="+ui.StockOrderCancel).page(t).mainText(), "The order is cancelled.")
	for code, says := range map[string]string{
		"inventory.insufficient_stock":       "does not hold enough stock",
		"inventory.batch_required":           "needs its batch",
		"inventory.serial_required":          "The serial numbers do not fit",
		"procurement.stock_transport_issued": "goods issue is posted already",
		"request.version_mismatch":           "changed since you opened the page",
	} {
		st.routes["POST "+at+open.String()+":postGoodsIssue"] = answer(409, problemJSON(409, code))
		r := b.do(http.MethodPost, stockOrderPath(open)+"/"+ui.StockOrderIssue, form(nil))
		status(t, code, r, http.StatusConflict)
		holds(t, code, r.page(t).mainText(), "The goods issue was not posted", says)
		if !strings.Contains(r.body, `value="B-7"`) || !strings.Contains(r.body, `value="S2"`) {
			t.Errorf("%s: got the batch or serial numbers typed dropped, want them kept", code)
		}
	}
	st.routes["POST "+at+transit.String()+":postGoodsReceipt"] = answer(409, problemJSON(409, "procurement.stock_transport_not_in_transit"))
	r := b.do(http.MethodPost, stockOrderPath(transit)+"/"+ui.StockOrderReceipt, form(nil))
	holds(t, "a receipt refused", r.page(t).mainText(), "The goods receipt was not posted", "The order is not in transit")
	st.routes["POST "+at+open.String()+":cancel"] = answer(409, problemJSON(409, "procurement.stock_transport_cancelled"))
	r = b.do(http.MethodPost, stockOrderPath(open)+"/"+ui.StockOrderCancel, form(nil))
	holds(t, "a cancellation refused", r.page(t).mainText(), "The order was not cancelled", "The order is cancelled and changes no more.")
	st.routes["POST "+at+open.String()+":cancel"] = rfqUnavailable
	status(t, "unavailable", b.do(http.MethodPost, stockOrderPath(open)+"/"+ui.StockOrderCancel, form(nil)), http.StatusServiceUnavailable)
	status(t, "no version", b.do(http.MethodPost, stockOrderPath(open)+"/"+ui.StockOrderCancel, form(url.Values{"if_match": {""}})), http.StatusBadRequest)
	status(t, "no id", b.do(http.MethodPost, ui.StockOrdersPath+"/x/"+ui.StockOrderCancel, form(nil)), http.StatusNotFound)
	st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "who am I", b.do(http.MethodPost, stockOrderPath(open)+"/"+ui.StockOrderCancel, form(nil)), http.StatusServiceUnavailable)
}

// TestStockOrderFormStubbed: the form of a new order for a person who
// may write them and none for another; the plants, the material and the
// storage locations looked up by their codes, what is not known said on
// its field before any write; the order sent with the form's key, a
// line left empty left out and a unit left empty the material's base
// unit; the API's refusal with what was typed kept.
func TestStockOrderFormStubbed(t *testing.T) {
	t.Parallel()
	st, _, _, _ := stockOrderStub(t, stockOrderPermissions...)
	var sent sentCall
	created := uuid.New()
	st.routes["POST /v1/stock-transport-orders"] = receive(&sent, 201, stockOrderJSON(t, created, "open", nil))
	_, b, token := stubStack(t, st)
	p := b.get(ui.NewStockOrderPath).page(t)
	holds(t, "the form", p.mainText(), "New stock transport order", "Supplying plant", "Item 1", "Item 3", "Create the order")
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "supplying_plant": {"p100"}, "receiving_plant": {"P200"},
			"item_material": {"MA1", "", ""}, "item_quantity": {"2", "", ""}, "item_unit": {"", "", ""}, "item_from_location": {"P100S", "", ""},
			"item_to_location": {"P200S", "", ""}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	for name, tc := range map[string]struct {
		change url.Values
		says   string
	}{
		"no plants":            {url.Values{"supplying_plant": {""}, "receiving_plant": {""}}, "plant"},
		"no lines":             {url.Values{"item_material": {""}, "item_quantity": {""}, "item_from_location": {""}, "item_to_location": {""}}, "New stock transport order"},
		"a line half typed":    {url.Values{"item_material": {"MA1", "MA1", ""}}, "Item 2"},
		"a quantity no number": {url.Values{"item_quantity": {"some"}}, "some"},
		"a unit no code":       {url.Values{"item_unit": {"a lot of"}}, "A LOT OF"},
		"a plant unknown":      {url.Values{"supplying_plant": {"P999"}}, "P999"},
		"a plant of two":       {url.Values{"receiving_plant": {"DUP"}}, "DUP"},
		"a material unknown":   {url.Values{"item_material": {"MA9"}}, "MA9"},
		"a location unknown":   {url.Values{"item_from_location": {"P200S"}}, "P200S"},
		"a location not there": {url.Values{"item_to_location": {"NOPE"}}, "NOPE"},
	} {
		sent = sentCall{}
		r := b.do(http.MethodPost, ui.NewStockOrderPath, form(tc.change))
		status(t, name, r, http.StatusUnprocessableEntity)
		if !strings.Contains(r.body, tc.says) || sent.key != "" {
			t.Errorf("%s: got %q sent or the form without %q, want nothing sent and what was typed kept", name, sent.body, tc.says)
		}
	}
	r := b.do(http.MethodPost, ui.NewStockOrderPath, form(nil))
	if r.status != http.StatusSeeOther || r.location() != stockOrderPath(created)+"?done=created" {
		t.Fatalf("a new order: got %d to %q, want its page saying so", r.status, r.location())
	}
	var body gen.StockTransportOrderCreate
	if err := json.Unmarshal([]byte(sent.body), &body); err != nil {
		t.Fatalf("a new order: sent %q: %v", sent.body, err)
	}
	if sent.key != key || len(body.Items) != 1 || body.Items[0].Quantity != (gen.Quantity{Value: "2", Unit: "EA"}) || body.SupplyingPlantID == uuid.Nil ||
		body.ReceivingPlantID == uuid.Nil || body.Items[0].MaterialID == uuid.Nil || body.Items[0].SupplyingStorageLocationID == uuid.Nil ||
		body.Items[0].ReceivingStorageLocationID == uuid.Nil {
		t.Errorf("a new order: sent %+v under %q, want one item of 2 EA with every id looked up, under the form's key", body, sent.key)
	}
	st.routes["POST /v1/stock-transport-orders"] = answer(422, problemJSON(422, "inventory.mixed_companies"))
	r = b.do(http.MethodPost, ui.NewStockOrderPath, form(url.Values{"item_unit": {"BOX", "", ""}}))
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The order was not created", "The two plants belong to different companies")
	if v := formValues(r.page(t).form(ui.NewStockOrderPath)); v.Get("supplying_plant") != "P100" || v.Get("item_material") != "MA1" || v.Get("idempotency_key") == key {
		t.Errorf("refused: got %v, want what was typed kept under a new key", v)
	}
	st.routes["POST /v1/stock-transport-orders"] = rfqUnavailable
	status(t, "unavailable", b.do(http.MethodPost, ui.NewStockOrderPath, form(nil)), http.StatusServiceUnavailable)
	status(t, "no key", b.do(http.MethodPost, ui.NewStockOrderPath, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadStockOrders))
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		barred := b.do(method, ui.NewStockOrderPath, form(nil))
		status(t, "barred "+method, barred, http.StatusForbidden)
		holds(t, "barred "+method, barred.page(t).mainText(), "You may not create stock transport orders")
	}
	st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "who am I", b.do(http.MethodPost, ui.NewStockOrderPath, form(nil)), http.StatusServiceUnavailable)
}
