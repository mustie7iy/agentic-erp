package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// poJSON is a purchase order of two items in the status, with further
// fields (extra: a leading comma each).
func poJSON(id, company, supplier uuid.UUID, status, extra string) string {
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"document_number":"4500000001","legal_entity_id":%q,"supplier_id":%q,"currency":"EUR","order_date":"2026-03-10","payment_term_code":"NT30",
		"status":%q,"total_amount":{"amount":"135.00","currency":"EUR"},"extensions":{},
		"items":[{"item_no":1,"description":"Paper","quantity":{"value":"10","unit":"EA"},"unit_price":{"amount":"12.00","currency":"EUR"},"account_id":%q,
			"tax_code":"V1","received_quantity":{"value":"4","unit":"EA"},"open_quantity":{"value":"6","unit":"EA"}},
			{"description":"Toner","quantity":{"value":"5","unit":"KG"},"unit_price":{"amount":"3.00","currency":"EUR"},"price_unit":100,"account_id":%q,
			"delivery_date":"2026-04-01","plant_code":"P100","storage_location_code":"S001","delivery_completed":true}]%s}`,
		id, uuid.New(), company, supplier, status, uuid.New(), uuid.New(), extra)
}

// poExpanded names an order's supplier, as the API's expansion does.
func poExpanded(supplier uuid.UUID) string {
	return fmt.Sprintf(`,"expanded":{"supplier":{"id":%q,"number":"S0001","name":"Tyrell","country_code":"AE","status":"active"}}`, supplier)
}

// stubReceiptsJSON is a page of goods movements with a next page: a
// receipt of the order's first item together with another order's, and
// its reversal.
func stubReceiptsJSON(order uuid.UUID, receipt uuid.UUID) string {
	gr := func(id uuid.UUID, number, movement, items string) string {
		return fmt.Sprintf(`{"id":%q,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"document_number":%q,"legal_entity_id":%q,"movement_type":%q,
			"document_date":"2026-03-12","posting_date":"2026-03-12","items":[%s]}`, id, uuid.New(), number, uuid.New(), movement, items)
	}
	item := func(po uuid.UUID, qty string) string {
		return fmt.Sprintf(`{"purchase_order_id":%q,"po_item_no":1,"quantity":{"value":%q,"unit":"EA"},"serial_numbers":[]}`, po, qty)
	}
	return `{"items":[` + gr(receipt, "5000000002", "102", item(order, "1")) + `,` +
		gr(uuid.New(), "5000000001", "101", item(order, "5")+","+item(uuid.New(), "99")) + `],"next_page_token":"r2"}`
}

// stubDownPaymentsJSON is a page of down payment requests with a next
// page: an open one, and one of a status the workspace does not know.
func stubDownPaymentsJSON(order uuid.UUID) string {
	dp := func(number, status, extra string) string {
		return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","document_number":%q,
			"legal_entity_id":%q,"supplier_id":%q,"purchase_order_id":%q,"amount":{"amount":"50.00","currency":"EUR"},
			"tax_amount":{"amount":"0.00","currency":"EUR"},"due_date":"2026-03-20","status":%q%s}`, uuid.New(), uuid.New(), number, uuid.New(), uuid.New(), order,
			status, extra)
	}
	return `{"items":[` + dp("DP-1", "open", `,"reference":"Advance"`) + `,` + dp("DP-2", "held", "") + `],"next_page_token":"d2"}`
}

