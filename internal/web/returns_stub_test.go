package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// returnsPerms are every permission the returns and credit memo request
// screens hide by.
var returnsPerms = []string{permReadSalesReturns, permWriteSalesReturns, permConfirmSalesReturns, permReceiveSalesReturns, permReadCredits, permWriteCredits,
	permApproveCredits, permRefundCredits, permReadBilling, permPostBilling, permReadSalesOrders, permReadSuppliers, permReadCompanies, permReadStock,
	permReadReceivables, permReadEntries}

// returnsStub is a stub API holding a posted billing document, a draft
// returns order and a confirmed one with a standing receipt and a
// reversed one, the sales order's deliveries (one by a goods issue, one
// reversed), a storage location, and an open, an approved and a posted
// credit memo request.
type returnsStub struct {
	st                                           *stubbed
	billing, order, draft, confirmed, company    uuid.UUID
	receipt, reversed, delivery, location        uuid.UUID
	open, approved, posted                       uuid.UUID
	draftPath, confirmedPath, openPath, postPath string
}

// returnsDay is every date of the stub.
var returnsDay = time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

// stubReturnsOrder is a returns order of the billing document.
func stubReturnsOrder(rs *returnsStub, id uuid.UUID, number, status string) gen.ReturnsOrder {
	q := func(v string) gen.Quantity { return gen.Quantity{Value: v, Unit: "KG"} }
	return gen.ReturnsOrder{ID: id, Version: 2, DocumentNumber: number, LegalEntityID: rs.company, CompanyCode: "2000", CompanyName: "Acme GmbH",
		CustomerID: rs.order, CustomerNumber: "BP7", CustomerName: "Northwind", BillingDocumentID: rs.billing, BillingDocumentNumber: "BD1",
		SalesOrderID: rs.order, SalesOrderNumber: "SO1", ReturnsDate: returnsDay, Reason: "defective", Status: status,
		Items: []gen.ReturnsOrderItem{{ItemNo: 1, BillingItemNo: 1, OrderItemNo: 1, ItemKey: gen.NewOptString("BRACKET-M8"), Description: "Bracket",
			BilledQuantity: q("2.5"), Quantity: q("2"), ReceivedQuantity: q("1"), OpenQuantity: q("1")},
			{ItemNo: 2, BillingItemNo: 2, OrderItemNo: 2, Description: "Service", BilledQuantity: q("1"), Quantity: q("1"), ReceivedQuantity: q("1"),
				OpenQuantity: q("0")}}}
}

// stubCredit is a credit memo request of the billing document.
func stubCredit(rs *returnsStub, id uuid.UUID, number, status string) gen.CreditMemoRequest {
	eur := func(v string) gen.Money { return gen.Money{Amount: v, Currency: "EUR"} }
	c := gen.CreditMemoRequest{ID: id, Version: 3, DocumentNumber: number, LegalEntityID: rs.company, CompanyCode: "2000", CompanyName: "Acme GmbH",
		CustomerID: rs.order, CustomerNumber: "BP7", CustomerName: "Northwind", BillingDocumentID: rs.billing, BillingDocumentNumber: "BD1",
		SalesOrderID: rs.order, SalesOrderNumber: "SO1", RequestDate: returnsDay, Reason: gen.NewOptString("Goodwill"), Status: status, Currency: "EUR",
		NetAmount: eur("10.00"), Items: []gen.CreditMemoRequestItem{{ItemNo: 1, BillingItemNo: 1, OrderItemNo: 1, Description: "Bracket",
			Quantity: gen.NewOptQuantity(gen.Quantity{Value: "1", Unit: "KG"}), BilledQuantity: gen.Quantity{Value: "2.5", Unit: "KG"},
			BilledAmount: eur("25.03"), NetAmount: eur("10.00"), AccountID: id, AccountNumber: "400000", AccountName: "Revenue"}}}
	if status == "posted" {
		c.ReturnsOrderID, c.ReturnsOrderNumber, c.PostingDate = gen.NewOptUUID(rs.confirmed), gen.NewOptString("RO2"), gen.NewOptDate(returnsDay)
		c.CustomerInvoiceID, c.CustomerInvoiceNumber, c.JournalEntryID = gen.NewOptUUID(id), gen.NewOptString("CI9"), gen.NewOptUUID(id)
		c.JournalEntryYear, c.JournalEntryNumber = gen.NewOptInt32(2026), gen.NewOptString("1800000001")
	}
	return c
}

