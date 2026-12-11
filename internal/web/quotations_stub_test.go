package web

import (
	"fmt"
	"io"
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

// quotationStub answers the quotation screens' calls: an open quotation
// revised once, an accepted one with an order made from it, and the
// answers to its writes chosen by the test (answers, by "METHOD verb");
// down names the one call that answers 503, "" for none.
type quotationStub struct {
	st             *stubbed
	down           atomic.Value
	open, accepted uuid.UUID
	company        uuid.UUID
	answers        map[string]http.HandlerFunc
}

// stubbedQuotation is a quotation of two items in the status, one priced
// from the price records with a tax code and jurisdiction, in a status
// the test names.
func stubbedQuotation(id uuid.UUID, status string) gen.Quotation {
	day := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	item := gen.SalesItem{ItemNo: 1, Description: "Machined bracket", Quantity: gen.Quantity{Value: "120", Unit: "EA"}, UnitPrice: eur("12.50"), PriceUnit: 1,
		PriceSource: "manual", Conditions: []gen.SalesCondition{}, NetAmount: eur("1500.00"), AccountID: uuid.New(), AccountNumber: "400000", AccountName: "Revenue"}
	listed := item
	listed.ItemNo, listed.ItemKey, listed.PriceSource, listed.TaxCode, listed.TaxJurisdiction = 2, gen.NewOptString("BRACKET-M8"), "rebate", gen.NewOptString("S5"),
		gen.NewOptString("AE-DU")
	return gen.Quotation{ID: id, Version: 3, DocumentNumber: "QT100001", LegalEntityID: uuid.New(), CompanyCode: "2000", CompanyName: "Acme GmbH",
		CustomerID: uuid.New(), CustomerNumber: "BP1", CustomerName: "Northwind", QuotationDate: day, ValidUntil: day.AddDate(0, 1, 0), Currency: "EUR",
		NetAmount: eur("3000.00"), Status: status, Revision: 2, Items: []gen.SalesItem{item, listed}}
}

// newQuotationStub is the stub behind a signed-in browser, and its CSRF
// token; every list has a next page.
func newQuotationStub(t *testing.T, permissions ...string) (*quotationStub, *browser, string) {
	t.Helper()
	qs := &quotationStub{open: uuid.New(), accepted: uuid.New(), company: uuid.New(), answers: map[string]http.HandlerFunc{}}
	qs.down.Store("")
	open, accepted := stubbedQuotation(qs.open, "open"), stubbedQuotation(qs.accepted, "accepted")
	next := gen.NewOptString("n2")
	day := time.Date(2026, 11, 19, 11, 0, 0, 0, time.UTC)
	revisions := &gen.QuotationRevisionPage{NextPageToken: next, Items: []gen.QuotationRevision{{ID: uuid.New(), Revision: 2, QuotationID: qs.open, Version: 2,
		Reason: gen.NewOptString("More brackets"), NetAmountBefore: eur("1500.00"), NetAmountAfter: eur("3000.00"), ValidUntilBefore: day, ValidUntilAfter: day,
		CreatedAt: day, CreatedBy: uuid.New(), CreatedByName: "Sally Sales", Items: []gen.QuotationRevisionItem{{ItemNo: 2, Description: "Machined bracket",
			Change: "added", QuantityBefore: gen.Quantity{Value: "0", Unit: "EA"}, QuantityAfter: gen.Quantity{Value: "120", Unit: "EA"},
			UnitPriceBefore: eur("0.00"), UnitPriceAfter: eur("12.50"), PriceUnitBefore: 1, PriceUnitAfter: 1, NetAmountBefore: eur("0.00"),
			NetAmountAfter: eur("1500.00")}}}}}
	order := gen.SalesOrder{ID: uuid.New(), Version: 1, DocumentNumber: "SO100001", OrderDate: day, Currency: "EUR", NetAmount: eur("3000.00"), Status: "confirmed",
		QuotationID: gen.NewOptUUID(qs.accepted), CreditBlock: "none", PaymentTermCode: "NT30", Items: []gen.SalesOrderItem{}}
	if len(permissions) == 0 {
		permissions = []string{permReadQuotations, permWriteQuotations, permReadSalesOrders, permWriteSalesOrders, permReadSuppliers,
			permReadAccounts, permReadCompanies}
	}
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":                                                answer(200, meJSON(permissions...)),
		"GET /v1/quotations":                                        answerOf(t, &gen.QuotationPage{Items: []gen.Quotation{open, accepted}, NextPageToken: next}),
		"GET /v1/quotations/" + qs.open.String():                    answerOf(t, &open),
		"GET /v1/quotations/" + qs.accepted.String():                answerOf(t, &accepted),
		"GET /v1/quotations/" + qs.open.String() + "/revisions":     answerOf(t, revisions),
		"GET /v1/quotations/" + qs.accepted.String() + "/revisions": answerOf(t, &gen.QuotationRevisionPage{Items: []gen.QuotationRevision{}}),
		"GET /v1/sales-orders": func(w http.ResponseWriter, r *http.Request) {
			page := &gen.SalesOrderPage{Items: []gen.SalesOrder{}}
			if r.URL.Query().Get("quotation_id") == qs.accepted.String() && len(qs.answers) == 0 {
				page.Items = []gen.SalesOrder{order}
			}
			answerOf(t, page)(w, r)
		},
		"GET /v1/legal-entities": answer(200, fmt.Sprintf(`{"items":[%s]}`, masterEntityJSON(qs.company, "2000", "active"))),
		"GET /v1/legal-entities/" + qs.company.String() + "/today": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"Asia/Dubai"}`,
			qs.company)),
		"GET /v1/business-partners": func(w http.ResponseWriter, r *http.Request) {
			if q := r.URL.Query(); q.Get("number") == "BP9" || q.Get("name_prefix") == "BP9" {
				answer(200, `{"items":[]}`)(w, r)
				return
			}
			answer(200, fmt.Sprintf(`{"items":[%s]}`, partnerJSON(uuid.New(), "BP1", "Northwind")))(w, r)
		},
		"GET /v1/accounts": answer(200, fmt.Sprintf(`{"items":[%s]}`, accountJSON(300000, false))),
		"POST /v1/quotations": func(w http.ResponseWriter, r *http.Request) {
			if h, ok := qs.answers["POST create"]; ok {
				h(w, r)
				return
			}
			w.Header().Set("Location", "/v1/quotations/"+qs.open.String())
			answer(201, mustJSON(t, &open))(w, r)
		},
		"POST /v1/quotations/": func(w http.ResponseWriter, r *http.Request) {
			_, verb, _ := strings.Cut(r.URL.Path, ":")
			if h, ok := qs.answers["POST "+verb]; ok {
				h(w, r)
				return
			}
			answer(200, mustJSON(t, &accepted))(w, r)
		},
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	qs.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key, h := range routes {
		qs.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if qs.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, qs.st)
	return qs, b, token
}

// mustJSON is a generated schema's JSON.
func mustJSON(t *testing.T, v interface{ MarshalJSON() ([]byte, error) }) string {
	t.Helper()
	b, err := v.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fieldsProblem is a 422 naming the fields with the code.
func fieldsProblem(code string, fields ...string) http.HandlerFunc {
	errs := make([]string, 0, len(fields))
	for _, f := range fields {
		errs = append(errs, fmt.Sprintf(`{"field":%q,"code":%q,"message":"Refused"}`, f, code))
	}
	return answer(422, fmt.Sprintf(`{"type":"about:blank","title":"Stubbed","status":422,"code":%q,"errors":[%s]}`, code, strings.Join(errs, ",")))
}

// quotationLineForm is a new quotation's form with one item, the values
// given replacing the defaults.
func quotationLineForm(token, company string, extra url.Values) url.Values {
	form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "legal_entity_id": {company}, "customer": {"BP1"}, "currency": {"eur"},
		"valid_until": {"2026-12-31"}, "item_key": {"BRACKET-M8"}, "item_description": {"Machined bracket"}, "item_quantity": {"120"}, "item_unit": {"ea"},
		"item_unit_price": {"12.50"}, "item_account": {"400000"}, "item_tax_code": {"s5"}, "item_tax_jurisdiction": {"ae-du"}}
	for k, v := range extra {
		form[k] = v
	}
	return form
}

// TestQuotationsStubbed: the list, the open quotation with its revision
// and its answers, the accepted one with the order made from it, and the
// forms, each as the API answers them.
func TestQuotationsStubbed(t *testing.T) {
	qs, b, _ := newQuotationStub(t)
	open, accepted := quotationPath(qs.open), quotationPath(qs.accepted)
	for name, tc := range map[string]struct {
		path  string
		wants []string
	}{
		"the list": {"/quotations?page=n1&status=open", []string{"QT100001", "BP1 Northwind", "Acme GmbH", "3,000.00", "Open", "Accepted",
			`href="/quotations?page=n2&amp;status=open"`, `href="/quotations/new"`}},
		"the open quotation": {open + "?done=created", []string{"The quotation was made.", "BRACKET-M8", "S5", "AE-DU", "rebate", "Entered",
			"Sally Sales", "More brackets", "Added", `action="` + open + `/accept"`, `action="` + open + `/decline"`, `href="` + open + `/revise"`,
			`href="` + open + `?page=n2"`, "No sales order made from it yet"}},
		"the accepted quotation": {accepted, []string{"Accepted", "SO100001", "Confirmed", `href="/sales-orders/`, "Not revised"}},
		"the form":               {"/quotations/new", []string{`value="AED"`, `value="2026-12-03"`, `value="BP1"`, `value="400000"`}},
		"the revision's form":    {open + "/revise", []string{`name="revised_quantity_1" translate="no" type="text" value="120"`, `name="if_match" type="hidden" value="&#34;3&#34;"`}},
		"a closed revision":      {accepted + "/revise", []string{"Only an open quotation is revised."}},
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
	b.get("/quotations")
	if q := qs.st.asked("order_by"); q.Get("order_by") != "quotation_date desc" {
		t.Errorf("the list's order: got %q, want the latest first", q.Get("order_by"))
	}
}

