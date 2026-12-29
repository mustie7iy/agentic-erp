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

// requisitionPerms are every permission the requisitions' screens ask
// about.
var requisitionPerms = []string{permReadRequisitions, permWriteRequisitions, permReadCompanies, permReadSuppliers, permReadAccounts, permReadCenters,
	permReadApprovals, permCreateOrders, permReadRfqs}

// requisitionItemJSON is a requisition's item on account: a quantity of
// EA at EUR 1,200.00 (extra: further fields, a leading comma each).
func requisitionItemJSON(no int, account uuid.UUID, extra string) string {
	return fmt.Sprintf(`{"item_no":%d,"description":"Laptop","quantity":{"value":"10","unit":"EA"},"unit_price":%s,"account_id":%q%s}`,
		no, moneyJSON("1200.00"), account, extra)
}

// requisitionJSON is a requisition of company and requester in the
// status with the items (extra: further fields, a leading comma each).
func requisitionJSON(id, company, requester uuid.UUID, status, items, extra string) string {
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"document_number":"5100000001","legal_entity_id":%q,"requester_id":%q,"currency":"EUR","requisition_date":"2026-10-22","status":%q,
		"items":[%s],"total_amount":%s,"extensions":{}%s}`, id, requester, company, requester, status, items, moneyJSON("12000.00"), extra)
}

// centerJSON is a cost center of company with its id and code.
func centerJSON(id, company uuid.UUID, code string) string {
	return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","legal_entity_id":%q,
		"code":%q,"name":"Center","responsible":"x","status":"active","periods":[]}`, id, uuid.New(), company, code)
}

// supplierExpandedJSON is a requisition's supplier with its expansion.
func supplierExpandedJSON(id uuid.UUID) string {
	return fmt.Sprintf(`,"supplier_id":%q,"expanded":{"supplier":{"id":%q,"number":"BP1","name":"Supplier GmbH","country_code":"DE","status":"active"}}`, id, id)
}

// requisitionStub is a stub of the API behind the requisitions' screens:
// a company with its chart (520000) and a cost center (CC-100), a
// supplier BP1, and what the test adds.
type requisitionStub struct {
	company, account, center, supplier, me uuid.UUID
	routes                                 map[string]http.HandlerFunc
}

