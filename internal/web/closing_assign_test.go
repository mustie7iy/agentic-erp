package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// assignRecorder answers a task's assignment with body and records what
// was sent: the method and path, If-Match, whether the idempotency key is
// one, and the body.
func assignRecorder(t *testing.T, sent *[]string, body string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("the stub: %v", err)
		}
		*sent = append(*sent, fmt.Sprint(r.Method, " ", r.URL.Path, " ", r.Header.Get("If-Match"), " ", uuid.Validate(r.Header.Get("Idempotency-Key")) == nil,
			" ", strings.TrimSpace(string(raw))))
		w.Header().Set("ETag", `"8"`)
		answer(200, body)(w, r)
	}
}

// peopleOf is a page of the tenant's active people.
func peopleOf(t *testing.T, ids map[string]uuid.UUID) http.HandlerFunc {
	t.Helper()
	day := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	var page gen.PrincipalPage
	for name, id := range ids {
		page.Items = append(page.Items, gen.Principal{ID: id, Version: 1, CreatedAt: day, CreatedBy: id, UpdatedAt: day, Kind: "human", DisplayName: name,
			Status: "active"})
	}
	return answerOf(t, &page)
}

// TestCloseTaskAssignStubbed: the task a close's page is about offers its
// assignment, its assignee chosen, to a person who may manage closes;
// sent, it is the API's merge patch at the close's ETag (no one is null),
// and the page says so with the task chosen; a choice that is no person,
// a form naming no task and the API's refusal are each said, the choice
// kept; a person who may not manage closes is offered none.
func TestCloseTaskAssignStubbed(t *testing.T) {
	cs, b, token := newClosingStub(t)
	ada, bo := uuid.New(), uuid.New()
	cs.st.routes["GET /v1/principals"] = peopleOf(t, map[string]uuid.UUID{"Ada Accountant": ada, "Bo Controller": bo})
	var sent []string
	base := "/v1/period-closes/" + cs.close.String()
	task := gen.CloseTask{CloseID: cs.close, CloseVersion: 8, LegalEntityID: uuid.New(), CompanyCode: "2000", CompanyName: "Acme GmbH", FiscalYear: 2026,
		FiscalPeriod: 3, Code: "EXPLAINED", Seq: 2, Name: "Task EXPLAINED", Kind: "check", DueOn: time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC),
		DependsOn: []string{}, BlockedBy: []string{}, Status: "open"}
	cs.st.routes["PATCH "+base+"/tasks/"] = assignRecorder(t, &sent, mustJSON(t, &task))
	path := closePath(cs.close)
	page := b.get(path + "?task=EXPLAINED").page(t)
	holds(t, "the task's assignment", page.raw, `action="`+path+`/assign"`, `name="task" type="hidden" value="EXPLAINED"`, "Ada Accountant", "Bo Controller",
		`<option selected value="">No one</option>`)
	post := func(fields url.Values) response {
		fields.Set("csrf_token", token)
		fields.Set("if_match", `"7"`)
		fields.Set("idempotency_key", uuid.NewString())
		return b.do(http.MethodPost, path+"/assign", fields)
	}
	for name, tc := range map[string]struct {
		assignee, want string
	}{
		"a person": {ada.String(), `PATCH ` + base + `/tasks/EXPLAINED "7" true {"assignee_id":"` + ada.String() + `"}`},
		"no one":   {"", `PATCH ` + base + `/tasks/EXPLAINED "7" true {"assignee_id":null}`},
	} {
		t.Run(name, func(t *testing.T) {
			sent = nil
			r := post(url.Values{"task": {"EXPLAINED"}, "assignee_id": {tc.assignee}})
			if want := path + "?done=assigned&task=EXPLAINED"; r.status != http.StatusSeeOther || r.location() != want {
				t.Errorf("got %d to %q, want 303 to %q", r.status, r.location(), want)
			}
			if len(sent) != 1 || sent[0] != tc.want {
				t.Errorf("sent: got %q, want %q", sent, tc.want)
			}
		})
	}
	holds(t, "assigned", b.get(path+"?done=assigned&task=EXPLAINED").page(t).mainText(), "The task is assigned.")

	sent = nil
	r := post(url.Values{"task": {"EXPLAINED"}, "assignee_id": {"Ada"}})
	status(t, "a choice that is no person", r, http.StatusUnprocessableEntity)
	holds(t, "a choice that is no person", r.page(t).mainText(), "Choose a person from the list.")
	status(t, "a form naming no task", post(url.Values{"task": {"not a code"}}), http.StatusBadRequest)
	if len(sent) != 0 {
		t.Errorf("forms that are not valid: got %q sent, want none", sent)
	}
	cs.st.routes["PATCH "+base+"/tasks/"] = answer(422, problemJSON(422, "closing.assignee_invalid"))
	r = post(url.Values{"task": {"EXPLAINED"}, "assignee_id": {bo.String()}})
	status(t, "refused", r, http.StatusUnprocessableEntity)
	refused := r.page(t)
	holds(t, "refused", refused.mainText(), "The person cannot be given the task")
	holds(t, "refused, the choice kept", refused.raw, `<option selected value="`+bo.String()+`">Bo Controller`)
	cs.st.routes["PATCH "+base+"/tasks/"] = answer(409, problemJSON(409, "request.version_mismatch"))
	status(t, "changed meanwhile", post(url.Values{"task": {"EXPLAINED"}, "assignee_id": {bo.String()}}), http.StatusConflict)

	cs.st.routes["GET /v1/me"] = answer(200, meJSON(permReadCloses, permReadEntries))
	if got := b.get(path + "?task=EXPLAINED").body; strings.Contains(got, path+"/assign") {
		t.Error("a person who may not manage closes: got the assignment offered")
	}
}

