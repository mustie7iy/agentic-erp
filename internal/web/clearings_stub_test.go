package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// clearingJSON is a clearing of two lines of company, reset when reset.
func clearingJSON(id, company uuid.UUID, reset bool) string {
	u := uuid.NewString
	extra := ""
	if reset {
		extra = fmt.Sprintf(`,"reset_at":"2026-03-25T10:00:00Z","reset_by":%q`, u())
	}
	return fmt.Sprintf(`{"id":%q,"created_at":"2026-03-20T10:00:00Z","created_by":%q,"legal_entity_id":%q,"clearing_date":"2026-03-20",
		"clearing_entry_id":%q,"items":[{"fiscal_year":2026,"journal_entry_id":%q,"line_no":1},{"fiscal_year":2026,"journal_entry_id":%q,"line_no":2}]%s}`,
		id, u(), company, u(), u(), u(), extra)
}

// clearableJSON is a page of two open items of company on account: entry's
// line 1 of the partner, due on 9 April, and another's without a partner
// or terms; with the next page's token when next is not "".
func clearableJSON(company, account, entry, partner uuid.UUID, next string) string {
	more := ""
	if next != "" {
		more = fmt.Sprintf(`,"next_page_token":%q`, next)
	}
	return fmt.Sprintf(`{"items":[{"fiscal_year":2026,"journal_entry_id":%q,"line_no":1,"legal_entity_id":%q,"account_id":%q,"partner_id":%q,
		"posting_date":"2026-03-10","amount":%s,"amount_lc":%s,"document_number":"1900000001","reference":"INV-1",
		"payment_terms":{"code":"NT30","baseline_date":"2026-03-10","net_due_date":"2026-04-09","discounts":[]}},
		{"fiscal_year":2026,"journal_entry_id":%q,"line_no":2,"legal_entity_id":%q,"account_id":%q,"posting_date":"2026-03-12",
		"amount":%s,"amount_lc":%s,"document_number":"100000007"}]%s}`,
		entry, company, account, partner, moneyJSON("-119.00"), moneyJSON("-119.00"), uuid.New(), company, account, moneyJSON("119.00"), moneyJSON("119.00"), more)
}

// reconciliationJSON is an account of the chart with its id, number and
// reconciliation kind.
func reconciliationJSON(id uuid.UUID, number, kind string) string {
	return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","chart_id":%q,
		"number":%q,"name":"Account","account_type":"liability","is_balance_sheet":true,"reconciliation_kind":%q,"status":"active","company_settings":[]}`,
		id, uuid.New(), uuid.New(), number, kind)
}

// templateJSON is an entry template of company in the status, saved by a
// person, with two lines of EUR 1,000.00, the first a partner's (extra:
// further fields, a leading comma each).
func templateJSON(id, company, partner uuid.UUID, status, extra string) string {
	u := uuid.NewString
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"legal_entity_id":%q,"ledger_id":%q,"name":"Monthly rent","document_type":"SA","currency":"EUR","status":%q,"created_by_kind":"human",
		"lines":[{"line_no":1,"account_id":%q,"amount":%s,"partner_id":%q},{"line_no":2,"account_id":%q,"amount":%s}]%s}`,
		id, u(), company, u(), status, u(), moneyJSON("1000.00"), partner, u(), moneyJSON("-1000.00"), extra)
}

// itemBoxes are the open items a page offers, and those ticked.
func itemBoxes(p page) (offered, ticked []string) {
	for _, in := range p.all("input", "") {
		if attrOf(in, "name") == "item" {
			offered = append(offered, attrOf(in, "value"))
			if hasAttr(in, "checked") {
				ticked = append(ticked, attrOf(in, "value"))
			}
		}
	}
	return offered, ticked
}

// formTo is the page's form posting to action, nil for none.
func formTo(p page, action string) *html.Node {
	for _, f := range p.all("form", "") {
		if attrOf(f, "action") == action && attrOf(f, "method") == "post" {
			return f
		}
	}
	return nil
}