func newRequisitionStub(perms ...string) *requisitionStub {
	rs := &requisitionStub{company: uuid.New(), account: uuid.New(), center: uuid.New(), supplier: uuid.New(), me: uuid.New()}
	rs.routes = map[string]http.HandlerFunc{
		"GET /v1/me":                answer(200, meAs(rs.me, perms...)),
		"GET /v1/legal-entities":    answer(200, `{"items":[`+companyJSON(rs.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/principal-names":   answer(500, problemJSON(500, "platform.internal")),
		"GET /v1/accounts":          answer(200, `{"items":[`+reconciliationJSON(rs.account, "520000", "none")+`]}`),
		"GET /v1/cost-centers":      answer(200, `{"items":[`+centerJSON(rs.center, rs.company, "CC-100")+`]}`),
		"GET /v1/business-partners": answer(200, `{"items":[`+partnerJSON(rs.supplier, "BP1", "Supplier GmbH")+`]}`),
	}
	return rs
}

// with is the stub with the route answered so.
func (rs *requisitionStub) with(route string, h http.HandlerFunc) *requisitionStub {
	rs.routes[route] = h
	return rs
}

// TestRequisitionListStubbed: the list from a stub behind the real
// sign-in: a company's drafts with a next page, a supplier named by the
// expansion and a status the catalog does not name; the filters sent as
// the API's; a company that is no id; the list refused or unavailable.
func TestRequisitionListStubbed(t *testing.T) {
	t.Parallel()
	rs := newRequisitionStub(requisitionPerms...)
	one, two := uuid.New(), uuid.New()
	rs.with("GET /v1/requisitions", answer(200, `{"items":[`+
		requisitionJSON(one, rs.company, rs.me, "draft", requisitionItemJSON(1, rs.account, ""), supplierExpandedJSON(rs.supplier)+`,"needed_by":"2026-11-30"`)+`,`+
		requisitionJSON(two, uuid.New(), rs.me, "frozen", requisitionItemJSON(1, rs.account, ""), "")+`],"next_page_token":"c2"}`))
	st := &stubbed{routes: rs.routes}
	_, b, _ := stubStack(t, st)
	r := b.get("/purchasing/requisitions?status=draft&legal_entity_id=" + rs.company.String() + "&page=c1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "5100000001 Draft Acme GmbH Unknown BP1 Supplier GmbH 2026-10-22 2026-11-30 12,000.00 EUR",
		"5100000001 frozen – Unknown – 2026-10-22 – 12,000.00 EUR", "New requisition")
	if want := "/purchasing/requisitions?legal_entity_id=" + rs.company.String() + "&page=c2&status=draft"; nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	if want := `href="/purchasing/requisitions?legal_entity_id=` + rs.company.String() + `&amp;status=approved"`; !strings.Contains(r.body, want) {
		t.Errorf("the approved tab: got no %s, want it to keep the company and drop the page", want)
	}
	var asked url.Values
	for _, q := range st.queries {
		if q.Has("order_by") {
			asked = q
		}
	}
	for name, want := range map[string]string{"legal_entity_id": rs.company.String(), "status": "draft", "page_token": "c1", "page_size": "25",
		"order_by": "created_at desc", "expand": "supplier"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listRequisitions %s: got %q, want %q", name, got, want)
		}
	}
	status(t, "a company that is no id", b.get("/purchasing/requisitions?legal_entity_id=x"), http.StatusBadRequest)

	for name, tc := range map[string]struct {
		route  string
		answer http.HandlerFunc
		status int
		says   string
	}{
		"refused":               {"GET /v1/requisitions", answer(403, problemJSON(403, "identity.permission_missing")), 403, "The requisitions could not be shown"},
		"unavailable":           {"GET /v1/requisitions", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"who am I, unavailable": {"GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			routes := map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadRequisitions)), tc.route: tc.answer}
			st := &stubbed{routes: routes}
			_, b, _ := stubStack(t, st)
			r := b.get("/purchasing/requisitions")
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
			if strings.Contains(r.body, `href="/purchasing/requisitions/new"`) {
				t.Error("a person who may not request: got the way to a new requisition, want none")
			}
			for _, q := range st.queries {
				if q.Has("expand") {
					t.Error("a person who may not read suppliers: got the expansion asked for")
				}
			}
		})
	}
}

// TestRequisitionDocStubbed: a requisition's page from a stub, by its
// status and the person: a draft of the person's with every way on and
// both decisions; one waiting or approved, cancelled alone, the approved
// one ordered on the new purchase order's form; an ordered one with
// nothing to do; another person's, told who decides; a person who may
// only read; accounts and cost centers the lists do not hold, by their
// ids; not found, refused, unavailable.
func TestRequisitionDocStubbed(t *testing.T) {
	t.Parallel()
	id, request, rfq, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	path := requisitionPath(id)
	links := fmt.Sprintf(`,"workflow_request_id":%q,"rfq_id":%q,"rfq_document_number":"6000000001","needed_by":"2026-11-30"`, request, rfq)
	for name, tc := range map[string]struct {
		perms  []string
		status string
		mine   bool
		change func(rs *requisitionStub)
		code   int
		says   []string
		has    []string // in the markup
		hasNot []string
	}{
		"my draft": {requisitionPerms, "draft", true, nil, 200,
			[]string{"Purchase requisition", "5100000001", "Draft", "Acme GmbH", "BP1 Supplier GmbH", "2026-11-30", "1 LAPTOP-15 Laptop 10 EA 1,200.00 EUR 12 520000 Account CC-100",
				"Estimated total 12,000.00 EUR", "6000000001", "The requisition is changed."},
			[]string{`href="` + path + `/edit"`, `action="` + path + `/submit"`, `action="` + path + `/cancel"`, `href="/approvals/` + request.String() + `"`,
				`href="/purchasing/rfqs/` + rfq.String() + `"`, `href="/suppliers/`},
			[]string{"/purchasing/orders/new"}},
		"mine, waiting": {requisitionPerms, "pending_approval", true, nil, 200, []string{"Waiting for approval"}, []string{`action="` + path + `/cancel"`},
			[]string{`action="` + path + `/submit"`, path + "/edit", "/purchasing/orders/new"}},
		"mine, approved": {requisitionPerms, "approved", true, nil, 200, []string{"Approved", "Create purchase order"},
			[]string{`action="` + path + `/cancel"`, `href="/purchasing/orders/new?requisition=` + id.String() + `"`}, []string{`action="` + path + `/submit"`}},
		"mine, ordered": {requisitionPerms, "ordered", true, nil, 200, []string{"Ordered"}, nil, []string{`action="` + path, "/purchasing/orders/new"}},
		"another person's": {requisitionPerms, "draft", false, nil, 200, []string{"Only the person who raised a requisition changes, submits or cancels it."}, nil,
			[]string{`action="` + path, path + "/edit"}},
		"a reader's": {[]string{permReadRequisitions}, "approved", true, nil, 200, []string{"Approved", "Suggested supplier", "6000000001"}, nil,
			[]string{`action="` + path, "/purchasing/orders/new", "/approvals/", "/purchasing/rfqs/", "/suppliers/", "CC-100"}},
		"codes no list holds": {requisitionPerms, "draft", true, func(rs *requisitionStub) {
			rs.with("GET /v1/accounts", answer(200, `{"items":[]}`)).with("GET /v1/cost-centers", answer(500, problemJSON(500, "platform.internal")))
		}, 200, []string{"Laptop"}, nil, []string{"520000", "CC-100"}},
		"not found": {requisitionPerms, "", true, func(rs *requisitionStub) {
			rs.with("GET /v1/requisitions/", answer(404, problemJSON(404, "request.not_found")))
		}, 404, nil, nil, nil},
		"refused": {requisitionPerms, "", true, func(rs *requisitionStub) {
			rs.with("GET /v1/requisitions/", answer(403, problemJSON(403, "identity.permission_missing")))
		}, 403, []string{"The requisition could not be shown", "Back to the requisitions"}, nil, nil},
		"unavailable": {requisitionPerms, "", true, func(rs *requisitionStub) {
			rs.with("GET /v1/requisitions/", answer(503, problemJSON(503, "platform.unavailable")))
		}, 503, nil, nil, nil},
		"who am I": {requisitionPerms, "", true, func(rs *requisitionStub) {
			rs.with("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
		}, 503, nil, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs := newRequisitionStub(tc.perms...)
			requester := rs.me
			if !tc.mine {
				requester = other
			}
			item := requisitionItemJSON(1, rs.account, fmt.Sprintf(`,"price_unit":12,"cost_center_id":%q,"item_key":"LAPTOP-15"`, rs.center))
			rs.with("GET /v1/requisitions/", answer(200, requisitionJSON(id, rs.company, requester, tc.status, item, links+supplierExpandedJSON(rs.supplier))))
			if len(tc.perms) == 1 { // a reader is answered without the expansion
				rs.with("GET /v1/requisitions/", answer(200, requisitionJSON(id, rs.company, requester, tc.status, item, links+fmt.Sprintf(`,"supplier_id":%q`, rs.supplier))))
			}
			if tc.change != nil {
				tc.change(rs)
			}
			_, b, _ := stubStack(t, &stubbed{routes: rs.routes})
			r := b.get(path + "?done=changed")
			status(t, name, r, tc.code)
			if len(tc.says) > 0 {
				holds(t, name, r.page(t).mainText(), tc.says...)
			}
			if len(tc.perms) == 1 {
				holds(t, name+", the supplier by its id", r.page(t).mainText(), rs.supplier.String())
			}
			holds(t, name+", markup", r.body, tc.has...)
			for _, not := range tc.hasNot {
				if strings.Contains(r.body, not) {
					t.Errorf("%s: got %q on the page, want it without", name, not)
				}
			}
		})
	}
	_, b, _ := stubStack(t, &stubbed{routes: newRequisitionStub(requisitionPerms...).routes})
	status(t, "a requisition that is no id", b.get("/purchasing/requisitions/x"), http.StatusNotFound)
	// An approved requisition no request for quotation sources yet leads
	// to the new request's form, for a person who may manage requests and
	// for no other.
	source := func(perms ...string) string {
		rs := newRequisitionStub(perms...)
		rs.with("GET /v1/requisitions/", answer(200, requisitionJSON(id, rs.company, rs.me, "approved", requisitionItemJSON(1, rs.account, ""), "")))
		_, b, _ := stubStack(t, &stubbed{routes: rs.routes})
		r := b.get(path)
		status(t, "an approved requisition to source", r, http.StatusOK)
		want := ui.NewRfqFor(id.String(), rs.company.String())
		if !linksOf(r.page(t))[want] {
			return ""
		}
		return want
	}
	if got := source(append([]string{permManageRfqs}, requisitionPerms...)...); got == "" {
		t.Error("an approved requisition, a person who manages requests: got no way to source it, want the new request's form")
	}
	if got := source(requisitionPerms...); got != "" {
		t.Errorf("an approved requisition, a person who may not manage requests: got the way to %q, want none", got)
	}
	if strings.Contains(markupOfApproved(t, id, links), "/purchasing/rfqs/new") {
		t.Error("an approved requisition a request already sources: got the way to a second request, want none")
	}
}

// markupOfApproved is the page of an approved requisition with more
// (its links to other documents), as a person who may do everything
// sees it.
func markupOfApproved(t *testing.T, id uuid.UUID, more string) string {
	t.Helper()
	rs := newRequisitionStub(append([]string{permManageRfqs}, requisitionPerms...)...)
	rs.with("GET /v1/requisitions/", answer(200, requisitionJSON(id, rs.company, rs.me, "approved", requisitionItemJSON(1, rs.account, ""), more)))
	_, b, _ := stubStack(t, &stubbed{routes: rs.routes})
	return b.get(requisitionPath(id)).body
}

// TestDecideRequisitionStubbed: a decision sent from a requisition's
// page: the submission and the cancellation, each at the version and with
// the key the form holds, said on the page they lead to (a submission
// approved at once said so); a form that is not the page's; the API's
// refusal, said on the page read again; the API unavailable.
func TestDecideRequisitionStubbed(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	path := requisitionPath(id)
	for name, tc := range map[string]struct {
		verb   string
		answer func(rs *requisitionStub) http.HandlerFunc
		drop   string // a field left out of the form
		code   int
		to     string
		says   string
	}{
		"submitted": {"submit", func(rs *requisitionStub) http.HandlerFunc {
			return answer(200, requisitionJSON(id, rs.company, rs.me, "pending_approval", requisitionItemJSON(1, rs.account, ""), ""))
		}, "", 303, path + "?done=submitted", ""},
		"approved at once": {"submit", func(rs *requisitionStub) http.HandlerFunc {
			return answer(200, requisitionJSON(id, rs.company, rs.me, "approved", requisitionItemJSON(1, rs.account, ""), ""))
		}, "", 303, path + "?done=approved", ""},
		"cancelled": {"cancel", func(rs *requisitionStub) http.HandlerFunc {
			return answer(200, requisitionJSON(id, rs.company, rs.me, "cancelled", requisitionItemJSON(1, rs.account, ""), ""))
		}, "", 303, path + "?done=cancelled", ""},
		"no policy": {"submit", func(*requisitionStub) http.HandlerFunc { return answer(422, problemJSON(422, "workflow.no_policy")) }, "", 422, "",
			"No approval policy decides requisitions here."},
		"another person's": {"cancel", func(*requisitionStub) http.HandlerFunc {
			return answer(403, problemJSON(403, "procurement.not_requester"))
		}, "", 403, "",
			"Only the person who raised the requisition changes, submits or cancels it."},
		"unavailable": {"cancel", func(*requisitionStub) http.HandlerFunc { return answer(503, problemJSON(503, "platform.unavailable")) }, "", 503, "", ""},
		"no version":  {"submit", nil, "if_match", 400, "", ""},
		"no key":      {"submit", nil, "idempotency_key", 400, "", ""},
		"who am I": {"submit", func(rs *requisitionStub) http.HandlerFunc {
			rs.with("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
			return nil
		}, "", 503, "", ""},
		"not this page": {"submit", nil, "", 404, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs := newRequisitionStub(requisitionPerms...)
			rs.with("GET /v1/requisitions/", answer(200, requisitionJSON(id, rs.company, rs.me, "draft", requisitionItemJSON(1, rs.account, ""), "")))
			var sent string
			if tc.answer != nil {
				if h := tc.answer(rs); h != nil {
					rs.with("POST /v1/requisitions/", func(w http.ResponseWriter, r *http.Request) {
						sent = r.URL.Path + " " + r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key")
						h(w, r)
					})
				}
			}
			_, b, token := stubStack(t, &stubbed{routes: rs.routes})
			key := uuid.NewString()
			form := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {key}}
			form.Del(tc.drop)
			to := path
			if name == "not this page" {
				to = "/purchasing/requisitions/x"
			}
			r := b.do(http.MethodPost, to+"/"+tc.verb, form)
			status(t, name, r, tc.code)
			if tc.to != "" {
				if r.location() != tc.to {
					t.Errorf("%s: got to %q, want %q", name, r.location(), tc.to)
				}
				if want := "/v1/requisitions/" + id.String() + ":" + tc.verb + ` "3" ` + key; sent != want {
					t.Errorf("%s: got %q sent, want %q", name, sent, want)
				}
			}
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), "The requisition was left as it is", tc.says, "Laptop")
			}
		})
	}
}