// stubOrderChangesJSON is a page of an order's changes: one applied as
// revision 2, and one of a status the workspace does not know.
func stubOrderChangesJSON(order, change uuid.UUID) string {
	c := func(id uuid.UUID, status, extra string) string {
		return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-23T10:00:00Z","created_by":%q,"updated_at":"2026-10-23T10:00:00Z","purchase_order_id":%q,
			"status":%q,"reason":"More paper","base_revision":1,"order_date":"2026-03-10","payment_term_code":"NT30",
			"items":[{"description":"Paper","quantity":{"value":"12","unit":"EA"},"unit_price":{"amount":"12.00","currency":"EUR"},"account_id":%q}],
			"total_before":{"amount":"135.00","currency":"EUR"},"total_after":{"amount":"159.00","currency":"EUR"}%s}`, id, uuid.New(), order, status, uuid.New(),
			extra)
	}
	return `{"items":[` + c(change, "applied", `,"revision":2`) + `,` + c(uuid.New(), "expired", "") + `]}`
}

// stubOrderInvoicesJSON is a page of the order's invoices with a next
// page: one with a line that names the order's item, a line of another
// order and a line of no order item, and one without lines of the order.
func stubOrderInvoicesJSON(order, invoice uuid.UUID) string {
	inv := func(id uuid.UUID, number, status, items string) string {
		return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
			"document_number":%q,"legal_entity_id":%q,"supplier_id":%q,"supplier_reference":"INV-7","invoice_date":"2026-03-15",
			"gross_amount":{"amount":"36.00","currency":"EUR"},"tax_amount":{"amount":"0.00","currency":"EUR"},"purchase_order_id":%q,"status":%q,
			"source":"manual","items":[%s],"extensions":{},"documentary_warnings":[]}`, id, uuid.New(), number, uuid.New(), uuid.New(), order, status, items)
	}
	line := func(extra string) string {
		return `{"quantity":{"value":"3","unit":"EA"},"amount":{"amount":"36.00","currency":"EUR"}` + extra + `}`
	}
	return `{"items":[` + inv(invoice, "SI100001", "posted", line(`,"po_item_no":1`)+","+line(fmt.Sprintf(`,"po_item_no":1,"purchase_order_id":%q`, uuid.New()))+
		","+line("")) + `,` + inv(uuid.New(), "SI100002", "in_review", line("")) + `],"next_page_token":"i2"}`
}

// stubPositionsJSON is the GR/IR position of the order's first item.
func stubPositionsJSON(company, order uuid.UUID) string {
	q := func(v string) string { return fmt.Sprintf(`{"value":%q,"unit":"EA"}`, v) }
	m := moneyJSON("-12.00")
	return fmt.Sprintf(`{"items":[{"legal_entity_id":%q,"purchase_order_id":%q,"po_item_no":1,"account_id":%q,"account_number":"219000",
		"account_name":"GR/IR clearing","received_quantity":%s,"invoiced_quantity":%s,"cleared_quantity":%s,"migrated_quantity":%s,"balance":%s,"balance_lc":%s,
		"balance_gc":%s,"last_posting_date":"2026-03-15"}]}`, company, order, uuid.New(), q("4"), q("3"), q("0"), q("0"), m, m, m)
}

// poForm is the form an order's page posts to the verb, nil when it
// offers none.
func poForm(p page, id uuid.UUID, verb string) *html.Node {
	return offeredForm(p, purchaseOrderPath(id)+"/"+verb)
}

// linksOf are the addresses the page's main part links to.
func linksOf(p page) map[string]bool {
	links := map[string]bool{}
	walk(p.all("main", "")[0], func(n *html.Node) {
		if n.Data == "a" {
			links[attrOf(n, "href")] = true
		}
	})
	return links
}

// poAllPermissions are the permissions of a buyer who may do everything
// the order's pages offer.
var poAllPermissions = []string{permReadOrders, permCreateOrders, permReleaseOrders, permPostReceipts, permReadReceipts, permReadInvoices, permReadEntries,
	permReadSuppliers, permReadCompanies, permReadApprovals, permReadRequisitions, permReadContracts}

// poStub answers an order's pages: the order released, through GR/IR,
// with everything, its lists each with a next page.
func poStub(id, company, supplier uuid.UUID, order string) *stubbed {
	at := "/v1/purchase-orders/" + id.String()
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                    answer(200, meJSON(poAllPermissions...)),
		"GET /v1/principal-names":       answer(500, problemJSON(500, "platform.internal")),
		"GET /v1/legal-entities":        answer(200, stubCompanyJSON(company)),
		"GET " + at:                     answer(200, order),
		"GET " + at + "/changes":        answer(200, stubOrderChangesJSON(id, uuid.New())),
		"GET /v1/goods-receipts":        answer(200, stubReceiptsJSON(id, uuid.New())),
		"GET /v1/down-payment-requests": answer(200, stubDownPaymentsJSON(id)),
		"GET /v1/supplier-invoices":     answer(200, stubOrderInvoicesJSON(id, uuid.New())),
		"GET /v1/gr-ir-balances":        answer(200, stubPositionsJSON(company, id)),
	}}
}