// TestClearingsStubbed: the clearings' list and a clearing's page from a
// stub behind the real sign-in: a page of a company's clearings with a
// next page, one reset, the new clearing offered by its permission; a
// company that is no id; the list refused; a reset clearing's page with
// its lines linked to their entries; a clearing not found or refused.
func TestClearingsStubbed(t *testing.T) {
	t.Parallel()
	company, held, reset := uuid.New(), uuid.New(), uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(permReadEntries, permReadCompanies, permPostClearings)),
		"GET /v1/legal-entities":  answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/principal-names": answer(500, problemJSON(500, "platform.internal")),
		"GET /v1/clearings":       answer(200, `{"items":[`+clearingJSON(held, company, false)+`,`+clearingJSON(reset, uuid.New(), true)+`],"next_page_token":"c2"}`),
		"GET /v1/clearings/":      answer(200, clearingJSON(reset, company, true)),
	}}
	_, b, _ := stubStack(t, st)
	r := b.get("/clearings?legal_entity_id=" + company.String() + "&page=c1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Clearings", "2026-03-20 Acme GmbH 2 Unknown Cleared", "2026-03-20 – 2 Unknown Reset", "Open items report")
	if want := "/clearings?legal_entity_id=" + company.String() + "&page=c2"; nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	asked := st.queries[len(st.queries)-2]
	for name, want := range map[string]string{"legal_entity_id": company.String(), "page_token": "c1", "page_size": "25", "order_by": "clearing_date desc"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listClearings %s: got %q, want %q", name, got, want)
		}
	}
	if !strings.Contains(r.body, `href="/clearings/new?legal_entity_id=`+company.String()+`"`) {
		t.Error("a person who may clear: got no way to a new clearing, want it for the company")
	}
	status(t, "a company that is no id", b.get("/clearings?legal_entity_id=x"), http.StatusBadRequest)

	d := b.get(clearingPath(reset) + "?done=cleared")
	status(t, "a reset clearing", d, http.StatusOK)
	holds(t, "a reset clearing", d.page(t).mainText(), "Clearing of 2026-03-20", "Reset", "The items are cleared.", "Company Acme GmbH",
		"its items are open again", "Reset on 2026-03-25", "Show the clearing entry in the journal", "Cleared items", "2026")
	if n := strings.Count(d.body, `href="/journal/entries/`); n != 3 {
		t.Errorf("links to entries: got %d, want the clearing entry's and each line's", n)
	}
	status(t, "a clearing that is no id", b.get("/clearings/x"), http.StatusNotFound)

	for name, tc := range map[string]struct {
		path   string
		route  string
		answer http.HandlerFunc
		status int
		says   string
	}{
		"the list refused":       {"/clearings", "GET /v1/clearings", answer(403, problemJSON(403, "identity.permission_missing")), 403, "The clearings could not be shown"},
		"a clearing refused":     {clearingPath(held), "GET /v1/clearings/", answer(403, problemJSON(403, "identity.permission_missing")), 403, "The clearing could not be shown"},
		"a clearing not found":   {clearingPath(held), "GET /v1/clearings/", answer(404, problemJSON(404, "request.not_found")), 404, ""},
		"the list unavailable":   {"/clearings", "GET /v1/clearings", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"a clearing unavailable": {clearingPath(held), "GET /v1/clearings/", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"who am I, unavailable":  {"/clearings", "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"a clearing: who am I":   {clearingPath(held), "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			routes := map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadEntries)), tc.route: tc.answer}
			_, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says, "You do not have the permission this needs.")
			}
			if strings.Contains(r.body, `href="/clearings/new`) {
				t.Error("a person who may not clear: got the way to a new clearing, want none")
			}
		})
	}
}