// TestQuotationsInvalidAndBarred: a filter that is no id, a quotation
// that is no id, and a person who may read but not write quotations: no
// answers, no new quotation and no form, nothing read for it.
func TestQuotationsInvalidAndBarred(t *testing.T) {
	t.Parallel()
	qs, b, token := newQuotationStub(t, permReadQuotations)
	status(t, "a company that is no id", b.get("/quotations?legal_entity_id=x"), http.StatusBadRequest)
	status(t, "a quotation that is no id", b.get("/quotations/x"), http.StatusNotFound)
	_, writer, _ := newQuotationStub(t, permReadQuotations, permWriteQuotations, permReadCompanies, permReadAccounts)
	if r := writer.get("/quotations/new"); strings.Contains(r.body, "BP1 Northwind") {
		t.Error("a person who may not list customers: got them suggested, want none")
	}
	status(t, "a revision of no id", b.get("/quotations/x/revise"), http.StatusNotFound)
	page := b.get(quotationPath(qs.open)).page(t)
	holds(t, "the open quotation, read only", page.mainText(), "The customer's answer is recorded by a person who may write quotations.")
	if strings.Contains(page.raw, "/accept") || strings.Contains(page.raw, "sales-orders") {
		t.Error("a reader: got the answers or the orders offered, want neither")
	}
	if strings.Contains(b.get("/quotations").page(t).raw, `href="/quotations/new"`) {
		t.Error("a reader: got a new quotation offered, want none")
	}
	form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"3"`}}
	for name, r := range map[string]response{
		"the form":        b.get("/quotations/new"),
		"a send":          b.do(http.MethodPost, "/quotations/new", form),
		"a revision":      b.get(quotationPath(qs.open) + "/revise"),
		"a revision sent": b.do(http.MethodPost, quotationPath(qs.open)+"/revise", form),
		"an answer":       b.do(http.MethodPost, quotationPath(qs.open)+"/accept", form),
	} {
		status(t, name, r, http.StatusForbidden)
		holds(t, name, r.page(t).mainText(), "You may not write quotations")
	}
}

// TestQuotationAnswersStubbed: the answers recorded, and refused: the
// page drawn again with the refusal in the quotation's words.
func TestQuotationAnswersStubbed(t *testing.T) {
	t.Parallel()
	qs, b, token := newQuotationStub(t)
	path := quotationPath(qs.open)
	form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"3"`}}
	r := b.do(http.MethodPost, path+"/accept", form)
	if status(t, "accepted", r, http.StatusSeeOther); r.location() != path+"?done=accepted" {
		t.Errorf("accepted: got %s, want the quotation's page", r.location())
	}
	qs.answers["POST decline"] = answer(409, problemJSON(409, "sales.invalid_status"))
	r = b.do(http.MethodPost, path+"/decline", form)
	status(t, "declined twice", r, http.StatusConflict)
	holds(t, "declined twice", r.page(t).mainText(), "The answer was not recorded", "already has the customer's answer")
	qs.answers["POST decline"] = answer(200, mustJSON(t, new(stubbedQuotation(qs.open, "rejected"))))
	if r = b.do(http.MethodPost, path+"/decline", form); r.location() != path+"?done=declined" {
		t.Errorf("declined: got %s, want the quotation's page", r.location())
	}
	status(t, "an answer of no id", b.do(http.MethodPost, "/quotations/x/accept", form), http.StatusNotFound)
	status(t, "an answer without its version", b.do(http.MethodPost, path+"/accept", url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}),
		http.StatusBadRequest)
}

