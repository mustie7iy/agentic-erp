package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// mrpComponents are the lane mrp's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func mrpComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"MrpPlans":                mrpPlans(true),
		"mrp plans plain":         mrpPlansPage(MrpPlanList{}),
		"mrp plans invalid":       mrpPlansPage(MrpPlanList{Invalid: true}),
		"mrp plans refused":       mrpPlansPage(MrpPlanList{Refusal: &r}),
		"mrp plans unknown":       mrpPlansPage(MrpPlanList{Material: "M9", MaterialError: i18n.MrpMaterialUnknown}),
		"MrpPlan":                 MrpPlan(signedIn(), mrpPlanDoc(true)),
		"mrp plan plain":          mrpPlanDocument(mrpPlanDoc(false)),
		"mrp plan refused":        mrpPlanDocument(MrpPlanDoc{StockRefusal: &r, RunsRefusal: &r}),
		"MrpPlanFormPage":         MrpPlanFormPage(signedIn(), mrpFormSample(true)),
		"mrp plan form new":       mrpPlanFormPage(mrpFormSample(false)),
		"mrp plan form unchanged": mrpPlanFormPage(MrpPlanForm{Edit: true, Unchanged: true}),
		"mrp plan form barred":    mrpPlanFormPage(MrpPlanForm{Barred: true}),
		"MrpRuns":                 MrpRuns(signedIn(), mrpRunList(true)),
		"mrp runs plain":          mrpRunsPage(MrpRunList{}),
		"mrp runs invalid":        mrpRunsPage(MrpRunList{Invalid: true}),
		"mrp runs refused":        mrpRunsPage(MrpRunList{Refusal: &r}),
		"MrpRun":                  MrpRun(signedIn(), mrpRunDoc(true)),
		"mrp run queued":          mrpRunDocument(mrpRunDoc(false)),
		"MrpRunStatus":            MrpRunStatus(mrpRunDoc(false)),
		"MrpRunFormPage":          MrpRunFormPage(signedIn(), mrpRunFormOf(true)),
		"mrp run form plain":      mrpRunFormPage(mrpRunFormOf(false)),
		"mrp run form barred":     mrpRunFormPage(MrpRunForm{Barred: true}),
	}
}

// mrpPlans is the plans' list: with every filter, a plan of each kind
// and a next page, or none of them.
func mrpPlans(full bool) templ.Component {
	l := MrpPlanList{}
	if full {
		days := int32(5)
		l = MrpPlanList{Plants: []Option{{Value: "p1", Text: "P100 Toronto", Selected: true}}, Material: "MA000009",
			Materials: []Option{{Value: "MA000009", Text: "MA000009 Hinge"}}, More: MaterialPlansPath + "?page=t2", New: NewMaterialPlanPath,
			Rows: []MrpPlanRow{{Path: MaterialPlanPath("1"), Material: "MA000009", Description: "Hinge H30", Plant: "P100 Toronto", Company: "3000",
				Type: Label{Key: i18n.MrpTypeReorder, Raw: "reorder_point"}, LotSize: Label{Key: i18n.MrpLotForLot, Raw: "lot_for_lot"},
				Reorder: MrpQuantity{Value: "30", Unit: "EA"}, LeadTime: &days},
				{Path: MaterialPlanPath("2"), Material: "MA000010", Type: Label{Raw: "forecast"}, LotSize: Label{Raw: "dynamic"}}}}
	}
	return MrpPlans(signedIn(), l)
}

// mrpPlanDoc is a plan: by period, with every quantity, its stock and
// its runs and every way on, just changed; or one without any.
func mrpPlanDoc(full bool) MrpPlanDoc {
	d := MrpPlanDoc{Material: "MA000009", Description: "Hinge H30", Plant: "P100 Toronto", Company: "3000",
		Type: Label{Key: i18n.MrpTypeReorder, Raw: "reorder_point"}, LotSize: Label{Key: i18n.MrpLotForLot, Raw: "lot_for_lot"},
		Reorder: MrpQuantity{Value: "30", Unit: "EA"}, Account: "150000", Created: day, Updated: day, RunsPath: PlanningRunsPath + "?plant_id=p1",
		StockHidden: true}
	if full {
		days := int32(7)
		q := MrpQuantity{Value: "10", Unit: "EA"}
		d.LotSize, d.Period, d.LotDate = Label{Key: i18n.MrpLotWeekly, Raw: "weekly"}, true, Label{Key: i18n.MrpLotDateStart, Raw: "period_start"}
		tolerance := int32(4)
		d.FixedLot, d.MaxStock, d.MinLot, d.MaxLot, d.Rounding, d.LeadTime, d.PushOut = q, q, q, q, q, &days, &tolerance
		d.StockHidden, d.StockPath = false, StockFor("MA000009", "p1")
		d.Stock = []MrpStockRow{{Location: "S100 Main", Unrestricted: MrpQuantity{Value: "200", Unit: "EA"}, QI: MrpQuantity{Value: "0", Unit: "EA"},
			Blocked: MrpQuantity{Value: "1.5", Unit: "EA"}}}
		d.Runs = mrpRunList(true).Rows
		d.Edit, d.Run, d.Done = MaterialPlanEditPath("1"), NewPlanningRunFor("p1"), i18n.MrpDoneChanged
	}
	return d
}