// newReturnsStub is the stub behind a signed-in browser of a person with
// perms, and its CSRF token.
func newReturnsStub(t *testing.T, perms ...string) (*returnsStub, *browser, string) {
	t.Helper()
	rs := &returnsStub{billing: uuid.New(), order: uuid.New(), draft: uuid.New(), confirmed: uuid.New(), company: uuid.New(), receipt: uuid.New(),
		reversed: uuid.New(), delivery: uuid.New(), location: uuid.New(), open: uuid.New(), approved: uuid.New(), posted: uuid.New()}
	rs.draftPath, rs.confirmedPath = returnsOrderPath(rs.draft), returnsOrderPath(rs.confirmed)
	rs.openPath, rs.postPath = creditRequestPath(rs.open), creditRequestPath(rs.posted)
	doc := stubbedBilling(rs.billing, rs.order, "BD1", "posted")
	draft, confirmed := stubReturnsOrder(rs, rs.draft, "RO1", "draft"), stubReturnsOrder(rs, rs.confirmed, "RO2", "confirmed")
	orders := map[string]*gen.ReturnsOrder{rs.draft.String(): &draft, rs.confirmed.String(): &confirmed}
	open, approved, posted := stubCredit(rs, rs.open, "CR1", "open"), stubCredit(rs, rs.approved, "CR2", "approved"), stubCredit(rs, rs.posted, "CR3", "posted")
	credits := map[string]*gen.CreditMemoRequest{rs.open.String(): &open, rs.approved.String(): &approved, rs.posted.String(): &posted}
	material := uuid.New()
	receipts := gen.ReturnReceiptPage{Items: []gen.ReturnReceipt{
		{ID: rs.receipt, ReceiptNo: 1, ReturnsOrderID: rs.confirmed, ReturnsOrderNumber: "RO2", ReceiptDate: returnsDay, CreatedAt: returnsDay, CreatedBy: material,
			MaterialDocumentID: gen.NewOptUUID(material), MaterialDocumentNumber: gen.NewOptString("4900000001"),
			Items: []gen.ReturnReceiptItem{{ItemNo: 1, BillingItemNo: 1, ItemKey: gen.NewOptString("BRACKET-M8"), Description: "Bracket",
				Quantity: gen.Quantity{Value: "1", Unit: "KG"}, Cost: gen.NewOptMoney(gen.Money{Amount: "6.00", Currency: "EUR"}),
				DeliveryID: gen.NewOptUUID(rs.delivery), DeliveryNo: gen.NewOptInt32(1)}}},
		{ID: rs.reversed, ReceiptNo: 2, ReturnsOrderID: rs.confirmed, ReturnsOrderNumber: "RO2", ReceiptDate: returnsDay, CreatedAt: returnsDay, CreatedBy: material,
			ReversalDate: gen.NewOptDate(returnsDay), ReversalMaterialDocumentID: gen.NewOptUUID(material), ReversalMaterialDocumentNumber: gen.NewOptString("4900000003"),
			Items: []gen.ReturnReceiptItem{{ItemNo: 2, BillingItemNo: 2, Description: "Service", Quantity: gen.Quantity{Value: "1", Unit: "KG"}}}}}}
	deliveries := gen.SalesDeliveryPage{Items: []gen.SalesDelivery{
		{ID: rs.delivery, DeliveryNo: 1, SalesOrderID: rs.order, SalesOrderNumber: "SO1", DeliveryDate: returnsDay, CreatedAt: returnsDay, CreatedBy: material,
			MaterialDocumentID: gen.NewOptUUID(material), Items: []gen.SalesDeliveryItem{{ItemNo: 2, Description: "Service", Quantity: gen.Quantity{Value: "1", Unit: "KG"}},
				{ItemNo: 1, Description: "Bracket", Quantity: gen.Quantity{Value: "2.5", Unit: "KG"}}}},
		{ID: uuid.New(), DeliveryNo: 2, SalesOrderID: rs.order, SalesOrderNumber: "SO1", DeliveryDate: returnsDay, CreatedAt: returnsDay, CreatedBy: material,
			MaterialDocumentID: gen.NewOptUUID(material), ReversalDate: gen.NewOptDate(returnsDay),
			Items: []gen.SalesDeliveryItem{{ItemNo: 1, Description: "Bracket", Quantity: gen.Quantity{Value: "1", Unit: "KG"}}}},
		{ID: uuid.New(), DeliveryNo: 3, SalesOrderID: rs.order, SalesOrderNumber: "SO1", DeliveryDate: returnsDay, CreatedAt: returnsDay, CreatedBy: material,
			Items: []gen.SalesDeliveryItem{{ItemNo: 1, Description: "Bracket", Quantity: gen.Quantity{Value: "1", Unit: "KG"}}}}}}
	units := gen.OrgUnitPage{Items: []gen.OrgUnit{{ID: rs.location, Code: "0001", Name: "Main store", Kind: "storage_location", Status: "active",
		LegalEntityID: rs.company, CreatedAt: returnsDay, UpdatedAt: returnsDay, Version: 1}}}
	byID := func(prefix string, found func(id string) (gen.ReturnsOrder, *gen.CreditMemoRequest, bool)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			o, c, ok := found(strings.TrimPrefix(r.URL.Path, prefix))
			switch {
			case !ok:
				answer(404, problemJSON(404, "request.not_found"))(w, r)
			case c != nil:
				answerOf(t, c)(w, r)
			default:
				answerOf(t, &o)(w, r)
			}
		}
	}
	rs.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                 func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(perms...))(w, r) },
		"GET /v1/legal-entities":     answerOf(t, &gen.LegalEntityPage{Items: []gen.LegalEntity{{ID: rs.company, Code: "2000", Name: "Acme GmbH"}}}),
		"GET /v1/legal-entities/":    answer(200, `{"legal_entity_id":"`+rs.company.String()+`","date":"2026-11-21","time_zone":"Europe/Berlin"}`),
		"GET /v1/billing-documents/": answerOf(t, &doc),
		"GET /v1/returns-orders":     answerOf(t, &gen.ReturnsOrderPage{Items: []gen.ReturnsOrder{draft, confirmed}, NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/returns-orders/": byID("/v1/returns-orders/", func(id string) (gen.ReturnsOrder, *gen.CreditMemoRequest, bool) {
			o, ok := orders[id]
			if !ok {
				return gen.ReturnsOrder{}, nil, false
			}
			return *o, nil, true
		}),
		"GET /v1/returns-orders/" + rs.confirmed.String() + "/receipts": answerOf(t, &receipts),
		"GET /v1/returns-orders/" + rs.draft.String() + "/receipts":     answerOf(t, &gen.ReturnReceiptPage{}),
		"GET /v1/sales-orders/":        answerOf(t, &deliveries),
		"GET /v1/org-units":            answerOf(t, &units),
		"GET /v1/credit-memo-requests": answerOf(t, &gen.CreditMemoRequestPage{Items: []gen.CreditMemoRequest{open, approved, posted}, NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/credit-memo-requests/": byID("/v1/credit-memo-requests/", func(id string) (gen.ReturnsOrder, *gen.CreditMemoRequest, bool) {
			c, ok := credits[id]
			return gen.ReturnsOrder{}, c, ok
		}),
	}}
	_, b, token := stubStack(t, rs.st)
	return rs, b, token
}

