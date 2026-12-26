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
)

// billingStub is a stub API holding three billing documents (one created,
// one posted and then cancelled, one in a status the workspace does not
// know) and the order they bill; perms are the person's permissions, down
// names the one call that answers 503 ("" for none), and created, posted
// and cancelled answer the three writes, counted in writes.
type billingStub struct {
	st                         *stubbed
	perms, down                atomic.Value
	created, posted, cancelled atomic.Value
	orderRead                  atomic.Value
	writes                     atomic.Int32
	open, cancelledDoc, odd    uuid.UUID
	order, company             uuid.UUID
}

// billingPerms are every permission the billing screens hide by.
var billingPerms = []string{permReadBilling, permWriteBilling, permPostBilling, permReadSalesOrders, permReadReceivables, permReadEntries,
	permReadSuppliers, permReadCompanies}

// stubbedBilling is a billing document of the order in the status.
func stubbedBilling(id, order uuid.UUID, number, status string) gen.BillingDocument {
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	return gen.BillingDocument{ID: id, Version: 3, DocumentNumber: number, CompanyCode: "2000", CompanyName: "Acme GmbH", CustomerID: order,
		CustomerNumber: "BP7", CustomerName: "Northwind", SalesOrderID: order, SalesOrderNumber: "SO1", PaymentTermCode: "NT30", BillingDate: day,
		Currency: "EUR", NetAmount: eur("25.03"), Status: status, Items: []gen.BillingDocumentItem{{ItemNo: 1, OrderItemNo: 1, Description: "Bracket",
			ItemKey: gen.NewOptString("BRACKET-M8"), Quantity: gen.Quantity{Value: "2.5", Unit: "KG"}, UnitPrice: eur("10.01"), PriceUnit: 1,
			NetAmount: eur("25.03"), CreditedAmount: eur("0.00"), AccountNumber: "400000", AccountName: "Revenue", TaxCode: gen.NewOptString("S5"),
			TaxJurisdiction: gen.NewOptString("DU")}},
		BillTo: gen.NewOptSalesOrderParty(gen.SalesOrderParty{PartnerID: uuid.New(), PartnerNumber: "BP8", PartnerName: "Northwind Billing"}),
		Payer:  gen.NewOptSalesOrderParty(gen.SalesOrderParty{PartnerID: billingPayer})}
}

// billingPayer is the payer of the stub's billing documents and order,
// which the API gives no number or name of: the pages show its id.
var billingPayer = uuid.New()

