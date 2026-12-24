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

// The year-end screens against a stubbed API (batch 117, lane yearend):
// the answers a configured tenant does not give easily, every refusal,
// and an API that cannot answer.

// yearEndCompanyJSON is the companies' list with one company.
func yearEndCompanyJSON(id uuid.UUID) string {
	return `{"items":[` + companyJSON(id, "3000", "Acme FZE", "AE", "AED") + `]}`
}

// yearCloseHead are the fields a year close has in the list and on its
// page, in the status, with extra fields (a leading comma each).
func yearCloseHead(id, company uuid.UUID, status, extra string) string {
	u := uuid.NewString
	return fmt.Sprintf(`"id":%q,"legal_entity_id":%q,"company_code":"3000","company_name":"Acme FZE","fiscal_year":2026,"year_end":"2026-12-31",
		"config_version":7,"status":%q,"read_date":"2027-01-05","time_zone":"Asia/Dubai","tasks_total":4,"tasks_done":2,"tasks_open":2,"tasks_overdue":1,
		"version":3,"created_at":"2027-01-02T10:00:00Z","created_by":%q,"updated_at":"2027-01-03T10:00:00Z","updated_by":%q%s`, id, company, status, u(), u(), extra)
}

// yearTaskJSON is a task of a year close, of the kind and in the status,
// with extra fields (a leading comma each).
func yearTaskJSON(id, company uuid.UUID, seq int, code, kind, status, extra string) string {
	return fmt.Sprintf(`{"close_id":%q,"close_version":3,"legal_entity_id":%q,"company_code":"3000","company_name":"Acme FZE","fiscal_year":2026,
		"code":%q,"seq":%d,"name":"Task %s","kind":%q,"due_on":"2027-01-04","depends_on":[],"blocked_by":[],"status":%q,"overdue":false,
		"read_date":"2027-01-05"%s}`, id, company, code, seq, code, kind, status, extra)
}

// yearLedgerJSON is a ledger a year close covers, with its periods 12 and
// 13 in the statuses.
func yearLedgerJSON(code string, leading bool, regular, special string) string {
	u := uuid.NewString
	return fmt.Sprintf(`{"ledger_id":%q,"ledger_code":%q,"ledger_name":"Ledger %s","is_leading":%v,"periods":[
		{"fiscal_period_id":%q,"period":12,"is_special":false,"status":%q},{"fiscal_period_id":%q,"period":13,"is_special":true,"status":%q}]}`,
		u(), code, code, leading, u(), regular, u(), special)
}

// yearCloseJSON is a year close with its tasks, ledgers and sign-offs.
func yearCloseJSON(id, company uuid.UUID, status, extra string, tasks, ledgers, signOffs []string) string {
	return "{" + yearCloseHead(id, company, status, extra) + fmt.Sprintf(`,"tasks":[%s],"ledgers":[%s],"sign_offs":[%s]}`, strings.Join(tasks, ","),
		strings.Join(ledgers, ","), strings.Join(signOffs, ","))
}

// yearSignOffJSON is a sign-off of a year close.
func yearSignOffJSON(id, company uuid.UUID, extra string) string {
	return fmt.Sprintf(`{"id":%q,"close_id":%q,"legal_entity_id":%q,"company_code":"3000","company_name":"Acme FZE","fiscal_year":2026,"signed_by":%q,
		"signed_by_name":"Carla Controller","signed_at":"2027-01-20T10:00:00Z","ledgers":[]%s}`, uuid.NewString(), id, company, uuid.NewString(), extra)
}

// yearCheckJSON is what a check found, passed or not.
func yearCheckJSON(passed bool) string {
	return fmt.Sprintf(`,"check":"no_parked_entries","check_result":{"check":"no_parked_entries","passed":%v,"checked_at":"2027-01-04T09:00:00Z",
		"checked_by":%q,"checked_by_name":"Avery Accountant","summary":"2 entries of the year are still parked.","warnings_count":0,"warnings":[]}`,
		passed, uuid.NewString())
}

// yearEndTasks are a year close's tasks of every kind and state the page
// tells apart: a done manual task with its note, an open one, an open one
// that waits, a check that failed, a check that passed, and a task of a
// kind and in a status the workspace does not know.
func yearEndTasks(id, company uuid.UUID) []string {
	done := fmt.Sprintf(`,"assignee_id":%q,"assignee_name":"Avery Accountant","completed_by":%q,"completed_by_name":"Avery Accountant",
		"completed_at":"2027-01-03T23:30:00-05:00","note":"Entered in period 13"`, uuid.NewString(), uuid.NewString())
	waits := strings.Replace(yearTaskJSON(id, company, 3, "TAX", "manual", "open", ""), `"blocked_by":[]`, `"blocked_by":["EQUITY"]`, 1)
	return []string{
		yearTaskJSON(id, company, 1, "AUDIT", "manual", "done", done),
		strings.Replace(yearTaskJSON(id, company, 2, "EQUITY", "manual", "open", ""), `"overdue":false`, `"overdue":true`, 1),
		waits,
		yearTaskJSON(id, company, 4, "PARKED", "check", "open", yearCheckJSON(false)),
		yearTaskJSON(id, company, 5, "REVALUED", "check", "done", yearCheckJSON(true)),
		yearTaskJSON(id, company, 6, "ROBOT", "automatic", "skipped", ""),
	}
}