// TestReturnsStubbed: the list leads to each order and keeps its filters;
// a draft is confirmed at its version; a confirmed order's receipt is
// sent with the lines typed (the location, the batch, the serials and
// the delivery chosen), its standing receipt reversed; every refusal is
// said on the page with what was typed kept.
func TestReturnsStubbed(t *testing.T) {
	rs, b, token := newReturnsStub(t, returnsPerms...)
	list := b.get(ui.ReturnsPath + "?status=draft")
	status(t, "the list", list, http.StatusOK)
	holds(t, "the list", list.page(t).mainText(), "RO1", "RO2", "Defective", "Draft", "Confirmed")
	if !strings.Contains(list.body, `href="`+rs.draftPath+`"`) || !strings.Contains(list.body, "page=n2") {
		t.Error("the list: got no link to the order or to the next page")
	}
	status(t, "a filter that is no id", b.get(ui.ReturnsPath+"?billing=x"), http.StatusBadRequest)

	draft := b.get(rs.draftPath)
	status(t, "the draft", draft, http.StatusOK)
	holds(t, "the draft", draft.page(t).mainText(), "RO1", "Bracket", "Confirm")
	v := formValues(draft.page(t).form(rs.draftPath + "/" + ui.ReturnsConfirm))
	var got sentCall
	confirm := "POST /v1/returns-orders/" + rs.draft.String() + ":confirm"
	rs.st.routes[confirm] = receive(&got, 200, mustJSON(t, ptr(stubReturnsOrder(rs, rs.draft, "RO1", "confirmed"))))
	r := b.do(http.MethodPost, rs.draftPath+"/"+ui.ReturnsConfirm, v)
	if r.status != http.StatusSeeOther || r.location() != rs.draftPath+"?done=confirmed" || got.ifMatch != v.Get(ui.FieldIfMatch) || got.key == "" {
		t.Fatalf("the confirmation: got %d to %q at %q, want the order's page at its version", r.status, r.location(), got.ifMatch)
	}
	holds(t, "confirmed", b.follow(r.location()).page(t).mainText(), "The returns order was confirmed.")
	rs.st.routes[confirm] = answer(409, problemJSON(409, "sales.invalid_status"))
	r = b.do(http.MethodPost, rs.draftPath+"/"+ui.ReturnsConfirm, v)
	status(t, "confirmed already", r, http.StatusConflict)
	holds(t, "confirmed already", r.page(t).mainText(), "no longer a draft")

	page := b.get(rs.confirmedPath)
	status(t, "the confirmed order", page, http.StatusOK)
	holds(t, "the confirmed order", page.page(t).mainText(), "4900000001", "4900000003", "6.00", "Reversed", "Main store", "1 · 2026-11-20 · 2.5 KG")
	if strings.Contains(page.body, "2 · 2026-11-20") || strings.Contains(page.body, "3 · 2026-11-20") {
		t.Error("the receipt's deliveries: got a reversed delivery or one without a goods issue offered")
	}
	receiveForm := formValues(page.page(t).form(rs.confirmedPath + "/" + ui.ReturnsReceipts))
	if receiveForm.Get(ui.FieldDate) != "2026-11-21" {
		t.Errorf("the receipt's date: got %q, want the company's today", receiveForm.Get(ui.FieldDate))
	}
	receiptForm := func(change url.Values) url.Values {
		f := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {"1b0e6c4e-4d6f-4f43-9a3e-5d1f2b7c9a11"}, ui.FieldDate: {"2026-11-21"}, ui.FieldRetItem: {"1"}, ui.FieldRetUnit: {"KG"},
			ui.FieldRetQuantity: {"0.5"}, ui.FieldRetLocation: {rs.location.String()}, ui.FieldRetBatch: {"B1"}, ui.FieldRetSerials: {"S1, S2"},
			ui.FieldRetDelivery: {rs.delivery.String()}}
		for k, val := range change {
			f[k] = val
		}
		return f
	}
	receipts := "POST /v1/returns-orders/" + rs.confirmed.String() + "/receipts"
	rs.st.routes[receipts] = receive(&got, 201, `{"id":"`+rs.receipt.String()+`","receipt_no":3,"returns_order_id":"`+rs.confirmed.String()+
		`","returns_order_number":"RO2","receipt_date":"2026-11-21","items":[],"created_at":"2026-11-21T00:00:00Z","created_by":"`+rs.receipt.String()+`"}`)
	r = b.do(http.MethodPost, rs.confirmedPath+"/"+ui.ReturnsReceipts, receiptForm(nil))
	if r.status != http.StatusSeeOther || r.location() != rs.confirmedPath+"?done=received" || got.key != "1b0e6c4e-4d6f-4f43-9a3e-5d1f2b7c9a11" {
		t.Fatalf("the receipt: got %d to %q with key %q, want the order's page", r.status, r.location(), got.key)
	}
	want := `{"receipt_date":"2026-11-21","items":[{"item_no":1,"quantity":{"value":"0.5","unit":"KG"},"storage_location_id":"` + rs.location.String() +
		`","batch_number":"B1","serial_numbers":["S1","S2"],"delivery_id":"` + rs.delivery.String() + `"}]}`
	if got.body != want {
		t.Errorf("the receipt: got %s, want %s", got.body, want)
	}
	for name, tc := range map[string]struct {
		change url.Values
		want   string
	}{
		"no quantity":        {url.Values{ui.FieldRetQuantity: {""}}, "Enter a quantity for at least one item."},
		"a quantity of none": {url.Values{ui.FieldRetQuantity: {"0"}}, "Enter a quantity greater than zero."},
		"no date":            {url.Values{ui.FieldDate: {""}}, "Enter"},
		"a location no id":   {url.Values{ui.FieldRetLocation: {"x"}}, "The ERP refused this line."},
		"not the page's":     {url.Values{ui.FieldRetBatch: {}}, "Enter a quantity for at least one item."},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.do(http.MethodPost, rs.confirmedPath+"/"+ui.ReturnsReceipts, receiptForm(tc.change))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.want)
		})
	}
	rs.st.routes[receipts] = answer(422, `{"type":"about:blank","title":"x","status":422,"code":"sales.exceeds_open_quantity","errors":[{"field":"items[0].quantity","code":"sales.exceeds_open_quantity","message":"m"}]}`)
	r = b.do(http.MethodPost, rs.confirmedPath+"/"+ui.ReturnsReceipts, receiptForm(nil))
	status(t, "more than expected", r, http.StatusUnprocessableEntity)
	holds(t, "more than expected", r.page(t).mainText(), "Nothing was received", "More than is still expected of this item.")
	if !strings.Contains(r.body, `value="B1"`) || strings.Contains(r.body, `value="1b0e6c4e-4d6f-4f43-9a3e-5d1f2b7c9a11"`) {
		t.Error("more than expected: got the batch dropped or the refused key kept (the API keeps its refusal under it)")
	}
	rs.st.routes[receipts] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the receipt: unavailable", b.do(http.MethodPost, rs.confirmedPath+"/"+ui.ReturnsReceipts, receiptForm(nil)), http.StatusServiceUnavailable)

	reverse := ui.ReturnsReceiptPath(rs.confirmed.String(), rs.receipt.String())
	if !strings.Contains(page.body, `action="`+reverse+`"`) || strings.Contains(page.body, ui.ReturnsReceiptPath(rs.confirmed.String(), rs.reversed.String())) {
		t.Error("the reversals: got none for the standing receipt, or one for the reversed")
	}
	rv := formValues(page.page(t).form(reverse))
	route := "POST /v1/returns-orders/" + rs.confirmed.String() + "/receipts/" + rs.receipt.String() + ":reverse"
	rs.st.routes[route] = receive(&got, 200, `{"id":"`+rs.receipt.String()+`","receipt_no":1,"returns_order_id":"`+rs.confirmed.String()+
		`","returns_order_number":"RO2","receipt_date":"2026-11-20","items":[],"created_at":"2026-11-21T00:00:00Z","created_by":"`+rs.receipt.String()+`"}`)
	r = b.do(http.MethodPost, reverse, rv)
	if r.status != http.StatusSeeOther || r.location() != rs.confirmedPath+"?done=reversed" || got.ifMatch != rv.Get(ui.FieldIfMatch) {
		t.Fatalf("the reversal: got %d to %q at %q, want the order's page at its version", r.status, r.location(), got.ifMatch)
	}
	rs.st.routes[route] = answer(409, problemJSON(409, "sales.receipt_credited"))
	r = b.do(http.MethodPost, reverse, rv)
	status(t, "credited", r, http.StatusConflict)
	holds(t, "credited", r.page(t).mainText(), "can no longer be reversed")

	for name, tc := range map[string]struct {
		method, path string
		status       int
	}{
		"no order":            {http.MethodGet, ui.ReturnsPath + "/x", http.StatusNotFound},
		"an order not found":  {http.MethodGet, returnsOrderPath(uuid.New()), http.StatusNotFound},
		"no order to confirm": {http.MethodPost, ui.ReturnsPath + "/x/" + ui.ReturnsConfirm, http.StatusNotFound},
		"no order to receive": {http.MethodPost, ui.ReturnsPath + "/x/" + ui.ReturnsReceipts, http.StatusNotFound},
		"no receipt":          {http.MethodPost, rs.confirmedPath + "/" + ui.ReturnsReceipts + "/x/" + ui.ReturnsReverse, http.StatusNotFound},
		"confirm without tag": {http.MethodPost, rs.draftPath + "/" + ui.ReturnsConfirm, http.StatusBadRequest},
		"reverse without tag": {http.MethodPost, reverse, http.StatusBadRequest},
		"receive without key": {http.MethodPost, rs.confirmedPath + "/" + ui.ReturnsReceipts, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			status(t, name, b.do(tc.method, tc.path, url.Values{"csrf_token": {token}}), tc.status)
		})
	}
}