// newBillingStub is the stub behind a signed-in browser, and its CSRF
// token; the list has a next page, and every write answers 200 or 201
// until a test says otherwise.
func newBillingStub(t *testing.T) (*billingStub, *browser, string) {
	t.Helper()
	bs := &billingStub{open: uuid.New(), cancelledDoc: uuid.New(), odd: uuid.New(), order: uuid.New(), company: uuid.New()}
	bs.perms.Store(billingPerms)
	bs.down.Store("")
	open := stubbedBilling(bs.open, bs.order, "BD1", "created")
	cancelled := stubbedBilling(bs.cancelledDoc, bs.order, "BD2", "cancelled")
	day := cancelled.BillingDate
	by := uuid.New()
	cancelled.PostingDate, cancelled.CustomerInvoiceID, cancelled.CustomerInvoiceNumber = gen.NewOptDate(day), gen.NewOptUUID(by), gen.NewOptString("CI1")
	cancelled.JournalEntryID, cancelled.JournalEntryYear, cancelled.JournalEntryNumber = gen.NewOptUUID(by), gen.NewOptInt32(2026), gen.NewOptString("1800000001")
	cancelled.Cancellation = gen.NewOptBillingCancellation(gen.BillingCancellation{DocumentNumber: "BD3", CancellationDate: day, Reason: "Wrong price",
		CustomerInvoiceID: gen.NewOptUUID(by), CustomerInvoiceNumber: gen.NewOptString("CI2"), JournalEntryID: gen.NewOptUUID(by), CreatedBy: by})
	odd := stubbedBilling(bs.odd, bs.order, "BD4", "reversed")
	docs := map[string]*gen.BillingDocument{bs.open.String(): &open, bs.cancelledDoc.String(): &cancelled, bs.odd.String(): &odd}
	order := gen.SalesOrder{ID: bs.order, Version: 2, DocumentNumber: "SO1", LegalEntityID: bs.company, CompanyCode: "2000", CompanyName: "Acme GmbH", CustomerNumber: "BP7",
		CustomerName: "Northwind", OrderDate: day, Currency: "EUR", NetAmount: eur("50.05"), PaymentTermCode: "NT30", Status: "confirmed", CreditBlock: "none",
		BillTo: gen.SalesOrderParty{PartnerID: uuid.New(), PartnerNumber: "BP8", PartnerName: "Northwind Billing"}, Payer: gen.SalesOrderParty{PartnerID: billingPayer},
		Items: []gen.SalesOrderItem{{ItemNo: 1, Description: "Bracket", Quantity: gen.Quantity{Value: "5", Unit: "KG"},
			UnitPrice: eur("10.01"), PriceUnit: 1, NetAmount: eur("50.05"), AccountNumber: "400000", AccountName: "Revenue",
			DeliveredQuantity: gen.Quantity{Value: "2.5", Unit: "KG"}, InDeliveryQuantity: gen.Quantity{Value: "0", Unit: "KG"},
			BilledQuantity: gen.Quantity{Value: "0", Unit: "KG"}, ReturnedQuantity: gen.Quantity{Value: "0", Unit: "KG"}}}}
	createdJSON, err := open.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	bs.created.Store(answer(201, string(createdJSON)))
	bs.posted.Store(answerOf(t, &open))
	bs.cancelled.Store(answerOf(t, &cancelled))
	bs.orderRead.Store(answerOf(t, &order))
	write := func(v *atomic.Value) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			bs.writes.Add(1)
			v.Load().(http.HandlerFunc)(w, r)
		}
	}
	routes := map[string]http.HandlerFunc{
		"GET /v1/me": func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(bs.perms.Load().([]string)...))(w, r) },
		"GET /v1/billing-documents": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("document_number") == "REFUSED" {
				answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
				return
			}
			answerOf(t, &gen.BillingDocumentPage{Items: []gen.BillingDocument{open, cancelled, odd}, NextPageToken: gen.NewOptString("n2")})(w, r)
		},
		"GET /v1/billing-documents/": func(w http.ResponseWriter, r *http.Request) {
			d, ok := docs[strings.TrimPrefix(r.URL.Path, "/v1/billing-documents/")]
			if !ok {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			answerOf(t, d)(w, r)
		},
		"POST /v1/billing-documents": write(&bs.created),
		"POST /v1/billing-documents/": func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ":post") {
				write(&bs.posted)(w, r)
				return
			}
			write(&bs.cancelled)(w, r)
		},
		"GET /v1/sales-orders/":   func(w http.ResponseWriter, r *http.Request) { bs.orderRead.Load().(http.HandlerFunc)(w, r) },
		"GET /v1/legal-entities/": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"Europe/Berlin"}`, bs.company)),
		"GET /v1/principal-names": answerOf(t, &gen.PrincipalNames{Items: []gen.PrincipalName{{ID: by, DisplayName: "Carla", Kind: "human"}}}),
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	bs.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key, h := range routes {
		bs.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if bs.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, bs.st)
	return bs, b, token
}

// TestBillingStubbed: the list with a next page asked for by the API's
// token, a filter that is not an id refused before the API is asked, the
// list of one order leading to it; a created document with its two
// actions, a posted and cancelled one with its invoice, entry, credit
// memo and who cancelled it and no action, one in a status the workspace
// does not know as it is, without an action; a reader who may not post is
// told so.
func TestBillingStubbed(t *testing.T) {
	bs, b, _ := newBillingStub(t)
	order := bs.order.String()
	for name, tc := range map[string]struct {
		path  string
		code  int
		wants []string
	}{
		"the list": {"/billing?page=n1", http.StatusOK, []string{"BD1", "Northwind BP7", "SO1", "2000 Acme GmbH", "25.03", "Not posted", "Cancelled", "reversed",
			`href="/billing?page=n2"`, `href="` + billingDocumentPath(bs.open) + `"`}},
		"an order's":            {"/billing?order=" + order, http.StatusOK, []string{"Open the sales order", `href="/sales-orders/` + order + `"`}},
		"a filter":              {"/billing?legal_entity_id=x", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"a status and a number": {"/billing?status=posted&number=BD1", http.StatusOK, []string{"BD1", `aria-current="page"`}},
		"refused":               {"/billing?number=REFUSED", http.StatusForbidden, []string{"The billing documents cannot be shown", "identity.permission_missing"}},
		"created": {billingDocumentPath(bs.open), http.StatusOK, []string{"Billing document BD1", "Not posted", "Not posted yet", "BRACKET-M8", "Bracket",
			"2.5", "KG", "10.01", "S5 DU", "400000 Revenue", `action="` + billingDocumentPath(bs.open) + `/post"`,
			`action="` + billingDocumentPath(bs.open) + `/cancel"`, "It posted nothing"}},
		"cancelled": {billingDocumentPath(bs.cancelledDoc) + "?done=cancelled", http.StatusOK, []string{"The billing document was cancelled.", "CI1", "1800000001",
			"2026", "BD3", "Wrong price", "Carla", `href="/customer-invoices/`, `href="/journal/entries/`, "The credit memo", "The customer"}},
		"odd":       {billingDocumentPath(bs.odd), http.StatusOK, []string{"reversed"}},
		"not found": {billingDocumentPath(uuid.New()), http.StatusNotFound, nil},
		"no id":     {"/billing/x", http.StatusNotFound, nil},
	} {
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
	for _, id := range []uuid.UUID{bs.cancelledDoc, bs.odd} {
		if p := b.get(billingDocumentPath(id)).page(t); strings.Contains(p.raw, `/cancel"`) || strings.Contains(p.raw, `/post"`) {
			t.Errorf("document %s: got an action offered, want none", id)
		}
	}
	bs.perms.Store([]string{permReadBilling})
	p := b.get(billingDocumentPath(bs.open)).page(t)
	holds(t, "a reader's document", p.mainText(), "You may read billing documents but not post or cancel them.")
	if strings.Contains(p.raw, `href="/sales-orders/`) || strings.Contains(p.raw, `href="/customers/`) || strings.Contains(p.raw, `/cancel"`) {
		t.Errorf("a reader's document: got a link or a form they may not use in %s", p.mainText())
	}
	if l := b.get("/billing?order=" + order).page(t); strings.Contains(l.raw, `href="/sales-orders/`) {
		t.Error("a reader's list of an order: got the order's page offered, want none without sales.order.read")
	}
}