// yearEndMe is a person who may do everything the year-end screens offer.
func yearEndMe() string {
	return meJSON(permYearEndRead, permYearEndManage, permYearEndSignOff, permLockPeriods, permReadEntries, permCarryRun, permReadCompanies,
		permReadPeriods, permReadAudit)
}

// formsTo are the actions of the page's forms that post under prefix.
func formsTo(p page, prefix string) []string {
	var out []string
	for _, f := range p.all("form", "") {
		if a := attrOf(f, "action"); strings.HasPrefix(a, prefix) {
			out = append(out, a+" "+field(f, ui.FieldYearTask))
		}
	}
	return out
}

// linked reports whether the page's main part links to an address that
// begins with prefix.
func linked(p page, prefix string) bool {
	found := false
	walk(p.all("main", "")[0], func(n *html.Node) {
		if n.Data == "a" && strings.HasPrefix(attrOf(n, "href"), prefix) {
			found = true
		}
	})
	return found
}

// taskForm is the form of the verb on the task, nil for none.
func taskForm(p page, close uuid.UUID, code, verb string) *html.Node {
	for _, f := range p.all("form", "") {
		if attrOf(f, "action") == yearClosePath(close)+"/"+verb && field(f, ui.FieldYearTask) == code {
			return f
		}
	}
	return nil
}

// TestYearClosesStubbed: the list names each close's company, year,
// status and counts as the API gives them, a status the workspace does
// not know as it is; it asks the API for the filters chosen, newest year
// end first; its tabs and next page keep the filters and not the notice;
// the start's form and the way to the carry-forwards are offered to those
// who may use them.
func TestYearClosesStubbed(t *testing.T) {
	t.Parallel()
	company, open, signed := uuid.New(), uuid.New(), uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, yearEndMe()),
		"GET /v1/legal-entities": answer(200, yearEndCompanyJSON(company)),
		"GET /v1/year-closes": answer(200, `{"items":[{`+yearCloseHead(open, company, "frozen", "")+`},{`+yearCloseHead(signed, company, "signed_off",
			fmt.Sprintf(`,"signed_off_at":"2027-01-20T23:30:00-05:00","signed_off_by":%q,"signed_off_by_name":"Carla Controller"`, uuid.New()))+
			`}],"next_page_token":"y2"}`),
	}}
	_, b, _ := stubStack(t, st)
	q := url.Values{"legal_entity_id": {company.String()}, "fiscal_year": {"2026"}, "status": {"open"}, "page": {"y1"}, "done": {"created"}}
	l := b.get("/year-end?" + q.Encode()).page(t)
	holds(t, "the list", l.mainText(), "Year-end", "3000 Acme FZE 2026 2026-12-31 frozen 2 of 4 1", "Signed off 2 of 4 1 Carla Controller 2027-01-21",
		"Start a year close", "Balance carry-forwards")
	sent := st.queries[len(st.queries)-1]
	for k, want := range map[string]string{"legal_entity_id": company.String(), "fiscal_year": "2026", "status": "open", "page_token": "y1",
		"order_by": "year_end desc", "page_size": "25"} {
		if got := sent.Get(k); got != want {
			t.Errorf("asked the API for %s: got %q, want %q", k, got, want)
		}
	}
	kept := url.Values{"legal_entity_id": {company.String()}, "fiscal_year": {"2026"}, "status": {"open"}, "page": {"y2"}}
	if got, want := l.nextPage(), "/year-end?"+kept.Encode(); got != want {
		t.Errorf("next page: got %q, want %q", got, want)
	}
	kept.Del("page")
	if got, want := l.currentTab(), "/year-end?"+kept.Encode(); got != want {
		t.Errorf("current tab: got %q, want %q, the open closes keeping the filters", got, want)
	}
	start := l.form(ui.YearEndStartPath)
	if got := l.selected("year-end-start-company"); got != company.String() || field(start, "fiscal_year") != "2026" {
		t.Errorf("the start's form: got company %q and year %q, want the list's", got, field(start, "fiscal_year"))
	}
	if !linked(l, yearClosePath(open)) {
		t.Error("the list: no link to the close's page")
	}

	st.routes["GET /v1/me"] = answer(200, meJSON(permYearEndRead))
	plain := b.get("/year-end").page(t)
	if len(plain.all("form", "erp-form")) != 0 || strings.Contains(plain.mainText(), "Balance carry-forwards") {
		t.Error("a person who may read closes alone: offered the start or the carry-forwards")
	}
}