// TestReturnsFormStubbed: a posted document's page leads to the form,
// which sends the reason and the quantities typed and goes to the new
// order; what is wrong is said with what was typed kept.
func TestReturnsFormStubbed(t *testing.T) {
	rs, b, token := newReturnsStub(t, returnsPerms...)
	doc := b.get(billingDocumentPath(rs.billing))
	for _, link := range []string{ui.NewReturnsFor(rs.billing.String()), ui.NewCreditsFor(rs.billing.String(), "")} {
		if !strings.Contains(doc.body, `href="`+strings.ReplaceAll(link, "&", "&amp;")+`"`) {
			t.Errorf("the posted document: got no link to %s", link)
		}
	}
	path := ui.NewReturnsFor(rs.billing.String())
	f := b.get(path)
	status(t, "the form", f, http.StatusOK)
	holds(t, "the form", f.page(t).mainText(), "BD1", "BP7 Northwind", "Bracket")
	key := formValues(f.page(t).form(ui.NewReturnsPath)).Get(ui.FieldIdempotency)
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {key}, ui.ReturnsBilling: {rs.billing.String()}, ui.FieldRetReason: {"defective"},
			ui.FieldRetText: {"Cracked"}, ui.FieldRetItem: {"1"}, ui.FieldRetUnit: {"KG"}, ui.FieldRetQuantity: {"1.5"}}
		for k, val := range change {
			v[k] = val
		}
		return v
	}
	var got sentCall
	rs.st.routes["POST /v1/returns-orders"] = receive(&got, 201, mustJSON(t, ptr(stubReturnsOrder(rs, rs.draft, "RO1", "draft"))))
	r := b.do(http.MethodPost, ui.NewReturnsPath, form(url.Values{ui.FieldRetQuantity: {"1.5"}}))
	if r.status != http.StatusSeeOther || r.location() != rs.draftPath+"?done=created" || got.key != key {
		t.Fatalf("the creation: got %d to %q with key %q, want the new order's page", r.status, r.location(), got.key)
	}
	want := `{"billing_document_id":"` + rs.billing.String() + `","reason":"defective","reason_text":"Cracked","items":[{"billing_item_no":1,"quantity":{"value":"1.5","unit":"KG"}}]}`
	if got.body != want {
		t.Errorf("the creation: got %s, want %s", got.body, want)
	}
	for name, tc := range map[string]struct {
		change url.Values
		want   string
	}{
		"no reason":     {url.Values{ui.FieldRetReason: {"bored"}}, "Choose a reason from the list."},
		"long words":    {url.Values{ui.FieldRetText: {strings.Repeat("x", 501)}}, "500"},
		"nothing":       {url.Values{ui.FieldRetQuantity: {""}}, "Enter a quantity for at least one item."},
		"no quantity":   {url.Values{ui.FieldRetQuantity: {"lots"}}, "Enter a quantity greater than zero."},
		"no document":   {url.Values{ui.ReturnsBilling: {"x"}}, ""},
		"not the lines": {url.Values{ui.FieldRetUnit: {}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.do(http.MethodPost, ui.NewReturnsPath, form(tc.change))
			if r.status != http.StatusUnprocessableEntity && r.status != http.StatusBadRequest {
				t.Errorf("got %d, want the form again", r.status)
			}
			holds(t, name, r.page(t).mainText(), tc.want)
		})
	}
	rs.st.routes["POST /v1/returns-orders"] = answer(422, `{"type":"about:blank","title":"x","status":422,"code":"sales.exceeds_returnable_quantity","errors":[{"field":"items[0].quantity","code":"sales.exceeds_returnable_quantity","message":"m"}]}`)
	r = b.do(http.MethodPost, ui.NewReturnsPath, form(nil))
	status(t, "too much", r, http.StatusUnprocessableEntity)
	holds(t, "too much", r.page(t).mainText(), "The returns order was not created", "More than is billed and not returned yet")
	if !strings.Contains(r.body, `value="1.5"`) || !strings.Contains(r.body, "Cracked") {
		t.Error("too much: got what was typed dropped")
	}
	rs.st.routes["POST /v1/returns-orders"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, ui.NewReturnsPath, form(nil)), http.StatusServiceUnavailable)
	holds(t, "no document named", b.get(ui.NewReturnsPath).page(t).mainText(), "No billing document chosen")
	status(t, "a document that is no id", b.get(ui.NewReturnsPath+"?billing=x"), http.StatusBadRequest)
	rs.st.routes["GET /v1/billing-documents/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such document", b.get(path), http.StatusNotFound)
	rs.st.routes["GET /v1/billing-documents/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	status(t, "a document refused", b.get(path), http.StatusForbidden)
	rs.st.routes["GET /v1/billing-documents/"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "a document unread", b.get(path), http.StatusServiceUnavailable)
}

