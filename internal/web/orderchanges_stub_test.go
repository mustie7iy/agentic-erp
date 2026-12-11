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

// poItemJSON is an order's or a change's item.
func poItemJSON(no int, description, quantity, unit, price string, account uuid.UUID, extra string) string {
	return fmt.Sprintf(`{"item_no":%d,"description":%q,"quantity":{"value":%q,"unit":%q},"unit_price":%s,"price_unit":1,"account_id":%q%s}`,
		no, description, quantity, unit, moneyJSON(price), account, extra)
}

// changedOrderJSON is order 4500000001 of 1 March in the status, at
// revision 1.
func changedOrderJSON(id, company uuid.UUID, status string, items ...string) string {
	return fmt.Sprintf(`{"id":%q,"version":2,"created_at":"2026-03-01T10:00:00Z","created_by":%q,"updated_at":"2026-03-01T10:00:00Z",
		"document_number":"4500000001","legal_entity_id":%q,"supplier_id":%q,"currency":"EUR","order_date":"2026-03-01","payment_term_code":"NT30",
		"status":%q,"revision":1,"items":[%s],"total_amount":%s,"extensions":{}}`, id, uuid.NewString(), company, uuid.NewString(), status,
		strings.Join(items, ","), moneyJSON("135.00"))
}

// orderChangeJSON is a change of the order in the status, of 2 March with
// other payment terms.
func orderChangeJSON(id, order, by uuid.UUID, status, extra string, items ...string) string {
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-03-02T10:00:00Z","created_by":%q,"updated_at":"2026-03-02T10:00:00Z","purchase_order_id":%q,
		"status":%q,"reason":"Paper for the whole year","base_revision":1,"order_date":"2026-03-02","payment_term_code":"NT45","items":[%s],
		"total_before":%s,"total_after":%s%s}`, id, by, order, status, strings.Join(items, ","), moneyJSON("135.00"), moneyJSON("1215.00"), extra)
}

// changeStub is the API of a person in front of an order of two items
// and one change of it, and what the workspace sent to change it.
type changeStub struct {
	*stubbed
	order, change, company, account, center, by uuid.UUID
	sent                                        string // the last write: its If-Match and its body
}

// orderItems are the order's two items: 10 EA of paper to deliver on
// 1 April with tax code V1, and 5 KG of toner.
func (c *changeStub) orderItems() []string {
	return []string{poItemJSON(1, "Paper", "10", "EA", "12.00", c.account, `,"tax_code":"V1","delivery_date":"2026-04-01"`),
		poItemJSON(2, "Toner", "5", "KG", "3.00", c.account, "")}
}

// path is the change's path in the API.
func (c *changeStub) path() string {
	return "/v1/purchase-orders/" + c.order.String() + "/changes/" + c.change.String()
}

// newChangeStub is the stub: the order in orderStatus, the change in
// changeStatus with extra and the items (the order's, with 100 EA of
// paper, when none are given), for a person with the permissions.
func newChangeStub(orderStatus, changeStatus, extra string, items []string, perms ...string) *changeStub {
	c := &changeStub{order: uuid.New(), change: uuid.New(), company: uuid.New(), account: uuid.New(), center: uuid.New(), by: uuid.New()}
	if items == nil {
		items = []string{poItemJSON(1, "Paper", "100", "EA", "12.00", c.account, `,"tax_code":"V1"`), c.orderItems()[1]}
	}
	order, change := "/v1/purchase-orders/"+c.order.String(), orderChangeJSON(c.change, c.order, c.by, changeStatus, extra, items...)
	tagged := func(tag, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", tag)
			answer(200, body)(w, r)
		}
	}
	written := func(status int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub
			c.sent = r.Header.Get("If-Match") + " " + string(body)
			w.Header().Set("ETag", `"4"`)
			answer(status, change)(w, r)
		}
	}
	c.stubbed = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(perms...)),
		"GET /v1/principal-names": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Avery","kind":"human"}]}`, c.by)),
		"GET /v1/accounts": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("number") == "999999" {
				answer(200, `{"items":[]}`)(w, r)
				return
			}
			answer(200, `{"items":[`+masterAccountJSON(c.account, "520000", "expense", "active")+`]}`)(w, r)
		},
		"GET /v1/cost-centers": answer(200, fmt.Sprintf(`{"items":[{%s,"legal_entity_id":%q,"code":"CC-100","name":"Office","responsible":"Avery","status":"active",
			"periods":[]}]}`, masterAuditJSON(c.center), c.company)),
		"GET " + order:              tagged(`"2"`, changedOrderJSON(c.order, c.company, orderStatus, c.orderItems()...)),
		"GET " + order + "/changes": answer(200, `{"items":[`+change+`]}`),
		"GET " + c.path():           tagged(`"3"`, change),
		"POST " + order + "/changes": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", c.path())
			written(201)(w, r)
		},
		"PATCH " + c.path():            written(200),
		"POST " + c.path() + ":submit": written(200),
		"POST " + c.path() + ":cancel": written(200),
	}}
	return c
}

