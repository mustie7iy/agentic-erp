package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// movementJSON is a goods movement of the type in company: one item of 4
// EA on the order's item 1 (extra: further fields, a leading comma
// each).
func movementJSON(id, company, order uuid.UUID, movement, extra string) string {
	return fmt.Sprintf(`{"id":%q,"created_at":"2026-03-05T10:00:00Z","created_by":%q,"document_number":"50000001","legal_entity_id":%q,
		"movement_type":%q,"document_date":"2026-03-04","posting_date":"2026-03-05",
		"items":[{"item_no":1,"purchase_order_id":%q,"po_item_no":1,"quantity":{"value":"4","unit":"EA"}}]%s}`, id, uuid.New(), company, movement, order, extra)
}

// tagged answers a document with its ETag.
func tagged(etag, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", etag)
		answer(200, body)(w, r)
	}
}

// orderedJSON is a released purchase order of company numbered
// 4500000001: item 1 is 10 EA of paper, 4 received and 6 open, a stock
// item at storage location 0001S; item 2 is 5 KG of toner delivered
// completely; item 3 is freight the order says nothing more of (extra:
// further fields, a leading comma each).
func orderedJSON(id, company uuid.UUID, extra string) string {
	u := uuid.NewString
	item := func(no int, description, qty, unit, more string) string {
		return fmt.Sprintf(`{"item_no":%d,"description":%q,"quantity":{"value":%q,"unit":%q},"unit_price":%s,"account_id":%q%s}`,
			no, description, qty, unit, moneyJSON("12.00"), u(), more)
	}
	return fmt.Sprintf(`{"id":%q,"version":2,"created_at":"2026-03-01T10:00:00Z","created_by":%q,"updated_at":"2026-03-01T10:00:00Z",
		"document_number":"4500000001","legal_entity_id":%q,"supplier_id":%q,"currency":"EUR","order_date":"2026-03-01","payment_term_code":"NT30",
		"status":"released","total_amount":%s,"extensions":{},"items":[%s,%s,%s]%s}`, id, u(), company, u(), moneyJSON("147.00"),
		item(1, "Paper", "10", "EA", fmt.Sprintf(`,"plant_id":%q,"storage_location_id":%q,"storage_location_code":"0001S","storage_location_name":"Main store",
			"received_quantity":{"value":"4","unit":"EA"},"open_quantity":{"value":"6.5","unit":"EA"},"delivery_completed":false`, u(), u())),
		item(2, "Toner", "5", "KG", `,"received_quantity":{"value":"5","unit":"KG"},"open_quantity":{"value":"0","unit":"KG"},"delivery_completed":true`),
		item(3, "Freight", "1", "EA", ""), extra)
}

// TestGoodsReceiptsStubbed: the goods receipts' list from a stub behind
// the real sign-in: a page of a company's and an order's movements with
// a next page, a movement type the workspace does not know shown as it
// is; filters that are no ids or dates; the list refused or unavailable.
func TestGoodsReceiptsStubbed(t *testing.T) {
	t.Parallel()
	company, order, receipt, reversal := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permReadReceipts, permReadCompanies)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/goods-receipts": answer(200, `{"items":[`+movementJSON(receipt, company, order, "101", `,"reference":"DN-7"`)+`,`+
			movementJSON(reversal, uuid.New(), order, "161", fmt.Sprintf(`,"reversal_of_id":%q`, receipt))+`],"next_page_token":"g2"}`),
	}}
	_, b, _ := stubStack(t, st)
	q := url.Values{"legal_entity_id": {company.String()}, "order": {order.String()}, "number": {"50000001"}, "from": {"2026-03-01"}, "to": {"2026-03-31"}}
	r := b.get(ui.GoodsReceiptsPath + "?" + q.Encode() + "&page=g1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Goods receipts", "50000001 Goods receipt (101) 2026-03-05 Acme GmbH DN-7 1", "50000001 161 2026-03-05 – – 1",
		"One purchase order's movements")
	q.Set("page", "g2")
	if want := ui.GoodsReceiptsPath + "?" + q.Encode(); nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	asked := st.queries[len(st.queries)-1]
	for name, want := range map[string]string{"legal_entity_id": company.String(), "purchase_order_id": order.String(), "document_number": "50000001",
		"posting_date_from": "2026-03-01", "posting_date_to": "2026-03-31", "page_token": "g1", "page_size": "25",
		"order_by": "posting_date desc"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listGoodsReceipts %s: got %q, want %q", name, got, want)
		}
	}
	if !linked(l, goodsReceiptPath(receipt)) || !linked(l, ui.PurchaseOrdersPath) {
		t.Error("the list: got no link to a movement or to the orders, want both")
	}
	every := b.get(ui.GoodsReceiptsPath)
	status(t, "every movement", every, http.StatusOK)
	if got := st.queries[len(st.queries)-1]; got.Has("document_number") || got.Has("page_token") || got.Has("purchase_order_id") {
		t.Errorf("listGoodsReceipts without filters: got %v, want none sent", got)
	}

	for name, tc := range map[string]struct {
		path   string
		route  string
		answer http.HandlerFunc
		status int
		says   string
	}{
		"a company that is no id": {"?legal_entity_id=x", "", nil, 400, "A filter in the address is not valid."},
		"an order that is no id":  {"?order=x", "", nil, 400, "A filter in the address is not valid."},
		"a date that is none":     {"?from=March&to=x", "", nil, 400, "Enter a date as year-month-day"},
		"the list refused":        {"", "GET /v1/goods-receipts", answer(403, problemJSON(403, "identity.permission_missing")), 403, "The goods receipts could not be shown"},
		"the list unavailable":    {"", "GET /v1/goods-receipts", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"who am I, unavailable":   {"", "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			routes := map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadReceipts)), "GET /v1/goods-receipts": answer(200, `{"items":[]}`)}
			if tc.route != "" {
				routes[tc.route] = tc.answer
			}
			_, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get(ui.GoodsReceiptsPath + tc.path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
		})
	}
}