// TestCreditsStubbed: the list leads to each request; an open request is
// approved, or rejected with its reason; an approved one posted on the
// date typed; a posted one's credit paid out; the form creates one by
// amount or by a returns order; refusals are said with what was typed.
func TestCreditsStubbed(t *testing.T) {
	rs, b, token := newReturnsStub(t, returnsPerms...)
	list := b.get(ui.CreditsPath + "?returns=" + rs.confirmed.String())
	status(t, "the list", list, http.StatusOK)
	holds(t, "the list", list.page(t).mainText(), "CR1", "CR3", "CI9", "Waiting for approval", "Posted")
	status(t, "a filter that is no id", b.get(ui.CreditsPath+"?returns=x"), http.StatusBadRequest)

	open := b.get(rs.openPath)
	holds(t, "the open request", open.page(t).mainText(), "CR1", "Goodwill", "Approve", "Reject")
	var got sentCall
	answered := mustJSON(t, ptr(stubCredit(rs, rs.open, "CR1", "approved")))
	for verb, op := range map[string]string{ui.CreditsRelease: ":release", ui.CreditsDecline: ":decline"} {
		action := rs.openPath + "/" + verb
		v := formValues(open.page(t).form(action))
		v.Set(ui.FieldComment, "Not ours")
		rs.st.routes["POST /v1/credit-memo-requests/"+rs.open.String()+op] = receive(&got, 200, answered)
		r := b.do(http.MethodPost, action, v)
		if r.status != http.StatusSeeOther || !strings.HasPrefix(r.location(), rs.openPath+"?done=") || got.ifMatch != `"3"` {
			t.Errorf("%s: got %d to %q at %q, want the request's page at its version", verb, r.status, r.location(), got.ifMatch)
		}
		if verb == ui.CreditsDecline && got.body != `{"reason":"Not ours"}` {
			t.Errorf("the rejection: got %s, want its reason", got.body)
		}
	}
	v := formValues(open.page(t).form(rs.openPath + "/" + ui.CreditsDecline))
	r := b.do(http.MethodPost, rs.openPath+"/"+ui.CreditsDecline, v)
	status(t, "a rejection without reason", r, http.StatusUnprocessableEntity)
	rs.st.routes["POST /v1/credit-memo-requests/"+rs.open.String()+":release"] = answer(409, problemJSON(409, "request.version_mismatch"))
	r = b.do(http.MethodPost, rs.openPath+"/"+ui.CreditsRelease, formValues(open.page(t).form(rs.openPath+"/"+ui.CreditsRelease)))
	status(t, "a stale approval", r, http.StatusConflict)
	holds(t, "a stale approval", r.page(t).mainText(), "changed since you opened it")

	approved := creditRequestPath(rs.approved)
	post := approved + "/" + ui.CreditsPost
	pv := formValues(b.get(approved).page(t).form(post))
	pv.Set(ui.FieldDate, "2026-11-21")
	rs.st.routes["POST /v1/credit-memo-requests/"+rs.approved.String()+":post"] = receive(&got, 200, mustJSON(t, ptr(stubCredit(rs, rs.approved, "CR2", "posted"))))
	r = b.do(http.MethodPost, post, pv)
	if r.status != http.StatusSeeOther || r.location() != approved+"?done=posted" || got.body != `{"posting_date":"2026-11-21"}` {
		t.Errorf("the posting: got %d to %q with %s, want the request's page and the date", r.status, r.location(), got.body)
	}
	pv.Set(ui.FieldDate, "soon")
	status(t, "a posting date of no shape", b.do(http.MethodPost, post, pv), http.StatusUnprocessableEntity)

	refund := rs.postPath + "/" + ui.CreditsRefund
	posted := b.get(rs.postPath)
	holds(t, "the posted request", posted.page(t).mainText(), "CI9", "1800000001", "RO2", "Pay the credit out")
	rv := formValues(posted.page(t).form(refund))
	rv.Set(ui.FieldRefundMethod, "T")
	rv.Set(ui.FieldRefundRef, "Ask 7")
	rs.st.routes["POST /v1/credit-memo-requests/"+rs.posted.String()+":refund"] = receive(&got, 201, refundJSON(rs))
	r = b.do(http.MethodPost, refund, rv)
	if r.status != http.StatusSeeOther || r.location() != rs.postPath+"?done=refunded" || got.body != `{"payment_method":"T","reference":"Ask 7"}` {
		t.Errorf("the refund: got %d to %q with %s, want the request's page", r.status, r.location(), got.body)
	}
	for name, change := range map[string][2]string{"a method of no shape": {"tt", ""}, "a long reference": {"", strings.Repeat("r", 41)}} {
		rv.Set(ui.FieldRefundMethod, change[0])
		rv.Set(ui.FieldRefundRef, change[1])
		r = b.do(http.MethodPost, refund, rv)
		status(t, name, r, http.StatusUnprocessableEntity)
	}
	rs.st.routes["POST /v1/credit-memo-requests/"+rs.posted.String()+":refund"] = answer(409, problemJSON(409, "receivables.nothing_to_refund"))
	rv.Set(ui.FieldRefundMethod, "")
	rv.Set(ui.FieldRefundRef, "")
	r = b.do(http.MethodPost, refund, rv)
	status(t, "nothing to refund", r, http.StatusConflict)
	holds(t, "nothing to refund", r.page(t).mainText(), "Nothing of the credit memo is left to pay out")
	rs.st.routes["POST /v1/credit-memo-requests/"+rs.posted.String()+":refund"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "refund unavailable", b.do(http.MethodPost, refund, rv), http.StatusServiceUnavailable)

	for name, tc := range map[string]struct {
		method, path string
		status       int
	}{
		"no request":         {http.MethodGet, ui.CreditsPath + "/x", http.StatusNotFound},
		"a request missing":  {http.MethodGet, creditRequestPath(uuid.New()), http.StatusNotFound},
		"no request to act":  {http.MethodPost, ui.CreditsPath + "/x/" + ui.CreditsRelease, http.StatusNotFound},
		"an act without tag": {http.MethodPost, rs.openPath + "/" + ui.CreditsRelease, http.StatusBadRequest},
		"a create, no key":   {http.MethodPost, ui.NewCreditsPath, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			status(t, name, b.do(tc.method, tc.path, url.Values{"csrf_token": {token}}), tc.status)
		})
	}
	creditsForm(t, rs, b, token)
}