// TestPurchaseOrdersStubbed: the list from a stub behind the real
// sign-in: a page with a next page, a status the workspace does not
// know, a supplier named by the expansion and one that is not, the
// filters sent as the API takes them and refused before it when they are
// none; the new order offered only to a person who may create one.
func TestPurchaseOrdersStubbed(t *testing.T) {
	id, other, company, supplier := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permReadOrders, permCreateOrders, permReadCompanies)),
		"GET /v1/legal-entities": answer(200, stubCompanyJSON(company)),
		"GET /v1/purchase-orders": answer(200, `{"items":[`+poJSON(id, company, supplier, "archived", poExpanded(supplier))+`,`+
			poJSON(other, uuid.New(), supplier, "released", "")+`],"next_page_token":"p2"}`),
	}}
	_, b, _ := stubStack(t, st)
	query := "status=archived&legal_entity_id=" + company.String() + "&document_number=+45+&order_date_from=2026-01-01&order_date_to=2026-12-31&page=p1"
	l := b.get("/purchasing/orders?" + query).page(t)
	holds(t, "the list", l.mainText(), "4500000001 Tyrell (S0001) Acme FZE 2026-03-10 archived 135.00 EUR", "4500000001 – – 2026-03-10 Released",
		"New purchase order")
	if more := nextPageOf(l, 0); !strings.Contains(more, "page=p2") || !strings.Contains(more, "status=archived") {
		t.Errorf("next page: got %q, want the next token and the filters kept", more)
	}
	if !linksOf(l)[purchaseOrderPath(id)] || !linksOf(l)[ui.NewPurchaseOrderPath] {
		t.Errorf("the list's links: got %v, want the order's page and the new order's form", linksOf(l))
	}
	sent := st.queries[len(st.queries)-1]
	for key, want := range map[string]string{"status": "archived", "legal_entity_id": company.String(), "document_number": "45", "order_date_from": "2026-01-01",
		"order_date_to": "2026-12-31", "page_token": "p1", "order_by": "order_date desc", "expand": "supplier", "page_size": "25"} {
		if got := sent.Get(key); got != want {
			t.Errorf("the list's %s: got %q, want %q", key, got, want)
		}
	}
	asked := len(st.queries)
	for path, want := range map[string]string{"/purchasing/orders?order_date_from=tomorrow": "Enter a date as year-month-day",
		"/purchasing/orders?order_date_to=31.12.2026": "Enter a date as year-month-day", "/purchasing/orders?legal_entity_id=x": "A filter in the address is not valid"} {
		r := b.get(path)
		status(t, path, r, http.StatusBadRequest)
		holds(t, path, r.page(t).mainText(), want)
	}
	if got := len(st.queries) - asked; got != 6 { // who the person is and the companies, for each page
		t.Errorf("filters that are not valid: %d calls, want none of the list", got)
	}
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadOrders))
	st.routes["GET /v1/purchase-orders"] = answer(200, `{"items":[]}`)
	r := b.get("/purchasing/orders").page(t)
	holds(t, "a reader's empty list", r.mainText(), "No purchase orders match")
	if strings.Contains(r.mainText(), "New purchase order") {
		t.Error("a reader: a new order is offered")
	}
	st.routes["GET /v1/purchase-orders"] = answer(403, problemJSON(403, "identity.permission_missing"))
	refused := b.get("/purchasing/orders")
	status(t, "the list refused", refused, http.StatusForbidden)
	holds(t, "the list refused", refused.page(t).mainText(), "identity.permission_missing")
}

