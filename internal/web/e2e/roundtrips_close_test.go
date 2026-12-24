package e2e

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of finance's close forms (PO 2026-12-16, ADR-0052 As
// built 2026-12-16: the form ledger): the periods and the revaluation,
// the close cockpit and its accrual proposals, and the year end with its
// carry-forward, each form filled in as its page draws it, sent wrong
// once and then right, its result read on the list, on the detail page
// (or the audit history) and through the API. A form that is a button
// alone has its refusal waived (formledger_test.go's waived).

// taskOf is what the API holds of the task of the code on the close at
// path (a period's or a year's close): its status, its note and whether
// its check passed.
func taskOf(t *testing.T, s stack, who pgtest.Actor, path, code string) string {
	t.Helper()
	status, body := apiRead(t, s, who, path)
	if status != http.StatusOK {
		return fmt.Sprintf("status=%d", status)
	}
	tasks, _ := body["tasks"].([]any) // a close without tasks holds none
	for _, raw := range tasks {
		k, ok := raw.(map[string]any)
		if !ok || k["code"] != code {
			continue
		}
		passed := "<nil>"
		if res, ok := k["check_result"].(map[string]any); ok {
			passed = fmt.Sprint(res["passed"])
		}
		return fmt.Sprintf("%s=%v note=%v passed=%s", code, k["status"], k["note"], passed)
	}
	return code + "=none"
}

// assigneeOfTask is what the API holds of the assignee of the task of the
// code on the close at path (a period's or a year's close).
func assigneeOfTask(t *testing.T, s stack, who pgtest.Actor, path, code string) string {
	t.Helper()
	status, body := apiRead(t, s, who, path)
	if status != http.StatusOK {
		return fmt.Sprintf("status=%d", status)
	}
	tasks, _ := body["tasks"].([]any) // a close without tasks holds none
	for _, raw := range tasks {
		if k, ok := raw.(map[string]any); ok && k["code"] == code {
			return fmt.Sprintf("%s=%v", code, k["assignee_id"])
		}
	}
	return code + "=none"
}

// assignees are the people a close's task is assigned to in a round
// trip: one who may act in company 2000 and one who may act in none, whom
// the API refuses; listing them takes identity.access.read.
func assignees(t *testing.T, f fixture.Env, who pgtest.Actor) (paula, nina pgtest.Actor) {
	t.Helper()
	f.Tenant.Grant(t, "identity.access.read", who)
	return f.Person(t, "Paula Preparer"), f.Reader(t, "Nina Nocompany")
}

// signedOff is what the API holds of the close at path once signed off:
// its status and the notes of its sign-offs.
func signedOff(t *testing.T, s stack, who pgtest.Actor, path string) string {
	t.Helper()
	status, body := apiRead(t, s, who, path)
	if status != http.StatusOK {
		return fmt.Sprintf("status=%d", status)
	}
	out := []string{fmt.Sprint(body["status"])}
	offs, _ := body["sign_offs"].([]any) // a close never signed off holds none
	for _, raw := range offs {
		if so, ok := raw.(map[string]any); ok {
			out = append(out, fmt.Sprint(so["note"]))
		}
	}
	return strings.Join(out, ",")
}