// creditsForm: the form by amount sends the reason and the amounts typed;
// by a returns order only its id (the reason optional); what is wrong is
// said with what was typed kept.
func creditsForm(t *testing.T, rs *returnsStub, b *browser, token string) {
	t.Helper()
	path := ui.NewCreditsFor(rs.billing.String(), "")
	f := b.get(path)
	status(t, "the form by amount", f, http.StatusOK)
	holds(t, "the form by amount", f.page(t).mainText(), "BD1", "Bracket", "25.03")
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.CreditsBilling: {rs.billing.String()}, ui.FieldCreditsReason: {"Goodwill"},
			ui.FieldRetItem: {"1"}, ui.FieldRetUnit: {"EUR"}, ui.FieldRetQuantity: {"10.00"}}
		for k, val := range change {
			v[k] = val
		}
		return v
	}
	var got sentCall
	rs.st.routes["POST /v1/credit-memo-requests"] = receive(&got, 201, mustJSON(t, ptr(stubCredit(rs, rs.open, "CR1", "open"))))
	r := b.do(http.MethodPost, ui.NewCreditsPath, form(nil))
	want := `{"billing_document_id":"` + rs.billing.String() + `","reason":"Goodwill","items":[{"billing_item_no":1,"net_amount":{"amount":"10.00","currency":"EUR"}}]}`
	if r.status != http.StatusSeeOther || r.location() != rs.openPath+"?done=created" || got.body != want {
		t.Errorf("the request by amount: got %d to %q with %s, want %s", r.status, r.location(), got.body, want)
	}
	r = b.do(http.MethodPost, ui.NewCreditsPath, form(url.Values{ui.CreditsReturns: {rs.confirmed.String()}, ui.FieldCreditsReason: {""}, ui.FieldRetItem: {}}))
	want = `{"billing_document_id":"` + rs.billing.String() + `","returns_order_id":"` + rs.confirmed.String() + `"}`
	if r.status != http.StatusSeeOther || got.body != want {
		t.Errorf("the request by returns: got %d with %s, want %s", r.status, got.body, want)
	}
	byReturns := b.get(ui.NewCreditsFor(rs.billing.String(), rs.confirmed.String()))
	holds(t, "the form by returns", byReturns.page(t).mainText(), "RO2", "For what the returns order received")
	for name, change := range map[string]url.Values{
		"no reason":         {ui.FieldCreditsReason: {""}},
		"a long reason":     {ui.FieldCreditsReason: {strings.Repeat("x", 501)}},
		"an amount of none": {ui.FieldRetQuantity: {"0"}},
		"a returns no id":   {ui.CreditsReturns: {"x"}},
		"a document, no id": {ui.CreditsBilling: {"x"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.do(http.MethodPost, ui.NewCreditsPath, form(change))
			if r.status < 400 {
				t.Errorf("got %d, want the form again", r.status)
			}
		})
	}
	rs.st.routes["POST /v1/credit-memo-requests"] = answer(422, `{"type":"about:blank","title":"x","status":422,"code":"sales.exceeds_billed_amount","errors":[{"field":"items[0].net_amount","code":"sales.exceeds_billed_amount","message":"m"}]}`)
	r = b.do(http.MethodPost, ui.NewCreditsPath, form(nil))
	status(t, "too much", r, http.StatusUnprocessableEntity)
	holds(t, "too much", r.page(t).mainText(), "The credit memo request was not created", "More than is billed of this item")
	rs.st.routes["POST /v1/credit-memo-requests"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.do(http.MethodPost, ui.NewCreditsPath, form(nil)), http.StatusServiceUnavailable)
	rs.st.routes["GET /v1/returns-orders/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such returns order", b.get(ui.NewCreditsFor(rs.billing.String(), uuid.NewString())), http.StatusNotFound)
	rs.st.routes["GET /v1/returns-orders/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	status(t, "a returns order refused", b.get(ui.NewCreditsFor(rs.billing.String(), uuid.NewString())), http.StatusOK)
	rs.st.routes["GET /v1/returns-orders/"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "a returns order unread", b.get(ui.NewCreditsFor(rs.billing.String(), uuid.NewString())), http.StatusServiceUnavailable)
}

