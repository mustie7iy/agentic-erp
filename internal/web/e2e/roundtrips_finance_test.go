package e2e

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of finance's planning, allocation, consolidation, tax,
// revenue and close forms (PO 2026-12-16, ADR-0052 As built 2026-12-16:
// the form ledger): plan versions with their lock, copy, batch and file,
// each form filled in as its page draws it, sent wrong once and then
// right, its result read on the list, on the detail page and through the
// API. A form that is a button alone has its refusal waived
// (formledger_test.go's waived).

// planYear is the fiscal year newCostPlans plans in, the year of its
// versions' lines: a year of data, never today's.
const planYear = "2026"

// planLines is what the API holds of the version's plan in company's
// planYear: each line "center account period amount", the center a cost
// center's code or a profit center's, "-" for none, sorted and joined by
// commas.
func planLines(t *testing.T, c costPlans, version string) string {
	t.Helper()
	q := url.Values{"legal_entity_id": {c.company}, "fiscal_year": {planYear}, "plan_category_id": {version}}
	var out []string
	for _, l := range apiItems(t, c.stack, c.ten.Human, "/v1/plan-lines?"+q.Encode()) {
		center := "-"
		for _, k := range []string{"cost_center_code", "profit_center_code"} {
			if v, ok := l[k].(string); ok {
				center = v
			}
		}
		amount, _ := l["amount"].(map[string]any) // a line without its amount shows <nil>
		out = append(out, fmt.Sprintf("%s %v %v %v", center, l["account_number"], l["fiscal_period"], amount["amount"]))
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

// TestRoundTripsOfPlanVersions: a plan version created (refused first
// for a code that is none), PLAN's plan copied into it at 110 percent
// (refused first for a percentage that is no number), cost center 2000
// planned in it by batch (refused first for a period the year does not
// have) and cost center 1000 by file (refused first with no file
// chosen), and the version locked and unlocked (buttons).
func TestRoundTripsOfPlanVersions(t *testing.T) {
	endToEnd(t)
	c := newCostPlans(t)
	v := visiting(t, c.stack)
	who := c.ten.Human
	versions := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, it := range apiItems(t, c.stack, who, "/v1/plan-categories?code=BUD1") {
			out = append(out, fmt.Sprintf("%v %v locked=%v", it["code"], it["name"], it["locked"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /plan-categories/new", page: "/plan-categories/new", form: "costplan-form",
		wrong: map[string]string{"code": "BUD-1", "name": "Budget next year"}, field: "code", right: map[string]string{"code": "BUD1"},
		read: versions, want: "BUD1 Budget next year locked=false", done: "The plan version was created.",
		shown: []string{"BUD1", "Budget next year"}, list: "/plan-categories"})
	items := apiItems(t, c.stack, who, "/v1/plan-categories?code=BUD1")
	if len(items) != 1 {
		t.Fatalf("got %d versions BUD1, want 1", len(items))
	}
	bud := fmt.Sprint(items[0]["id"])
	lines := func(t *testing.T) string {
		t.Helper()
		return planLines(t, c, bud)
	}
	linesOf := "/plan-lines?" + url.Values{"legal_entity_id": {c.company}, "fiscal_year": {planYear}, "plan_category_id": {bud}}.Encode()

	roundTrip(t, v, trip{route: "POST /plan-categories/{id}/copy", page: "/plan-categories/" + c.plan + "/copy", form: "costplan-copy-form",
		wrong: map[string]string{"target_plan_category_id": bud, "legal_entity_id": c.company, "fiscal_year": planYear, "percentage": "lots"},
		field: "percentage", right: map[string]string{"percentage": "110"},
		read: lines, want: "1000 610000 1 110.00,PC1 610000 2 -22.00", done: "The plan was copied",
		shown: []string{"110.00", "(22.00)"}, list: linesOf})

	roundTrip(t, v, trip{route: "POST /plan-lines/new", page: "/plan-lines/new?legal_entity_id=" + c.company + "&plan_category_id=" + bud,
		form: "costplan-batch-form", press: "costplan-batch-save",
		wrong: map[string]string{"fiscal_year": planYear, "line_cost_center#1": "2000", "line_account#1": "610000", "line_period#1": "17",
			"line_amount#1": "250.00"}, field: "line_period", right: map[string]string{"line_period#1": "2"},
		read: lines, want: "1000 610000 1 110.00,2000 610000 2 250.00,PC1 610000 2 -22.00", done: "The batch was applied",
		shown: []string{"250.00"}, list: linesOf})

	file := "fiscal_period,account,cost_center,amount,currency\n3,610000,1000,75.00,EUR\n"
	roundTrip(t, v, trip{route: "POST /plan-lines/upload", page: "/plan-lines/upload?legal_entity_id=" + c.company + "&plan_category_id=" + bud,
		form: "costplan-upload-form", wrong: map[string]string{"fiscal_year": planYear}, field: "file",
		files: map[string]upload{"file": {name: "plan.csv", contentType: "text/csv", content: []byte(file)}},
		read:  lines, want: "1000 610000 3 75.00,2000 610000 2 250.00,PC1 610000 2 -22.00", done: "The file was loaded",
		shown: []string{"75.00"}, list: linesOf})

	page := "/plan-categories/" + bud
	locked := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, c.stack, who, "/v1"+page, "code", "locked")
	}
	roundTrip(t, v, trip{route: "POST /plan-categories/{id}/lock", page: page, form: "costplan-lock",
		read: locked, want: "code=BUD1 locked=true", done: "The version was locked.", shown: []string{"Locked"},
		list: "/plan-categories?code=BUD1", listed: []string{"BUD1", "Locked"}})
	roundTrip(t, v, trip{route: "POST /plan-categories/{id}/unlock", page: page, form: "costplan-unlock",
		read: locked, want: "code=BUD1 locked=false", done: "The version was unlocked.", shown: []string{"Open"},
		list: "/plan-categories?code=BUD1", listed: []string{"BUD1", "Open"}})
}

// allocYear is the fiscal year newAllocations posts and runs in: a year
// of data, never today's.
const allocYear = "2026"

// TestRoundTripsOfAllocations: the fixture's run of cycle SHARED
// reversed (a button), so that cost center 1000's November costs are its
// own again; cycle OFFICE created to distribute them to 2000 (refused
// first for a percentage above 100); and OFFICE run for November
// (refused first for a period the year does not have).
func TestRoundTripsOfAllocations(t *testing.T) {
	endToEnd(t)
	a := newAllocations(t)
	v := visiting(t, a.stack)
	who := a.ten.Human
	run := "/allocation-runs/" + a.run
	roundTrip(t, v, trip{route: "POST /allocation-runs/{id}/reverse", page: run, form: "alloc-reverse",
		read: func(t *testing.T) string {
			t.Helper()
			_, body := apiRead(t, a.stack, who, "/v1"+run)
			return fmt.Sprintf("reversed=%v", body["reversed_at"] != nil)
		}, want: "reversed=true", done: "The run was reversed.", shown: []string{"SHARED"},
		list: "/allocation-runs?reversed=true", listed: []string{"SHARED", "900.00"}})

	cycles := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, a.stack, who, "/v1/allocation-cycles?code=OFFICE") {
			out = append(out, fmt.Sprintf("%v %v %v %v", c["code"], c["name"], c["kind"], c["sender_cost_center_code"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /allocation-cycles/new", page: "/allocation-cycles/new?legal_entity_id=" + a.company, form: "alloc-cycle-form",
		wrong: map[string]string{"code": "OFFICE", "name": "Office services", "sender": "1000", "receiver#1": "2000", "percentage#1": "150"},
		field: "percentage", right: map[string]string{"percentage#1": "100"},
		read: cycles, want: "OFFICE Office services distribution 1000", done: "The cycle was created.",
		shown: []string{"OFFICE", "Office services"}, list: "/allocation-cycles"})
	items := apiItems(t, a.stack, who, "/v1/allocation-cycles?code=OFFICE")
	if len(items) != 1 {
		t.Fatalf("got %d cycles OFFICE, want 1", len(items))
	}
	office := fmt.Sprint(items[0]["id"])
	runs := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, a.stack, who, "/v1/allocation-runs") {
			if r["allocation_cycle_id"] == office {
				out = append(out, fmt.Sprintf("%v/%v reversed=%v", r["fiscal_year"], r["fiscal_period"], r["reversed_at"] != nil))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /allocation-cycles/{id}/run", page: "/allocation-cycles/" + office + "/run", form: "alloc-run",
		wrong: map[string]string{"fiscal_year": allocYear, "period": "17"}, field: "period", right: map[string]string{"period": "11"},
		read: runs, want: allocYear + "/11 reversed=false", done: "The cycle was run and its entry posted.",
		shown: []string{"OFFICE", "900.00"}, list: "/allocation-runs", listed: []string{"OFFICE", "SHARED"}})
}

// TestRoundTripsOfConsolidation: November's open intercompany difference
// accepted with its reason (refused first without one), the computed run
// finalized and the failed one discarded (buttons), and the period's
// next run started (refused first for a period that is not a regular
// one).
func TestRoundTripsOfConsolidation(t *testing.T) {
	endToEnd(t)
	s := newConsolidating(t, true)
	v := visiting(t, s.stack)
	who := s.ten.Human
	run := "/consolidation/" + s.run.String()
	api := "/v1/consolidation-runs/" + s.run.String()
	differences := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, d := range apiItems(t, s.stack, who, api+"/differences") {
			el, _ := d["elimination"].(map[string]any) // a difference without one shows <nil>
			out = append(out, fmt.Sprintf("%v %v %v", el["code"], d["status"], d["reason"]))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	var open string
	for _, d := range apiItems(t, s.stack, who, api+"/differences") {
		if d["status"] == "open" {
			open = fmt.Sprint(d["id"])
		}
	}
	roundTrip(t, v, trip{route: "POST /consolidation/{id}/differences/accept", page: run + "/differences?accept=" + open, form: "accept-difference",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Goods in transit at the period end"},
		read: differences, want: "IC_BALANCES within_tolerance <nil>,IC_RESULTS accepted Goods in transit at the period end",
		done: "The difference is accepted.", shown: []string{"Accepted"}, list: run + "/differences?status=accepted", listed: []string{"IC_RESULTS"}})

	status := func(api string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return apiFields(t, s.stack, who, api, "status")
		}
	}
	roundTrip(t, v, trip{route: "POST /consolidation/{id}/finalize", page: run, form: "run-finalize",
		read: status(api), want: "status=final", done: "The run is final", shown: []string{"Final"},
		list: "/consolidation?status=final", listed: []string{"ACME", "Period 11 of 2026"}})
	failed := "/consolidation/" + s.failed.String()
	roundTrip(t, v, trip{route: "POST /consolidation/{id}/discard", page: failed, form: "run-discard",
		read: status("/v1/consolidation-runs/" + s.failed.String()), want: "status=discarded", done: "The run is discarded.", shown: []string{"Discarded"},
		list: "/consolidation?status=discarded", listed: []string{"ACME", "Period 11 of 2026"}})

	runs := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, who, "/v1/consolidation-runs") {
			out = append(out, fmt.Sprintf("%v %v/%v %v", r["group_code"], r["fiscal_year"], r["period"], r["status"]))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /consolidation/new", page: "/consolidation", form: "/consolidation/new",
		wrong: map[string]string{"group_code": "ACME", "fiscal_year": "2026", "period": "13"}, field: "period", right: map[string]string{"period": "11"},
		read: runs, want: "ACME 2026/11 discarded,ACME 2026/11 final,ACME 2026/11 queued", done: "The run is started.", shown: []string{"ACME", "Period 11 of 2026"},
		list: "/consolidation?status=queued", listed: []string{"ACME", "Period 11 of 2026"}})
}