// TestRoundTripsOfPeriods: March's revaluation cancelled with its reason
// (refused without one); March closed, opened again and, closed once
// more, locked (buttons); and its unlock asked for with a reason
// (refused without one), which waits for the controller.
func TestRoundTripsOfPeriods(t *testing.T) {
	endToEnd(t)
	// Without the fixture's January, whose unlock waits, so that March's
	// unlock is the only one the periods' list shows.
	s := newClosing(t, false)
	s.f.Tenant.Grant(t, "audit.event.read", s.accountant)
	v := visiting(t, s.stack)
	posted := apiSend(t, s.stack, s.accountant, http.StatusCreated, "/v1/revaluation-runs",
		fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-03-31"}`, s.f.DE), "")
	s.run = uuid.MustParse(fmt.Sprint(posted["id"]))
	run := "/close/revaluation/" + s.run.String()
	roundTrip(t, v, trip{route: "POST /close/revaluation/{id}/cancel", page: run, form: run + "/cancel",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Rates of the 31st corrected by the bank"},
		read: func(t *testing.T) string {
			t.Helper()
			return apiFields(t, s.stack, s.accountant, "/v1/revaluation-runs/"+s.run.String(), "status")
		}, want: "status=cancelled", done: "The revaluation is cancelled: its entries are reversed.",
		detail: auditOf(s.run), shown: []string{"Rates of the 31st corrected by the bank"},
		list: "/close/revaluation?legal_entity_id=" + s.f.DE.String(), listed: []string{"2026-03-31", "Cancelled"}})

	march := s.period(t, 3)
	page, api := periodPage(march), "/v1/fiscal-periods/"+march.String()
	status := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.accountant, api, "status")
	}
	periods := "/close?" + url.Values{"legal_entity_id": {s.f.DE.String()}, "ledger_id": {s.leading.String()}, "fiscal_year": {"2026"}}.Encode()
	roundTrip(t, v, trip{route: "POST /close/periods/{id}/close", page: page, form: "period-close",
		read: status, want: "status=closed", done: "The period is closed.", shown: []string{"Closed"}, list: periods, listed: []string{"Period 3 of 2026"}})
	roundTrip(t, v, trip{route: "POST /close/periods/{id}/open", page: page, form: "period-open",
		read: status, want: "status=open", done: "The period is open.", shown: []string{"Open"}, list: periods, listed: []string{"Period 3 of 2026"}})
	apiSend(t, s.stack, s.accountant, http.StatusOK, api+":close", "", versionOf(t, s.stack, s.accountant, api))
	roundTrip(t, v, trip{route: "POST /close/periods/{id}/lock", page: page, form: "period-lock",
		read: status, want: "status=locked", done: "The period is locked.", shown: []string{"Locked"}, list: periods, listed: []string{"Period 3 of 2026"}})

	// The unlock waits: the period stays locked with its request pending;
	// the reason typed, which the API keeps in the audit trail alone, is
	// read on the period's audit history.
	asked := func(t *testing.T) string {
		t.Helper()
		out := []string{status(t)}
		for _, r := range apiItems(t, s.stack, s.accountant, "/v1/approval-requests?object_id="+march.String()) {
			out = append(out, fmt.Sprintf("%v %v", r["object_type"], r["status"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /close/periods/{id}/unlock", page: page, form: "period-unlock",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Stock count adjustment found after the lock"},
		read: asked, want: "status=locked,period_unlock pending", done: "The unlock is asked for. It waits for the controller's approval.",
		detail: auditOf(march), shown: []string{"Stock count adjustment found after the lock"}, list: periods,
		listed: []string{"Period 3 of 2026", "Unlock requested"}})
}

// TestRoundTripsOfTheCloseCockpit: the agent's accrual proposal on
// March's close rejected with its reason (refused without one), so
// March's check, run again (a button), passes; February's close started
// (refused first for a period that is none), its manual task done with a
// note (refused for one too long), reopened with a reason (refused
// without one) and assigned to a person (refused first to one without
// the company); and March, its periods closed, signed off with a note
// (refused for one too long).
func TestRoundTripsOfTheCloseCockpit(t *testing.T) {
	endToEnd(t)
	s := newCockpit(t)
	who := s.ten.Human
	s.f.Tenant.Grant(t, "audit.event.read", who)
	v := visiting(t, s.stack)
	march := "/v1/period-closes/" + s.march.String()
	roundTrip(t, v, trip{route: "POST /accruals/{id}/reject", page: s.accrualPage(), form: s.accrualPage() + "/reject",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "The courier's March invoice came on 2 April"},
		read: func(t *testing.T) string {
			t.Helper()
			return apiFields(t, s.stack, who, "/v1/accrual-proposals/"+s.accrual.String(), "status")
		}, want: "status=rejected", done: "The proposal is rejected: its parked entry is cancelled.",
		detail: auditOf(s.accrual), shown: []string{"The courier's March invoice came on 2 April"},
		list: "/accruals?" + url.Values{"close_id": {s.march.String()}, "status": {"rejected"}}.Encode(), listed: []string{"Courier of March"}})

	task := func(path, code string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return taskOf(t, s.stack, who, path, code)
		}
	}
	done := "/closing/tasks?" + url.Values{"assignee": {"all"}, "status": {"done"}}.Encode()
	roundTrip(t, v, trip{route: "POST /closing/{id}/check", page: s.closePage() + "?task=NO_PARKED", form: s.closePage() + "/check",
		read: task(march, "NO_PARKED"), want: "NO_PARKED=done note=<nil> passed=true", done: "The check passed: its task is done.",
		list: done, listed: []string{"No entry of the period left parked"}})

	closes := "/closing?legal_entity_id=" + s.f.DE.String()
	started := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, who, "/v1/period-closes?legal_entity_id="+s.f.DE.String()) {
			out = append(out, fmt.Sprintf("%v/%v %v", c["fiscal_period"], c["fiscal_year"], c["status"]))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /closing/start", page: closes, form: "/closing/start",
		wrong: map[string]string{"legal_entity_id": s.f.DE.String(), "fiscal_year": "2026", "fiscal_period": "Feb"}, field: "fiscal_period",
		right: map[string]string{"fiscal_period": "2"},
		read:  started, want: "2/2026 open,3/2026 open", done: "The close is started. Its tasks are below.",
		shown: []string{"Period 2 of 2026"}, list: closes})

	var feb string
	for _, c := range apiItems(t, s.stack, who, "/v1/period-closes?legal_entity_id="+s.f.DE.String()) {
		if fmt.Sprint(c["fiscal_period"]) == "2" {
			feb = fmt.Sprint(c["id"])
		}
	}
	if feb == "" {
		t.Fatal("no close of February after its start")
	}
	febPage, febAPI := "/closing/"+feb, "/v1/period-closes/"+feb
	roundTrip(t, v, trip{route: "POST /closing/{id}/complete", page: febPage + "?task=AP_CUTOFF", form: febPage + "/complete",
		wrong: map[string]string{"comment": strings.Repeat("x", 2001)}, field: "comment", right: map[string]string{"comment": "February's invoices all in by the 3rd"},
		read: task(febAPI, "AP_CUTOFF"), want: "AP_CUTOFF=done note=February's invoices all in by the 3rd passed=<nil>", done: "The task is done.",
		shown: []string{"February's invoices all in by the 3rd"}, list: done, listed: []string{"Period 2 of 2026"}})
	roundTrip(t, v, trip{route: "POST /closing/{id}/reopen", page: febPage + "?task=AP_CUTOFF", form: febPage + "/reopen",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "A late credit note from the courier"},
		read: task(febAPI, "AP_CUTOFF"), want: "AP_CUTOFF=open note=<nil> passed=<nil>", done: "The task is open again.",
		detail: auditOf(uuid.MustParse(feb)), shown: []string{"A late credit note from the courier"},
		list:   "/closing/tasks?" + url.Values{"assignee": {"all"}, "status": {"open"}}.Encode(),
		listed: []string{"Period 2 of 2026", "Supplier invoices of the period entered"}})

	paula, nina := assignees(t, s.f, who)
	roundTrip(t, v, trip{route: "POST /closing/{id}/assign", page: febPage + "?task=AP_CUTOFF", form: "task-assign",
		wrong: map[string]string{"assignee_id": nina.ID.String()}, field: "assignee_id", right: map[string]string{"assignee_id": paula.ID.String()},
		read: func(t *testing.T) string {
			t.Helper()
			return assigneeOfTask(t, s.stack, who, febAPI, "AP_CUTOFF")
		}, want: "AP_CUTOFF=" + paula.ID.String(), done: "The task is assigned.", shown: []string{"Paula Preparer"},
		list:   "/closing/tasks?" + url.Values{"assignee": {"all"}, "status": {"open"}}.Encode(),
		listed: []string{"Supplier invoices of the period entered", "Paula Preparer"}})

	for _, l := range []string{"0L", "2L"} {
		var period uuid.UUID
		pgtest.Scan(t, `SELECT id FROM ledger.period_status WHERE tenant_id = $1 AND legal_entity_id = $2 AND ledger_id = $3 AND fiscal_year = 2026
			AND period = 3`, []any{s.f.Tenant.ID, s.f.DE, s.f.Ledger(t, l)}, &period)
		api := "/v1/fiscal-periods/" + period.String()
		apiSend(t, s.stack, who, http.StatusOK, api+":close", "", versionOf(t, s.stack, who, api))
	}
	signed := func(t *testing.T) string {
		t.Helper()
		return signedOff(t, s.stack, who, march)
	}
	roundTrip(t, v, trip{route: "POST /closing/{id}/sign-off", page: s.closePage(), form: s.closePage() + "/sign-off",
		wrong: map[string]string{"comment": strings.Repeat("x", 2001)}, field: "comment", right: map[string]string{"comment": "March reviewed with the controller"},
		read: signed, want: "signed_off,March reviewed with the controller", done: "The close is signed off.",
		shown: []string{"March reviewed with the controller"}, list: closes + "&status=signed_off", listed: []string{"Period 3 of 2026"}})
}

