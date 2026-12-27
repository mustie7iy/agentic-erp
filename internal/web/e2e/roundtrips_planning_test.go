package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// The round trips of the stock module's planning forms (PO 2026-12-16,
// ADR-0052 As built 2026-12-16): a material planned at a plant and its
// plan changed, a planning run of the plant started; a sales and
// operations review started, its consensus changed, a draft submitted and
// another fixed. Each form a person types into is sent wrong once and
// then right; a decision with nothing to type (a button) has no wrong
// input, and its ledger row waives the refusal.

// TestRoundTripsOfMaterialPlans: the hinge planned at the plant with a
// push-out tolerance of 7 days (a create, refused first without its
// account), the bracket's reorder point changed and a tolerance given
// (an edit at its version, refused first for a tolerance of no days),
// and a run of the plant started with the S&OP plan's demand (refused
// first without its plant).
func TestRoundTripsOfMaterialPlans(t *testing.T) {
	endToEnd(t)
	s := newPlanning(t)
	v := visiting(t, s.stack)
	plans := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, p := range apiItems(t, s.stack, s.ten.Human, "/v1/material-plans?plant_id="+s.plant.String()) {
			q, _ := p["reorder_point"].(map[string]any) // a reorder point plan has its point
			out = append(out, fmt.Sprintf("%v %v %v %v v%v tolerance %v", p["material_number"], p["mrp_type"], q["value"], p["account_number"],
				p["version"], p["push_out_tolerance_days"]))
		}
		return strings.Join(out, ", ")
	}
	roundTrip(t, v, trip{route: "POST /planning/plans/new", page: "/planning/plans/new?plant_id=" + s.plant.String(), form: "mrp-plan-form",
		wrong: map[string]string{"material": s.unplanned, "reorder_point": "12.5", "account": "", "push_out_tolerance_days": "7"}, field: "account",
		right: map[string]string{"account": "150000"},
		read:  plans, want: s.bracket + " reorder_point 30 150000 v1 tolerance <nil>, " + s.unplanned + " reorder_point 12.5 150000 v1 tolerance 7",
		done:  "The material plan is saved.",
		shown: []string{s.unplanned, "12.5", "150000", "7 days"}, list: "/planning/plans", listed: []string{s.unplanned, "12.5"}})

	plan := "/planning/plans/" + s.plan.String()
	roundTrip(t, v, trip{route: "POST /planning/plans/{id}/edit", page: plan + "/edit", form: "mrp-plan-form",
		wrong: map[string]string{"reorder_point": "40", "push_out_tolerance_days": "0"}, field: "push_out_tolerance_days",
		right: map[string]string{"push_out_tolerance_days": "5"},
		read:  plans, want: s.bracket + " reorder_point 40 150000 v2 tolerance 5, " + s.unplanned + " reorder_point 12.5 150000 v1 tolerance 7",
		done: "The material plan is changed.", detail: plan,
		shown: []string{"40", "5 days"}, list: "/planning/plans", listed: []string{s.bracket, "40"}})

	runs := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, s.ten.Human, "/v1/mrp-runs?plant_id="+s.plant.String()) {
			out = append(out, fmt.Sprintf("%v sop=%v", r["plant_code"], r["sop_plan_demand"]))
		}
		return strings.Join(out, ", ")
	}
	roundTrip(t, v, trip{route: "POST /planning/runs/new", page: "/planning/runs/new", form: "mrp-run-form",
		wrong: map[string]string{"plant_id": "", "sop_plan_demand": "true"}, field: "plant_id", right: map[string]string{"plant_id": s.plant.String()},
		read: runs, want: "P100 sop=false, P100 sop=true", done: "The planning run is started.",
		shown: []string{"P100"}, list: "/planning/runs", listed: []string{"P100"}})
}