// mrpPlanFormOf is the form: a change refused, with what is wrong with
// each of its fields and an MRP type the workspace does not know; or a
// new plan's.
func mrpFormSample(edit bool) MrpPlanForm {
	f := MrpPlanForm{Action: NewMaterialPlanPath, Back: MaterialPlansPath, CSRF: "c", Key: "k",
		Values:    map[string]string{FieldMrpType: "reorder_point", FieldMrpLotSize: "lot_for_lot", FieldMrpLotDate: "first_requirement"},
		Plants:    []Option{{Value: "p1", Text: "P100 Toronto"}},
		Materials: []Option{{Value: "MA000009", Text: "MA000009 Hinge"}}}
	if edit {
		r := refusal()
		f = MrpPlanForm{Edit: true, Action: MaterialPlanEditPath("1"), Back: MaterialPlanPath("1"), CSRF: "c", Key: "k", ETag: `"3"`, Material: "MA000009",
			Plant: "P100 Toronto", Accounts: []Option{{Value: "150000", Text: "150000 Inventory"}}, Refusal: &r,
			Values: map[string]string{FieldMrpType: "forecast", FieldMrpReorder: "-1", FieldMrpLotSize: "fixed", FieldMrpLotDate: "first_requirement",
				FieldMrpAccount: "999999", FieldMrpLeadTime: "0"},
			Errors: map[string]i18n.Key{FieldMrpReorder: i18n.MrpQuantityInvalid, FieldMrpAccount: i18n.MrpAccountUnknown,
				FieldMrpLeadTime: i18n.MrpLeadTimeInvalid}}
	}
	return f
}

// mrpRunList is the runs' list: a run of each status with a next page
// and the way to start one, or none.
func mrpRunList(full bool) MrpRunList {
	if !full {
		return MrpRunList{}
	}
	n := int32(3)
	return MrpRunList{Tabs: []StatusTab{{Label: i18n.MrpRunsAll, Path: PlanningRunsPath, Current: true}}, Plants: []Option{{Value: "p1", Text: "P100 Toronto"}},
		More: PlanningRunsPath + "?page=t2", New: NewPlanningRunPath,
		Rows: []MrpRunRow{{Path: PlanningRunPath("r1"), Plant: "P100 Toronto", Company: "3000", Status: Label{Key: i18n.MrpStatusCompleted, Raw: "completed"},
			RunDate: &day, Planned: &n, Proposed: &n, Started: day, By: Name{Text: "Avery"}},
			{Path: PlanningRunPath("r2"), Plant: "P100 Toronto", Status: Label{Raw: "paused"}, Started: day, By: Name{Text: "Planner", Agent: true}}}}
}

// mrpRunDoc is a run: completed by an S&OP plan with a failure, a line
// with its requisition linked and one not, and a replaced requisition; or
// one queued.
func mrpRunDoc(done bool) MrpRunDoc {
	d := MrpRunDoc{ID: "r1", Plant: "P100 Toronto", Company: "3000", Status: Label{Key: i18n.MrpStatusQueued, Raw: "queued"}, Queued: true, Started: day,
		By: Name{Text: "Avery"}, SopDemand: true}
	if done {
		r := refusal()
		n, lots := int32(2), int32(4)
		d.Status, d.Queued, d.RunDate, d.Planned, d.Proposed, d.Replacements, d.SopPlan = Label{Key: i18n.MrpStatusCompleted, Raw: "completed"}, false,
			&day, &n, &n, &n, &n
		d.Error, d.Done = &r, i18n.MrpDoneStarted
		d.Lines = []MrpRunLine{{Material: "MA000009", Description: "Hinge H30", Unit: "EA", Reorder: "30", Demand: "50", Stock: "20", Receipts: "0",
			Shortage: "60", Proposed: "60", LotSize: Label{Key: i18n.MrpLotFixed, Raw: "fixed"}, Lots: &lots, OrderBy: &day, Requisition: "0010000001",
			RequisitionPath: RequisitionPath("q1"), PushOut: &n},
			{Material: "MA000010", Unit: "KG", Reorder: "0", Demand: "0", Stock: "5", Receipts: "0", Shortage: "0", Proposed: "0", LotSize: Label{Raw: "dynamic"}}}
		item := int32(10)
		d.Reschedules = []MrpReschedule{{Material: "MA000009", Action: Label{Key: i18n.MrpReschedForward, Raw: "bring_forward"},
			Kind: Label{Key: i18n.MrpReschedOrder, Raw: "purchase_order"}, Number: "4500000017", Path: PurchaseOrderPath("o1"), Item: &item,
			Open: MrpQuantity{Value: "30", Unit: "EA"}, Present: day.AddDate(0, 0, 14), Proposed: day.AddDate(0, 0, 7),
			Requirement: Label{Key: i18n.MrpNeedSales, Raw: "sales_order"}},
			{Material: "MA000009", Action: Label{Raw: "cancel"}, Kind: Label{Key: i18n.MrpLineRequisition, Raw: "requisition"}, Number: "0010000007",
				Open: MrpQuantity{Value: "5", Unit: "EA"}, Present: day, Proposed: day, Requirement: Label{Raw: "forecast"}}}
		d.Replaced = []MrpReplaced{{Requisition: "0010000000", Path: RequisitionPath("q0"), Material: "MA000009"}, {Requisition: "0010000002", Material: "MA000010"}}
	}
	return d
}