// TestGoodsReceiptStubbed: a movement's page from a stub: a return of a
// stock item with its order numbered, its entry and material document,
// and the reversal offered at its version; a reversal, which offers
// none; a movement of two orders, each item linked to its own; what a
// person who may only read receipts is shown; an order that cannot be
// read; a movement not found, refused or unavailable.
func TestGoodsReceiptStubbed(t *testing.T) {
	t.Parallel()
	company, order, id, entry, first := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	returned := movementJSON(id, company, order, "122", fmt.Sprintf(`,"reference":"DN-7","reason":"Damaged in transit","journal_entry_id":%q,
		"journal_entry_year":2026,"material_document_id":%q,"material_document_number":"4900000001"`, entry, uuid.New()))
	returned = strings.Replace(returned, `"quantity":{"value":"4","unit":"EA"}`, `"quantity":{"value":"-4","unit":"EA"},"batch_number":"L2612A",
		"serial_numbers":["SN-1","SN-2"],"stock_type":"unrestricted"`, 1)
	all := []string{permReadReceipts, permReadCompanies, permReadOrders, permReadEntries, permPostReceipts}
	base := func(perms ...string) map[string]http.HandlerFunc {
		return map[string]http.HandlerFunc{
			"GET /v1/me":               answer(200, meJSON(perms...)),
			"GET /v1/legal-entities":   answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
			"GET /v1/principal-names":  answer(500, problemJSON(500, "platform.internal")),
			"GET /v1/goods-receipts/":  tagged(`"g1"`, returned),
			"GET /v1/purchase-orders/": answer(200, orderedJSON(order, company, "")),
		}
	}
	_, b, _ := stubStack(t, &stubbed{routes: base(all...)})
	r := b.get(goodsReceiptPath(id) + "?done=returned")
	status(t, "a return", r, http.StatusOK)
	p := r.page(t)
	holds(t, "a return", p.mainText(), "Goods movement 50000001", "Return to supplier (122)", "The return to the supplier is posted.", "Company Acme GmbH",
		"Posting date 2026-03-05", "Document date 2026-03-04", "Reference DN-7", "Reason for the return Damaged in transit", "Material document 4900000001",
		"Show the purchase order", "Show the journal entry it posted", "1 4500000001 1 (4) EA Unrestricted L2612A SN-1 SN-2", "Reverse this movement")
	for name, href := range map[string]string{"the order": ui.PurchaseOrderPath(order.String()), "the entry": entryPath(entry)} {
		if !linked(p, href) {
			t.Errorf("%s: got no link to %s", name, href)
		}
	}
	form := formTo(p, goodsReceiptPath(id)+"/reverse")
	if form == nil || field(form, "if_match") != `"g1"` || field(form, "idempotency_key") == "" {
		t.Errorf("the reversal's form: got %v, want it with the movement's version and a key", form)
	}
	status(t, "a movement that is no id", b.get(ui.GoodsReceiptPath("x")), http.StatusNotFound)

	two := strings.Replace(movementJSON(id, company, order, "102", fmt.Sprintf(`,"reversal_of_id":%q`, first)), `]`,
		fmt.Sprintf(`,{"item_no":2,"purchase_order_id":%q,"po_item_no":3,"quantity":{"value":"-1","unit":"EA"},"stock_type":"consignment"}]`, uuid.New()), 1)
	for name, tc := range map[string]struct {
		perms  []string
		change func(routes map[string]http.HandlerFunc)
		status int
		says   []string
		not    []string
	}{
		"a reversal of two orders' items": {all, func(rs map[string]http.HandlerFunc) { rs["GET /v1/goods-receipts/"] = tagged(`"g2"`, two) }, 200,
			[]string{"Reversal of a receipt (102)", "Reverses 50000001", "Show the movement this one reverses", "1 Purchase order 1 4 EA",
				"2 Purchase order 3 (1) EA consignment"},
			[]string{"Reverse this movement", "Show the purchase order", "4500000001"}},
		"the movement reversed unread": {all, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/goods-receipts/"] = func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, first.String()) {
					answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
					return
				}
				tagged(`"g2"`, two)(w, r)
			}
		}, 200, []string{"Reversal of a receipt (102)", "Show the movement this one reverses"}, []string{"Reverses"}},
		"may only read receipts": {[]string{permReadReceipts}, func(map[string]http.HandlerFunc) {}, 200, []string{"1 Purchase order 1 (4) EA"},
			[]string{"Reverse this movement", "Show the purchase order", "Show the journal entry", "Company"}},
		"the order unread": {all, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/purchase-orders/"] = answer(403, problemJSON(403, "identity.permission_missing"))
		}, 200, []string{"Show the purchase order", "1 Purchase order 1 (4) EA"}, []string{"4500000001"}},
		"no version to reverse at": {all, func(rs map[string]http.HandlerFunc) { rs["GET /v1/goods-receipts/"] = answer(200, returned) }, 200,
			[]string{"Return to supplier (122)"}, []string{"Reverse this movement"}},
		"refused": {all, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/goods-receipts/"] = answer(403, problemJSON(403, "identity.permission_missing"))
		}, 403, []string{"The goods movement could not be shown", "You do not have the permission this needs."}, nil},
		"not found": {all, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/goods-receipts/"] = answer(404, problemJSON(404, "request.not_found"))
		}, 404, nil, nil},
		"unavailable": {all, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/goods-receipts/"] = answer(503, problemJSON(503, "platform.unavailable"))
		}, 503, nil, nil},
		"who am I, unavailable": {all, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
		}, 503, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			routes := base(tc.perms...)
			tc.change(routes)
			s, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get(goodsReceiptPath(id))
			status(t, name, r, tc.status)
			if tc.says == nil {
				return
			}
			got := r.page(t).mainText()
			holds(t, name, got, tc.says...)
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("%s: got %q on the page, want it without", name, not)
				}
			}
			if logs := s.logs.String(); strings.Contains(logs, "4500000001") || strings.Contains(logs, "Paper") {
				t.Errorf("%s: got the order's answer in the log, want the operation, status and code alone", name)
			}
		})
	}
}