// TestRoundTripsOfTheYearEnd: company 2000's year close of 2026 started
// (refused first for a year that is none); its auditors' task done with a
// note (refused for one too long), reopened with a reason (refused
// without one), its equity task assigned (refused first to a person
// without the company) and, the tasks done, its check run (a button) and the
// year signed off with a note (refused for one too long); and 2026
// carried forward (refused first for a year that is none).
func TestRoundTripsOfTheYearEnd(t *testing.T) {
	endToEnd(t)
	s := newYearEnd(t, false)
	who := s.ten.Human
	s.f.Tenant.Grant(t, "audit.event.read", who)
	v := visiting(t, s.stack)
	de := s.f.DE.String()
	closes := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, who, "/v1/year-closes?legal_entity_id="+de) {
			out = append(out, fmt.Sprintf("%v %v", c["fiscal_year"], c["status"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /year-end/start", page: "/year-end", form: "/year-end/start",
		wrong: map[string]string{"legal_entity_id": de, "fiscal_year": "20x6"}, field: "fiscal_year", right: map[string]string{"fiscal_year": "2026"},
		read: closes, want: "2026 open", done: "The year close is open.", shown: []string{"2026-12-31"}, list: "/year-end"})

	items := apiItems(t, s.stack, who, "/v1/year-closes?legal_entity_id="+de)
	if len(items) != 1 {
		t.Fatalf("the year closes started: got %d, want 1", len(items))
	}
	id := uuid.MustParse(fmt.Sprint(items[0]["id"]))
	page, api := "/year-end/"+id.String(), "/v1/year-closes/"+id.String()
	audit := func(t *testing.T) string {
		t.Helper()
		return taskOf(t, s.stack, who, api, "AUDIT")
	}
	roundTrip(t, v, trip{route: "POST /year-end/{id}/complete", page: page, form: "task-AUDIT-complete",
		wrong: map[string]string{"comment": strings.Repeat("x", 2001)}, field: "comment", right: map[string]string{"comment": "Auditors' entries posted in period 13"},
		read: audit, want: "AUDIT=done note=Auditors' entries posted in period 13 passed=<nil>", done: "The task is done.",
		shown: []string{"Auditors' entries posted in period 13"}, list: "/year-end", listed: []string{"1 of 3"}})
	roundTrip(t, v, trip{route: "POST /year-end/{id}/reopen", page: page, form: "task-AUDIT-reopen",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "The auditors sent one more adjustment"},
		read: audit, want: "AUDIT=open note=<nil> passed=<nil>", done: "The task is open again.",
		detail: auditOf(id), shown: []string{"The auditors sent one more adjustment"}, list: "/year-end", listed: []string{"0 of 3"}})

	paula, nina := assignees(t, s.f, who)
	roundTrip(t, v, trip{route: "POST /year-end/{id}/assign", page: page, form: "year-assign",
		wrong: map[string]string{"task": "EQUITY", "assignee_id": nina.ID.String()}, field: "assignee_id",
		right: map[string]string{"assignee_id": paula.ID.String()},
		read: func(t *testing.T) string {
			t.Helper()
			return assigneeOfTask(t, s.stack, who, api, "EQUITY")
		}, want: "EQUITY=" + paula.ID.String(), done: "The task is assigned.", shown: []string{"Paula Preparer"}, list: "/year-end",
		listed: []string{"0 of 3"}})

	for _, code := range []string{"AUDIT", "EQUITY"} {
		apiSend(t, s.stack, who, http.StatusOK, api+"/tasks/"+code+":complete", "", versionOf(t, s.stack, who, api))
	}
	roundTrip(t, v, trip{route: "POST /year-end/{id}/check", page: page, form: "task-PARKED-check",
		read: func(t *testing.T) string {
			t.Helper()
			return taskOf(t, s.stack, who, api, "PARKED")
		}, want: "PARKED=done note=<nil> passed=true", done: "The check ran. Its result is on the task.",
		list: "/year-end", listed: []string{"3 of 3"}})

	runs := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, who, "/v1/balance-carry-forwards?legal_entity_id="+de) {
			out = append(out, fmt.Sprintf("%v %v->%v %v %v", r["ledger_code"], r["from_fiscal_year"], r["to_fiscal_year"], r["status"], r["result_lc"]))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /carry-forwards/run", page: "/carry-forwards?legal_entity_id=" + de, form: "/carry-forwards/run",
		wrong: map[string]string{"legal_entity_id": de, "fiscal_year": "2026a"}, field: "fiscal_year", right: map[string]string{"fiscal_year": "2026"},
		read: runs, want: "0L 2026->2027 current map[amount:-1000.00 currency:EUR]", done: "The year is carried forward.", shown: []string{"1,000.00"}, list: "/carry-forwards?legal_entity_id=" + de})

	// The year's regular periods, closed, are locked before the sign-off.
	for _, p := range apiItems(t, s.stack, who, "/v1/fiscal-periods?legal_entity_id="+de+"&fiscal_year=2026&status=closed&page_size=200") {
		if p["is_special"] == true {
			continue
		}
		period := "/v1/fiscal-periods/" + fmt.Sprint(p["id"])
		apiSend(t, s.stack, who, http.StatusOK, period+":lock", "", versionOf(t, s.stack, who, period))
	}
	signed := func(t *testing.T) string {
		t.Helper()
		return signedOff(t, s.stack, who, api)
	}
	// The company separates the sign-off from the preparation: someone
	// who did none of the tasks signs off.
	s.signInAs(s.f.Approver)
	signer := visiting(t, s.stack)
	roundTrip(t, signer, trip{route: "POST /year-end/{id}/sign-off", page: page, form: "year-end-sign-off",
		wrong: map[string]string{"comment": strings.Repeat("x", 2001)}, field: "comment", right: map[string]string{"comment": "2026 agreed with the auditors"},
		read: signed, want: "signed_off,2026 agreed with the auditors", done: "The year close is signed off.",
		shown: []string{"2026 agreed with the auditors"}, list: "/year-end?status=signed_off", listed: []string{"2026-12-31"}})
}
