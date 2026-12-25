package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// poSent records what a stubbed write received: its path, If-Match, key
// and body.
func poSent(into *string, status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body) // a test's request: read whole or the comparison fails
		*into = r.URL.Path + " " + r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key") + " " + string(raw)
		answer(status, body)(w, r)
	}
}

// poByHandJSON is a released order of three items: one open, one its
// receipts completed and one set delivery completed by hand.
func poByHandJSON(id, company, supplier uuid.UUID, extra string) string {
	item := func(no int, more string) string {
		return fmt.Sprintf(`{"item_no":%d,"description":"Paper","quantity":{"value":"10","unit":"EA"},"unit_price":{"amount":"12.00","currency":"EUR"},
			"account_id":%q%s}`, no, uuid.New(), more)
	}
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"document_number":"4500000001","legal_entity_id":%q,"supplier_id":%q,"currency":"EUR","order_date":"2026-03-10","payment_term_code":"NT30",
		"status":"released","total_amount":{"amount":"360.00","currency":"EUR"},"extensions":{},"items":[%s,%s,%s]%s}`, id, uuid.New(), company, supplier,
		item(1, ""), item(2, `,"delivery_completed":true`), item(3, `,"delivery_completed":true,"delivery_completed_by_hand":true`), extra)
}

// TestPurchaseOrderDeliveryCompletedStubbed: a released order's open
// item offers the indicator and one set by hand its taking off, at the
// order's version with a key, to a person who may release orders; an
// item its receipts completed, an intercompany order and a reader offer
// none; the setting is sent as the button says; the API's refusals are
// said on the order's page.
func TestPurchaseOrderDeliveryCompletedStubbed(t *testing.T) {
	t.Parallel()
	id, company, supplier := uuid.New(), uuid.New(), uuid.New()
	at := "/v1/purchase-orders/" + id.String()
	st := poStub(id, company, supplier, poByHandJSON(id, company, supplier, ""))
	var sent string
	for _, no := range []string{"1", "3"} {
		st.routes["POST "+at+"/items/"+no+":setDeliveryCompleted"] = poSent(&sent, 200, poByHandJSON(id, company, supplier, ""))
	}
	_, b, token := stubStack(t, st)
	oid := id.String()
	p := b.get(purchaseOrderPath(id)).page(t)
	holds(t, "the items", p.mainText(), "Set completed", "Delivered completely", "Completed by hand", "Take off")
	for no, want := range map[int32]string{1: "true", 3: "false"} {
		f := p.form(ui.PurchaseOrderItemDeliveryPath(oid, no))
		if f == nil || field(f, "if_match") != `"3"` || field(f, "idempotency_key") == "" || field(f, ui.FieldDeliveryCompleted) != want {
			t.Errorf("item %d: got no form at the order's version with a key setting %s", no, want)
		}
	}
	if strings.Contains(p.raw, ui.PurchaseOrderItemDeliveryPath(oid, 2)) {
		t.Error("an item its receipts completed: got the indicator offered, want none")
	}
	key := uuid.NewString()
	form := func(set string) url.Values {
		return url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {key}, ui.FieldDeliveryCompleted: {set}}
	}
	for no, tc := range map[int32]struct{ set, body, done, says string }{
		1: {"true", `{"delivery_completed":true}`, poDeliverySet, "The item is set delivery completed"},
		3: {"false", `{"delivery_completed":false}`, poDeliveryOff, "The delivery-completed setting is taken off the item."},
	} {
		r := b.do(http.MethodPost, ui.PurchaseOrderItemDeliveryPath(oid, no), form(tc.set))
		if r.status != http.StatusSeeOther || r.location() != purchaseOrderPath(id)+"?done="+tc.done {
			t.Fatalf("item %d: got %d to %q, want the order's page saying %s", no, r.status, r.location(), tc.done)
		}
		if want := fmt.Sprintf(`%s/items/%d:setDeliveryCompleted "3" %s %s`, at, no, key, tc.body); sent != want {
			t.Errorf("item %d: sent %q, want %q", no, sent, want)
		}
		holds(t, "done", b.follow(r.location()).page(t).mainText(), tc.says)
	}
	for code, says := range map[string]string{
		"procurement.delivery_completed_unchanged":    "The item has this setting already",
		"procurement.intercompany_delivery_completed": "not set on an intercompany order",
		"request.version_mismatch":                    "changed since you opened the page",
	} {
		st.routes["POST "+at+"/items/1:setDeliveryCompleted"] = answer(409, problemJSON(409, code))
		r := b.do(http.MethodPost, ui.PurchaseOrderItemDeliveryPath(oid, 1), form("true"))
		status(t, code, r, http.StatusConflict)
		holds(t, code, r.page(t).mainText(), "The delivery-completed indicator was not changed", says)
	}
	st.routes["POST "+at+"/items/1:setDeliveryCompleted"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, ui.PurchaseOrderItemDeliveryPath(oid, 1), form("true")), http.StatusServiceUnavailable)
	for name, path := range map[string]string{"no order": ui.PurchaseOrdersPath + "/x/items/1/" + ui.PODeliveryCompleted,
		"no item": purchaseOrderPath(id) + "/items/x/" + ui.PODeliveryCompleted, "item zero": purchaseOrderPath(id) + "/items/0/" + ui.PODeliveryCompleted} {
		status(t, name, b.do(http.MethodPost, path, form("true")), http.StatusNotFound)
	}
	status(t, "no version", b.do(http.MethodPost, ui.PurchaseOrderItemDeliveryPath(oid, 1), url.Values{"csrf_token": {token}, "idempotency_key": {key}}),
		http.StatusBadRequest)

	st.routes["GET "+at] = answer(200, poByHandJSON(id, company, supplier, fmt.Sprintf(`,"supplying_plant_id":%q`, uuid.New())))
	if body := b.get(purchaseOrderPath(id)).body; strings.Contains(body, ui.PODeliveryCompleted) || !strings.Contains(body, "Completed by hand") {
		t.Error("an intercompany order: got the indicator offered or the setting not shown")
	}
	st.routes["GET "+at] = answer(200, poByHandJSON(id, company, supplier, ""))
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadOrders))
	if strings.Contains(b.get(purchaseOrderPath(id)).body, ui.PODeliveryCompleted) {
		t.Error("a reader: got the indicator offered, want none")
	}
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I", b.do(http.MethodPost, ui.PurchaseOrderItemDeliveryPath(oid, 1), form("true")), http.StatusServiceUnavailable)
}

// stubClearingsJSON is a page of GR/IR clearings with a next page: one
// pending of two items, one posted with its entry and comment, and one
// of a status the workspace does not know without items; without a
// request, one clearing as a create answers it.
func stubClearingsJSON(order, request uuid.UUID) string {
	c := func(status, items, extra string) string {
		return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
			"purchase_order_id":%q,"purchase_order_number":"4500000001","legal_entity_id":%q,"status":%q,"reason":"Delivered short","posting_date":"2026-03-20",
			"offset_account":{"id":%q,"number":"590000","name":"Price differences"},"items":[%s],"total":{"amount":"-58.00","currency":"EUR"},
			"approval_request_id":%q%s}`, uuid.New(), uuid.New(), order, uuid.New(), status, uuid.New(), items, request, extra)
	}
	item := func(no int, qty, amount string) string {
		return fmt.Sprintf(`{"po_item_no":%d,"description":"Paper","quantity":{"value":%q,"unit":"EA"},"amount":{"amount":%q,"currency":"EUR"},
			"offset_account":{"id":%q,"number":"590000","name":"Price differences"}}`, no, qty, amount, uuid.New())
	}
	if request == uuid.Nil {
		return c("pending", item(1, "-4", "-48.00"), "")
	}
	return `{"items":[` + c("pending", item(1, "-4", "-48.00")+","+item(2, "-1", "-10.00"), "") + `,` +
		c("posted", item(1, "2", "24.00"), fmt.Sprintf(`,"journal_entry":{"id":%q,"fiscal_year":2026,"document_number":"5000000007"},"decision_comment":"Agreed"`,
			uuid.New())) + `,` + c("held", "", "") + `],"next_page_token":"c2"}`
}