// TestReverseGoodsReceiptStubbed: the reversal sent at the version the
// form read with its key and date, or without a date; done, the
// reversal's page; a form that is not the page's; a date that is none,
// said before any call; the API's refusals in the page's words with the
// date kept.
func TestReverseGoodsReceiptStubbed(t *testing.T) {
	company, order, id, made := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var sent string
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(permReadReceipts, permPostReceipts)),
		"GET /v1/principal-names": answer(200, `{"items":[]}`),
		"GET /v1/goods-receipts/": tagged(`"g1"`, movementJSON(id, company, order, "101", "")),
		"POST /v1/goods-receipts/": func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub
			sent = r.URL.Path + " " + r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key") + " " + string(body)
			answer(200, movementJSON(made, company, order, "102", fmt.Sprintf(`,"reversal_of_id":%q`, id)))(w, r)
		},
	}}
	_, b, token := stubStack(t, st)
	path, key := goodsReceiptPath(id)+"/reverse", uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"g1"`}, "posting_date": {"2026-03-20"}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, path, form(nil))
	if done.status != http.StatusSeeOther || done.location() != goodsReceiptPath(made)+"?done=reversed" {
		t.Errorf("reversed: got %d to %q, want the reversal's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, "/v1/goods-receipts/"+id.String()+":reverse", `"g1"`, key, `"posting_date":"2026-03-20"`)
	b.do(http.MethodPost, path, form(url.Values{"posting_date": {" "}}))
	if strings.Contains(sent, "posting_date") {
		t.Errorf("no date: got %q sent, want the API to date the reversal", sent)
	}

	status(t, "no key", b.do(http.MethodPost, path, form(url.Values{"idempotency_key": {"x"}})), http.StatusBadRequest)
	status(t, "a movement that is no id", b.do(http.MethodPost, ui.GoodsReceiptPath("x")+"/reverse", form(nil)), http.StatusNotFound)
	wrong := b.do(http.MethodPost, path, form(url.Values{"posting_date": {"20 March"}}))
	status(t, "a date that is none", wrong, http.StatusUnprocessableEntity)
	wp := wrong.page(t)
	holds(t, "a date that is none", wp.mainText(), "Enter the date as year-month-day")
	if got := field(formTo(wp, path), "posting_date"); got != "20 March" {
		t.Errorf("the date typed: got %q, want it kept", got)
	}

	for name, tc := range map[string]struct {
		status int
		code   string
		says   string
	}{
		"nothing left to reverse": {409, "procurement.reversal_exceeds_receipts", "It may be reversed already."},
		"invoiced since":          {409, "procurement.reversal_below_invoiced", "Post the supplier's credit memo first, or return the goods."},
		"another version":         {412, "request.version_mismatch", "send the form again"},
		"the period closed":       {422, "ledger.period_not_open", "Choose a date in an open period."},
		"not permitted":           {403, "identity.permission_missing", "You do not have the permission this needs."},
		"a code unknown":          {422, "procurement.new_rule", "Stubbed"},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes["POST /v1/goods-receipts/"] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, path, form(nil))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), "The movement was not reversed", tc.says, tc.code)
			if got := field(formTo(p, path), "posting_date"); got != "2026-03-20" {
				t.Errorf("the date after the refusal: got %q, want it kept", got)
			}
			if got := field(formTo(p, path), "idempotency_key"); got == key || got == "" {
				t.Errorf("the form's key after the refusal: got %q, want a fresh one", got)
			}
		})
	}
	st.routes["POST /v1/goods-receipts/"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
}

// goodsRoutes are the stubs of the receipt's and the return's forms: a
// person with perms, the order with its supplier named, and its
// company's date today.
func goodsRoutes(company, order uuid.UUID, perms ...string) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(perms...)),
		"GET /v1/legal-entities/": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-03-20","time_zone":"Europe/Berlin"}`, company)),
		"GET /v1/purchase-orders/": answer(200, orderedJSON(order, company, fmt.Sprintf(`,"expanded":{"supplier":{"id":%q,"number":"BP1","name":"Supplier GmbH",
			"country_code":"DE","status":"active"}}`, uuid.New()))),
	}
}