// requisitionBody is what a stubbed write received: its path, its
// If-Match, its key and its body.
type requisitionBody struct{ path, ifMatch, key, body string }

// taking is a stub of a requisition's write that records what it
// received and answers with the requisition.
func (rs *requisitionStub) taking(route string, code int, id uuid.UUID, got *requisitionBody) *requisitionStub {
	return rs.with(route, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test's own stub: its body is the form's
		*got = requisitionBody{r.URL.Path, r.Header.Get("If-Match"), r.Header.Get("Idempotency-Key"), string(body)}
		w.Header().Set("Location", "/v1/requisitions/"+id.String())
		answer(code, requisitionJSON(id, rs.company, rs.me, "draft", requisitionItemJSON(1, rs.account, ""), ""))(w, r)
	})
}

// requisitionLineValues is a form's line that can be sent, changed by
// change.
func requisitionLineValues(change url.Values) url.Values {
	v := url.Values{"pr_description": {"Chairs"}, "pr_quantity": {"12"}, "pr_unit": {"ea"}, "pr_price": {"80.00"}, "pr_price_unit": {""},
		"pr_account": {"520000"}, "pr_cost_center": {""}, "pr_kept": {""}}
	for k, vs := range change {
		v[k] = vs
	}
	return v
}

// TestNewRequisitionStubbed: the new requisition's form from a stub: in
// the company's currency, with its accounts suggested; for a person who
// may not request, no form; without a company, none either; who am I
// unavailable.
func TestNewRequisitionStubbed(t *testing.T) {
	t.Parallel()
	rs := newRequisitionStub(requisitionPerms...)
	_, b, _ := stubStack(t, &stubbed{routes: rs.routes})
	r := b.get("/purchasing/requisitions/new?legal_entity_id=" + rs.company.String())
	status(t, "the form", r, http.StatusOK)
	p := r.page(t)
	holds(t, "the form", p.mainText(), "New requisition", "Acme GmbH", "Item 1", "Save as draft")
	f := formTo(p, "/purchasing/requisitions/new")
	if got := field(f, "currency"); got != "EUR" {
		t.Errorf("the currency: got %q, want the company's", got)
	}
	if strings.Contains(r.body, `list="requisition-accounts"`) {
		t.Error("the form of a person who reads no list: got the accounts suggested, want the typed field alone (ADR-0087)")
	}
	for name, tc := range map[string]struct {
		perms []string
		route string
		code  int
		says  string
	}{
		"may not request": {[]string{permReadRequisitions, permReadCompanies}, "", 403, "You cannot raise requisitions"},
		"no company":      {[]string{permWriteRequisitions}, "", 200, "There is no company you can raise a requisition in."},
		"who am I":        {requisitionPerms, "GET /v1/me", 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs := newRequisitionStub(tc.perms...)
			if tc.route != "" {
				rs.with(tc.route, answer(503, problemJSON(503, "platform.unavailable")))
			}
			st := &stubbed{routes: rs.routes}
			_, b, token := stubStack(t, st)
			for _, r := range []response{b.get("/purchasing/requisitions/new"),
				b.do(http.MethodPost, "/purchasing/requisitions/new", url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "op": {"add"}})} {
				status(t, name, r, tc.code)
				if tc.says != "" {
					holds(t, name, r.page(t).mainText(), tc.says)
				}
				if formTo(r.page(t), "/purchasing/requisitions/new") != nil {
					t.Errorf("%s: got the form, want none", name)
				}
			}
		})
	}
}