// TestPurchaseOrderClearingsStubbed: a closed order's page links its
// GR/IR clearings; the page lists them as the API answers them, every
// amount the API's, with the form that proposes one for a person who may
// on a closed order and for no other; a reason, a date and item numbers
// that are none are said before any call; the clearing is sent with the
// form's key; the API's refusals are said with what was typed kept.
func TestPurchaseOrderClearingsStubbed(t *testing.T) {
	t.Parallel()
	id, company, supplier, request := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	at := "/v1/purchase-orders/" + id.String()
	st := poStub(id, company, supplier, poJSON(id, company, supplier, "closed", `,"valuation":"gr_ir"`))
	st.routes["GET /v1/me"] = answer(200, meJSON(append([]string{permClearGRIR}, poAllPermissions...)...))
	st.routes["GET "+at+"/gr-ir-clearings"] = answer(200, stubClearingsJSON(id, request))
	var sent string
	st.routes["POST "+at+"/gr-ir-clearings"] = poSent(&sent, 201, stubClearingsJSON(id, uuid.Nil))
	_, b, token := stubStack(t, st)
	path := ui.PurchaseOrderClearingsPath(id.String())
	if !linksOf(b.get(purchaseOrderPath(id)).page(t))[path] {
		t.Error("a closed order valued through GR/IR: its clearings are not linked")
	}
	p := b.get(path + "?page=c1&done=proposed").page(t)
	holds(t, "the clearings", p.mainText(), "GR/IR clearings 4500000001 Closed", "The clearing is proposed and waits for its approval.",
		"2026-10-22 Pending approval 2026-03-20 1 (4) EA (48.00) EUR 590000 Price differences (58.00) EUR None Delivered short – Open the approval request",
		"2026-10-22 Pending approval 2026-03-20 2 (1) EA (10.00) EUR 590000 Price differences (58.00) EUR",
		"2026-10-22 Posted 2026-03-20 1 2 EA 24.00 EUR 590000 Price differences (58.00) EUR 5000000007 Delivered short Agreed",
		"2026-10-22 held 2026-03-20 – – – None (58.00) EUR", "Propose a clearing")
	links := linksOf(p)
	for _, want := range []string{ui.ApprovalsPath + "/" + request.String(), path + "?page=c2", purchaseOrderPath(id)} {
		if !links[want] {
			t.Errorf("link %q: not on the clearings' page: %v", want, links)
		}
	}
	var asked bool
	for _, q := range st.queries {
		asked = asked || q.Get("page_token") == "c1" && q.Get("order_by") == "created_at desc"
	}
	if !asked {
		t.Errorf("the list asked: got %v, want page c1, the newest first", st.queries)
	}
	if v := formValues(p.form(path)); v.Get("idempotency_key") == "" {
		t.Errorf("the form: got %v, want a key", v)
	}
	key := uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "comment": {" Delivered short "}, "posting_date": {"2026-03-20"}, "po_item_nos": {"1, 2"}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	for name, tc := range map[string]struct {
		change url.Values
		says   string
	}{
		"no reason":         {url.Values{"comment": {" "}}, "Enter the reason."},
		"no date":           {url.Values{"posting_date": {"next week"}}, "date"},
		"an item no number": {url.Values{"po_item_nos": {"1, two"}}, "Enter item numbers as digits"},
		"item zero":         {url.Values{"po_item_nos": {"0"}}, "Enter item numbers as digits"},
	} {
		sent = ""
		r := b.do(http.MethodPost, path, form(tc.change))
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), tc.says)
		if sent != "" {
			t.Errorf("%s: got %q sent, want nothing", name, sent)
		}
	}
	r := b.do(http.MethodPost, path, form(nil))
	if r.status != http.StatusSeeOther || r.location() != path+"?done=proposed" {
		t.Fatalf("the clearing: got %d to %q, want its page saying so", r.status, r.location())
	}
	if want := at + `/gr-ir-clearings  ` + key + ` {"reason":"Delivered short","posting_date":"2026-03-20","po_item_nos":[1,2]}`; sent != want {
		t.Errorf("the clearing: sent %q, want %q", sent, want)
	}
	if b.do(http.MethodPost, path, form(url.Values{"po_item_nos": {""}})); !strings.HasSuffix(sent, `{"reason":"Delivered short","posting_date":"2026-03-20"}`) {
		t.Errorf("every open position: sent %q, want no items named", sent)
	}
	for code, says := range map[string]string{
		"procurement.nothing_to_clear":       "no open GR/IR position to clear",
		"procurement.gr_ir_clearing_pending": "waits for its approval already",
		"procurement.invalid_item_no":        "An item named has no open position",
		"ledger.no_price_difference_account": "no price difference account",
		"procurement.invalid_status":         "The clearing was not proposed",
	} {
		st.routes["POST "+at+"/gr-ir-clearings"] = answer(409, problemJSON(409, code))
		r := b.do(http.MethodPost, path, form(nil))
		status(t, code, r, http.StatusConflict)
		holds(t, code, r.page(t).mainText(), "The clearing was not proposed", says)
		if v := formValues(r.page(t).form(path)); !strings.Contains(r.body, "Delivered short </textarea>") || v.Get("po_item_nos") != "1, 2" ||
			v.Get("posting_date") != "2026-03-20" || v.Get("idempotency_key") == key || v.Get("idempotency_key") == "" {
			t.Errorf("%s: got %v, want what was typed kept under a new key", code, v)
		}
	}
	st.routes["POST "+at+"/gr-ir-clearings"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
	status(t, "no key", b.do(http.MethodPost, path, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		status(t, "no order "+method, b.do(method, ui.PurchaseOrdersPath+"/x/"+ui.POClearingsVerb, form(nil)), http.StatusNotFound)
	}

	st.routes["GET "+at+"/gr-ir-clearings"] = answer(403, problemJSON(403, "identity.permission_missing"))
	refused := b.get(path)
	status(t, "the list refused", refused, http.StatusForbidden)
	holds(t, "the list refused", refused.page(t).mainText(), "GR/IR clearings", "Propose a clearing")
	st.routes["GET "+at+"/gr-ir-clearings"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the list unavailable", b.get(path), http.StatusServiceUnavailable)
	st.routes["GET "+at+"/gr-ir-clearings"] = answer(200, `{"items":[]}`)
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadOrders))
	none := b.get(path).page(t)
	holds(t, "a reader", none.mainText(), "No clearing was proposed for this order.")
	if strings.Contains(none.raw, "po-clearing-button") {
		t.Error("a reader: got the form, want none")
	}
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadOrders, permClearGRIR))
	st.routes["GET "+at] = answer(200, poJSON(id, company, supplier, "released", `,"valuation":"gr_ir"`))
	if strings.Contains(b.get(path).body, "po-clearing-button") || linksOf(b.get(purchaseOrderPath(id)).page(t))[path] {
		t.Error("an order not closed: got the form or the link, want neither")
	}
	st.routes["GET "+at] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such order", b.get(path), http.StatusNotFound)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, reading", b.get(path), http.StatusServiceUnavailable)
	status(t, "who am I, writing", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
}