// TestYearClosesRefused: a filter that is no company or no year is said
// on the page without asking the API; the API's refusal of the list is
// shown in its place; the start of a close is checked before it is sent,
// and its refusal keeps what was sent.
func TestYearClosesRefused(t *testing.T) {
	t.Parallel()
	company, created := uuid.New(), uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, yearEndMe()),
		"GET /v1/legal-entities": answer(200, yearEndCompanyJSON(company)),
		"GET /v1/year-closes":    answer(403, problemJSON(403, "identity.permission_missing")),
		"POST /v1/year-closes":   answer(409, problemJSON(409, "closing.year_close_exists")),
	}}
	_, b, token := stubStack(t, st)
	r := b.get("/year-end?legal_entity_id=x")
	status(t, "a company that is no id", r, http.StatusBadRequest)
	holds(t, "a company that is no id", r.page(t).mainText(), "A filter in the address is not valid.")
	r = b.get("/year-end?fiscal_year=26")
	status(t, "a year that is none", r, http.StatusUnprocessableEntity)
	holds(t, "a year that is none", r.page(t).mainText(), "Enter the fiscal year as four digits")
	r = b.get("/year-end")
	status(t, "the list refused", r, http.StatusForbidden)
	holds(t, "the list refused", r.page(t).mainText(), "The year closes could not be shown", "identity.permission_missing")

	send := func(fields url.Values) response {
		fields.Set("csrf_token", token)
		return b.do(http.MethodPost, ui.YearEndStartPath, fields)
	}
	r = send(url.Values{"idempotency_key": {"x"}})
	status(t, "a start without its key", r, http.StatusBadRequest)
	r = send(url.Values{"idempotency_key": {uuid.NewString()}, "fiscal_year": {"26"}})
	status(t, "a start that is not valid", r, http.StatusUnprocessableEntity)
	holds(t, "a start that is not valid", r.page(t).mainText(), "Choose the company.", "Enter the fiscal year as four digits")
	r = send(url.Values{"idempotency_key": {uuid.NewString()}, "legal_entity_id": {company.String()}, "fiscal_year": {"2026"}})
	status(t, "a start the API refuses", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "a start the API refuses", p.mainText(), "The year close was not started", "The company already has a year close of this fiscal year.")
	if got := field(p.form(ui.YearEndStartPath), "fiscal_year"); got != "2026" {
		t.Errorf("the start's form after the refusal: got year %q, want what was sent", got)
	}

	st.routes["POST /v1/year-closes"] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"1"`)
		answer(201, yearCloseJSON(created, company, "open", "", nil, nil, nil))(w, r)
	}
	r = send(url.Values{"idempotency_key": {uuid.NewString()}, "legal_entity_id": {company.String()}, "fiscal_year": {" 2026 "}})
	if r.status != http.StatusSeeOther || r.location() != yearClosePath(created)+"?done=created" {
		t.Errorf("a start: got %d to %q, want 303 to the close's page", r.status, r.location())
	}
}

// TestYearCloseStubbed: a year close's page shows its summary, its
// checklist with each task's state, what a check found, the ledgers with
// their periods and its sign-offs as the API gives them, and offers each
// task the actions its kind and state take: an open manual task its
// completion unless it waits, a check its run, a done task its
// reopening, a task the workspace does not know nothing.
func TestYearCloseStubbed(t *testing.T) {
	t.Parallel()
	company, id := uuid.New(), uuid.New()
	signedOff := fmt.Sprintf(`,"signed_off_at":"2027-01-20T10:00:00Z","signed_off_by":%q,"signed_off_by_name":"Carla Controller"`, uuid.New())
	ledgers := []string{yearLedgerJSON("0L", true, "locked", "closed"), yearLedgerJSON("2L", false, "locked", "frozen")}
	signOffs := []string{yearSignOffJSON(id, company, `,"note":"Reviewed with the CFO"`), yearSignOffJSON(id, company, "")}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":           answer(200, yearEndMe()),
		"GET /v1/year-closes/": answer(200, yearCloseJSON(id, company, "signed_off", signedOff, yearEndTasks(id, company), ledgers, signOffs)),
	}}
	_, b, _ := stubStack(t, st)
	p := b.get(yearClosePath(id) + "?done=completed").page(t)
	holds(t, "the page", p.mainText(), "Year close 2026 Signed off", "Company 3000 Acme FZE", "Year ends 2026-12-31", "Tasks done 2 of 4", "Overdue tasks 1",
		"Overdue as of 2027-01-05", "Time zone Asia/Dubai", "Signed off by Carla Controller", "The task is done.", "Tasks done: 2 of 4",
		"1 AUDIT Task AUDIT Manual 2027-01-04 Done Avery Accountant Avery Accountant 2027-01-04", "EQUITY Task EQUITY Manual 2027-01-04 Open Overdue",
		"Open Waits for EQUITY", "6 ROBOT Task ROBOT automatic 2027-01-04 skipped", "Note Entered in period 13", "Last check Failed",
		"What it found 2 entries of the year are still parked.", "Checked by Avery Accountant", "Last check Passed", "0L Ledger 0L (leading ledger)",
		"13 Special Closed", "13 Special frozen", "12 Regular Locked", "Sign-offs", "Carla Controller 2027-01-20 Reviewed with the CFO", "Sign off the year close")
	want := []string{yearClosePath(id) + "/assign ", yearClosePath(id) + "/reopen AUDIT", yearClosePath(id) + "/complete EQUITY", yearClosePath(id) + "/check PARKED",
		yearClosePath(id) + "/check REVALUED", yearClosePath(id) + "/reopen REVALUED", yearClosePath(id) + "/sign-off "}
	if got := formsTo(p, yearClosePath(id)+"/"); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("the actions offered: got %v, want %v", got, want)
	}
	f := taskForm(p, id, "EQUITY", ui.YearTaskComplete)
	if field(f, "if_match") != `"3"` || uuid.Validate(field(f, "idempotency_key")) != nil || field(f, "csrf_token") == "" {
		t.Error("a task's form: want the close's version, a fresh key and the CSRF token")
	}
	for _, link := range []string{"/close/periods/", "/carry-forwards?fiscal_year=2026&legal_entity_id=" + company.String(), "/reports/audit?"} {
		if !linked(p, link) {
			t.Errorf("the page: got no link to %s", link)
		}
	}

	// Signed off with every period locked: nothing is left to do.
	locked := []string{yearLedgerJSON("0L", true, "locked", "locked")}
	st.routes["GET /v1/year-closes/"] = answer(200, yearCloseJSON(id, company, "signed_off", signedOff, yearEndTasks(id, company), locked, signOffs))
	p = b.get(yearClosePath(id)).page(t)
	holds(t, "a close signed off and locked", p.mainText(), "The year close is signed off and every period of the year is locked.")
	if got := formsTo(p, yearClosePath(id)+"/"); len(got) != 0 {
		t.Errorf("a close signed off and locked: got the actions %v, want none", got)
	}

	// A person who may read alone is told so, and is given no link they
	// could not follow; one who may manage and not sign off works on tasks.
	open := answer(200, yearCloseJSON(id, company, "open", "", yearEndTasks(id, company), ledgers, nil))
	st.routes["GET /v1/year-closes/"] = open
	st.routes["GET /v1/me"] = answer(200, meJSON(permYearEndRead))
	p = b.get(yearClosePath(id)).page(t)
	holds(t, "a reader", p.mainText(), "You may read this year close.")
	if len(formsTo(p, yearClosePath(id)+"/")) != 0 || linked(p, "/close/periods/") || linked(p, "/carry-forwards") {
		t.Error("a reader: offered an action, a period's page or the carry-forwards")
	}
	st.routes["GET /v1/me"] = answer(200, meJSON(permYearEndRead, permYearEndManage, permYearEndSignOff))
	p = b.get(yearClosePath(id)).page(t)
	if got := formsTo(p, yearClosePath(id)+"/"); len(got) != 6 || strings.Contains(p.mainText(), "You may read this year close.") ||
		strings.Contains(p.mainText(), "Sign off the year") {
		t.Errorf("a person who may not lock periods: got the actions %v, want the tasks' and the assignment alone and no sign-off", got)
	}
}

// TestYearCloseActions: each action sends the close's version as
// If-Match and the form's key to its operation, a completion and a
// sign-off their note only when one was typed, a reopening its reason;
// done, the page says so; a reason that is missing or a note too long
// stays on the page, as does the API's refusal, with what was typed.
func TestYearCloseActions(t *testing.T) {
	company, id := uuid.New(), uuid.New()
	var sent []string
	record := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("the stub: %v", err)
			}
			sent = append(sent, fmt.Sprint(r.Method, " ", r.URL.Path, " ", r.Header.Get("If-Match"), " ", uuid.Validate(r.Header.Get("Idempotency-Key")) == nil,
				" ", string(raw)))
			w.Header().Set("ETag", `"4"`)
			answer(200, body)(w, r)
		}
	}
	base := "/v1/year-closes/" + id.String()
	task := yearTaskJSON(id, company, 1, "AUDIT", "manual", "done", "")
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                answer(200, yearEndMe()),
		"GET /v1/year-closes/":      answer(200, yearCloseJSON(id, company, "open", "", yearEndTasks(id, company), nil, nil)),
		"POST " + base + "/tasks/":  record(task),
		"POST " + base + ":signOff": record(yearSignOffJSON(id, company, "")),
	}}
	_, b, token := stubStack(t, st)
	post := func(verb string, fields url.Values) response {
		fields.Set("csrf_token", token)
		fields.Set("if_match", `"3"`)
		fields.Set("idempotency_key", uuid.NewString())
		return b.do(http.MethodPost, yearClosePath(id)+"/"+verb, fields)
	}
	for _, tc := range []struct {
		name, verb string
		fields     url.Values
		done, want string
	}{
		{"complete", "complete", url.Values{"task": {"EQUITY"}}, "completed", "POST " + base + `/tasks/EQUITY:complete "3" true `},
		{"complete with a note", "complete", url.Values{"task": {"EQUITY"}, "comment": {" Reviewed "}}, "completed",
			"POST " + base + `/tasks/EQUITY:complete "3" true {"note":"Reviewed"}`},
		{"check", "check", url.Values{"task": {"PARKED"}}, "checked", "POST " + base + `/tasks/PARKED:check "3" true `},
		{"reopen", "reopen", url.Values{"task": {"AUDIT"}, "comment": {"Adjustment missing"}}, "reopened",
			"POST " + base + `/tasks/AUDIT:reopen "3" true {"reason":"Adjustment missing"}`},
		{"sign off", "sign-off", url.Values{}, "signed-off", "POST " + base + `:signOff "3" true `},
		{"sign off with a note", "sign-off", url.Values{"comment": {"Reviewed with the CFO"}}, "signed-off",
			"POST " + base + `:signOff "3" true {"note":"Reviewed with the CFO"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent = nil
			r := post(tc.verb, tc.fields)
			if r.status != http.StatusSeeOther || r.location() != yearClosePath(id)+"?done="+tc.done {
				t.Errorf("got %d to %q, want 303 to the page saying %s", r.status, r.location(), tc.done)
			}
			if len(sent) != 1 || sent[0] != tc.want {
				t.Errorf("sent to the API: got %q, want %q", sent, tc.want)
			}
			if got := b.get(r.location()).page(t).all("div", "erp-message--success"); len(got) != 1 {
				t.Errorf("the notice: got %d, want the page to say what was done", len(got))
			}
		})
	}

	sent = nil
	r := post("reopen", url.Values{"task": {"AUDIT"}, "comment": {"  "}})
	status(t, "a reopening without a reason", r, http.StatusUnprocessableEntity)
	holds(t, "a reopening without a reason", r.page(t).mainText(), "Enter the reason.")
	r = post("sign-off", url.Values{"comment": {strings.Repeat("x", 2001)}})
	status(t, "a note too long", r, http.StatusUnprocessableEntity)
	holds(t, "a note too long", r.page(t).mainText(), "at most 2,000 characters")
	r = post("complete", url.Values{"task": {"not a code"}})
	status(t, "a form naming no task", r, http.StatusBadRequest)
	r = b.do(http.MethodPost, yearClosePath(id)+"/check", url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "task": {"PARKED"}})
	status(t, "a form without the version", r, http.StatusBadRequest)
	if len(sent) != 0 {
		t.Errorf("forms that are not valid: got %q sent to the API, want none", sent)
	}

	st.routes["POST "+base+"/tasks/"] = answer(409, problemJSON(409, "closing.task_blocked"))
	st.routes["POST "+base+":signOff"] = answer(409, problemJSON(409, "closing.signer_is_preparer"))
	r = post("reopen", url.Values{"task": {"AUDIT"}, "comment": {"Adjustment missing"}})
	status(t, "a task's refusal", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "a task's refusal", p.mainText(), "The year close was not changed", "The task waits for other tasks that are still open.")
	if got := text(taskForm(p, id, "AUDIT", ui.YearTaskReopen)); !strings.Contains(got, "Adjustment missing") {
		t.Errorf("the form after its refusal: got %q, want what was typed", got)
	}
	r = post("sign-off", url.Values{"comment": {"Mine"}})
	status(t, "the sign-off's refusal", r, http.StatusConflict)
	holds(t, "the sign-off's refusal", r.page(t).mainText(), "Another person signs it off.", "Mine")
}