// TestPurchaseOrderStubbed: an order's page from a stub: everything the
// API answers, shown as it answers it; each list a page at its own
// token; the pages it leads to and the decisions it offers by its status
// and the person's permissions, and none to a reader.
func TestPurchaseOrderStubbed(t *testing.T) {
	id, company, supplier, requisition, contract, request, plant := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	full := poExpanded(supplier) + fmt.Sprintf(`,"revision":2,"valuation":"gr_ir","delivery_completed":true,"requisition_id":%q,"contract_id":%q,
		"release_request_id":%q,"supplying_plant_id":%q,"supplying_plant_code":"P900","supplying_plant_name":"Hamburg","supplying_company_code":"1000",
		"issue_document_number":"4900000001","issue_date":"2026-03-11"`, requisition, contract, request, plant)
	st := poStub(id, company, supplier, poJSON(id, company, supplier, "released", full))
	_, b, _ := stubStack(t, st)
	path := purchaseOrderPath(id)
	p := b.get(path + "?done=release&receipts_page=r1&down_page=d1").page(t)
	holds(t, "the order", p.mainText(), "Purchase order 4500000001 Released", "The order is released.", "Supplier Tyrell (S0001)", "Order date 2026-03-10",
		"Total 135.00 EUR", "Payment terms NT30", "Revision 2", "Through GR/IR", "Delivered completely", "Open the requisition", "Open the contract",
		"Open the approval request", "Supplying plant P900 Hamburg", "Supplying company 1000", "Goods issue 4900000001", "2026-03-11", "Created by Unknown",
		"1 Paper 10 EA 12.00 EUR 1 V1 – –", "2 Toner 5 KG 3.00 EUR 100 None 2026-04-01 P100 S001", "5000000002 2026-03-12 102 1 1 EA",
		"5000000001 2026-03-12 101 1 5 EA", "DP-1 Open 50.00 EUR 2026-03-20 Advance", "DP-2 held 50.00 EUR 2026-03-20",
		"2026-10-23 Applied More paper 1 2 135.00 EUR 159.00 EUR", "2026-10-23 expired More paper 1 – 135.00 EUR 159.00 EUR", "Show all changes",
		"Close the order", "Cancel the order")
	if strings.Contains(p.mainText(), "99 EA") {
		t.Error("the order's receipts: hold another order's item")
	}
	oid := id.String()
	links := linksOf(p)
	for _, want := range []string{ui.SuppliersPath + "/" + supplier.String(), ui.RequisitionPath(requisition.String()), ui.ContractPath(contract.String()),
		ui.ApprovalsPath + "/" + request.String(), ui.PurchaseOrderMatchPath(oid), ui.PurchaseOrderMatchPath(oid) + "#" + ui.POInvoicesAnchor,
		ui.PurchaseOrderDocumentPath(oid), ui.PurchaseOrderChangesPath(oid), ui.NewPurchaseOrderChangePath(oid), ui.NewGoodsReceiptFor(oid),
		ui.ReturnGoodsReceiptFor(oid), path + "?down_page=d1&receipts_page=r2", path + "?down_page=d2&receipts_page=r1"} {
		if !links[want] {
			t.Errorf("link %q: not on the order's page: %v", want, links)
		}
	}
	if links[ui.PurchaseOrderEditPath(oid)] {
		t.Error("a released order: its form is offered")
	}
	tokens := map[string]bool{}
	for _, q := range st.queries {
		tokens[q.Get("page_token")] = true
	}
	if !tokens["r1"] || !tokens["d1"] {
		t.Errorf("the pages asked: got %v, want r1 and d1", tokens)
	}
	if f := poForm(p, id, ui.POClose); f == nil || field(f, "if_match") != `"3"` || field(f, "idempotency_key") == "" {
		t.Error("a released order: its closing is not offered at its version with a key")
	}
	if poForm(p, id, ui.POCancel) == nil || poForm(p, id, ui.PORelease) != nil {
		t.Error("a released order: want its cancellation offered, not its release")
	}

	for name, tc := range map[string]struct {
		status      string
		permissions []string
		forms       []string
		links       []string
	}{
		"a draft":                  {"draft", poAllPermissions, []string{ui.PORelease, ui.POCancel}, []string{ui.PurchaseOrderEditPath(oid)}},
		"a draft, release alone":   {"draft", []string{permReadOrders, permReleaseOrders}, []string{ui.PORelease}, nil},
		"waiting for its approval": {"pending_approval", poAllPermissions, []string{ui.POCancel}, nil},
		"closed":                   {"closed", poAllPermissions, nil, []string{ui.PurchaseOrderDocumentPath(oid)}},
		"cancelled":                {"cancelled", poAllPermissions, nil, nil},
		"a reader, released":       {"released", []string{permReadOrders}, nil, []string{ui.PurchaseOrderDocumentPath(oid)}},
	} {
		t.Run(name, func(t *testing.T) {
			st := poStub(id, company, supplier, poJSON(id, company, supplier, tc.status, poExpanded(supplier)+fmt.Sprintf(`,"requisition_id":%q,"contract_id":%q,
				"release_request_id":%q`, requisition, contract, request)))
			st.routes["GET /v1/me"] = answer(200, meJSON(tc.permissions...))
			_, b, _ := stubStack(t, st)
			p := b.get(path).page(t)
			for _, verb := range []string{ui.PORelease, ui.POClose, ui.POCancel} {
				if got, want := poForm(p, id, verb) != nil, strings.Contains(strings.Join(tc.forms, " "), verb); got != want {
					t.Errorf("%s offered: got %v, want %v", verb, got, want)
				}
			}
			links := linksOf(p)
			optional := []string{ui.PurchaseOrderEditPath(oid), ui.PurchaseOrderDocumentPath(oid), ui.NewPurchaseOrderChangePath(oid), ui.NewGoodsReceiptFor(oid),
				ui.ReturnGoodsReceiptFor(oid)}
			for _, l := range optional {
				if got, want := links[l], strings.Contains(strings.Join(tc.links, " "), l); got != want {
					t.Errorf("link %s: got %v, want %v", l, got, want)
				}
			}
			if len(tc.permissions) > 2 {
				return
			}
			for _, barred := range []string{ui.SuppliersPath + "/" + supplier.String(), ui.RequisitionPath(requisition.String()),
				ui.ContractPath(contract.String()), ui.ApprovalsPath + "/" + request.String(), ui.PurchaseOrderMatchPath(oid) + "#" + ui.POInvoicesAnchor} {
				if links[barred] {
					t.Errorf("link %s: offered without its permission", barred)
				}
			}
			for _, section := range []string{"Goods receipts and returns", "Down payment requests"} {
				if strings.Contains(p.mainText(), section) {
					t.Errorf("%s: shown to a person who may not read it", section)
				}
			}
			for _, q := range st.queries {
				if q.Has("purchase_order_id") {
					t.Errorf("a list the person may not read was asked for: %v", q)
				}
			}
		})
	}
}