// changesPath is the order's changes' list in the workspace, changePath
// the change's page.
func (c *changeStub) changesPath() string { return ui.PurchaseOrderChangesPath(c.order.String()) }

func (c *changeStub) changePath() string {
	return ui.PurchaseOrderChangePath(c.order.String(), c.change.String())
}

// valuesOf are the values of the form's inputs of the name, in order.
func valuesOf(form *html.Node, name string) []string {
	var out []string
	walk(form, func(n *html.Node) {
		if (n.Data == "input" || n.Data == "textarea") && attrOf(n, "name") == name {
			if n.Data == "textarea" {
				out = append(out, text(n))
				return
			}
			out = append(out, attrOf(n, "value"))
		}
	})
	return out
}

var changeWriter = []string{permReadOrders, permCreateOrders, permReadAccounts, permReadApprovals}

// TestOrderChangesStubbed: the list of an order's changes from a stub
// behind the real sign-in: a change with who proposed it, a status the
// workspace does not know, a next page; the new change offered by its
// permission while the order is released; an order that is no id, not
// found, refused or unavailable; the list refused or unavailable.
func TestOrderChangesStubbed(t *testing.T) {
	t.Parallel()
	c := newChangeStub("released", "pending_approval", `,"revision":2`, nil, changeWriter...)
	c.routes["GET /v1/purchase-orders/"+c.order.String()+"/changes"] = answer(200, `{"items":[`+
		orderChangeJSON(c.change, c.order, c.by, "pending_approval", `,"revision":2`, c.orderItems()...)+`,`+
		orderChangeJSON(uuid.New(), c.order, uuid.New(), "on_hold", "", c.orderItems()...)+`],"next_page_token":"t2"}`)
	_, b, _ := stubStack(t, c.stubbed)
	r := b.get(c.changesPath() + "?page=t1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Purchase orders", "4500000001", "Changes to the order", "Propose a change",
		"Paper for the whole year Waiting for approval 1 2 135.00 EUR 1,215.00 EUR Avery 2026-03-02", "Paper for the whole year on_hold 1 – 135.00 EUR")
	if want := c.changesPath() + "?page=t2"; nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	if !strings.Contains(r.body, `href="`+c.changePath()+`"`) || !strings.Contains(r.body, `href="`+ui.NewPurchaseOrderChangePath(c.order.String())+`"`) {
		t.Error("links: got no link to the change's page or to the form, want both")
	}
	var asked url.Values
	for _, q := range c.queries {
		if q.Has("order_by") {
			asked = q
		}
	}
	for name, want := range map[string]string{"page_token": "t1", "page_size": "25", "order_by": "created_at desc"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listPurchaseOrderChanges %s: got %q, want %q", name, got, want)
		}
	}
	status(t, "an order that is no id", b.get("/purchasing/orders/x/changes"), http.StatusNotFound)

	for name, tc := range map[string]struct {
		order string
		perms []string
		says  string
		form  bool
	}{
		"a reader's":            {"released", []string{permReadOrders}, "Waiting for approval", false},
		"an order not released": {"closed", changeWriter, "Only a released order takes a change.", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newChangeStub(tc.order, "pending_approval", "", nil, tc.perms...)
			_, b, _ := stubStack(t, c.stubbed)
			r := b.get(c.changesPath())
			status(t, name, r, http.StatusOK)
			holds(t, name, r.page(t).mainText(), tc.says)
			if got := strings.Contains(r.body, ui.NewPurchaseOrderChangePath(c.order.String())); got != tc.form {
				t.Errorf("the form offered: got %t, want %t", got, tc.form)
			}
		})
	}
	for name, tc := range map[string]struct {
		route  string
		status int
		says   string
	}{
		"the order refused":      {"", 403, "The order's changes could not be shown"},
		"the order not found":    {"", 404, ""},
		"the order unavailable":  {"", 503, ""},
		"the list refused":       {"/changes", 403, "The order's changes could not be shown"},
		"the list unavailable":   {"/changes", 503, ""},
		"who am I, unavailable":  {"me", 503, ""},
		"the list's bad request": {"/changes", 400, "The order's changes could not be shown"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newChangeStub("released", "draft", "", nil, changeWriter...)
			route := "GET /v1/purchase-orders/" + c.order.String() + tc.route
			switch tc.route {
			case "me":
				route = "GET /v1/me"
			case "change":
				route = "GET " + c.path()
			}
			c.routes[route] = answer(tc.status, problemJSON(tc.status, "identity.permission_missing"))
			_, b, _ := stubStack(t, c.stubbed)
			r := b.get(c.changesPath())
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says, "identity.permission_missing")
			}
		})
	}
}