// TestCarryForwardsStubbed: the runs' list names each run's company,
// ledger, years, state, basis and result as the API gives them, a stale
// run said so; it asks the API for the filters chosen, newest first; the
// run of a year is checked before it is sent, shows the year's runs when
// done and keeps what was sent when refused.
func TestCarryForwardsStubbed(t *testing.T) {
	t.Parallel()
	company, current, old := uuid.New(), uuid.New(), uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, yearEndMe()),
		"GET /v1/legal-entities": answer(200, yearEndCompanyJSON(company)),
		"GET /v1/balance-carry-forwards": answer(200, `{"items":[`+carryRunJSON(current, company, "current", "all_years", "")+","+
			carryRunJSON(old, company, "replaced", "guessed", `,"stale":true`)+`],"next_page_token":"c2"}`),
		"POST /v1/balance-carry-forwards": answer(409, problemJSON(409, "ledger.carry_forward_periods_open")),
	}}
	_, b, token := stubStack(t, st)
	q := url.Values{"legal_entity_id": {company.String()}, "fiscal_year": {"2026"}, "status": {"current"}, "page": {"c1"}, "done": {"run"}}
	l := b.get("/carry-forwards?" + q.Encode()).page(t)
	holds(t, "the list", l.mainText(), "Balance carry-forwards", "The year is carried forward.",
		"3000 Acme FZE 0L Ledger 0L 2026 into 2027 Current Computed from every year (1,200.00) AED 7 Avery Accountant 2027-01-06",
		"replaced Stale guessed", "Carry a fiscal year forward")
	sent := st.queries[len(st.queries)-1]
	for k, want := range map[string]string{"legal_entity_id": company.String(), "fiscal_year": "2026", "status": "current", "page_token": "c1",
		"order_by": "created_at desc"} {
		if got := sent.Get(k); got != want {
			t.Errorf("asked the API for %s: got %q, want %q", k, got, want)
		}
	}
	kept := url.Values{"legal_entity_id": {company.String()}, "fiscal_year": {"2026"}, "status": {"current"}, "page": {"c2"}}
	if got, want := l.nextPage(), "/carry-forwards?"+kept.Encode(); got != want {
		t.Errorf("next page: got %q, want %q", got, want)
	}
	if !linked(l, carryPath(current)) {
		t.Error("the list: no link to the run's page")
	}

	r := b.get("/carry-forwards?legal_entity_id=x")
	status(t, "a company that is no id", r, http.StatusBadRequest)
	r = b.get("/carry-forwards?fiscal_year=x")
	status(t, "a year that is none", r, http.StatusUnprocessableEntity)
	send := func(fields url.Values) response {
		fields.Set("csrf_token", token)
		return b.do(http.MethodPost, ui.CarryRunPath, fields)
	}
	status(t, "a run without its key", send(url.Values{}), http.StatusBadRequest)
	r = send(url.Values{"idempotency_key": {uuid.NewString()}, "legal_entity_id": {company.String()}})
	status(t, "a run without a year", r, http.StatusUnprocessableEntity)
	r = send(url.Values{"idempotency_key": {uuid.NewString()}, "legal_entity_id": {company.String()}, "fiscal_year": {"2026"}})
	status(t, "a run the API refuses", r, http.StatusConflict)
	holds(t, "a run the API refuses", r.page(t).mainText(), "The year was not carried forward", "A period of the year or of an earlier year is still open.")
	st.routes["POST /v1/balance-carry-forwards"] = answer(201, `{"items":[`+carryRunJSON(current, company, "current", "chained", "")+`]}`)
	r = send(url.Values{"idempotency_key": {uuid.NewString()}, "legal_entity_id": {company.String()}, "fiscal_year": {"2026"}})
	want := "/carry-forwards?" + url.Values{"legal_entity_id": {company.String()}, "fiscal_year": {"2026"}, "done": {"run"}}.Encode()
	if r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("a run: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}

	// The list refused, also behind the run's own refusal, whose status
	// the page keeps; a person who may not run is offered no form.
	st.routes["GET /v1/balance-carry-forwards"] = answer(403, problemJSON(403, "identity.permission_missing"))
	st.routes["POST /v1/balance-carry-forwards"] = answer(409, problemJSON(409, "ledger.next_year_not_set_up"))
	r = b.get("/carry-forwards")
	status(t, "the list refused", r, http.StatusForbidden)
	holds(t, "the list refused", r.page(t).mainText(), "The carry-forward runs could not be shown")
	r = send(url.Values{"idempotency_key": {uuid.NewString()}, "legal_entity_id": {company.String()}, "fiscal_year": {"2026"}})
	status(t, "a run refused, the list too", r, http.StatusConflict)
	holds(t, "a run refused, the list too", r.page(t).mainText(), "The next fiscal year is not set up in a ledger", "The carry-forward runs could not be shown")
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadEntries, permReadCompanies))
	if got := b.get("/carry-forwards").page(t).all("form", "erp-form"); len(got) != 0 {
		t.Errorf("a person who may not run: got %d forms, want none", len(got))
	}
}