// sopPlans are the company's S&OP plans as the API holds them, in the
// order it lists them: "status v<version>: consensus" of each, its lines'
// consensus by line.
func sopPlans(t *testing.T, s sop) string {
	t.Helper()
	var out []string
	for _, p := range apiItems(t, s.stack, s.ten.Human, "/v1/sop-plans?legal_entity_id="+s.f.DE.String()) {
		code, body := apiRead(t, s.stack, s.ten.Human, fmt.Sprint("/v1/sop-plans/", p["id"]))
		if code != 200 {
			return fmt.Sprintf("status=%d", code)
		}
		lines, _ := body["lines"].([]any) // a plan has its lines
		var c []string
		for _, l := range lines {
			q, _ := l.(map[string]any)["consensus"].(map[string]any)
			c = append(c, fmt.Sprint(q["value"]))
		}
		out = append(out, fmt.Sprintf("%v v%v: %s", body["status"], body["version"], strings.Join(c, " ")))
	}
	return strings.Join(out, "; ")
}

// TestRoundTripsOfSop: a review of three months started (refused first
// for a horizon of thirteen), the draft's first consensus changed (an
// edit at its version, refused first for a quantity that is no number)
// and submitted, fixed at once as the company needs no approval, and the
// new review fixed (buttons).
func TestRoundTripsOfSop(t *testing.T) {
	endToEnd(t)
	s := newSop(t)
	v := visiting(t, s.stack)
	held := func(t *testing.T) string { t.Helper(); return sopPlans(t, s) }
	roundTrip(t, v, trip{route: "POST /planning/sop/new", page: "/planning/sop/new", form: "sop-form",
		wrong: map[string]string{"legal_entity_id": s.f.DE.String(), "months": "13"}, field: "months", right: map[string]string{"months": "3"},
		read: held, want: "draft v1: 0 0; draft v1: 0 0 0", done: "The review was started",
		shown: []string{"FASTENERS"}, list: "/planning/sop", listed: []string{"2000"}})
	draft := strings.TrimPrefix(s.draft, "/planning/sop/")
	var created string
	for _, p := range apiItems(t, s.stack, s.ten.Human, "/v1/sop-plans?legal_entity_id="+s.f.DE.String()) {
		if p["id"] != draft {
			created = fmt.Sprint(p["id"])
		}
	}

	code, body := apiRead(t, s.stack, s.ten.Human, "/v1/sop-plans/"+draft)
	if code != 200 {
		t.Fatalf("the draft: got %d, want 200", code)
	}
	lines, _ := body["lines"].([]any) // a plan has its lines
	if len(lines) == 0 {
		t.Fatalf("the draft: got no lines (%v), want its consensus lines", body)
	}
	line, _ := lines[0].(map[string]any) // a line is an object
	first := "consensus:" + fmt.Sprint(line["key"])
	roundTrip(t, v, trip{route: "POST /planning/sop/{id}/edit", page: s.draft + "/edit", form: "sop-edit-form",
		wrong: map[string]string{first: "lots"}, field: first, right: map[string]string{first: "120.5"},
		read: held, want: "draft v2: 120.5 0; draft v1: 0 0 0", done: "The consensus was saved.", detail: s.draft,
		shown: []string{"120.5"}, list: "/planning/sop", listed: []string{"2000"}})
	roundTrip(t, v, trip{route: "POST /planning/sop/{id}/submit", page: s.draft, form: "sop-submit",
		read: held, want: "fixed v3: 120.5 0; draft v1: 0 0 0", done: "The plan was fixed as the company's consensus.",
		shown: []string{"120.5"}, list: "/planning/sop?status=fixed", listed: []string{"2000"}})
	roundTrip(t, v, trip{route: "POST /planning/sop/{id}/fix", page: "/planning/sop/" + created, form: "sop-fix",
		read: held, want: "fixed v3: 120.5 0; fixed v2: 0 0 0", done: "The plan was fixed as the company's consensus.",
		shown: []string{"FASTENERS"}, list: "/planning/sop?status=fixed", listed: []string{"2000"}})
}
