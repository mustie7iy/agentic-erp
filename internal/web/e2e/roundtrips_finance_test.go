package e2e

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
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