// TestOrderChangeStubbed: a change's page in its states: a draft's with
// its values beside the order's now, its form's link and both decisions
// at its version; one waiting, linked to its approval request for a
// person who may read requests; one that adds an item and one that takes
// one out; a reader's without decisions; one not found, refused or
// unavailable, or whose order is.
func TestOrderChangeStubbed(t *testing.T) {
	t.Parallel()
	c := newChangeStub("released", "draft", "", nil, changeWriter...)
	_, b, _ := stubStack(t, c.stubbed)
	r := b.get(c.changePath() + "?done=created")
	status(t, "a draft", r, http.StatusOK)
	p := r.page(t)
	holds(t, "a draft", p.mainText(), "Order change", "4500000001", "Draft", "Total before 135.00 EUR", "Total after 1,215.00 EUR", "Based on revision 1",
		"Proposed by Avery", "Paper for the whole year", "Order date 2026-03-01 2026-03-02", "Payment terms NT30 NT45", "at revision 1",
		"1 Order now Paper 10 EA 12.00 EUR 1 V1 2026-04-01 520000 Account 520000", "1 This change Paper 100 EA 12.00 EUR 1 V1 – 520000 Account 520000",
		"2 This change Toner 5 KG 3.00 EUR 1 None", "The change is drafted. Nothing changes until it is submitted.", "Submit the change", "Cancel the change")
	for _, verb := range []string{"submit", "cancel"} {
		f := formTo(p, c.changePath()+"/"+verb)
		if f == nil || field(f, "if_match") != `"3"` || field(f, "idempotency_key") == "" || field(f, "csrf_token") == "" {
			t.Errorf("the %s form: got %v, want it at the change's version with a key and the token", verb, f != nil)
		}
	}
	if !strings.Contains(r.body, `href="`+ui.POChangeEditPath(c.order.String(), c.change.String())+`"`) {
		t.Error("the draft's form: got no link to it")
	}
	status(t, "a change that is no id", b.get(c.changesPath()+"/x"), http.StatusNotFound)
	status(t, "an order that is no id", b.get("/purchasing/orders/x/changes/"+c.change.String()), http.StatusNotFound)

	request := uuid.New()
	asked := fmt.Sprintf(`,"approval_request_id":%q`, request)
	for name, tc := range map[string]struct {
		status, extra string
		items         func(c *changeStub) []string
		perms         []string
		says          []string
		link, decide  bool
	}{
		"waiting":              {"pending_approval", asked, nil, changeWriter, []string{"Waiting for approval", "Open the approval request"}, true, false},
		"waiting, no requests": {"pending_approval", asked, nil, []string{permReadOrders, permCreateOrders}, []string{"Waiting for approval"}, false, false},
		"applied":              {"applied", asked + `,"revision":2`, nil, changeWriter, []string{"Applied", "Made revision 2"}, true, false},
		"a status not known":   {"on_hold", "", nil, changeWriter, []string{"on_hold"}, false, false},
		"a reader's draft":     {"draft", "", nil, []string{permReadOrders}, []string{"Draft", "1 This change Paper 100 EA 12.00 EUR 1 V1 – –"}, false, false},
		"a draft adding an item": {"draft", "", func(c *changeStub) []string {
			return append(c.orderItems(), poItemJSON(3, "Ink", "2", "EA", "9.50", uuid.New(), ""))
		},
			changeWriter, []string{"3 Order now Not in the order now", "3 This change Ink 2 EA 9.50 EUR"}, false, true},
		"a draft taking one out": {"draft", "", func(c *changeStub) []string { return c.orderItems()[:1] }, changeWriter,
			[]string{"2 Order now Toner 5 KG", "2 This change Not in this change"}, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newChangeStub("released", "draft", "", nil, tc.perms...)
			items := c.orderItems()
			items[0] = poItemJSON(1, "Paper", "100", "EA", "12.00", c.account, `,"tax_code":"V1"`)
			if tc.items != nil {
				items = tc.items(c)
			}
			c.routes["GET "+c.path()] = answer(200, orderChangeJSON(c.change, c.order, c.by, tc.status, tc.extra, items...))
			_, b, _ := stubStack(t, c.stubbed)
			r := b.get(c.changePath())
			status(t, name, r, http.StatusOK)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says...)
			if got := strings.Contains(r.body, `href="/approvals/`+request.String()+`"`); got != tc.link {
				t.Errorf("the approval request linked: got %t, want %t", got, tc.link)
			}
			f := formTo(p, c.changePath()+"/submit")
			if got := f != nil; got != tc.decide {
				t.Errorf("the decisions offered: got %t, want %t", got, tc.decide)
			}
			if f != nil && field(f, "if_match") != `"3"` {
				t.Errorf("a change read without an ETag: got If-Match %q, want its version's", field(f, "if_match"))
			}
		})
	}
	for name, tc := range map[string]struct {
		route  string
		status int
		says   string
	}{
		"refused":               {"change", 403, "The change could not be shown"},
		"not found":             {"change", 404, ""},
		"unavailable":           {"change", 503, ""},
		"its order refused":     {"", 403, "The change could not be shown"},
		"its order unavailable": {"", 503, ""},
		"who am I, unavailable": {"me", 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newChangeStub("released", "draft", "", nil, changeWriter...)
			route := "GET /v1/purchase-orders/" + c.order.String() + tc.route
			switch tc.route {
			case "me":
				route = "GET /v1/me"
			case "change":
				route = "GET " + c.path()
			}
			c.routes[route] = answer(tc.status, problemJSON(tc.status, "identity.permission_missing"))
			_, b, _ := stubStack(t, c.stubbed)
			r := b.get(c.changePath())
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says, "identity.permission_missing")
			}
		})
	}
}