// approveThroughAPI approves the request pending on the object as each
// approver in turn, through the API, until none is pending: what the
// fixture's Approve does once the stack is built.
func approveThroughAPI(t *testing.T, s stack, object string, approvers ...pgtest.Actor) {
	t.Helper()
	for _, a := range approvers {
		pending := apiItems(t, s, a, "/v1/approval-requests?status=pending&object_id="+object)
		if len(pending) == 0 {
			return
		}
		apiSend(t, s, a, http.StatusOK, fmt.Sprintf("/v1/approval-requests/%v:approve", pending[0]["id"]), `{"comment": "Agreed with the ledger"}`,
			fmt.Sprintf(`"%v"`, pending[0]["version"]))
	}
}

// TestRoundTripsOfTaxReturns: the first quarter's return prepared from
// its draft (a button: its period is the draft's, its kind a choice),
// withdrawn with a reason (refused first without one), prepared again
// and approved, and recorded as filed (refused first for a filing date
// that is no date).
func TestRoundTripsOfTaxReturns(t *testing.T) {
	endToEnd(t)
	s := newTaxing(t, false)
	v := visiting(t, s.stack)
	who := s.ten.Human
	returns := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, who, "/v1/tax-registrations/"+s.registration.String()+"/returns") {
			out = append(out, fmt.Sprintf("%v %v %v", r["period_start"], r["kind"], r["status"]))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	draft := s.registrationPage() + "/draft?period_start=2026-01-01"
	prepare := "/tax/registrations/" + s.registration.String() + "/prepare"
	roundTrip(t, v, trip{route: "POST /tax/registrations/{id}/prepare", page: draft, form: prepare,
		read: returns, want: "2026-01-01 original prepared", done: "The return is prepared and waits for its approval.",
		shown: []string{"GSTHST", "2026-03-31"}, list: s.registrationPage(), listed: []string{"2026-01-01", "Prepared"}})

	latest := func(t *testing.T, status string) string {
		t.Helper()
		for _, r := range apiItems(t, s.stack, who, "/v1/tax-registrations/"+s.registration.String()+"/returns") {
			if r["status"] == status {
				return fmt.Sprint(r["id"])
			}
		}
		t.Fatalf("no return %s", status)
		return ""
	}
	first := latest(t, "prepared")
	page := "/tax/returns/" + first
	status := func(id string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return apiFields(t, s.stack, who, "/v1/tax-returns/"+id, "status")
		}
	}
	roundTrip(t, v, trip{route: "POST /tax/returns/{id}/withdraw", page: page, form: "tax-withdraw",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Sales of March posted late"},
		read: status(first), want: "status=withdrawn", done: "The return is withdrawn.", shown: []string{"Withdrawn"},
		list: s.registrationPage(), listed: []string{"2026-01-01", "Withdrawn"}})

	// Prepared again from the draft, the period's items released, and
	// approved by the tenant's approvers, so that it can be filed.
	again := formOf(t, v.in(t).get(draft), prepare).submit(v, nil)
	if again.status != http.StatusSeeOther {
		t.Fatalf("the return prepared again: got %d, want 303 (%s)", again.status, mainText(again))
	}
	second := latest(t, "prepared")
	approveThroughAPI(t, s.stack, second, s.f.Approver, s.f.Approver2)
	filedOn := daysFromNow(-1) // the authority's date is never after today
	roundTrip(t, v, trip{route: "POST /tax/returns/{id}/file", page: "/tax/returns/" + second, form: "tax-file",
		wrong: map[string]string{"confirmation_number": "CRA-0420-00042", "filed_on": "last Monday"}, field: "filed_on",
		right: map[string]string{"filed_on": filedOn},
		read: func(t *testing.T) string {
			t.Helper()
			_, body := apiRead(t, s.stack, who, "/v1/tax-returns/"+second)
			filing, _ := body["filing"].(map[string]any) // a return not filed has none
			return fmt.Sprintf("status=%v filing=%v %v", body["status"], filing["confirmation_number"], filing["filed_on"])
		},
		want: "status=filed filing=CRA-0420-00042 " + filedOn, done: "The return is recorded as filed.",
		shown: []string{"Filed", "CRA-0420-00042", filedOn}, list: s.registrationPage(), listed: []string{"2026-01-01", "Filed", "Withdrawn"}})
}