// mrpRunFormOf is the run's form: refused, the plant not chosen and the
// S&OP plan asked for; or plain.
func mrpRunFormOf(refused bool) MrpRunForm {
	f := MrpRunForm{CSRF: "c", Key: "k", Plants: []Option{{Value: "p1", Text: "P100 Toronto", Selected: true}}}
	if refused {
		r := refusal()
		f.Refusal, f.PlantError, f.SopDemand = &r, i18n.MrpPlantNeeded, true
	}
	return f
}

// TestMrpPaths: the paths the lane builds besides the scaffold's.
func TestMrpPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"plans of a plant": {MaterialPlansFor(url.Values{FieldPlant: {"p1"}}), "/planning/plans?plant_id=p1"},
		"runs of a plant":  {PlanningRunsFor(url.Values{FieldPlant: {"p1"}}), "/planning/runs?plant_id=p1"},
		"every run":        {PlanningRunsFor(url.Values{FieldPlant: {""}}), "/planning/runs"},
		"run a plant":      {NewPlanningRunFor("p 1"), "/planning/runs/new?plant_id=p+1"},
		"a run's status":   {MrpRunStatusPath("r1"), "/planning/runs/r1?part=status"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// TestMrpForms: each form posts to its action the fields it names, the
// token and a key, a change the plan's version as If-Match.
func TestMrpForms(t *testing.T) {
	plan := " mrp_type reorder_point lot_size fixed_lot_size maximum_stock_level minimum_lot_size maximum_lot_size rounding_value period_lot_date" +
		" account replenishment_lead_time_days push_out_tolerance_days"
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"new plan":    {mrpPlanFormPage(mrpFormSample(false)), NewMaterialPlanPath, "csrf_token idempotency_key plant_id material" + plan},
		"plan change": {mrpPlanFormPage(mrpFormSample(true)), MaterialPlanEditPath("1"), "csrf_token if_match idempotency_key" + plan},
		"run":         {mrpRunFormPage(mrpRunFormOf(false)), NewPlanningRunPath, "csrf_token idempotency_key plant_id sop_plan_demand"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
		})
	}
}

// TestMrpPages: what each page says and links to in its states.
func TestMrpPages(t *testing.T) {
	for name, tc := range map[string]struct {
		page     templ.Component
		has, not []string
	}{
		"plan with everything": {mrpPlanDocument(mrpPlanDoc(true)), []string{`href="/planning/plans/1/edit"`, `href="/planning/runs/new?plant_id=p1"`,
			`href="/stock?material=MA000009&amp;plant_id=p1"`, `href="/planning/runs/r1"`, "Weekly lots", "Start of the period", "7 days", "S100 Main",
			"Push-out tolerance", "4 days"}, nil},
		"plan without": {mrpPlanDocument(mrpPlanDoc(false)), []string{"Lot for lot", "None", `href="/planning/runs?plant_id=p1"`},
			[]string{"/edit", "/planning/runs/new", "Stock at the plant", "Period lot needed by", "Fixed lot size"}},
		"run done": {mrpRunDocument(mrpRunDoc(true)), []string{`href="/purchasing/requisitions/q1"`, `href="/purchasing/requisitions/q0"`, "0010000002",
			"Version 2", "Materials planned", "Rescheduling proposals", `href="/purchasing/orders/o1"`, "4500000017", "Bring forward", "Sales orders",
			"0010000007", "cancel", "forecast", "These proposals inform only", "2 days"}, []string{"hx-get", "updates on its own", "<form"}},
		"run queued": {mrpRunDocument(mrpRunDoc(false)), []string{`hx-get="/planning/runs/r1?part=status"`, "every 2s", "updates on its own",
			"Asked for; the company had fixed no plan"}, []string{"<table", "Rescheduling proposals"}},
		"run not by plan": {mrpRunDocument(MrpRunDoc{ID: "r3"}), []string{"Not counted", "This run proposes no rescheduling."},
			[]string{"These proposals inform only"}},
		"plans refused material": {mrpPlansPage(MrpPlanList{Material: "M9", MaterialError: i18n.MrpMaterialUnknown}).Filters,
			[]string{"No material has this number."}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.page)
			for _, want := range tc.has {
				if !strings.Contains(got, want) {
					t.Errorf("got it without %q", want)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("got %q on it, want it absent", not)
				}
			}
		})
	}
}