// TestQuotationOrderStubbed: an accepted quotation with no order yet
// offers to make it; made, the person goes to the draft order's page,
// the quotation alone sent; refused, the quotation's page says why.
func TestQuotationOrderStubbed(t *testing.T) {
	t.Parallel()
	qs, b, token := newQuotationStub(t)
	path := quotationPath(qs.accepted)
	made := uuid.New()
	var sent string
	qs.answers["POST order"] = answer(201, fmt.Sprintf(`{"id":%q}`, made)) // any answer: the list of its orders is then empty
	qs.st.routes["POST /v1/sales-orders"] = func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a body that does not read is an empty one, refused below
		sent = string(body)
		order := gen.SalesOrder{ID: made, Version: 1, DocumentNumber: "SO100002", Currency: "EUR", NetAmount: eur("3000.00"), Status: "draft",
			CreditBlock: "none", PaymentTermCode: "NT30", Items: []gen.SalesOrderItem{}}
		answer(201, mustJSON(t, &order))(w, r)
	}
	form := b.get(path).page(t).form(path + "/" + ui.QuotationToOrder)
	if field(form, "if_match") != "" || field(form, "idempotency_key") == "" {
		t.Errorf("the order's form: got If-Match %q, key %q, want no version and a key", field(form, "if_match"), field(form, "idempotency_key"))
	}
	post := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}
	r := b.do(http.MethodPost, path+"/"+ui.QuotationToOrder, post)
	if status(t, "ordered", r, http.StatusSeeOther); r.location() != ui.SalesOrderPath(made.String()) {
		t.Errorf("ordered: got %s, want the order's page", r.location())
	}
	if want := fmt.Sprintf(`{"quotation_id":%q}`, qs.accepted); sent != want {
		t.Errorf("ordered: sent %s, want %s", sent, want)
	}
	qs.st.routes["POST /v1/sales-orders"] = answer(409, problemJSON(409, "sales.quotation_ordered"))
	r = b.do(http.MethodPost, path+"/"+ui.QuotationToOrder, post)
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The sales order was not made")
	status(t, "an order of no quotation", b.do(http.MethodPost, "/quotations/x/order", post), http.StatusNotFound)
	status(t, "an order without its key", b.do(http.MethodPost, path+"/"+ui.QuotationToOrder, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	qs.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "service.unavailable"))
	if r = b.do(http.MethodPost, path+"/"+ui.QuotationToOrder, post); r.status == http.StatusSeeOther {
		t.Errorf("an order while the person cannot be read: got %d to %s, want no order made", r.status, r.location())
	}
}