// carryRunJSON is a carry-forward run of 2026 into 2027 in ledger 0L,
// with a profit of 1,200.00, in the status and on the basis, with extra
// fields (a leading comma each; a later "stale" replaces the first).
func carryRunJSON(id, company uuid.UUID, status, basis, extra string) string {
	aed := func(v string) string { return fmt.Sprintf(`{"amount":%q,"currency":"AED"}`, v) }
	stale := `"stale":false,`
	if strings.Contains(extra, `"stale"`) {
		stale = ""
	}
	return fmt.Sprintf(`{"id":%q,"legal_entity_id":%q,"company_code":"3000","company_name":"Acme FZE","ledger_id":%q,"ledger_code":"0L",
		"ledger_name":"Ledger 0L","from_fiscal_year":2026,"to_fiscal_year":2027,"basis":%q,
		"retained_earnings_account":{"id":%q,"number":"330000","name":"Retained earnings"},"status":%q,"row_count":7,"local_currency":"AED",
		"group_currency":"USD","result_lc":%s,"result_gc":%s,"debit_lc":%s,"credit_lc":%s,"debit_gc":%s,"credit_gc":%s,
		"totals":[{"currency":"EUR","result":%s,"result_lc":%s,"result_gc":%s,"debit":%s,"credit":%s,"debit_lc":%s,"credit_lc":%s,"debit_gc":%s,"credit_gc":%s}],
		"created_at":"2027-01-05T23:30:00-05:00","created_by":%q,"created_by_name":"Avery Accountant",%s"opened_since":[]%s}`,
		id, company, uuid.NewString(), basis, uuid.NewString(), status, aed("-1200.00"), aed("-326.70"), aed("5000.00"), aed("5000.00"), aed("1361.25"),
		aed("1361.25"), aed("-300.00"), aed("-1200.00"), aed("-326.70"), aed("1250.00"), aed("1250.00"), aed("5000.00"), aed("5000.00"), aed("1361.25"),
		aed("1361.25"), uuid.NewString(), stale, extra)
}

