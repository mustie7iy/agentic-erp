package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestTemplatesStubbed: the entry templates' list from a stub behind the
// real sign-in: the statuses as tabs keeping the company, a scheduled
// template a person owns and one in a status and a frequency the
// workspace does not know that no person owns, a next page; a company
// that is no id; the list refused or unavailable.
func TestTemplatesStubbed(t *testing.T) {
	t.Parallel()
	company, owned, other, owner := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	scheduled := fmt.Sprintf(`,"owner_id":%q,"schedule":{"frequency":"monthly","day_of_month":1,"starts_on":"2026-11-01"},"next_due_on":"2026-12-01"`, owner)
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(permReadEntries, permReadCompanies)),
		"GET /v1/legal-entities":  answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/principal-names": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Avery","kind":"human"}]}`, owner)),
		"GET /v1/entry-templates": answer(200, `{"items":[`+templateJSON(owned, company, uuid.New(), "active", scheduled)+`,`+
			templateJSON(other, uuid.New(), uuid.New(), "frozen", `,"schedule":{"frequency":"weekly","day_of_month":1,"starts_on":"2026-11-01"}`)+`],"next_page_token":"t2"}`),
	}}
	_, b, _ := stubStack(t, st)
	r := b.get("/templates?status=active&legal_entity_id=" + company.String() + "&page=t1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Recurring entries", "Monthly rent Active Acme GmbH SA EUR Monthly 2026-12-01 Avery", "Monthly rent frozen – SA EUR weekly – No one yet")
	if want := "/templates?legal_entity_id=" + company.String() + "&page=t2&status=active"; nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	if !strings.Contains(r.body, `href="/templates?legal_entity_id=`+company.String()+`&amp;status=retired"`) {
		t.Error("the retired templates' tab: got none that keeps the company")
	}
	var asked url.Values
	for _, q := range st.queries {
		if q.Has("order_by") {
			asked = q
		}
	}
	for name, want := range map[string]string{"legal_entity_id": company.String(), "status": "active", "page_token": "t1", "page_size": "25", "order_by": "created_at desc"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listEntryTemplates %s: got %q, want %q", name, got, want)
		}
	}
	b.get("/templates")
	if got := st.queries[len(st.queries)-1]; got.Has("status") || got.Has("legal_entity_id") {
		t.Errorf("every template: got asked %v, want no status and no company", got)
	}
	status(t, "a company that is no id", b.get("/templates?legal_entity_id=x"), http.StatusBadRequest)

	for name, tc := range map[string]struct {
		route  string
		status int
		says   string
	}{
		"refused":               {"GET /v1/entry-templates", 403, "The recurring entries could not be shown"},
		"unavailable":           {"GET /v1/entry-templates", 503, ""},
		"who am I, unavailable": {"GET /v1/me", 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			code := "identity.permission_missing"
			routes := map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadEntries))}
			routes[tc.route] = answer(tc.status, problemJSON(tc.status, code))
			_, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get("/templates")
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says, "You do not have the permission this needs.")
			}
		})
	}
}

// templateStub is the API of a person (me) in front of one template in
// the status with extra, whose first line names a partner.
func templateStub(me, id, company uuid.UUID, status, extra string, perms ...string) *stubbed {
	partner := uuid.New()
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                answer(200, meAs(me, perms...)),
		"GET /v1/legal-entities":    answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/accounts":          answer(200, `{"items":[]}`),
		"GET /v1/principal-names":   answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Avery","kind":"human"}]}`, me)),
		"GET /v1/business-partners": answer(200, `{"items":[`+partnerJSON(partner, "BP1", "Landlord AG")+`]}`),
		"GET /v1/entry-templates/": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"3"`)
			answer(200, templateJSON(id, company, partner, status, extra))(w, r)
		},
	}}
}

// TestTemplateStubbed: a template's page in its states: its owner's, with
// its schedule, the schedule's last refusal as the API explained it, its
// lines' partner named, and both decisions at its version; another
// person's, parked from but not retired; an agent's that no person owns,
// offered to take on; a retired one and a reader's, without decisions;
// one not found or refused.
func TestTemplateStubbed(t *testing.T) {
	t.Parallel()
	me, id, company := uuid.New(), uuid.New(), uuid.New()
	all := []string{permReadEntries, permParkEntries, permReadCompanies, permReadAccounts, permReadSuppliers}
	mine := fmt.Sprintf(`,"owner_id":%q,"reference":"RENT","header_text":"Office rent","schedule":{"frequency":"monthly","day_of_month":1,"starts_on":"2026-11-01",
		"ends_on":"2027-10-01","occurrences":12},"next_due_on":"2026-12-01","last_occurrence_on":"2026-11-01",
		"last_refusal":{"occurrence_date":"2026-11-01","code":"ledger.account_not_postable","detail":"Account 630000 is blocked for posting."}`, me)
	_, b, _ := stubStack(t, templateStub(me, id, company, "active", mine, all...))
	r := b.get(templatePath(id) + "?done=retired")
	status(t, "the owner's", r, http.StatusOK)
	p := r.page(t)
	holds(t, "the owner's", p.mainText(), "Recurring entry", "Monthly rent", "Active", "Company Acme GmbH", "Owner Avery", "Reference RENT", "Office rent",
		"Schedule Monthly", "Day of the month 1", "Starts on 2026-11-01", "Ends on 2027-10-01", "Number of dates 12", "Next due 2026-12-01", "Last parked for 2026-11-01",
		"The schedule could not park an entry", "ledger.account_not_postable", "Account 630000 is blocked for posting.", "BP1 Landlord AG", "1,000.00",
		"Park an entry from it", "Retire the template", "The template is retired.")
	for _, verb := range []string{"park", "retire"} {
		f := formTo(p, templatePath(id)+"/"+verb)
		if f == nil || field(f, "if_match") != `"3"` || field(f, "idempotency_key") == "" || field(f, "csrf_token") == "" {
			t.Errorf("the %s form: got %v, want it at the template's version with a key and the token", verb, f != nil)
		}
	}

	for name, tc := range map[string]struct {
		status, extra string
		perms         []string
		park, retire  bool
		says          string
	}{
		"another person's": {"active", fmt.Sprintf(`,"owner_id":%q`, uuid.New()), all, true, false, "Only the template's owner retires it."},
		"no person's": {"active", `,"schedule":{"frequency":"yearly","day_of_month":31,"starts_on":"2026-12-31"}`, all, true, true,
			"No person owns this template yet, so its schedule parks nothing."},
		"retired":    {"retired", fmt.Sprintf(`,"owner_id":%q`, me), all, false, false, "This template is retired: nothing is parked from it."},
		"a reader's": {"active", fmt.Sprintf(`,"owner_id":%q`, me), []string{permReadEntries}, false, false, "Monthly rent"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, _ := stubStack(t, templateStub(me, id, company, tc.status, tc.extra, tc.perms...))
			r := b.get(templatePath(id))
			status(t, name, r, http.StatusOK)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says)
			if got := formTo(p, templatePath(id)+"/park") != nil; got != tc.park {
				t.Errorf("parking offered: got %t, want %t", got, tc.park)
			}
			if got := formTo(p, templatePath(id)+"/retire") != nil; got != tc.retire {
				t.Errorf("retirement offered: got %t, want %t", got, tc.retire)
			}
		})
	}
	status(t, "a template that is no id", b.get("/templates/x"), http.StatusNotFound)
	for name, tc := range map[string]struct {
		route  string
		status int
		says   string
	}{
		"refused":               {"GET /v1/entry-templates/", 403, "The recurring entry could not be shown"},
		"not found":             {"GET /v1/entry-templates/", 404, ""},
		"unavailable":           {"GET /v1/entry-templates/", 503, ""},
		"who am I, unavailable": {"GET /v1/me", 503, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := templateStub(me, id, company, "active", "", all...)
			st.routes[tc.route] = answer(tc.status, problemJSON(tc.status, "identity.permission_missing"))
			_, b, _ := stubStack(t, st)
			r := b.get(templatePath(id))
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says, "Back to the recurring entries")
			}
		})
	}
}

// TestTemplateDecisionsStubbed: an entry parked from a template, sent
// with its dates and reference at the version read, lands on the parked
// entry's page; a retirement on the template's, which says so; what is
// wrong with a date or the reference is said before any call and kept;
// the API's refusals are said in the screen's words; a form that is not
// the page's is refused.
func TestTemplateDecisionsStubbed(t *testing.T) {
	me, id, company, parked := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := templateStub(me, id, company, "active", fmt.Sprintf(`,"owner_id":%q`, me), permReadEntries, permParkEntries, permReadCompanies)
	var sent string
	st.routes["POST /v1/entry-templates/"+id.String()+":park"] = func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 1024)
		n, _ := r.Body.Read(body) // a test's own stub: a short body, read at once
		sent = r.Header.Get("If-Match") + " " + string(body[:n])
		w.Header().Set("Location", "/v1/parked-journal-entries/"+parked.String())
		answer(201, parkedJSON(parked, company, "parked", ""))(w, r)
	}
	st.routes["POST /v1/entry-templates/"+id.String()+":retire"] = answer(200, templateJSON(id, company, uuid.New(), "retired", ""))
	_, b, token := stubStack(t, st)
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}, "posting_date": {"2026-12-01"}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	park, retire := templatePath(id)+"/park", templatePath(id)+"/retire"
	done := b.do(http.MethodPost, park, form(url.Values{"document_date": {"2026-11-30"}, "reference": {" RENT-12 "}}))
	if done.status != http.StatusSeeOther || done.location() != parkedPath(parked)+"?done=parked" {
		t.Errorf("parked: got %d to %q, want the parked entry's page", done.status, done.location())
	}
	holds(t, "what was sent", sent, `"3"`, `"posting_date":"2026-12-01"`, `"document_date":"2026-11-30"`, `"reference":"RENT-12"`)
	b.do(http.MethodPost, park, form(nil))
	if strings.Contains(sent, "document_date") || strings.Contains(sent, "reference") {
		t.Errorf("the dates alone: got %q sent, want no document date and no reference", sent)
	}
	gone := b.do(http.MethodPost, retire, form(nil))
	if gone.status != http.StatusSeeOther || gone.location() != templatePath(id)+"?done=retired" {
		t.Errorf("retired: got %d to %q, want the template's page", gone.status, gone.location())
	}

	wrong := b.do(http.MethodPost, park, form(url.Values{"posting_date": {""}, "document_date": {"30 November"}, "reference": {strings.Repeat("x", 41)}}))
	status(t, "what is wrong", wrong, http.StatusUnprocessableEntity)
	w := wrong.page(t)
	holds(t, "what is wrong", w.mainText(), "Enter a date as year-month-day")
	if f := formTo(w, park); field(f, "document_date") != "30 November" || field(f, "reference") != strings.Repeat("x", 41) {
		t.Errorf("what was typed: got %q and %q, want both kept", field(f, "document_date"), field(f, "reference"))
	}
	if n := strings.Count(wrong.body, `aria-invalid="true"`); n != 3 {
		t.Errorf("fields in error: got %d, want the posting date, the document date and the reference", n)
	}

	for name, tc := range map[string]struct {
		path   string
		change url.Values
		status int
	}{
		"park: no id":        {"/templates/x/park", nil, 404},
		"retire: no id":      {"/templates/x/retire", nil, 404},
		"park: no key":       {park, url.Values{"idempotency_key": {"x"}}, 400},
		"retire: no key":     {retire, url.Values{"idempotency_key": {"x"}}, 400},
		"park: no version":   {park, url.Values{"if_match": {""}}, 400},
		"retire: no version": {retire, url.Values{"if_match": {""}}, 400},
	} {
		status(t, name, b.do(http.MethodPost, tc.path, form(tc.change)), tc.status)
	}

	for name, tc := range map[string]struct {
		path, route string
		status      int
		code, says  string
	}{
		"park: retired meanwhile":  {park, ":park", 409, "ledger.template_retired", "The template is retired: it changes no more and parks nothing."},
		"park: an account blocked": {park, ":park", 422, "ledger.account_not_postable", "The entry was not parked"},
		"park: a version passed":   {park, ":park", 412, "request.version_mismatch", "The template was changed meanwhile."},
		"retire: not the owner":    {retire, ":retire", 403, "ledger.not_template_owner", "Only the template's owner retires it."},
		"retire: retired already":  {retire, ":retire", 409, "ledger.template_retired", "The template was not retired"},
	} {
		t.Run(name, func(t *testing.T) {
			st.routes["POST /v1/entry-templates/"+id.String()+tc.route] = answer(tc.status, problemJSON(tc.status, tc.code))
			r := b.do(http.MethodPost, tc.path, form(url.Values{"reference": {"RENT-12"}}))
			status(t, name, r, tc.status)
			holds(t, name, r.page(t).mainText(), tc.says, tc.code)
		})
	}
	for _, verb := range []string{":park", ":retire"} {
		st.routes["POST /v1/entry-templates/"+id.String()+verb] = answer(503, problemJSON(503, "platform.unavailable"))
	}
	status(t, "park: unavailable", b.do(http.MethodPost, park, form(nil)), http.StatusServiceUnavailable)
	status(t, "retire: unavailable", b.do(http.MethodPost, retire, form(nil)), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "park: who am I", b.do(http.MethodPost, park, form(nil)), http.StatusServiceUnavailable)
	status(t, "retire: who am I", b.do(http.MethodPost, retire, form(nil)), http.StatusServiceUnavailable)
}