// TestPurchaseOrderRefusedInPlace: a list of an order's page or of its
// match the API refuses is said in its place, the rest of the page
// shown.
func TestPurchaseOrderRefusedInPlace(t *testing.T) {
	id, company, supplier := uuid.New(), uuid.New(), uuid.New()
	st := poStub(id, company, supplier, poJSON(id, company, supplier, "released", `,"valuation":"gr_ir"`))
	refused := answer(403, problemJSON(403, "identity.permission_missing"))
	for _, route := range []string{"GET /v1/goods-receipts", "GET /v1/down-payment-requests", "GET /v1/purchase-orders/" + id.String() + "/changes",
		"GET /v1/supplier-invoices", "GET /v1/gr-ir-balances"} {
		st.routes[route] = refused
	}
	_, b, _ := stubStack(t, st)
	for path, ids := range map[string][]string{purchaseOrderPath(id): {"receipts-refusal", "down-refusal", "changes-refusal"},
		ui.PurchaseOrderMatchPath(id.String()): {"positions-refusal", "receipts-refusal", "invoices-refusal"}} {
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		p := r.page(t)
		holds(t, path, p.mainText(), "4500000001", "Paper", "identity.permission_missing")
		for _, want := range ids {
			found := false
			walk(p.doc, func(n *html.Node) { found = found || attrOf(n, "id") == want+"-title" })
			if !found {
				t.Errorf("%s: no refusal %q in its place", path, want)
			}
		}
	}
}