// refundJSON is the customer refund a credit's refund creates.
func refundJSON(rs *returnsStub) string {
	id := rs.posted.String()
	return `{"id":"` + id + `","version":1,"created_at":"2026-11-21T00:00:00Z","created_by":"` + id + `","updated_at":"2026-11-21T00:00:00Z",` +
		`"document_number":"RF1","status":"requested","legal_entity_id":"` + rs.company.String() + `","company_code":"2000","company_name":"Acme GmbH",` +
		`"customer_id":"` + id + `","customer_number":"BP7","customer_name":"Northwind","amount":{"amount":"10.50","currency":"EUR"},` +
		`"requested_on":"2026-11-21","items":[]}`
}

// TestReturnsBarred: a person who may only read sees the lists and pages
// with no action, no form, and the forms barred (403) with nothing read.
func TestReturnsBarred(t *testing.T) {
	rs, b, _ := newReturnsStub(t, permReadSalesReturns, permReadCredits, permReadBilling)
	page := b.get(rs.draftPath)
	if strings.Contains(page.body, "/"+ui.ReturnsConfirm+`"`) {
		t.Error("a reader: got the confirmation offered")
	}
	if strings.Contains(b.get(rs.confirmedPath).body, `/receipts"`) {
		t.Error("a reader: got the receipt's form")
	}
	holds(t, "a reader's request", b.get(rs.openPath).page(t).mainText(), "Waiting for approval by a person who may approve")
	holds(t, "a reader's approved request", b.get(creditRequestPath(rs.approved)).page(t).mainText(), "waiting to be posted by a person")
	status(t, "the returns form", b.get(ui.NewReturnsFor(rs.billing.String())), http.StatusForbidden)
	status(t, "the credit form", b.get(ui.NewCreditsFor(rs.billing.String(), "")), http.StatusForbidden)
	if strings.Contains(b.get(billingDocumentPath(rs.billing)).body, ui.NewReturnsPath) {
		t.Error("a reader: got the returns form linked from the document")
	}
}