// TestBillingFormStubbed: the form shows the order with what is ordered,
// delivered and billed of it, dated its company's today; without an order
// it says where an order is billed from, an order that is no id is
// refused, one not found is not found, one the API refuses is said in its
// place; a person who may not read orders gets the form alone; one who may
// not bill gets no form, nothing read and nothing sent.
func TestBillingFormStubbed(t *testing.T) {
	t.Parallel()
	bs, b, token := newBillingStub(t)
	form := "/billing/new?order=" + bs.order.String()
	r := b.get(form)
	status(t, "the form", r, http.StatusOK)
	holds(t, "the form", r.page(t).mainText(), "Bill a sales order", "SO1", "BP7 Northwind", "2000 Acme GmbH", "Bracket", "Ordered", "Delivered", "Billed",
		"Bill the order")
	if got := field(formTo(r.page(t), "/billing/new"), "date"); got != "2026-11-03" {
		t.Errorf("the billing date: got %q, want the company's today", got)
	}
	none := b.get("/billing/new")
	status(t, "no order", none, http.StatusOK)
	holds(t, "no order", none.page(t).mainText(), "No sales order chosen", "Open the sales orders")
	status(t, "an order that is no id", b.get("/billing/new?order=x"), http.StatusBadRequest)
	bs.orderRead.Store(answer(404, problemJSON(404, "request.not_found")))
	status(t, "an order not found", b.get(form), http.StatusNotFound)
	bs.orderRead.Store(answer(403, problemJSON(403, "identity.permission_missing")))
	refused := b.get(form)
	status(t, "an order refused", refused, http.StatusForbidden)
	holds(t, "an order refused", refused.page(t).mainText(), "The sales order cannot be shown", "Bill the order")

	bs.perms.Store([]string{permReadBilling, permWriteBilling})
	plain := b.get(form)
	status(t, "a biller who may not read orders", plain, http.StatusOK)
	if strings.Contains(plain.page(t).mainText(), "BP7 Northwind") {
		t.Error("a biller who may not read orders: got the order's facts, want the form alone")
	}

	bs.perms.Store([]string{permReadBilling})
	barred := b.get(form)
	status(t, "barred", barred, http.StatusForbidden)
	holds(t, "barred", barred.page(t).mainText(), "You cannot bill sales orders")
	sent := b.do(http.MethodPost, "/billing/new", url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "order": {bs.order.String()}})
	status(t, "barred, sent", sent, http.StatusForbidden)
	if n := bs.writes.Load(); n != 0 {
		t.Errorf("barred: got %d writes, want none", n)
	}
}