// TestPurchaseOrderDecisionsStubbed: a closing or a cancellation whose
// box is not ticked stays on the page and is not sent; sent, a decision
// carries the order's version and the form's key and no body, and the
// page says it is done, a release that waits for its approval saying
// that; refused, the page says why in the screen's words; a form that is
// not the page's is refused before the API.
func TestPurchaseOrderDecisionsStubbed(t *testing.T) {
	id, company, supplier := uuid.New(), uuid.New(), uuid.New()
	var mu sync.Mutex
	var got []string
	record := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			got = append(got, r.URL.Path+" "+r.Header.Get("If-Match")+" "+r.Header.Get("Idempotency-Key"))
			mu.Unlock()
			answer(status, body)(w, r)
		}
	}
	at := "/v1/purchase-orders/" + id.String()
	st := poStub(id, company, supplier, poJSON(id, company, supplier, "released", ""))
	st.routes["POST "+at+":release"] = record(200, poJSON(id, company, supplier, "pending_approval", ""))
	st.routes["POST "+at+":close"] = record(200, poJSON(id, company, supplier, "closed", ""))
	st.routes["POST "+at+":cancel"] = record(409, problemJSON(409, "procurement.order_received"))
	_, b, token := stubStack(t, st)
	key := uuid.NewString()
	form := func(confirm string) url.Values {
		return url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {key}, ui.FieldPOConfirm: {confirm}}
	}
	path := purchaseOrderPath(id)
	for _, verb := range []string{ui.POClose, ui.POCancel} {
		r := b.do(http.MethodPost, path+"/"+verb, form(""))
		status(t, verb+" without its box", r, http.StatusUnprocessableEntity)
		kept := poForm(r.page(t), id, verb)
		if kept == nil || !strings.Contains(text(kept), "Tick the box to confirm.") {
			t.Errorf("%s without its box: its form does not say so", verb)
		}
	}
	if len(got) != 0 {
		t.Errorf("decisions without their box: sent %v", got)
	}
	for verb, done := range map[string]string{ui.POClose: ui.POClose, ui.PORelease: poWaits} {
		got = nil
		r := b.do(http.MethodPost, path+"/"+verb, form("true"))
		if r.status != http.StatusSeeOther || r.location() != path+"?done="+done {
			t.Errorf("%s: got %d to %q, want the order's page saying %s", verb, r.status, r.location(), done)
		}
		if want := at + ":" + verb + ` "3" ` + key; len(got) != 1 || got[0] != want {
			t.Errorf("%s: sent %v, want %q", verb, got, want)
		}
	}
	holds(t, "a release that waits", b.get(path+"?done="+poWaits).page(t).mainText(), "The order waits for the approval of its release.")
	st.routes["POST "+at+":release"] = record(200, poJSON(id, company, supplier, "released", ""))
	if r := b.do(http.MethodPost, path+"/release", form("")); r.location() != path+"?done=release" {
		t.Errorf("a release: got %d to %q, want the order's page saying it is released", r.status, r.location())
	}
	r := b.do(http.MethodPost, path+"/cancel", form("true"))
	status(t, "a cancellation refused", r, http.StatusConflict)
	holds(t, "a cancellation refused", r.page(t).mainText(), "The decision was refused", "Goods were received against this order", "procurement.order_received")
	st.routes["POST "+at+":close"] = answer(412, problemJSON(412, "request.version_mismatch"))
	r = b.do(http.MethodPost, path+"/close", form("true"))
	status(t, "a closing of an older version", r, http.StatusPreconditionFailed)
	holds(t, "a closing of an older version", r.page(t).mainText(), "changed since you opened the page")
	for name, values := range map[string]url.Values{
		"no version": {"csrf_token": {token}, "idempotency_key": {key}},
		"no key":     {"csrf_token": {token}, "if_match": {`"3"`}},
	} {
		if r := b.do(http.MethodPost, path+"/release", values); r.status != http.StatusBadRequest {
			t.Errorf("a form with %s: got %d, want 400", name, r.status)
		}
	}
}

// TestPurchaseOrderMatchStubbed: the match shows each item's figures as
// the API answers them and computes none: an item with a GR/IR position
// its invoiced quantity and balance, one without the dash; the invoices'
// lines that name the order's items, and an invoice without one alone;
// no position is asked for an order not valued through GR/IR or a
// person who may not read ledger entries, and no list for a reader.
func TestPurchaseOrderMatchStubbed(t *testing.T) {
	id, company, supplier, invoice := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := poStub(id, company, supplier, poJSON(id, company, supplier, "released", `,"valuation":"gr_ir"`))
	st.routes["GET /v1/supplier-invoices"] = answer(200, stubOrderInvoicesJSON(id, invoice))
	_, b, _ := stubStack(t, st)
	path := ui.PurchaseOrderMatchPath(id.String())
	p := b.get(path + "?receipts_page=r1&invoices_page=i1").page(t)
	holds(t, "the match", p.mainText(), "Ordered, received, invoiced 4500000001 Released", "1 Paper 10 EA 4 EA 6 EA 3 EA (12.00) EUR –",
		"2 Toner 5 KG – – – – Delivered completely", "5000000001 2026-03-12 101 1 5 EA", "SI100001 INV-7 2026-03-15 Posted 1 3 EA 36.00 EUR",
		"SI100002 INV-7 2026-03-15 in_review – – –")
	if n := strings.Count(p.mainText(), "SI100001"); n != 1 {
		t.Errorf("the invoice's lines: %d rows, want the one that names the order's item", n)
	}
	links := linksOf(p)
	for _, want := range []string{purchaseOrderPath(id), invoicePath(invoice), path + "?invoices_page=i1&receipts_page=r2", path + "?invoices_page=i2&receipts_page=r1"} {
		if !links[want] {
			t.Errorf("link %q: not on the match: %v", want, links)
		}
	}
	anchored := false
	walk(p.doc, func(n *html.Node) { anchored = anchored || attrOf(n, "id") == ui.POInvoicesAnchor })
	if !anchored {
		t.Error("the match: its invoices have no anchor for the order's link")
	}
	var positions url.Values
	for _, q := range st.queries {
		if q.Has("open_only") || (q.Get("legal_entity_id") == company.String() && q.Get("page_size") == "500") {
			positions = q
		}
	}
	if positions.Get("purchase_order_id") != id.String() {
		t.Errorf("the positions asked: got %v, want the order's in its company", positions)
	}
	for name, tc := range map[string]struct {
		order       string
		permissions []string
	}{
		"an order booked directly":            {poJSON(id, company, supplier, "released", `,"valuation":"direct"`), poAllPermissions},
		"a person without the ledger":         {poJSON(id, company, supplier, "released", `,"valuation":"gr_ir"`), []string{permReadOrders, permReadReceipts, permReadInvoices}},
		"a reader of orders and nothing else": {poJSON(id, company, supplier, "draft", ""), []string{permReadOrders}},
	} {
		t.Run(name, func(t *testing.T) {
			st := poStub(id, company, supplier, tc.order)
			st.routes["GET /v1/me"] = answer(200, meJSON(tc.permissions...))
			st.routes["GET /v1/gr-ir-balances"] = answer(418, "not asked")
			_, b, _ := stubStack(t, st)
			r := b.get(path)
			status(t, name, r, http.StatusOK)
			holds(t, name, r.page(t).mainText(), "1 Paper 10 EA 4 EA 6 EA – – –")
			if got, want := strings.Contains(r.page(t).mainText(), "Supplier invoices"), len(tc.permissions) > 1; got != want {
				t.Errorf("the invoices shown: got %v, want %v", got, want)
			}
		})
	}
}