// TestGoodsFormsStubbed: the receipt's and the return's forms from a
// stub: the order's items with its own figures, a receipt's quantities
// the order's open ones in the person's locale and a return's empty,
// dated the company's today; a stock item's fields; no form, and no
// order read, for a person who may not post; an address without an
// order; an order refused, not found or unavailable.
func TestGoodsFormsStubbed(t *testing.T) {
	t.Parallel()
	company, order := uuid.New(), uuid.New()
	perms := []string{permReadReceipts, permPostReceipts, permReadOrders, permReadCompanies}
	st := &stubbed{routes: goodsRoutes(company, order, perms...)}
	_, b, _ := stubStack(t, st)
	receive, giveBack := ui.NewGoodsReceiptFor(order.String()), ui.ReturnGoodsReceiptFor(order.String())
	r := b.get(receive, "Accept-Language", "fr-CA")
	status(t, "the receipt's form", r, http.StatusOK)
	p := r.page(t)
	f := formTo(p, receive)
	if f == nil {
		t.Fatalf("the receipt's form: got none posting to %s", receive)
	}
	for name, want := range map[string]string{"posting_date": "2026-03-20", "document_date": "2026-03-20", "quantity_1": "6,5", "quantity_2": "", "quantity_3": "",
		"reference": "", "batch_1": ""} {
		if got := field(f, name); got != want {
			t.Errorf("the receipt's %s: got %q, want %q", name, got, want)
		}
	}
	if got := st.queries[len(st.queries)-2].Get("expand"); got != "supplier" {
		t.Errorf("getPurchaseOrder expand: got %q, want the supplier", got)
	}
	en := b.get(receive).page(t)
	holds(t, "the receipt's form", en.mainText(), "Post goods receipt", "Purchase order 4500000001", "Supplier Supplier GmbH (BP1)", "Item 1: Paper",
		"Ordered 10 EA", "Received so far 4 EA", "Still to receive 6.5 EA", "Storage location 0001S Main store", "Stock type", "Serial numbers",
		"Item 2: Toner", "Delivered completely", "Item 3: Freight")
	if !linked(en, ui.PurchaseOrderPath(order.String())) {
		t.Error("the receipt's form: got no link to its order")
	}
	back := b.get(giveBack)
	status(t, "the return's form", back, http.StatusOK)
	bp := back.page(t)
	holds(t, "the return's form", bp.mainText(), "Return to supplier", "Reason", "Quantity returned", "Post the return")
	if got := field(formTo(bp, giveBack), "quantity_1"); got != "" {
		t.Errorf("the return's quantity: got %q, want it empty", got)
	}
	if strings.Contains(bp.mainText(), "Stock type") || strings.Contains(bp.mainText(), "Batch made on") {
		t.Error("the return's form: got a stock type or a batch's dates, want neither")
	}

	for name, tc := range map[string]struct {
		path   string
		change func(routes map[string]http.HandlerFunc)
		status int
		says   string
	}{
		"may not post": {receive, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/me"] = answer(200, meJSON(permReadReceipts, permReadOrders))
			delete(rs, "GET /v1/purchase-orders/") // nothing is read for them: a call would answer 418
		}, 403, "You cannot post goods movements"},
		"may not return": {giveBack, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/me"] = answer(200, meJSON(permReadReceipts, permReadOrders))
			delete(rs, "GET /v1/purchase-orders/")
		}, 403, "You cannot post goods movements"},
		"no order":               {ui.NewGoodsReceiptPath, func(map[string]http.HandlerFunc) {}, 400, "No purchase order is named"},
		"an order that is no id": {ui.ReturnGoodsReceiptFor("x"), func(map[string]http.HandlerFunc) {}, 400, "This form is opened from a purchase order's page."},
		"the order refused": {receive, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/purchase-orders/"] = answer(403, problemJSON(403, "identity.permission_missing"))
		}, 403, "The purchase order could not be shown"},
		"the order not found": {receive, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/purchase-orders/"] = answer(404, problemJSON(404, "request.not_found"))
		}, 404, ""},
		"the order unavailable": {receive, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/purchase-orders/"] = answer(503, problemJSON(503, "platform.unavailable"))
		}, 503, ""},
		"who am I, unavailable": {receive, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
		}, 503, ""},
		"no supplier named, no date told": {receive, func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/purchase-orders/"] = answer(200, orderedJSON(order, company, ""))
			rs["GET /v1/legal-entities/"] = answer(500, problemJSON(500, "platform.internal"))
		}, 200, "Supplier –"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			routes := goodsRoutes(company, order, perms...)
			tc.change(routes)
			_, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
			if tc.status != http.StatusOK && tc.says != "" && (formTo(r.page(t), receive) != nil || formTo(r.page(t), giveBack) != nil) {
				t.Errorf("%s: got a form, want none", name)
			}
		})
	}
}