// TestBillingWritesStubbed: billing an order leads to the new document,
// whose page says so; the API's refusal of nothing to bill is explained,
// stocked items included, the date kept; a date that is not one is refused
// before the API is asked, as a form without its key or its order; posting
// and cancelling lead back to the document, which says so; a refusal is
// explained on the page with what was typed; a cancellation without a
// reason or with one too long, or a date that is not one, is refused
// before the API is asked.
func TestBillingWritesStubbed(t *testing.T) {
	bs, b, token := newBillingStub(t)
	doc := billingDocumentPath(bs.open)
	bill := func(v url.Values) response {
		form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "order": {bs.order.String()}}
		for k, vs := range v {
			form[k] = vs
		}
		return b.do(http.MethodPost, "/billing/new", form)
	}
	act := func(verb string, v url.Values) response {
		form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"3"`}}
		for k, vs := range v {
			form[k] = vs
		}
		return b.do(http.MethodPost, doc+"/"+verb, form)
	}
	if r := bill(url.Values{"date": {"2026-11-20"}}); r.status != http.StatusSeeOther || r.location() != doc+"?done=created" {
		t.Errorf("billed: got %d to %q, want 303 to the document", r.status, r.location())
	}
	holds(t, "billed", b.get(doc+"?done=created").page(t).mainText(), "The billing document was created.")
	if r := act("post", url.Values{"date": {"2026-11-21"}}); r.status != http.StatusSeeOther || r.location() != doc+"?done=posted" {
		t.Errorf("posted: got %d to %q, want 303 to the document", r.status, r.location())
	}
	if r := act("post", nil); r.status != http.StatusSeeOther {
		t.Errorf("posted today: got %d, want 303", r.status)
	}
	if r := act("cancel", url.Values{"comment": {"Wrong price"}}); r.status != http.StatusSeeOther || r.location() != doc+"?done=cancelled" {
		t.Errorf("cancelled: got %d to %q, want 303 to the document", r.status, r.location())
	}
	before := bs.writes.Load()
	bs.created.Store(answer(422, problemJSON(422, "sales.nothing_to_bill")))
	bs.posted.Store(answer(409, problemJSON(409, "sales.invalid_status")))
	bs.cancelled.Store(answer(409, problemJSON(409, "sales.billing_document_referenced")))
	for name, tc := range map[string]struct {
		r     func() response
		code  int
		wants []string
		sent  bool
	}{
		"nothing to bill": {func() response { return bill(url.Values{"date": {"2026-11-20"}}) }, http.StatusUnprocessableEntity,
			[]string{"The order was not billed", "goods issue", `value="2026-11-20"`}, true},
		"a billing date":   {func() response { return bill(url.Values{"date": {"20.11.2026"}}) }, http.StatusUnprocessableEntity, []string{"Enter a date"}, false},
		"no key":           {func() response { return bill(url.Values{"idempotency_key": {""}}) }, http.StatusBadRequest, nil, false},
		"no order":         {func() response { return bill(url.Values{"order": {"x"}}) }, http.StatusBadRequest, nil, false},
		"posted meanwhile": {func() response { return act("post", nil) }, http.StatusConflict, []string{"no longer in a status that allows this"}, true},
		"a posting date":   {func() response { return act("post", url.Values{"date": {"x"}}) }, http.StatusUnprocessableEntity, []string{"Enter a date"}, false},
		"referenced": {func() response { return act("cancel", url.Values{"comment": {"Wrong price"}}) }, http.StatusConflict,
			[]string{"A returns order or a credit memo request", "Wrong price"}, true},
		"no reason":  {func() response { return act("cancel", nil) }, http.StatusUnprocessableEntity, []string{"Enter the reason."}, false},
		"too long":   {func() response { return act("cancel", url.Values{"comment": {strings.Repeat("x", 501)}}) }, http.StatusUnprocessableEntity, []string{"at most 500"}, false},
		"no version": {func() response { return act("cancel", url.Values{"if_match": {""}}) }, http.StatusBadRequest, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			was := bs.writes.Load()
			r := tc.r()
			status(t, name, r, tc.code)
			if tc.wants != nil {
				holds(t, name, r.page(t).raw, tc.wants...)
			}
			if sent := bs.writes.Load() != was; sent != tc.sent {
				t.Errorf("sent to the API: got %v, want %v", sent, tc.sent)
			}
		})
	}
	if bs.writes.Load() == before {
		t.Error("the refusals: got no write sent, want the API's refusals")
	}
	status(t, "an action on no id", b.do(http.MethodPost, "/billing/x/post", url.Values{"csrf_token": {token}}), http.StatusNotFound)
}

// TestBillingUnavailable: an API that cannot answer makes each billing
// page unavailable, never half a page, and each write too: who the person
// is, or the page's own read.
func TestBillingUnavailable(t *testing.T) {
	bs, b, token := newBillingStub(t)
	doc, form := billingDocumentPath(bs.open), "/billing/new?order="+bs.order.String()
	sent := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}, "comment": {"A reason"}, "order": {bs.order.String()}}
	const me, list, one, order, create, change = "GET /v1/me", "GET /v1/billing-documents", "GET /v1/billing-documents/", "GET /v1/sales-orders/",
		"POST /v1/billing-documents", "POST /v1/billing-documents/"
	for name, tc := range map[string]struct{ down, method, path string }{
		"the list: who am I":     {me, http.MethodGet, "/billing"},
		"the list":               {list, http.MethodGet, "/billing"},
		"a document: who am I":   {me, http.MethodGet, doc},
		"a document":             {one, http.MethodGet, doc},
		"the form: who am I":     {me, http.MethodGet, form},
		"the form's order":       {order, http.MethodGet, form},
		"a bill: who am I":       {me, http.MethodPost, "/billing/new"},
		"a bill":                 {create, http.MethodPost, "/billing/new"},
		"a posting: who am I":    {me, http.MethodPost, doc + "/post"},
		"a posting":              {change, http.MethodPost, doc + "/post"},
		"a cancellation":         {change, http.MethodPost, doc + "/cancel"},
		"a cancellation refused": {one, http.MethodPost, doc + "/cancel"},
	} {
		t.Run(name, func(t *testing.T) {
			bs.down.Store(tc.down)
			defer bs.down.Store("")
			if name == "a cancellation refused" {
				bs.cancelled.Store(answer(409, problemJSON(409, "sales.invalid_status")))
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