// TestPurchaseOrderDocumentStubbed: the order's document is served as a
// plain-text file to keep, never as a page; an order that has none says
// why with the way back.
func TestPurchaseOrderDocumentStubbed(t *testing.T) {
	id := uuid.New()
	at := "GET /v1/purchase-orders/" + id.String() + "/document"
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(permReadOrders)),
		at: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("PURCHASE ORDER 4500000001\n<b>Paper</b>\n")) // a test's own stub
		},
	}}
	_, b, _ := stubStack(t, st)
	path := ui.PurchaseOrderDocumentPath(id.String())
	r := b.get(path)
	status(t, "the document", r, http.StatusOK)
	for header, want := range map[string]string{"Content-Type": "text/plain; charset=utf-8", "Cache-Control": "no-store",
		"Content-Disposition": `attachment; filename="purchase-order-` + id.String() + `.txt"`, "X-Content-Type-Options": "nosniff"} {
		if got := r.header.Get(header); got != want {
			t.Errorf("%s: got %q, want %q", header, got, want)
		}
	}
	if r.body != "PURCHASE ORDER 4500000001\n<b>Paper</b>\n" {
		t.Errorf("the document: got %q, want the API's text as it is", r.body)
	}
	st.routes[at] = answer(409, problemJSON(409, "procurement.invalid_status"))
	refused := b.get(path)
	status(t, "a draft's document", refused, http.StatusConflict)
	holds(t, "a draft's document", refused.page(t).mainText(), "The order document could not be downloaded", "status does not allow this")
	if !linksOf(refused.page(t))[purchaseOrderPath(id)] {
		t.Error("a draft's document: no way back to the order")
	}
	st.routes[at] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such order's document", b.get(path), http.StatusNotFound)
}