// TestNewClearingStubbed: the form's rarer states from a stub: the items
// of a partner named by number on an account of the chart, with a next
// page; a partner no one has, one that may not or could not be looked up;
// an account another company holds dropped; the items of every partner
// named by their ids; none open; the items refused in their place; a
// company or an account that is no id.
func TestNewClearingStubbed(t *testing.T) {
	t.Parallel()
	company, payables, receivables, entry, partner := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	perms := []string{permReadEntries, permReadCompanies, permPostClearings, permReadAccounts, permReadSuppliers}
	base := func() map[string]http.HandlerFunc {
		return map[string]http.HandlerFunc{
			"GET /v1/me":              answer(200, meJSON(perms...)),
			"GET /v1/legal-entities":  answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
			"GET /v1/legal-entities/": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-03-20","time_zone":"Europe/Berlin"}`, company)),
			"GET /v1/accounts": answer(200, `{"items":[`+reconciliationJSON(payables, "160000", "supplier")+`,`+reconciliationJSON(receivables, "140000", "customer")+
				`,`+reconciliationJSON(uuid.New(), "100000", "none")+`]}`),
			"GET /v1/business-partners": answer(200, `{"items":[`+partnerJSON(partner, "BP1", "Supplier GmbH")+`]}`),
			"GET /v1/open-items":        answer(200, clearableJSON(company, payables, entry, partner, "t2")),
		}
	}
	st := &stubbed{routes: base()}
	_, b, _ := stubStack(t, st)
	r := b.get("/clearings/new?account_id=" + payables.String() + "&partner=BP1&page=t1")
	status(t, "a partner's items", r, http.StatusOK)
	p := r.page(t)
	holds(t, "a partner's items", p.mainText(), "Clear open items", "140000 Account", "160000 Account", "1900000001 BP1 Supplier GmbH INV-1 2026-03-10 2026-04-09 (119.00) EUR (119.00) EUR",
		"100000007 None – 2026-03-12 No due date 119.00 EUR 119.00 EUR")
	if strings.Contains(p.mainText(), "100000 Account") {
		t.Error("the accounts offered: got one that reconciles nothing, want the supplier and customer accounts alone")
	}
	offered, ticked := itemBoxes(p)
	if len(offered) != 2 || offered[0] != "2026:"+entry.String()+":1" || len(ticked) != 0 {
		t.Errorf("the items offered: got %v, ticked %v, want both, none ticked", offered, ticked)
	}
	f := formTo(p, "/clearings/new")
	for name, want := range map[string]string{"legal_entity_id": company.String(), "account_id": payables.String(), "partner": "BP1", "page": "t1", "date": "2026-03-20"} {
		if got := field(f, name); got != want {
			t.Errorf("the form's %s: got %q, want %q", name, got, want)
		}
	}
	want := "/clearings/new?" + url.Values{"legal_entity_id": {company.String()}, "account_id": {payables.String()}, "partner": {"BP1"}, "page": {"t2"}}.Encode()
	if got := nextPageOf(p, 0); got != want {
		t.Errorf("next page: got %q, want %q", got, want)
	}
	var asked url.Values
	for _, q := range st.queries {
		if q.Has("partner_id") {
			asked = q
		}
	}
	for name, want := range map[string]string{"legal_entity_id": company.String(), "account_id": payables.String(), "partner_id": partner.String(),
		"page_token": "t1", "page_size": "100", "aging_key_date": ""} {
		if got := asked.Get(name); got != want {
			t.Errorf("listOpenItems %s: got %q, want %q", name, got, want)
		}
	}

	every := b.get("/clearings/new?account_id=" + uuid.NewString()).page(t)
	holds(t, "every partner's items", every.mainText(), "1900000001 BP1 Supplier GmbH INV-1")
	if got := field(formTo(every, "/clearings/new"), "account_id"); got != "" {
		t.Errorf("an account the company does not hold: got %q kept, want every account", got)
	}

	for name, tc := range map[string]struct {
		path   string
		change func(routes map[string]http.HandlerFunc)
		status int
		says   string
	}{
		"a partner no one has": {"/clearings/new?partner=BP9", func(rs map[string]http.HandlerFunc) { rs["GET /v1/business-partners"] = answer(200, `{"items":[]}`) },
			422, "No business partner has this number."},
		"the lookup refused": {"/clearings/new?partner=BP1", func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/business-partners"] = answer(403, problemJSON(403, "identity.permission_missing"))
		}, 422, "You may not look this up"},
		"the lookup failed": {"/clearings/new?partner=BP1", func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/business-partners"] = answer(500, problemJSON(500, "platform.internal"))
		}, 422, "The business partner could not be looked up."},
		"no permission to look up": {"/clearings/new?partner=BP1", func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/me"] = answer(200, meJSON(permReadEntries, permReadCompanies, permPostClearings))
		}, 422, "You may not look this up"},
		"none open": {"/clearings/new", func(rs map[string]http.HandlerFunc) { rs["GET /v1/open-items"] = answer(200, `{"items":[]}`) }, 200, "No open items match."},
		"the items refused": {"/clearings/new", func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/open-items"] = answer(403, problemJSON(403, "identity.permission_missing"))
		}, 403, "The open items could not be shown"},
		"the items unavailable": {"/clearings/new", func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/open-items"] = answer(503, problemJSON(503, "platform.unavailable"))
		}, 503, ""},
		"who am I, unavailable": {"/clearings/new", func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
		}, 503, ""},
		"no company": {"/clearings/new", func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/me"] = answer(200, meJSON(permReadEntries, permPostClearings))
		}, 400, "A filter in the address is not valid."},
		"may not clear": {"/clearings/new", func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/me"] = answer(200, meJSON(permReadEntries, permReadCompanies))
		}, 403, "You cannot clear open items"},
		"an account that is no id": {"/clearings/new?account_id=x", func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/accounts"] = answer(500, problemJSON(500, "platform.internal"))
		}, 400, "A filter in the address is not valid."},
		"the chart unread": {"/clearings/new?account_id=" + payables.String(), func(rs map[string]http.HandlerFunc) {
			rs["GET /v1/accounts"] = answer(500, problemJSON(500, "platform.internal"))
		}, 200, "1900000001"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			routes := base()
			tc.change(routes)
			_, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
		})
	}
}