// carryBalancesJSON is a page of a run's rows: a balance sheet account's
// balance and the year's result on an account of a type the workspace
// does not know, with a next page when more is given.
func carryBalancesJSON(run uuid.UUID, more string) string {
	aed := func(v string) string { return fmt.Sprintf(`{"amount":%q,"currency":"AED"}`, v) }
	row := func(number, name, kind, typ, amount string) string {
		return fmt.Sprintf(`{"account":{"id":%q,"number":%q,"name":%q,"type":%q},"kind":%q,"currency":"AED","amount":%s,"amount_lc":%s,"amount_gc":%s}`,
			uuid.NewString(), number, name, typ, kind, aed(amount), aed(amount), aed(amount))
	}
	return fmt.Sprintf(`{"items":[%s,%s],%s"run_id":%q,"local_currency":"AED","group_currency":"USD","totals":[],"result_lc":%s,"result_gc":%s,
		"debit_lc":%s,"credit_lc":%s,"debit_gc":%s,"credit_gc":%s}`, row("100000", "Bank", "balance", "asset", "5000.00"),
		row("330000", "Retained earnings", "result", "reserve", "-1200.00"), more, run, aed("0.00"), aed("0.00"), aed("0.00"), aed("0.00"), aed("0.00"), aed("0.00"))
}