// TestYearCloseTaskAssignStubbed: a year close's page offers the
// assignment of any of its tasks to a person who may manage it; sent, it
// is the API's merge patch at the close's ETag and the page says so; a
// task that is none, a choice that is no person and the API's refusal are
// each said with the choice kept; a signed-off close whose periods are
// all locked offers none.
func TestYearCloseTaskAssignStubbed(t *testing.T) {
	company, id, ada := uuid.New(), uuid.New(), uuid.New()
	var sent []string
	base := "/v1/year-closes/" + id.String()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                answer(200, yearEndMe()),
		"GET /v1/principals":        peopleOf(t, map[string]uuid.UUID{"Ada Accountant": ada}),
		"GET /v1/year-closes/":      answer(200, yearCloseJSON(id, company, "open", "", yearEndTasks(id, company), nil, nil)),
		"PATCH " + base + "/tasks/": assignRecorder(t, &sent, yearTaskJSON(id, company, 2, "EQUITY", "manual", "open", "")),
	}}
	_, b, token := stubStack(t, st)
	page := b.get(yearClosePath(id)).page(t)
	holds(t, "the assignment", page.raw, `action="`+yearClosePath(id)+`/assign"`, `<option value="EQUITY">EQUITY Task EQUITY</option>`, "Ada Accountant")
	post := func(fields url.Values) response {
		fields.Set("csrf_token", token)
		fields.Set("if_match", `"3"`)
		fields.Set("idempotency_key", uuid.NewString())
		return b.do(http.MethodPost, yearClosePath(id)+"/assign", fields)
	}
	r := post(url.Values{"task": {"EQUITY"}, "assignee_id": {ada.String()}})
	if want := yearClosePath(id) + "?done=assigned"; r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if want := `PATCH ` + base + `/tasks/EQUITY "3" true {"assignee_id":"` + ada.String() + `"}`; len(sent) != 1 || sent[0] != want {
		t.Errorf("sent: got %q, want %q", sent, want)
	}
	holds(t, "assigned", b.get(yearClosePath(id)+"?done=assigned").page(t).mainText(), "The task is assigned.")

	sent = nil
	for name, tc := range map[string]struct {
		task, assignee, says string
	}{
		"a task that is none":        {"", ada.String(), "Choose a task from the list."},
		"a choice that is no person": {"EQUITY", "Ada", "Choose a person from the list."},
	} {
		t.Run(name, func(t *testing.T) {
			r := post(url.Values{"task": {tc.task}, "assignee_id": {tc.assignee}})
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.says)
		})
	}
	if len(sent) != 0 {
		t.Errorf("forms that are not valid: got %q sent, want none", sent)
	}
	st.routes["PATCH "+base+"/tasks/"] = answer(422, problemJSON(422, "closing.assignee_invalid"))
	r = post(url.Values{"task": {"AUDIT"}, "assignee_id": {ada.String()}})
	status(t, "refused", r, http.StatusUnprocessableEntity)
	refused := r.page(t)
	holds(t, "refused", refused.mainText(), "The person cannot be given the task")
	holds(t, "refused, the choices kept", refused.raw, `<option selected value="AUDIT">`, `<option selected value="`+ada.String()+`">Ada Accountant`)

	locked := yearLedgerJSON("0L", true, "locked", "locked")
	st.routes["GET /v1/year-closes/"] = answer(200, yearCloseJSON(id, company, "signed_off", "", yearEndTasks(id, company), []string{locked}, nil))
	if got := b.get(yearClosePath(id)).body; strings.Contains(got, yearClosePath(id)+"/assign") {
		t.Error("a close that no longer changes: got the assignment offered")
	}
}