// TestCreateClearingStubbed: what is sent from the form: the items
// ticked, as the API's references, with the date and the form's key; the
// clearing made, its page; a form that is not the page's; a date or a
// choice missing, said before any call with the choice kept; the API's
// refusal, said in the form's words with the choice kept.
func TestCreateClearingStubbed(t *testing.T) {
	company, payables, entry, partner, made := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var sent string
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":                answer(200, meJSON(permReadEntries, permReadCompanies, permPostClearings, permReadSuppliers)),
		"GET /v1/legal-entities":    answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/business-partners": answer(200, `{"items":[`+partnerJSON(partner, "BP1", "Supplier GmbH")+`]}`),
		"GET /v1/open-items":        answer(200, clearableJSON(company, payables, entry, partner, "")),
		"POST /v1/clearings": func(w http.ResponseWriter, r *http.Request) {
			body := make([]byte, 2048)
			n, _ := r.Body.Read(body) // a test's own stub: a short body, read at once
			sent = r.Header.Get("Idempotency-Key") + " " + string(body[:n])
			w.Header().Set("Location", "/v1/clearings/"+made.String())
			answer(201, clearingJSON(made, company, false))(w, r)
		},
	}
	st := &stubbed{routes: routes}
	_, b, token := stubStack(t, st)
	item, key := "2026:"+entry.String()+":1", uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "legal_entity_id": {company.String()}, "date": {"2026-03-20"}, "item": {item}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, "/clearings/new", form(nil))
	if done.status != http.StatusSeeOther || done.location() != clearingPath(made)+"?done=cleared" {
		t.Errorf("cleared: got %d to %q, want the clearing's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, key, `"legal_entity_id":"`+company.String()+`"`, `"clearing_date":"2026-03-20"`,
		`"fiscal_year":2026`, `"journal_entry_id":"`+entry.String()+`"`, `"line_no":1`)

	for name, change := range map[string]url.Values{"no key": {"idempotency_key": {"x"}}, "no company": {"legal_entity_id": {"x"}}, "no item of the form's": {"item": {"x"}}} {
		status(t, name, b.do(http.MethodPost, "/clearings/new", form(change)), http.StatusBadRequest)
	}
	missing := b.do(http.MethodPost, "/clearings/new", form(url.Values{"date": {"20 March"}, "item": nil}))
	status(t, "nothing chosen, no date", missing, http.StatusUnprocessableEntity)
	holds(t, "nothing chosen, no date", missing.page(t).mainText(), "Choose the items to clear.", "Enter the clearing date as year-month-day")
	if got := field(formTo(missing.page(t), "/clearings/new"), "date"); got != "20 March" {
		t.Errorf("the date typed: got %q, want it kept", got)
	}

	for name, tc := range map[string]struct {
		status int
		code   string
		says   string
	}{
		"not balanced":    {422, "ledger.clearing_not_balanced", "The items chosen do not net to zero for each partner in every currency."},
		"before an item":  {422, "ledger.clearing_before_item", "The clearing date is before the posting date of an item chosen."},
		"cleared already": {409, "ledger.item_already_cleared", "An item chosen was cleared meanwhile."},
		"not permitted":   {403, "identity.permission_missing", "You do not have the permission this needs."},
		"a code unknown":  {422, "ledger.new_rule", "Stubbed"},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes["POST /v1/clearings"] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, "/clearings/new", form(url.Values{"partner": {"BP1"}}))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), "The items were not cleared", tc.says, tc.code)
			if _, ticked := itemBoxes(p); len(ticked) != 1 || ticked[0] != item {
				t.Errorf("the choice after the refusal: got %v ticked, want %q kept", ticked, item)
			}
			if got := field(formTo(p, "/clearings/new"), "idempotency_key"); got == key || got == "" {
				t.Errorf("the form's key after the refusal: got %q, want a fresh one", got)
			}
		})
	}
	st.routes["POST /v1/clearings"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API unavailable", b.do(http.MethodPost, "/clearings/new", form(nil)), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who am I, unavailable", b.do(http.MethodPost, "/clearings/new", form(nil)), http.StatusServiceUnavailable)
}