// TestCarryForwardStubbed: a run's page shows its summary, its totals and
// a page of its rows as the API gives them, every amount as it is; a
// stale run says which periods were opened since; a run chained from
// another and superseded links both; the rows' refusal is shown in their
// place.
func TestCarryForwardStubbed(t *testing.T) {
	t.Parallel()
	company, id, from, by := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	extra := fmt.Sprintf(`,"chained_from_id":%q,"superseded_by_id":%q,"superseded_at":"2027-02-01T10:00:00Z","stale":true,
		"opened_since":[{"ledger_id":%q,"ledger_code":"0L","fiscal_year":2026,"period":12}]`, from, by, uuid.New())
	run := strings.Replace(carryRunJSON(id, company, "superseded", "chained", extra), `"opened_since":[],`, "", 1)
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                      answer(200, yearEndMe()),
		"GET /v1/balance-carry-forwards/": answer(200, run),
		"GET /v1/balance-carry-forwards/" + id.String() + "/balances": answer(200, carryBalancesJSON(id, `"next_page_token":"b2",`)),
	}}
	_, b, _ := stubStack(t, st)
	p := b.get(carryPath(id) + "?page=b1").page(t)
	holds(t, "the run", p.mainText(), "Carry-forward 2026 into 2027 Superseded Stale", "This run is stale", "Ledger 0L: period 12 of 2026",
		"Company 3000 Acme FZE", "Ledger 0L Ledger 0L", "Basis Chained from the previous year", "Retained earnings account 330000 Retained earnings",
		"Rows 7", "Run by Avery Accountant", "Run on 2027-01-06", "Superseded on 2027-02-01", "Year's result, local currency (1,200.00) AED",
		"Year's result, group currency (326.70) AED", "Debits, group currency 1,361.25 AED", "EUR (300.00) AED 1,250.00 AED 1,250.00 AED (1,200.00) AED",
		"100000 Bank Asset Balance 5,000.00 AED", "330000 Retained earnings reserve Year's result (1,200.00) AED")
	if got := st.queries[len(st.queries)-1]; got.Get("page_token") != "b1" || got.Get("page_size") != "50" {
		t.Errorf("asked the API for the rows: got %v, want the page asked for, 50 rows", got)
	}
	if got, want := p.nextPage(), carryPath(id)+"?page=b2"; got != want {
		t.Errorf("next page: got %q, want %q", got, want)
	}
	for _, link := range []string{carryPath(from), carryPath(by), "/carry-forwards?fiscal_year=2026&legal_entity_id=" + company.String()} {
		if !linked(p, link) {
			t.Errorf("the run: got no link to %s", link)
		}
	}

	st.routes["GET /v1/balance-carry-forwards/"] = answer(200, carryRunJSON(id, company, "current", "all_years", ""))
	st.routes["GET /v1/balance-carry-forwards/"+id.String()+"/balances"] = answer(400, problemJSON(400, "request.invalid_page_token"))
	r := b.get(carryPath(id))
	status(t, "the rows refused", r, http.StatusOK)
	p = r.page(t)
	holds(t, "the rows refused", p.mainText(), "Carry-forward 2026 into 2027 Current", "request.invalid_page_token")
	if strings.Contains(p.mainText(), "This run is stale") || strings.Contains(p.mainText(), "Superseded by") {
		t.Error("a current run: said stale or superseded")
	}
}