// TestOrderChangeDecisionsStubbed: a draft submitted or cancelled at the
// version read lands on its page, which says so; a form that is not the
// page's is refused; the API's refusals are said in the screen's words
// on the change's page.
func TestOrderChangeDecisionsStubbed(t *testing.T) {
	c := newChangeStub("released", "draft", "", nil, changeWriter...)
	_, b, token := stubStack(t, c.stubbed)
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	submit, cancel := c.changePath()+"/submit", c.changePath()+"/cancel"
	for verb, path := range map[string]string{"submitted": submit, "cancelled": cancel} {
		done := b.do(http.MethodPost, path, form(nil))
		if done.status != http.StatusSeeOther || done.location() != c.changePath()+"?done="+verb {
			t.Errorf("%s: got %d to %q, want the change's page", verb, done.status, done.location())
		}
		if !strings.HasPrefix(c.sent, `"3"`) {
			t.Errorf("%s: got %q sent, want the version read as If-Match", verb, c.sent)
		}
		holds(t, verb, b.get(done.location()).page(t).mainText(), "The change is "+verb+".")
	}
	for name, tc := range map[string]struct {
		path   string
		change url.Values
		status int
	}{
		"submit: no change id": {c.changesPath() + "/x/submit", nil, 404},
		"cancel: no order id":  {"/purchasing/orders/x/changes/" + c.change.String() + "/cancel", nil, 404},
		"submit: no key":       {submit, url.Values{"idempotency_key": {"x"}}, 400},
		"cancel: no version":   {cancel, url.Values{"if_match": {""}}, 400},
	} {
		status(t, name, b.do(http.MethodPost, tc.path, form(tc.change)), tc.status)
	}
	for name, tc := range map[string]struct {
		path, route string
		status      int
		code, says  string
	}{
		"submit: no tiers":         {submit, ":submit", 422, "workflow.no_policy", "No approval tiers are configured for purchase orders"},
		"submit: a version passed": {submit, ":submit", 412, "request.version_mismatch", "The change was changed meanwhile."},
		"submit: not a draft":      {submit, ":submit", 409, "procurement.invalid_status", "The change was not submitted"},
		"cancel: not a draft":      {cancel, ":cancel", 409, "procurement.invalid_status", "The change was not cancelled"},
		"cancel: forbidden":        {cancel, ":cancel", 403, "identity.permission_missing", "You do not have the permission this needs."},
	} {
		t.Run(name, func(t *testing.T) {
			c.routes["POST "+c.path()+tc.route] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, tc.path, form(nil))
			status(t, name, r, tc.status)
			holds(t, name, r.page(t).mainText(), tc.says, tc.code, "Paper for the whole year")
		})
	}
	c.routes["POST "+c.path()+":submit"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "submit: unavailable", b.do(http.MethodPost, submit, form(nil)), http.StatusServiceUnavailable)
	c.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "submit: who am I", b.do(http.MethodPost, submit, form(nil)), http.StatusServiceUnavailable)
}