// TestOpenItemsOfferClearing: the open items' report leads to the form
// that clears the company's items for a person who may clear, and to
// nothing for one who may only read.
func TestOpenItemsOfferClearing(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	for name, tc := range map[string]struct {
		perms []string
		want  bool
	}{
		"may clear": {[]string{permReadEntries, permPostClearings}, true},
		"may read":  {[]string{permReadEntries}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, _ := stubStack(t, &stubbed{routes: map[string]http.HandlerFunc{
				"GET /v1/me":         answer(200, meJSON(tc.perms...)),
				"GET /v1/open-items": answer(200, `{"items":[]}`),
			}})
			r := b.get(ui.OpenItemsPath + "?" + url.Values{ui.FieldCompany: {company.String()}}.Encode())
			status(t, "the open items", r, http.StatusOK)
			if got := linked(r.page(t), ui.NewClearingPath+"?"+ui.FieldCompany+"="+company.String()); got != tc.want {
				t.Errorf("the new clearing offered: got %v, want %v", got, tc.want)
			}
			// The form itself, by its address: none for who may only read.
			form := b.get(ui.NewClearingPath + "?" + url.Values{ui.FieldCompany: {company.String()}}.Encode())
			if got := form.status == http.StatusForbidden; got == tc.want {
				t.Errorf("the form: got status %d for a person who may clear: %v", form.status, tc.want)
			}
			if got := formTo(form.page(t), ui.NewClearingPath) != nil; got && !tc.want {
				t.Error("the form is offered to a person who may not clear")
			}
			if !tc.want {
				holds(t, "the barred form", form.page(t).mainText(), "You cannot clear open items")
			}
		})
	}
}