// TestYearEndUnavailable: an API that cannot answer, limits the rate or
// fails makes a year-end page unavailable, never a half page; its 401
// signs the person in again, back to the page a form was sent from; a
// document it refuses is said on a page of its own, one it does not know
// is not found.
func TestYearEndUnavailable(t *testing.T) {
	t.Parallel()
	id, company := uuid.New(), uuid.New()
	me := answer(200, yearEndMe())
	challenge := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_user_authentication", acr_values="urn:erp:mfa"`)
		answer(401, problemJSON(401, "identity.mfa_required"))(w, r)
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	companies := answer(200, yearEndCompanyJSON(company))
	closeOK := answer(200, yearCloseJSON(id, company, "open", "", nil, nil, nil))
	path, run := yearClosePath(id), carryPath(id)
	for name, tc := range map[string]struct {
		routes   map[string]http.HandlerFunc
		method   string
		path     string
		status   int
		location string
	}{
		"list: who am I, 401":  {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodGet, "/year-end", http.StatusSeeOther, "return=%2Fyear-end"},
		"list: unavailable":    {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/legal-entities": companies, "GET /v1/year-closes": unavailable}, http.MethodGet, "/year-end", http.StatusServiceUnavailable, ""},
		"start: who am I, 401": {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodPost, "/year-end/start", http.StatusOK, "return=%2Fyear-end"},
		"start: unavailable":   {map[string]http.HandlerFunc{"GET /v1/me": me, "POST /v1/year-closes": unavailable}, http.MethodPost, "/year-end/start", http.StatusServiceUnavailable, ""},
		"close: no id":         {map[string]http.HandlerFunc{}, http.MethodGet, "/year-end/x", http.StatusNotFound, ""},
		"close: who am I, 401": {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodGet, path, http.StatusSeeOther, "return=%2Fyear-end%2F" + id.String()},
		"close: unavailable":   {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/year-closes/": unavailable}, http.MethodGet, path, http.StatusServiceUnavailable, ""},
		"close: not found":     {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/year-closes/": answer(404, problemJSON(404, "request.not_found"))}, http.MethodGet, path, http.StatusNotFound, ""},
		"close: refused":       {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/year-closes/": answer(403, problemJSON(403, "identity.permission_missing"))}, http.MethodGet, path, http.StatusForbidden, ""},
		"task: no id":          {map[string]http.HandlerFunc{}, http.MethodPost, "/year-end/x/complete", http.StatusNotFound, ""},
		"task: who am I, 401":  {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodPost, path + "/complete", http.StatusOK, "return=%2Fyear-end%2F" + id.String()},
		"task: unavailable":    {map[string]http.HandlerFunc{"GET /v1/me": me, "POST /v1/year-closes/": unavailable}, http.MethodPost, path + "/complete", http.StatusServiceUnavailable, ""},
		"task: refused, the close gone": {map[string]http.HandlerFunc{"GET /v1/me": me, "POST /v1/year-closes/": answer(409, problemJSON(409, "closing.task_blocked")),
			"GET /v1/year-closes/": unavailable}, http.MethodPost, path + "/complete", http.StatusServiceUnavailable, ""},
		"sign-off: who am I, 401": {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodPost, path + "/sign-off", http.StatusOK, "return=%2Fyear-end%2F" + id.String()},
		"sign-off: rate limited":  {map[string]http.HandlerFunc{"GET /v1/me": me, "POST /v1/year-closes/": answer(429, problemJSON(429, "request.rate_limited")), "GET /v1/year-closes/": closeOK}, http.MethodPost, path + "/sign-off", http.StatusServiceUnavailable, ""},
		"runs: who am I, 401":     {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodGet, "/carry-forwards", http.StatusSeeOther, "return=%2Fcarry-forwards"},
		"runs: unavailable":       {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/legal-entities": companies, "GET /v1/balance-carry-forwards": unavailable}, http.MethodGet, "/carry-forwards", http.StatusServiceUnavailable, ""},
		"carry: who am I, 401":    {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodPost, "/carry-forwards/run", http.StatusOK, "return=%2Fcarry-forwards"},
		"carry: unavailable":      {map[string]http.HandlerFunc{"GET /v1/me": me, "POST /v1/balance-carry-forwards": unavailable}, http.MethodPost, "/carry-forwards/run", http.StatusServiceUnavailable, ""},
		"run: no id":              {map[string]http.HandlerFunc{}, http.MethodGet, "/carry-forwards/x", http.StatusNotFound, ""},
		"run: who am I, 401":      {map[string]http.HandlerFunc{"GET /v1/me": challenge}, http.MethodGet, run, http.StatusSeeOther, "return=%2Fcarry-forwards%2F" + id.String()},
		"run: not found":          {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/balance-carry-forwards/": answer(404, problemJSON(404, "request.not_found"))}, http.MethodGet, run, http.StatusNotFound, ""},
		"run: refused":            {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/balance-carry-forwards/": answer(403, problemJSON(403, "identity.permission_missing"))}, http.MethodGet, run, http.StatusForbidden, ""},
		"run: rows unavailable": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/balance-carry-forwards/" + id.String() + "/balances": unavailable,
			"GET /v1/balance-carry-forwards/": answer(200, carryRunJSON(id, company, "current", "chained", ""))}, http.MethodGet, run, http.StatusServiceUnavailable, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, token := stubStack(t, &stubbed{routes: tc.routes})
			var r response
			if tc.method == http.MethodGet {
				r = b.get(tc.path)
			} else {
				r = b.do(tc.method, tc.path, url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {uuid.NewString()},
					"task": {"AUDIT"}, "legal_entity_id": {company.String()}, "fiscal_year": {"2026"}})
			}
			if r.status != tc.status || !strings.HasSuffix(r.next(t), tc.location) {
				t.Errorf("got %d to %q, want %d to %q", r.status, r.next(t), tc.status, tc.location)
			}
		})
	}
}