// TestQuotationFormStubbed: a new quotation's form sent with a line
// added, with what is wrong said on its fields, refused by the API on an
// item's field, and made.
func TestQuotationFormStubbed(t *testing.T) {
	t.Parallel()
	qs, b, token := newQuotationStub(t)
	company := qs.company.String()
	r := b.do(http.MethodPost, "/quotations/new", quotationLineForm(token, company, url.Values{"op": {"add"}}))
	status(t, "a line added", r, http.StatusOK)
	holds(t, "a line added", r.body, `id="quotation-line-2-item_key"`)
	wrong := url.Values{"customer": {""}, "currency": {"euro"}, "valid_until": {"31.12."}, "legal_entity_id": {"x"},
		"item_key": {strings.Repeat("K", 41), ""}, "item_description": {" ", ""}, "item_quantity": {"-1", ""}, "item_unit": {"", ""},
		"item_unit_price": {"1,2,3", ""}, "item_account": {"", ""}, "item_tax_code": {"", ""}, "item_tax_jurisdiction": {"Dubai", ""}}
	r = b.do(http.MethodPost, "/quotations/new", quotationLineForm(token, company, wrong))
	status(t, "a form that is wrong", r, http.StatusUnprocessableEntity)
	holds(t, "a form that is wrong", r.page(t).mainText(), "Choose the company.", "Enter the customer's number.", "Say what is sold.",
		"Enter the date as year-month-day")
	r = b.do(http.MethodPost, "/quotations/new", quotationLineForm(token, company, url.Values{"item_description": {""}, "item_quantity": {""},
		"item_unit": {""}, "item_account": {""}, "item_key": {""}, "item_unit_price": {""}, "item_tax_code": {""}, "item_tax_jurisdiction": {""}}))
	holds(t, "no items", r.page(t).mainText(), "A quotation has at least one item.")
	r = b.do(http.MethodPost, "/quotations/new", quotationLineForm(token, company, url.Values{"customer": {"BP9"}, "item_account": {"999999"},
		"item_quantity": {""}}))
	holds(t, "unknown codes", r.page(t).mainText(), "No customer has this number or a name that begins so.", "No account of the company's chart has this number.",
		"Enter the quantity.")
	r = b.do(http.MethodPost, "/quotations/new", quotationLineForm(token, company, url.Values{"item_remove": {"1"}, "item_description": {"A", "B"},
		"item_quantity": {"1", "x"}, "item_unit": {"EA", "EA"}, "item_account": {"400000", "400000"}}))
	holds(t, "a line left out", r.page(t).mainText(), "Enter the quantity as digits")
	qs.answers["POST create"] = fieldsProblem("sales.no_price", "items[0].unit_price", "items[0]", "customer_id")
	r = b.do(http.MethodPost, "/quotations/new", quotationLineForm(token, company, nil))
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The quotation was not made", "Unit price: refused by the ERP (sales.no_price).", "The item: refused")
	delete(qs.answers, "POST create")
	r = b.do(http.MethodPost, "/quotations/new", quotationLineForm(token, company, nil))
	if status(t, "made", r, http.StatusSeeOther); r.location() != quotationPath(qs.open)+"?done=created" {
		t.Errorf("made: got %s, want the quotation's page", r.location())
	}
	status(t, "a send without its key", b.do(http.MethodPost, "/quotations/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
}

// TestQuotationRevisionStubbed: a revision's form sent with a new item
// added, with what is wrong said on its fields, refused by the API on a
// new item's field, and revised with what differs alone.
func TestQuotationRevisionStubbed(t *testing.T) {
	t.Parallel()
	qs, b, token := newQuotationStub(t)
	path := quotationPath(qs.open) + "/revise"
	base := func(extra url.Values) url.Values {
		form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"3"`}, "valid_until": {"2026-12-31"},
			"revised_quantity_1": {"150"}, "revised_quantity_2": {"120"}, "revised_remove": {"2"}, "comment": {"More brackets"}}
		for k, v := range extra {
			form[k] = v
		}
		return form
	}
	r := b.do(http.MethodPost, path, base(url.Values{"op": {"add"}}))
	status(t, "a new item added", r, http.StatusOK)
	holds(t, "a new item added", r.body, `id="quotation-line-1-item_key"`, `name="revised_quantity_1" translate="no" type="text" value="150"`, `checked id="quotation-item-2-remove"`)
	r = b.do(http.MethodPost, path, base(url.Values{"valid_until": {"x"}, "revised_quantity_1": {"many"}, "comment": {strings.Repeat("r", 501)},
		"item_description": {"Installation"}, "item_quantity": {"2"}, "item_unit": {"H"}, "item_account": {"999999"}}))
	status(t, "a revision that is wrong", r, http.StatusUnprocessableEntity)
	holds(t, "a revision that is wrong", r.page(t).mainText(), "A reason has at most 500 characters.", "Enter the date as year-month-day",
		"Enter the quantity as digits", "No account of the company's chart has this number.")
	qs.answers["POST change"] = fieldsProblem("sales.unknown_unit", "new_items[0].quantity.unit")
	r = b.do(http.MethodPost, path, base(url.Values{"item_description": {"Installation"}, "item_quantity": {"2"}, "item_unit": {"XX"},
		"item_account": {"400000"}}))
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The quotation was not revised", "Unit: refused by the ERP (sales.unknown_unit).")
	if field(r.page(t).all("form", "")[1], "if_match") != `"3"` {
		t.Error("refused: got another version, want the one the form was opened at")
	}
	delete(qs.answers, "POST change")
	r = b.do(http.MethodPost, path, base(nil))
	if status(t, "revised", r, http.StatusSeeOther); r.location() != quotationPath(qs.open)+"?done=revised" {
		t.Errorf("revised: got %s, want the quotation's page", r.location())
	}
	status(t, "a revision of no id", b.do(http.MethodPost, "/quotations/x/revise", base(nil)), http.StatusNotFound)
	status(t, "a revision without its version", b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}),
		http.StatusBadRequest)
}

// TestQuotationsUnavailable: an API that cannot answer makes each page
// unavailable, never half a page, and each write too.
func TestQuotationsUnavailable(t *testing.T) {
	qs, b, token := newQuotationStub(t)
	open := quotationPath(qs.open)
	form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"3"`}}
	create := quotationLineForm(token, qs.company.String(), nil)
	changed := url.Values{"revised_quantity_1": {"150"}, "revised_quantity_2": {"120"}, "valid_until": {"2026-12-18"}}
	for k, v := range form {
		changed[k] = v
	}
	const me, list, one = "GET /v1/me", "GET /v1/quotations", "GET /v1/quotations/"
	for name, tc := range map[string]struct {
		down, method, path string
		body               url.Values
	}{
		"the list: who am I":     {me, http.MethodGet, "/quotations", nil},
		"the list":               {list, http.MethodGet, "/quotations", nil},
		"a quotation: who am I":  {me, http.MethodGet, open, nil},
		"a quotation":            {one + qs.open.String(), http.MethodGet, open, nil},
		"its revisions":          {one + qs.open.String() + "/revisions", http.MethodGet, open, nil},
		"its orders":             {"GET /v1/sales-orders", http.MethodGet, open, nil},
		"an answer: who am I":    {me, http.MethodPost, open + "/accept", form},
		"an answer":              {"POST /v1/quotations/", http.MethodPost, open + "/accept", form},
		"the form: who am I":     {me, http.MethodGet, "/quotations/new", nil},
		"a send: who am I":       {me, http.MethodPost, "/quotations/new", create},
		"a send":                 {"POST /v1/quotations", http.MethodPost, "/quotations/new", create},
		"a revision: who am I":   {me, http.MethodGet, open + "/revise", nil},
		"a revision":             {one + qs.open.String(), http.MethodGet, open + "/revise", nil},
		"a revision sent: who":   {me, http.MethodPost, open + "/revise", form},
		"a revision sent: read":  {one + qs.open.String(), http.MethodPost, open + "/revise", form},
		"a revision sent: write": {"POST /v1/quotations/", http.MethodPost, open + "/revise", changed},
	} {
		t.Run(name, func(t *testing.T) {
			qs.down.Store(tc.down)
			defer qs.down.Store("")
			if tc.method == http.MethodPost {
				status(t, name, b.do(tc.method, tc.path, tc.body), http.StatusServiceUnavailable)
				return
			}
			status(t, name, b.get(tc.path), http.StatusServiceUnavailable)
		})
	}
	// The suggestions are no reason to refuse the form: logged, it is drawn
	// without them.
	qs.down.Store("GET /v1/business-partners")
	defer qs.down.Store("")
	status(t, "the form without its customers", b.get("/quotations/new"), http.StatusOK)
}

// TestQuotationReadsRefused: the revisions and orders refused are said
// in their place, the rest of the page drawn.
func TestQuotationReadsRefused(t *testing.T) {
	t.Parallel()
	qs, b, _ := newQuotationStub(t)
	open := "GET /v1/quotations/" + qs.open.String()
	qs.st.routes[open+"/revisions"] = answer(403, problemJSON(403, "auth.forbidden"))
	qs.st.routes["GET /v1/sales-orders"] = answer(403, problemJSON(403, "auth.forbidden"))
	qs.st.routes["GET /v1/quotations"] = answer(400, problemJSON(400, "request.invalid_page_token"))
	r := b.get(quotationPath(qs.open))
	status(t, "the reads refused", r, http.StatusOK)
	holds(t, "the reads refused", r.page(t).mainText(), "The revisions could not be listed", "The sales orders could not be listed")
	status(t, "the list refused", b.get("/quotations"), http.StatusBadRequest)
	qs.st.routes[open] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "not found", b.get(quotationPath(qs.open)), http.StatusNotFound)
}