// TestCreateRequisitionStubbed: what the new requisition's form sends:
// its header and its items with their codes as the API's ids, under the
// form's key, and the way to the draft's page; a line asked for, or left
// out by its box; what is wrong, said on its field before any write with
// what was typed kept; codes and a supplier the lists do not hold, looked
// up one by one; the API's refusal, said on the form and on the line its
// field errors name.
func TestCreateRequisitionStubbed(t *testing.T) {
	t.Parallel()
	made := uuid.New()
	type tcase struct {
		perms  []string
		change func(rs *requisitionStub)
		form   url.Values
		code   int
		says   []string
		sent   []string // in the body sent; none: nothing is sent
	}
	found := uuid.New()
	cases := map[string]tcase{
		"saved": {form: requisitionLineValues(url.Values{"supplier": {"BP1"}, "needed_by": {"2026-12-01"}, "pr_price_unit": {"10"}, "pr_cost_center": {"cc-100"}}), code: 303,
			sent: []string{`"currency":"EUR"`, `"needed_by":"2026-12-01"`, `"description":"Chairs"`, `"quantity":{"value":"12","unit":"EA"}`, `"unit_price":{"amount":"80.00","currency":"EUR"}`,
				`"price_unit":10`}},
		"saved, plain": {form: requisitionLineValues(nil), code: 303, sent: []string{`"description":"Chairs"`}},
		"a supplier and a center by id": {form: requisitionLineValues(url.Values{"supplier": {found.String()}, "pr_cost_center": {found.String()}, "pr_account": {found.String()}}), code: 303,
			sent: []string{`"supplier_id":"` + found.String() + `"`, `"cost_center_id":"` + found.String() + `"`, `"account_id":"` + found.String() + `"`}},
		"another line": {form: func() url.Values { v := requisitionLineValues(nil); v.Set("op", "add"); return v }(), code: 200, says: []string{"Item 1", "Item 2"}},
		"a line left out": {form: func() url.Values {
			v := requisitionLineValues(url.Values{"line_remove": {"1"}})
			v.Set("op", "add")
			return v
		}(), code: 200, says: []string{"Item 1"}},
		"nothing typed": {form: url.Values{"legal_entity_id": {"x"}, "currency": {"euro"}, "needed_by": {"soon"}, "pr_description": {""}}, code: 422,
			says: []string{"Choose the company.", "Enter the currency as three capital letters", "Enter a date as year-month-day", "Enter at least one item."}},
		"a line of nothing right": {form: requisitionLineValues(url.Values{"pr_description": {" "}, "pr_quantity": {""}, "pr_unit": {""}, "pr_price": {""}, "pr_price_unit": {"0"},
			"pr_account": {""}, "pr_cost_center": {"not a code"}}), code: 422,
			says: []string{"Say what is needed", "Enter the quantity.", "Enter the quantity's unit", "Enter the estimated price.", "whole number of 1 or more", "Enter the number of the account",
				"A code has at most 10 letters"}},
		"shapes": {form: requisitionLineValues(url.Values{"pr_quantity": {"many"}, "pr_unit": {"each one"}, "pr_price": {"cheap"}, "pr_price_unit": {"x"}}), code: 422,
			says: []string{"Enter the quantity as digits", "A unit has 1 to 6 capital letters or digits", "Enter the amount as digits", "whole number of 1 or more"}},
		"codes no list holds": {form: requisitionLineValues(url.Values{"pr_account": {"999999"}, "pr_cost_center": {"CC-9"}, "supplier": {"BP9"}}), code: 422,
			change: func(rs *requisitionStub) { rs.with("GET /v1/business-partners", answer(200, `{"items":[]}`)) },
			says:   []string{"No account of the company's chart has this number.", "The company has no cost center with this code.", "No supplier has this number or a name that begins so."}},
		"the supplier's lookup refused": {form: requisitionLineValues(url.Values{"supplier": {"BP1"}}), code: 422,
			change: func(rs *requisitionStub) {
				rs.with("GET /v1/business-partners", answer(403, problemJSON(403, "identity.permission_missing")))
			},
			says: []string{"You may not look this up"}},
		"the supplier's lookup failed": {form: requisitionLineValues(url.Values{"supplier": {"BP1"}}), code: 422,
			change: func(rs *requisitionStub) {
				rs.with("GET /v1/business-partners", answer(500, problemJSON(500, "platform.internal")))
			},
			says: []string{"This could not be looked up just now."}},
		"no permission to look suppliers or accounts up": {perms: []string{permWriteRequisitions, permReadCompanies}, form: requisitionLineValues(url.Values{"supplier": {"BP1"}}), code: 422,
			change: func(rs *requisitionStub) {
				rs.with("GET /v1/accounts", answer(403, problemJSON(403, "identity.permission_missing")))
			},
			says: []string{"You may not look this up"}},
		"refused by the API": {form: requisitionLineValues(nil), code: 422,
			change: func(rs *requisitionStub) {
				rs.with("POST /v1/requisitions", answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"procurement.unknown_unit",
					"errors":[{"field":"items[0].quantity.unit","code":"procurement.unknown_unit","message":"x"},{"field":"items[0]","code":"x.y","message":"x"},
					{"field":"items[0].extensions.a","code":"x.z","message":"x"},{"field":"currency","code":"x","message":"x"}]}`))
			},
			says: []string{"The requisition was not saved", "The ERP does not know an item's unit.", "Unit: refused by the ERP (procurement.unknown_unit).", "This line: refused by the ERP (x.y).",
				"This line: refused by the ERP (x.z)."}},
		"unavailable": {form: requisitionLineValues(nil), code: 503,
			change: func(rs *requisitionStub) {
				rs.with("POST /v1/requisitions", answer(503, problemJSON(503, "platform.unavailable")))
			}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			perms := tc.perms
			if perms == nil {
				perms = requisitionPerms
			}
			rs := newRequisitionStub(perms...)
			var got requisitionBody
			rs.taking("POST /v1/requisitions", 201, made, &got)
			if tc.change != nil {
				tc.change(rs)
			}
			_, b, token := stubStack(t, &stubbed{routes: rs.routes})
			key := uuid.NewString()
			form := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "legal_entity_id": {rs.company.String()}, "currency": {"eur"}}
			for k, vs := range tc.form {
				form[k] = vs
			}
			r := b.do(http.MethodPost, "/purchasing/requisitions/new", form)
			status(t, name, r, tc.code)
			if tc.code == http.StatusSeeOther {
				if want := requisitionPath(made) + "?done=created"; r.location() != want {
					t.Errorf("%s: got to %q, want %q", name, r.location(), want)
				}
				if got.key != key {
					t.Errorf("%s: got the key %q sent, want the form's", name, got.key)
				}
				holds(t, name+", sent", got.body, append(tc.sent, `"legal_entity_id":"`+rs.company.String()+`"`)...)
				return
			}
			if got.body != "" && tc.code != http.StatusServiceUnavailable && len(tc.sent) == 0 && !strings.Contains(name, "API") {
				t.Errorf("%s: got %q sent, want no write", name, got.body)
			}
			if len(tc.says) > 0 {
				p := r.page(t)
				holds(t, name, p.mainText(), tc.says...)
				if formTo(p, "/purchasing/requisitions/new") == nil {
					t.Errorf("%s: got no form, want it with what was typed", name)
				}
			}
		})
	}
	_, b, token := stubStack(t, &stubbed{routes: newRequisitionStub(requisitionPerms...).routes})
	status(t, "a form without its key", b.do(http.MethodPost, "/purchasing/requisitions/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
}

// TestEditRequisitionStubbed: the form of a draft's change from a stub:
// the draft as it is, its supplier, accounts and cost centers by their
// numbers and codes (by their ids where the person may not read them or
// the lists do not hold them), each item's catalog item and material
// kept; a requisition that is no draft, or another person's, leads to its
// page; a draft of more items than the form takes is not changed here; a
// person who may not request gets no form.
func TestEditRequisitionStubbed(t *testing.T) {
	t.Parallel()
	id, catalog, material, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	path := requisitionPath(id) + "/edit"
	long := make([]string, 0, 101)
	for i := range 101 {
		long = append(long, requisitionItemJSON(i+1, uuid.New(), ""))
	}
	for name, tc := range map[string]struct {
		perms  []string
		status string
		mine   bool
		items  string
		change func(rs *requisitionStub)
		code   int
		to     string
		says   string
		fields map[string]string
	}{
		"my draft": {requisitionPerms, "draft", true, "", nil, 200, "", "Change the requisition",
			map[string]string{"if_match": `"3"`, "currency": "EUR", "needed_by": "2026-11-30", "supplier": "BP1", "pr_description": "Laptop", "pr_quantity": "10", "pr_unit": "EA",
				"pr_price": "1200.00", "pr_price_unit": "12", "pr_account": "520000", "pr_cost_center": "CC-100", "pr_kept": catalog.String() + "|" + material.String()}},
		"codes no list holds": {[]string{permReadRequisitions, permWriteRequisitions}, "draft", true, "", nil, 200, "", "Change the requisition", map[string]string{"pr_kept": catalog.String() + "|" + material.String()}},
		"too long":            {requisitionPerms, "draft", true, strings.Join(long, ","), nil, 200, "", "It has more than 100 items", nil},
		"no draft":            {requisitionPerms, "approved", true, "", nil, 303, requisitionPath(id), "", nil},
		"another person's":    {requisitionPerms, "draft", false, "", nil, 303, requisitionPath(id), "", nil},
		"may not request":     {[]string{permReadRequisitions}, "draft", true, "", nil, 403, "", "You cannot raise requisitions", nil},
		"not found": {requisitionPerms, "draft", true, "", func(rs *requisitionStub) {
			rs.with("GET /v1/requisitions/", answer(404, problemJSON(404, "request.not_found")))
		}, 404, "", "", nil},
		"who am I": {requisitionPerms, "draft", true, "", func(rs *requisitionStub) {
			rs.with("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
		}, 503, "", "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs := newRequisitionStub(tc.perms...)
			requester := rs.me
			if !tc.mine {
				requester = other
			}
			items := tc.items
			if items == "" {
				items = requisitionItemJSON(1, rs.account, fmt.Sprintf(`,"price_unit":12,"cost_center_id":%q,"catalog_item_id":%q,"material_id":%q`, rs.center, catalog, material))
			}
			extra := `,"needed_by":"2026-11-30"` + supplierExpandedJSON(rs.supplier)
			if len(tc.perms) == 2 { // answered without the expansion
				extra = fmt.Sprintf(`,"supplier_id":%q`, rs.supplier)
				tc.fields["supplier"], tc.fields["pr_account"], tc.fields["pr_cost_center"] = rs.supplier.String(), rs.account.String(), rs.center.String()
			}
			rs.with("GET /v1/requisitions/", answer(200, requisitionJSON(id, rs.company, requester, tc.status, items, extra)))
			if tc.change != nil {
				tc.change(rs)
			}
			_, b, _ := stubStack(t, &stubbed{routes: rs.routes})
			r := b.get(path)
			status(t, name, r, tc.code)
			if r.location() != tc.to {
				t.Errorf("%s: got to %q, want %q", name, r.location(), tc.to)
			}
			if tc.says == "" {
				return
			}
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says)
			f := formTo(p, path)
			if (f != nil) != (tc.fields != nil) {
				t.Fatalf("%s: got the form %v, want it %v", name, f != nil, tc.fields != nil)
			}
			for field, want := range tc.fields {
				if got := fieldOf(f, field); got != want {
					t.Errorf("%s, %s: got %q, want %q", name, field, got, want)
				}
			}
		})
	}
	_, b, _ := stubStack(t, &stubbed{routes: newRequisitionStub(requisitionPerms...).routes})
	status(t, "a requisition that is no id", b.get("/purchasing/requisitions/x/edit"), http.StatusNotFound)
}

// fieldOf is the value of the form's first input of the name.
func fieldOf(form *html.Node, name string) string {
	v, found := "", false
	walk(form, func(n *html.Node) {
		if n.Data == "input" && attrOf(n, "name") == name && !found {
			v, found = attrOf(n, "value"), true
		}
	})
	return v
}

// TestSaveRequisitionStubbed: what a draft's change sends: a merge patch
// of its header (a supplier and a date left empty cleared) and its items
// as a whole, each with the catalog item and the material it kept, at
// the version the form was opened with and under its key; a line asked
// for; what is wrong said before any write; the API's refusal said on
// the form as typed, at the version sent; a form that is not the page's.
func TestSaveRequisitionStubbed(t *testing.T) {
	t.Parallel()
	id, catalog, material := uuid.New(), uuid.New(), uuid.New()
	path := requisitionPath(id) + "/edit"
	long := make([]string, 0, 101)
	for i := range 101 {
		long = append(long, requisitionItemJSON(i+1, uuid.New(), ""))
	}
	for name, tc := range map[string]struct {
		perms  []string
		form   url.Values
		drop   string
		change func(rs *requisitionStub)
		code   int
		says   []string
		sent   []string
	}{
		"changed": {form: requisitionLineValues(url.Values{"supplier": {"BP1"}, "needed_by": {"2026-12-01"}, "pr_kept": {catalog.String() + "|" + material.String()}}), code: 303,
			sent: []string{`"needed_by":"2026-12-01"`, `"catalog_item_id":"` + catalog.String() + `"`, `"material_id":"` + material.String() + `"`, `"currency":"EUR"`, `"description":"Chairs"`}},
		"cleared": {form: requisitionLineValues(url.Values{"pr_kept": {"x|y"}}), code: 303, sent: []string{`"supplier_id":null`, `"needed_by":null`}},
		"a kept line emptied": {form: requisitionLineValues(url.Values{"pr_description": {""}, "pr_quantity": {""}, "pr_unit": {""}, "pr_price": {""}, "pr_account": {""},
			"pr_kept": {catalog.String() + "|"}}), code: 422, says: []string{"Say what is needed"}},
		"another line":  {form: func() url.Values { v := requisitionLineValues(nil); v.Set("op", "add"); return v }(), code: 200, says: []string{"Item 2"}},
		"nothing typed": {form: url.Values{"pr_description": {""}}, code: 422, says: []string{"Enter at least one item.", "Item 1"}},
		"changed meanwhile": {form: requisitionLineValues(nil), code: 412,
			change: func(rs *requisitionStub) {
				rs.with("PATCH /v1/requisitions/", answer(412, problemJSON(412, "request.version_mismatch")))
			},
			says: []string{"The requisition was not saved", "The requisition changed since you opened it."}},
		"unavailable": {form: requisitionLineValues(nil), code: 503,
			change: func(rs *requisitionStub) {
				rs.with("PATCH /v1/requisitions/", answer(503, problemJSON(503, "platform.unavailable")))
			}},
		"too long": {form: requisitionLineValues(nil), code: 200, says: []string{"It has more than 100 items"},
			change: func(rs *requisitionStub) {
				rs.with("GET /v1/requisitions/", answer(200, requisitionJSON(id, rs.company, rs.me, "draft", strings.Join(long, ","), "")))
			}},
		"not found": {form: requisitionLineValues(nil), code: 404,
			change: func(rs *requisitionStub) {
				rs.with("GET /v1/requisitions/", answer(404, problemJSON(404, "request.not_found")))
			}},
		"may not request": {perms: []string{permReadRequisitions}, form: requisitionLineValues(nil), code: 403, says: []string{"You cannot raise requisitions"}},
		"who am I": {form: requisitionLineValues(nil), code: 503,
			change: func(rs *requisitionStub) {
				rs.with("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
			}},
		"no version": {form: requisitionLineValues(nil), drop: "if_match", code: 400},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			perms := tc.perms
			if perms == nil {
				perms = requisitionPerms
			}
			rs := newRequisitionStub(perms...)
			rs.with("GET /v1/requisitions/", answer(200, requisitionJSON(id, rs.company, rs.me, "draft", requisitionItemJSON(1, rs.account, ""), "")))
			var got requisitionBody
			rs.taking("PATCH /v1/requisitions/", 200, id, &got)
			if tc.change != nil {
				tc.change(rs)
			}
			_, b, token := stubStack(t, &stubbed{routes: rs.routes})
			key := uuid.NewString()
			form := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"3"`}, "currency": {"EUR"}}
			for k, vs := range tc.form {
				form[k] = vs
			}
			form.Del(tc.drop)
			r := b.do(http.MethodPost, path, form)
			status(t, name, r, tc.code)
			if tc.code == http.StatusSeeOther {
				if want := requisitionPath(id) + "?done=changed"; r.location() != want {
					t.Errorf("%s: got to %q, want %q", name, r.location(), want)
				}
				if got.path != "/v1/requisitions/"+id.String() || got.ifMatch != `"3"` || got.key != key {
					t.Errorf("%s: got %+v sent, want the requisition's change at the version and under the key of the form", name, got)
				}
				holds(t, name+", sent", got.body, tc.sent...)
				if strings.Contains(got.body, "contract_id") {
					t.Errorf("%s: got the contract in %q, want it left as it is", name, got.body)
				}
				return
			}
			if got.body != "" {
				t.Errorf("%s: got %q sent, want no write", name, got.body)
			}
			if len(tc.says) > 0 {
				p := r.page(t)
				holds(t, name, p.mainText(), tc.says...)
				if f := formTo(p, path); f != nil && field(f, "if_match") != `"3"` {
					t.Errorf("%s: got the form at %q, want the version it was opened with", name, field(f, "if_match"))
				}
				if f := formTo(p, path); f != nil && tc.code == http.StatusPreconditionFailed && field(f, "pr_description") != "Chairs" {
					t.Errorf("%s: got %q in the form, want what was typed", name, field(f, "pr_description"))
				}
			}
		})
	}
	_, b, token := stubStack(t, &stubbed{routes: newRequisitionStub(requisitionPerms...).routes})
	status(t, "a requisition that is no id", b.do(http.MethodPost, "/purchasing/requisitions/x/edit", url.Values{"csrf_token": {token}}), http.StatusNotFound)
}