// TestPostGoodsStubbed: what the forms send: the items a quantity was
// typed for, in the order item's unit, a stock item's batch, serial
// numbers and stock type, the dates, the reference and the form's key; a
// return's movement type and reason, without stock type or batch dates;
// done, the movement's page; what is wrong said before any call with
// what was typed kept; the API's refusals in the form's words; no form
// and no call for a person who may not post.
func TestPostGoodsStubbed(t *testing.T) {
	company, order, made := uuid.New(), uuid.New(), uuid.New()
	var sent string
	routes := goodsRoutes(company, order, permReadReceipts, permPostReceipts, permReadOrders, permReadCompanies)
	post := func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test's own stub
		sent = r.Header.Get("Idempotency-Key") + " " + string(body)
		w.Header().Set("Location", "/v1/goods-receipts/"+made.String())
		answer(201, movementJSON(made, company, order, "101", ""))(w, r)
	}
	routes["POST /v1/goods-receipts"] = post
	st := &stubbed{routes: routes}
	_, b, token := stubStack(t, st)
	receive, giveBack, key := ui.NewGoodsReceiptFor(order.String()), ui.ReturnGoodsReceiptFor(order.String()), uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "posting_date": {"2026-03-20"}, "document_date": {"2026-03-19"},
			"reference": {" DN-7 "}, "quantity_1": {"2.5"}, "quantity_2": {""}, "quantity_3": {"1"}, "stock_type_1": {"quality_inspection"},
			"batch_1": {"L2612A"}, "batch_made_1": {"2026-02-01"}, "batch_expires_1": {"2027-02-01"}, "serials_1": {"SN-1, SN-2\nSN-3"},
			"batch_3": {"IGNORED"}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, receive, form(url.Values{"quantity_1": {"2,5"}}), "Accept-Language", "fr-CA")
	if done.status != http.StatusSeeOther || done.location() != goodsReceiptPath(made)+"?done=posted" {
		t.Fatalf("received: got %d to %q, want the movement's page", done.status, done.location())
	}
	holds(t, "the receipt sent", sent, key, `"legal_entity_id":"`+company.String()+`"`, `"document_date":"2026-03-19"`, `"posting_date":"2026-03-20"`,
		`"reference":"DN-7"`, `"purchase_order_id":"`+order.String()+`","po_item_no":1,"quantity":{"value":"2.5","unit":"EA"}`,
		`"batch":{"number":"L2612A","manufacture_date":"2026-02-01","expiry_date":"2027-02-01"}`, `"serial_numbers":["SN-1","SN-2","SN-3"]`,
		`"stock_type":"quality_inspection"`, `"po_item_no":3,"quantity":{"value":"1","unit":"EA"}}`)
	for _, not := range []string{"movement_type", "reason", "IGNORED", `"po_item_no":2`} {
		if strings.Contains(sent, not) {
			t.Errorf("the receipt sent: got %q in %s, want it left out", not, sent)
		}
	}
	bare := b.do(http.MethodPost, receive, form(url.Values{"reference": {""}, "stock_type_1": {""}, "batch_1": {""}, "batch_made_1": {""}, "batch_expires_1": {""},
		"serials_1": {""}}))
	status(t, "a receipt of quantities alone", bare, http.StatusSeeOther)
	for _, not := range []string{"reference", "batch", "serial_numbers", "stock_type"} {
		if strings.Contains(sent, not) {
			t.Errorf("a receipt of quantities alone: got %q in %s, want it left out", not, sent)
		}
	}
	returned := b.do(http.MethodPost, giveBack, form(url.Values{"reason": {" Damaged in transit "}, "quantity_3": {""}}))
	if returned.status != http.StatusSeeOther || returned.location() != goodsReceiptPath(made)+"?done=returned" {
		t.Errorf("returned: got %d to %q, want the movement's page", returned.status, returned.location())
	}
	holds(t, "the return sent", sent, `"movement_type":"122"`, `"reason":"Damaged in transit"`, `"batch":{"number":"L2612A"}`, `"serial_numbers":["SN-1","SN-2","SN-3"]`)
	for _, not := range []string{"stock_type", "manufacture_date", "expiry_date", `"po_item_no":3`} {
		if strings.Contains(sent, not) {
			t.Errorf("the return sent: got %q in %s, want it left out", not, sent)
		}
	}

	status(t, "no key", b.do(http.MethodPost, receive, form(url.Values{"idempotency_key": {"x"}})), http.StatusBadRequest)
	status(t, "no order", b.do(http.MethodPost, ui.NewGoodsReceiptPath, form(nil)), http.StatusBadRequest)
	long := strings.Repeat("é", 201)
	for name, tc := range map[string]struct {
		path   string
		change url.Values
		says   []string
		kept   [2]string
	}{
		"no dates": {receive, url.Values{"posting_date": {"20 March"}, "document_date": {""}}, []string{"Enter the date as year-month-day"},
			[2]string{"posting_date", "20 March"}},
		"a long reference": {receive, url.Values{"reference": {long[:82]}}, []string{"Shorten the reference to 40 characters."}, [2]string{"reference", long[:82]}},
		"a quantity that is no number": {receive, url.Values{"quantity_1": {"six"}}, []string{"Enter the quantity as a number above zero"},
			[2]string{"quantity_1", "six"}},
		"a quantity below zero": {receive, url.Values{"quantity_3": {"-1"}}, []string{"Enter the quantity as a number above zero"}, [2]string{"quantity_3", "-1"}},
		"a batch's dates that are none": {receive, url.Values{"batch_made_1": {"x"}, "batch_expires_1": {"y"}}, []string{"Enter the date as year-month-day"},
			[2]string{"batch_1", "L2612A"}},
		"no quantity": {receive, url.Values{"quantity_1": {""}, "quantity_3": {" "}}, []string{"Enter a quantity for at least one item."},
			[2]string{"posting_date", "2026-03-20"}},
		"a return without a reason": {giveBack, nil, []string{"Enter why the goods go back."}, [2]string{"quantity_1", "2.5"}},
		"a return's long reason":    {giveBack, url.Values{"reason": {long}}, []string{"Shorten the reason to 200 characters."}, [2]string{"quantity_1", "2.5"}},
		"a return's reason of spaces": {giveBack, url.Values{"reason": {"   "}}, []string{"Enter why the goods go back."},
			[2]string{"reason", "   "}},
	} {
		t.Run(name, func(t *testing.T) {
			sent = ""
			r := b.do(http.MethodPost, tc.path, form(tc.change))
			status(t, name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says...)
			got := field(formTo(p, tc.path), tc.kept[0])
			walk(formTo(p, tc.path), func(n *html.Node) { // the reason is a text area
				if n.Data == "textarea" && attrOf(n, "name") == tc.kept[0] && n.FirstChild != nil {
					got = n.FirstChild.Data
				}
			})
			if got != tc.kept[1] {
				t.Errorf("%s typed: got %q, want %q kept", tc.kept[0], got, tc.kept[1])
			}
			if sent != "" {
				t.Errorf("%s: got %q sent, want no call", name, sent)
			}
		})
	}

	for name, tc := range map[string]struct {
		path   string
		status int
		code   string
		says   []string
	}{
		"beyond the tolerance": {receive, 409, "procurement.over_delivery", []string{"The goods receipt was not posted", "over-delivery tolerance"}},
		"a batch missing":      {receive, 422, "inventory.batch_required", []string{"The goods receipt was not posted", "enter its batch"}},
		"more than received":   {giveBack, 409, "procurement.return_exceeds_receipts", []string{"The return was not posted", "More would go back than was received"}},
		"not permitted":        {receive, 403, "identity.permission_missing", []string{"You do not have the permission this needs."}},
		"a code unknown":       {giveBack, 422, "procurement.new_rule", []string{"The return was not posted", "Stubbed"}},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes["POST /v1/goods-receipts"] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, tc.path, form(url.Values{"reason": {"Damaged"}}))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), append(tc.says, tc.code)...)
			f := formTo(p, tc.path)
			for field1, want := range map[string]string{"quantity_1": "2.5", "batch_1": "L2612A", "reference": "DN-7", "posting_date": "2026-03-20"} {
				if got := field(f, field1); got != want {
					t.Errorf("%s after the refusal: got %q, want %q kept", field1, got, want)
				}
			}
			if got := field(f, "idempotency_key"); got == key || got == "" {
				t.Errorf("the form's key after the refusal: got %q, want a fresh one", got)
			}
		})
	}
	st.routes["POST /v1/goods-receipts"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API unavailable", b.do(http.MethodPost, receive, form(nil)), http.StatusServiceUnavailable)

	sent = ""
	st.routes["POST /v1/goods-receipts"] = post
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadReceipts, permReadOrders))
	delete(st.routes, "GET /v1/purchase-orders/")
	for name, path := range map[string]string{"a receipt": receive, "a return": giveBack} {
		barred := b.do(http.MethodPost, path, form(url.Values{"reason": {"Damaged"}}))
		status(t, name+" by a person who may not post", barred, http.StatusForbidden)
		holds(t, name+" by a person who may not post", barred.page(t).mainText(), "You cannot post goods movements")
	}
	if sent != "" {
		t.Errorf("a person who may not post: got %q sent, want no call", sent)
	}
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.do(http.MethodPost, receive, form(nil)), http.StatusServiceUnavailable)
}