// TestOrderChangePagesWeigh: the list at a full page of changes, and the
// page and the form of a change to an order of 25 items with long
// descriptions, each stay well under ADR-0052 §10's 100 KB of HTML. The
// API gives a change's items whole, so its page and form grow with the
// order's items.
func TestOrderChangePagesWeigh(t *testing.T) {
	t.Parallel()
	c := newChangeStub("released", "draft", "", nil, changeWriter...)
	items := make([]string, 25)
	for i := range items {
		items[i] = poItemJSON(i+1, "An item described at the length of a long one, in its supplier's words", "1234567.891", "EA", "1234567.89", c.account,
			`,"tax_code":"V1","delivery_date":"2026-04-01"`)
	}
	order := "GET /v1/purchase-orders/" + c.order.String()
	c.routes[order] = answer(200, changedOrderJSON(c.order, c.company, "released", items...))
	c.routes["GET "+c.path()] = answer(200, orderChangeJSON(c.change, c.order, c.by, "draft", "", items...))
	c.routes[order+"/changes"] = answer(200, `{"items":[`+many(orderChangePageSize, func() string {
		return orderChangeJSON(uuid.New(), c.order, c.by, "pending_approval", `,"revision":2`, items...)
	})+`],"next_page_token":"t2"}`)
	_, b, _ := stubStack(t, c.stubbed)
	for name, path := range map[string]string{"the list": c.changesPath(), "a change": c.changePath(), "a draft's form": c.changePath() + "/edit"} {
		r := b.get(path)
		status(t, name, r, http.StatusOK)
		if got := len(r.body); got > 60_000 {
			t.Errorf("%s: got %d bytes of HTML, want well under 100 KB", name, got)
		}
	}
}