// TestPurchaseOrdersUnavailable: the API down, rate-limiting or asking
// to sign in again is answered as on every screen, whichever of a page's
// calls meets it; an address that names no order is not found, and an
// order the API refuses is said on a page of its own.
func TestPurchaseOrdersUnavailable(t *testing.T) {
	id, company, supplier := uuid.New(), uuid.New(), uuid.New()
	me := answer(200, meJSON(poAllPermissions...))
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	limited := answer(429, problemJSON(429, "request.rate_limited"))
	empty := answer(200, `{"items":[]}`)
	order := answer(200, poJSON(id, company, supplier, "released", `,"valuation":"gr_ir"`))
	at := "/v1/purchase-orders/" + id.String()
	path, match, document := purchaseOrderPath(id), ui.PurchaseOrderMatchPath(id.String()), ui.PurchaseOrderDocumentPath(id.String())
	for name, tc := range map[string]struct {
		routes map[string]http.HandlerFunc
		method string
		path   string
		status int
	}{
		"list: who am I, 503": {map[string]http.HandlerFunc{"GET /v1/me": unavailable}, http.MethodGet, "/purchasing/orders", http.StatusServiceUnavailable},
		"list: rate limited": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/legal-entities": empty, "GET /v1/purchase-orders": limited}, http.MethodGet,
			"/purchasing/orders", http.StatusServiceUnavailable},
		"order: no id":        {map[string]http.HandlerFunc{}, http.MethodGet, "/purchasing/orders/x", http.StatusNotFound},
		"order: who am I":     {map[string]http.HandlerFunc{"GET /v1/me": unavailable}, http.MethodGet, path, http.StatusServiceUnavailable},
		"order: unavailable":  {map[string]http.HandlerFunc{"GET /v1/me": me, "GET " + at: unavailable}, http.MethodGet, path, http.StatusServiceUnavailable},
		"order: not found":    {map[string]http.HandlerFunc{"GET /v1/me": me, "GET " + at: answer(404, problemJSON(404, "request.not_found"))}, http.MethodGet, path, http.StatusNotFound},
		"order: refused":      {map[string]http.HandlerFunc{"GET /v1/me": me, "GET " + at: answer(403, problemJSON(403, "identity.permission_missing"))}, http.MethodGet, path, http.StatusForbidden},
		"order: receipts 503": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET " + at: order, "GET /v1/goods-receipts": unavailable}, http.MethodGet, path, http.StatusServiceUnavailable},
		"order: down payments 503": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET " + at: order, "GET /v1/goods-receipts": empty,
			"GET /v1/down-payment-requests": unavailable}, http.MethodGet, path, http.StatusServiceUnavailable},
		"order: changes 503": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET " + at: order, "GET /v1/goods-receipts": empty,
			"GET /v1/down-payment-requests": empty, "GET " + at + "/changes": unavailable}, http.MethodGet, path, http.StatusServiceUnavailable},
		"match: no id":         {map[string]http.HandlerFunc{}, http.MethodGet, "/purchasing/orders/x/match", http.StatusNotFound},
		"match: who am I":      {map[string]http.HandlerFunc{"GET /v1/me": unavailable}, http.MethodGet, match, http.StatusServiceUnavailable},
		"match: order 503":     {map[string]http.HandlerFunc{"GET /v1/me": me, "GET " + at: unavailable}, http.MethodGet, match, http.StatusServiceUnavailable},
		"match: positions 503": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET " + at: order, "GET /v1/gr-ir-balances": unavailable}, http.MethodGet, match, http.StatusServiceUnavailable},
		"match: receipts 503": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET " + at: order, "GET /v1/gr-ir-balances": empty, "GET /v1/goods-receipts": unavailable},
			http.MethodGet, match, http.StatusServiceUnavailable},
		"match: invoices 503": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET " + at: order, "GET /v1/gr-ir-balances": empty, "GET /v1/goods-receipts": empty,
			"GET /v1/supplier-invoices": unavailable}, http.MethodGet, match, http.StatusServiceUnavailable},
		"document: no id":       {map[string]http.HandlerFunc{}, http.MethodGet, "/purchasing/orders/x/document", http.StatusNotFound},
		"document: who am I":    {map[string]http.HandlerFunc{"GET /v1/me": unavailable}, http.MethodGet, document, http.StatusServiceUnavailable},
		"document: unavailable": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET " + at + "/document": limited}, http.MethodGet, document, http.StatusServiceUnavailable},
		"decision: no id":       {map[string]http.HandlerFunc{}, http.MethodPost, "/purchasing/orders/x/release", http.StatusNotFound},
		"decision: who am I":    {map[string]http.HandlerFunc{"GET /v1/me": unavailable}, http.MethodPost, path + "/release", http.StatusServiceUnavailable},
		"decision: unavailable": {map[string]http.HandlerFunc{"GET /v1/me": me, "POST " + at: unavailable}, http.MethodPost, path + "/cancel", http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			_, b, token := stubStack(t, &stubbed{routes: tc.routes})
			var r response
			if tc.method == http.MethodGet {
				r = b.get(tc.path)
			} else {
				r = b.do(tc.method, tc.path, url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {uuid.NewString()},
					ui.FieldPOConfirm: {"true"}})
			}
			status(t, name, r, tc.status)
		})
	}
}

// TestJoined: a code and a name read as one text, either alone when the
// API gives only one.
func TestJoined(t *testing.T) {
	for name, tc := range map[string]struct{ code, name, want string }{
		"both":     {"P900", "Hamburg", "P900 Hamburg"},
		"the code": {"P900", "", "P900"},
		"the name": {"", "Hamburg", "Hamburg"},
		"neither":  {"", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := joined(tc.code, tc.name); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
