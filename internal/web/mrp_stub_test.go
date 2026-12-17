package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// mrpPermissions are those of a planner who reads plants, materials,
// stock, accounts and requisitions, plans and starts runs.
var mrpPermissions = []string{permMrpPlanRead, permMrpPlanWrite, permMrpRunStart, permReadCompanies, permReadMaterials, permReadStock,
	permReadAccounts, permReadRequisitions}

// mrpBody is v as the API writes it.
func mrpBody(t *testing.T, v json.Marshaler) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// mrpStub are the ids the stubbed tenant's plan and runs name.
type mrpStub struct {
	plan, plant, company, material, account, other uuid.UUID
	run, queued, failed, requisition, replaced     uuid.UUID
	by                                             uuid.UUID
}

func newMrpStub() mrpStub {
	u := uuid.New
	return mrpStub{plan: u(), plant: u(), company: u(), material: u(), account: u(), other: u(), run: u(), queued: u(), failed: u(), requisition: u(),
		replaced: u(), by: u()}
}

// mrpPlanJSON is the hinge's plan at P100 by reorder point 30 EA, lot
// for lot, on account 150000, changed by change.
func mrpPlanJSON(t *testing.T, x mrpStub, change func(*gen.MaterialPlan)) string {
	t.Helper()
	at := time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)
	p := gen.MaterialPlan{ID: x.plan, Version: 3, CreatedAt: at, CreatedBy: x.by, UpdatedAt: at, PlantID: x.plant, PlantCode: "P100", PlantName: "Toronto",
		LegalEntityID: x.company, CompanyCode: "3000", MaterialID: x.material, MaterialNumber: "MA000009", MaterialDescription: "Hinge H30",
		MrpType: "reorder_point", ReorderPoint: gen.Quantity{Value: "30", Unit: "EA"}, LotSize: "lot_for_lot", PeriodLotDate: "first_requirement",
		AccountID: x.account, AccountNumber: "150000"}
	if change != nil {
		change(&p)
	}
	return mrpBody(t, &p)
}

// mrpRunJSON is a run of P100 in the status: completed, a line of the
// hinge that proposed a requisition of two lots and one of another
// material that proposed none, and a requisition replaced; failed, the
// problem; queued, nothing yet.
func mrpRunJSON(t *testing.T, x mrpStub, id uuid.UUID, status string, change func(*gen.MrpRun)) string {
	t.Helper()
	at := time.Date(2026, 11, 22, 8, 0, 0, 0, time.UTC)
	q := func(v string) gen.Quantity { return gen.Quantity{Value: v, Unit: "EA"} }
	r := gen.MrpRun{ID: id, Version: 2, CreatedAt: at, CreatedBy: x.by, UpdatedAt: at, PlantID: x.plant, PlantCode: "P100", PlantName: "Toronto",
		LegalEntityID: x.company, CompanyCode: "3000", Status: status, OperationID: uuid.New(), Lines: []gen.MrpRunLine{}, Replaced: []gen.MrpRunReplaced{}}
	if status == "completed" {
		r.RunDate, r.MaterialsPlanned, r.ProposalsCreated, r.ProposalsReplaced = gen.NewOptDate(at), gen.NewOptInt32(2), gen.NewOptInt32(1), gen.NewOptInt32(1)
		r.Lines = []gen.MrpRunLine{{MaterialID: x.material, MaterialNumber: "MA000009", MaterialDescription: "Hinge H30", ReorderPoint: q("30"),
			Demand: q("50"), Stock: q("20"), Receipts: q("0"), Shortage: q("60"), LotSize: "fixed", Proposed: q("60"), Lots: gen.NewOptInt32(2),
			RequisitionID: gen.NewOptUUID(x.requisition), RequisitionNumber: gen.NewOptString("0010000001"), OrderBy: gen.NewOptDate(at)},
			{MaterialID: x.other, MaterialNumber: "MA000010", MaterialDescription: "Bolt", ReorderPoint: q("0"), Demand: q("0"), Stock: q("5"),
				Receipts: q("0"), Shortage: q("0"), LotSize: "dynamic", Proposed: q("0")}}
		r.Replaced = []gen.MrpRunReplaced{{RequisitionID: x.replaced, RequisitionNumber: "0010000000", MaterialID: x.material, MaterialNumber: "MA000009"}}
	}
	if change != nil {
		change(&r)
	}
	return mrpBody(t, &r)
}

// mrpStubbed is the API of the tenant: plants P100 and P200, the hinge
// on the materials' first page, the plan, its stock, the plant's runs
// with a next page and their starter's name, and the run of each
// status.
func mrpStubbed(t *testing.T, x mrpStub, permissions ...string) *stubbed {
	t.Helper()
	runs := `{"items":[` + mrpRunJSON(t, x, x.run, "completed", nil) + `,` + mrpRunJSON(t, x, x.queued, "paused", nil) + `],"next_page_token":"r2"}`
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":         answer(200, meJSON(permissions...)),
		"GET /v1/org-units":  answer(200, `{"items":[`+orgUnitJSON(x.plant, x.company, "plant", "P100", "")+`,`+orgUnitJSON(uuid.New(), x.company, "plant", "P200", "")+`]}`),
		"GET /v1/org-units/": answer(200, orgUnitJSON(x.plant, x.company, "plant", "P100", "")),
		"GET /v1/materials":  answer(200, `{"items":[`+materialJSON(x.material, "MA000009", "Hinge H30")+`]}`),
		"GET /v1/accounts":   answer(200, `{"items":[`+reconciliationJSON(x.account, "150000", "none")+`,`+reconciliationJSON(x.other, "160000", "none")+`]}`),
		"GET /v1/material-plans": answer(200, `{"items":[`+mrpPlanJSON(t, x, nil)+`,`+mrpPlanJSON(t, x, func(p *gen.MaterialPlan) {
			p.ID, p.MrpType, p.LotSize, p.MaterialNumber = uuid.New(), "forecast", "dynamic", "MA000010"
			p.ReplenishmentLeadTimeDays = gen.NewOptInt32(12)
		})+`],"next_page_token":"p2"}`),
		"GET /v1/material-plans/": answer(200, mrpPlanJSON(t, x, nil)),
		"GET /v1/stock": answer(200, mrpBody(t, &gen.StockPage{Items: []gen.Stock{{MaterialID: x.material, PlantID: x.plant, StorageLocationID: uuid.New(),
			StorageLocationCode: "S100", StorageLocationName: "Main", LegalEntityID: x.company, Quantity: gen.Quantity{Value: "200", Unit: "EA"},
			QualityInspectionQuantity: gen.Quantity{Value: "0", Unit: "EA"}, BlockedQuantity: gen.Quantity{Value: "1.5", Unit: "EA"}}}})),
		"GET /v1/mrp-runs":                      answer(200, runs),
		"GET /v1/mrp-runs/" + x.run.String():    answer(200, mrpRunJSON(t, x, x.run, "completed", nil)),
		"GET /v1/mrp-runs/" + x.queued.String(): answer(200, mrpRunJSON(t, x, x.queued, "queued", nil)),
		"GET /v1/mrp-runs/" + x.failed.String(): answer(200, mrpRunJSON(t, x, x.failed, "failed", func(r *gen.MrpRun) {
			r.Error = gen.NewOptMrpRunError(gen.MrpRunError{Code: "mrp.too_many_lots", Detail: "Material MA000009 needs 120 lots."})
		})),
		"GET /v1/principal-names": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Avery","kind":"human"}]}`, x.by)),
	}}
}

// TestMrpPlansStubbed: the plans' list from a stub behind the real
// sign-in: a plant's and a material's plans with a next page, values the
// workspace does not know shown as they are, the new plan offered by its
// permission; a material found by its number alone, one no list holds
// said on its field and nothing read; a plan's page with its lot sizing,
// its stock and the plant's runs, the ways to change it and to plan the
// plant; a person who may only read is offered nothing.
func TestMrpPlansStubbed(t *testing.T) {
	t.Parallel()
	x := newMrpStub()
	st := mrpStubbed(t, x, mrpPermissions...)
	_, b, _ := stubStack(t, st)
	r := b.get("/planning/plans?plant_id=" + x.plant.String() + "&material=MA000009&page=p1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Material plans", "MA000009", "Hinge H30", "P100 Toronto", "3000", "Reorder point", "30 EA", "Lot for lot",
		"MA000010", "forecast", "dynamic", "12 days", "New material plan")
	if want := "/planning/plans?material=MA000009&page=p2&plant_id=" + x.plant.String(); nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	asked := st.queries[len(st.queries)-1]
	for name, want := range map[string]string{"plant_id": x.plant.String(), "material_id": x.material.String(), "page_token": "p1", "page_size": "25"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listMaterialPlans %s: got %q, want %q", name, got, want)
		}
	}
	if !strings.Contains(r.body, `href="/planning/plans/`+x.plan.String()+`"`) {
		t.Error("the list: got no link to the plan's page")
	}
	found := b.get("/planning/plans?material=MA000099")
	status(t, "a material found by its number", found, http.StatusOK)
	if got := st.queries[len(st.queries)-2].Get("number"); got != "MA000099" {
		t.Errorf("the material looked up: got %q, want MA000099", got)
	}

	plan := b.get(mrpPlanPath(x.plan) + "?done=changed")
	status(t, "the plan", plan, http.StatusOK)
	holds(t, "the plan", plan.page(t).mainText(), "Material plan", "MA000009", "Reorder point", "Lot for lot", "150000", "Replenishment lead time None",
		"Stock at the plant", "S100 Main", "200 EA", "1.5 EA", "Latest planning runs of the plant", "Completed", "Avery", "The material plan is changed.")
	for _, want := range []string{`href="` + ui.MaterialPlanEditPath(x.plan.String()) + `"`, `href="/planning/runs/new?plant_id=` + x.plant.String() + `"`,
		`href="/stock?material=MA000009&amp;plant_id=` + x.plant.String() + `"`, `href="/planning/runs?plant_id=` + x.plant.String() + `"`,
		`href="/planning/runs/` + x.run.String() + `"`} {
		if !strings.Contains(plan.body, want) {
			t.Errorf("the plan: got no %s", want)
		}
	}

	_, reader, _ := stubStack(t, mrpStubbed(t, x, permMrpPlanRead))
	rl := reader.get("/planning/plans")
	holds(t, "the list for a reader", rl.page(t).mainText(), "MA000009")
	rp := reader.get(mrpPlanPath(x.plan))
	for _, not := range []string{"New material plan", "/edit", "/planning/runs/new", "Stock at the plant"} {
		if strings.Contains(rl.body+rp.page(t).mainText()+rp.body, not) {
			t.Errorf("a person who may only read: got %q offered", not)
		}
	}
	// The stock's list finds the material by its number: a stock reader
	// without the materials' read sees the stock but no link to that list.
	_, stocker, _ := stubStack(t, mrpStubbed(t, x, permMrpPlanRead, permReadStock))
	sp := stocker.get(mrpPlanPath(x.plan))
	holds(t, "a stock reader's plan", sp.page(t).mainText(), "Stock at the plant")
	if strings.Contains(sp.body, `href="/stock?material=`) {
		t.Error("a stock reader without the materials' read: got the stock's list by the material's number offered, want none")
	}
}

// TestMrpPlansRefused: a material no list holds, a plant that is no id,
// a list or a plan refused, a plan not found, its stock and its runs
// refused in their places, and materials that cannot be listed.
func TestMrpPlansRefused(t *testing.T) {
	t.Parallel()
	x := newMrpStub()
	forbidden := answer(403, problemJSON(403, "identity.permission_missing"))
	for name, tc := range map[string]struct {
		routes map[string]http.HandlerFunc
		path   string
		status int
		says   string
	}{
		"material unknown":  {map[string]http.HandlerFunc{"GET /v1/materials": answer(200, `{"items":[]}`)}, "/planning/plans?material=X", 422, "No material has this number."},
		"materials refused": {map[string]http.HandlerFunc{"GET /v1/materials": forbidden}, "/planning/plans?material=X", 422, "You may not look this up"},
		"plant no id":       {nil, "/planning/plans?plant_id=x", 400, "A filter in the address is not valid."},
		"list refused":      {map[string]http.HandlerFunc{"GET /v1/material-plans": forbidden}, "/planning/plans", 403, "The material plans could not be shown"},
		"plan refused":      {map[string]http.HandlerFunc{"GET /v1/material-plans/": forbidden}, mrpPlanPath(x.plan), 403, "The material plan could not be shown"},
		"plan not found":    {map[string]http.HandlerFunc{"GET /v1/material-plans/": answer(404, problemJSON(404, "request.not_found"))}, mrpPlanPath(x.plan), 404, ""},
		"plan no id":        {nil, "/planning/plans/x", 404, ""},
		"stock refused":     {map[string]http.HandlerFunc{"GET /v1/stock": forbidden}, mrpPlanPath(x.plan), 200, "The stock could not be shown"},
		"runs refused":      {map[string]http.HandlerFunc{"GET /v1/mrp-runs": forbidden}, mrpPlanPath(x.plan), 200, "The planning runs could not be shown"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := mrpStubbed(t, x, mrpPermissions...)
			for k, h := range tc.routes {
				st.routes[k] = h
			}
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.says != "" {
				holds(t, name, r.page(t).mainText(), tc.says)
			}
		})
	}
}

// mrpPlanValues are the new plan's form as the page carries it, changed
// by change.
func mrpPlanValues(t *testing.T, b *browser, action string, change url.Values) url.Values {
	t.Helper()
	v := formValues(b.get(action).page(t).form(action))
	for k, vs := range change {
		v[k] = vs
	}
	return v
}

// TestMrpPlanFormStubbed: the new plan's form lists the plants and
// suggests the materials; sent, it looks the material, the plant's
// company and the account up and creates the plan with what was typed,
// a quantity in the person's decimals, and goes to its page; what is
// wrong is said on its field; the API's refusal on the form, as typed.
// A person who may not plan is answered 403 with no form, read or sent.
func TestMrpPlanFormStubbed(t *testing.T) {
	t.Parallel()
	x := newMrpStub()
	st := mrpStubbed(t, x, mrpPermissions...)
	var sent sentCall
	st.routes["POST /v1/material-plans"] = receive(&sent, 201, mrpPlanJSON(t, x, nil))
	_, b, _ := stubStack(t, st)
	form := b.get("/planning/plans/new?plant_id=" + x.plant.String())
	status(t, "the form", form, http.StatusOK)
	holds(t, "the form", form.page(t).mainText(), "New material plan", "Plant", "Material", "MRP type", "Lot sizing", "Account", "Save")
	if !strings.Contains(form.body, `value="MA000009"`) || !strings.Contains(form.body, `selected`) {
		t.Error("the form: got no material suggested or no plant chosen")
	}
	v := mrpPlanValues(t, b, "/planning/plans/new", url.Values{"material": {"MA000009"}, "reorder_point": {"30.5"}, "account": {"150000"},
		"lot_size": {"fixed"}, "fixed_lot_size": {"100"}, "replenishment_lead_time_days": {"7"}, "plant_id": {x.plant.String()}})
	r := b.do(http.MethodPost, "/planning/plans/new", v)
	if r.status != http.StatusSeeOther || r.location() != mrpPlanPath(x.plan)+"?done=created" {
		t.Fatalf("created: got %d to %q, want 303 to the plan's page", r.status, r.location())
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(sent.body), &body); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]any{"plant_id": x.plant.String(), "material_id": x.material.String(), "account_id": x.account.String(),
		"mrp_type": "reorder_point", "reorder_point": "30.5", "lot_size": "fixed", "fixed_lot_size": "100", "period_lot_date": "first_requirement",
		"replenishment_lead_time_days": float64(7)} {
		if body[k] != want {
			t.Errorf("createMaterialPlan %s: got %v, want %v", k, body[k], want)
		}
	}
	if _, has := body["minimum_lot_size"]; has || sent.key != v.Get("idempotency_key") {
		t.Errorf("createMaterialPlan: got %s with key %q, want no minimum lot size and the form's key", sent.body, sent.key)
	}

	wrong := b.do(http.MethodPost, "/planning/plans/new", mrpPlanValues(t, b, "/planning/plans/new", url.Values{"plant_id": {""}, "material": {""},
		"reorder_point": {"1,000"}, "account": {""}, "maximum_lot_size": {"-1"}, "replenishment_lead_time_days": {"1000"}, "mrp_type": {""}}))
	status(t, "a form with what is wrong", wrong, http.StatusUnprocessableEntity)
	holds(t, "a form with what is wrong", wrong.page(t).mainText(), "Choose a plant.", "Enter the material's number.", "Enter zero or more",
		"Enter the account's number.", "Enter a whole number of days from 1 to 999.", "Choose one.")

	st.routes["POST /v1/material-plans"] = answer(409, problemJSON(409, "mrp.material_plan_exists"))
	refused := b.do(http.MethodPost, "/planning/plans/new", mrpPlanValues(t, b, "/planning/plans/new", url.Values{"material": {"MA000009"},
		"reorder_point": {"30"}, "account": {"150000"}, "plant_id": {x.plant.String()}}))
	status(t, "refused", refused, http.StatusConflict)
	holds(t, "refused", refused.page(t).mainText(), "The material is already planned at this plant.")
	if !strings.Contains(refused.body, `value="150000"`) {
		t.Error("refused: got the account typed lost")
	}

	_, barred, token := stubStack(t, mrpStubbed(t, x, permMrpPlanRead))
	for _, r := range []response{barred.get("/planning/plans/new"), barred.do(http.MethodPost, "/planning/plans/new", url.Values{"csrf_token": {token},
		"idempotency_key": {uuid.NewString()}}), barred.get(ui.MaterialPlanEditPath(x.plan.String()))} {
		status(t, "barred", r, http.StatusForbidden)
		holds(t, "barred", r.page(t).mainText(), "You may not plan materials.")
		if strings.Contains(r.body, `id="mrp-plan-form"`) {
			t.Error("barred: got the form")
		}
	}
}

// TestMrpPlanLookups: what the new plan's form cannot look up is said on
// its field, and nothing is created.
func TestMrpPlanLookups(t *testing.T) {
	t.Parallel()
	x := newMrpStub()
	forbidden := answer(403, problemJSON(403, "identity.permission_missing"))
	for name, tc := range map[string]struct {
		routes      map[string]http.HandlerFunc
		permissions []string
		change      url.Values
		says        string
	}{
		"material unknown": {map[string]http.HandlerFunc{"GET /v1/materials": answer(200, `{"items":[]}`)}, nil, nil, "No material has this number."},
		"plant unknown": {map[string]http.HandlerFunc{"GET /v1/org-units/": answer(404, problemJSON(404, "request.not_found"))}, nil, nil,
			"Choose a plant."},
		"plant refused":    {map[string]http.HandlerFunc{"GET /v1/org-units/": forbidden}, nil, nil, "You may not look this up"},
		"account unknown":  {nil, nil, url.Values{"account": {"999999"}}, "The plant's company has no account of this number."},
		"accounts refused": {nil, []string{permMrpPlanWrite, permReadCompanies, permReadMaterials}, nil, "You may not look this up"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			perms := mrpPermissions
			if tc.permissions != nil {
				perms = tc.permissions
			}
			st := mrpStubbed(t, x, perms...)
			for k, h := range tc.routes {
				st.routes[k] = h
			}
			st.routes["POST /v1/material-plans"] = answer(500, problemJSON(500, "platform.internal")) // never called
			_, b, _ := stubStack(t, st)
			change := url.Values{"material": {"MA000009"}, "reorder_point": {"30"}, "account": {"150000"}, "plant_id": {x.plant.String()}}
			for k, vs := range tc.change {
				change[k] = vs
			}
			r := b.do(http.MethodPost, "/planning/plans/new", mrpPlanValues(t, b, "/planning/plans/new", change))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.says)
		})
	}
}

// TestMrpPlanEditStubbed: the change's form shows the plan as it is;
// sent unchanged, it says so and sends nothing; changed, only what
// differs is patched at the version read, a quantity left empty and the
// lead time removed, another account looked up; refused, the form says
// why as typed.
func TestMrpPlanEditStubbed(t *testing.T) {
	t.Parallel()
	x := newMrpStub()
	st := mrpStubbed(t, x, mrpPermissions...)
	st.routes["GET /v1/material-plans/"] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"3"`)
		answer(200, mrpPlanJSON(t, x, func(p *gen.MaterialPlan) {
			p.LotSize, p.PeriodLotDate = "weekly", "period_start"
			p.RoundingValue, p.ReplenishmentLeadTimeDays = gen.NewOptQuantity(gen.Quantity{Value: "5", Unit: "EA"}), gen.NewOptInt32(7)
		}))(w, r)
	}
	var sent sentCall
	st.routes["PATCH /v1/material-plans/"] = receive(&sent, 200, mrpPlanJSON(t, x, nil))
	_, b, _ := stubStack(t, st)
	holds(t, "a plan by period", b.get(mrpPlanPath(x.plan)).page(t).mainText(), "Weekly lots", "Rounding value 5 EA", "Start of the period", "7 days")
	edit := ui.MaterialPlanEditPath(x.plan.String())
	form := b.get(edit)
	status(t, "the change's form", form, http.StatusOK)
	holds(t, "the change's form", form.page(t).mainText(), "Change the material plan", "MA000009", "P100 Toronto")
	for _, want := range []string{`value="30"`, `value="5"`, `value="7"`, `value="150000"`, `list="mrp-accounts"`, `value="160000"`} {
		if !strings.Contains(form.body, want) {
			t.Errorf("the change's form: got no %s", want)
		}
	}
	same := b.do(http.MethodPost, edit, mrpPlanValues(t, b, edit, nil))
	status(t, "unchanged", same, http.StatusUnprocessableEntity)
	holds(t, "unchanged", same.page(t).mainText(), "Nothing was changed")
	if sent.body != "" {
		t.Errorf("unchanged: got %s sent", sent.body)
	}

	r := b.do(http.MethodPost, edit, mrpPlanValues(t, b, edit, url.Values{"reorder_point": {"40"}, "rounding_value": {""}, "maximum_lot_size": {"90"},
		"replenishment_lead_time_days": {""}, "account": {"160000"}}))
	if r.status != http.StatusSeeOther || r.location() != mrpPlanPath(x.plan)+"?done=changed" {
		t.Fatalf("changed: got %d to %q, want 303 to the plan's page", r.status, r.location())
	}
	var patch map[string]any
	if err := json.Unmarshal([]byte(sent.body), &patch); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"reorder_point": "40", "rounding_value": nil, "maximum_lot_size": "90", "replenishment_lead_time_days": nil,
		"account_id": x.other.String()}
	if len(patch) != len(want) || sent.ifMatch != `"3"` {
		t.Errorf("the patch: got %s at %s, want only %v at \"3\"", sent.body, sent.ifMatch, want)
	}
	for k, v := range want {
		if got, has := patch[k]; !has || got != v {
			t.Errorf("the patch's %s: got %v, want %v", k, got, v)
		}
	}
	lead := b.do(http.MethodPost, edit, mrpPlanValues(t, b, edit, url.Values{"replenishment_lead_time_days": {"9"}}))
	if lead.status != http.StatusSeeOther || !strings.Contains(sent.body, `"replenishment_lead_time_days":9`) {
		t.Errorf("a lead time changed: got %d sending %s", lead.status, sent.body)
	}

	st.routes["PATCH /v1/material-plans/"] = answer(412, problemJSON(412, "request.version_mismatch"))
	refused := b.do(http.MethodPost, edit, mrpPlanValues(t, b, edit, url.Values{"reorder_point": {"41"}}))
	status(t, "refused", refused, http.StatusPreconditionFailed)
	holds(t, "refused", refused.page(t).mainText(), "The plan was changed meanwhile.")
	if !strings.Contains(refused.body, `value="41"`) {
		t.Error("refused: got what was typed lost")
	}
	wrong := b.do(http.MethodPost, edit, mrpPlanValues(t, b, edit, url.Values{"account": {"999999"}}))
	status(t, "an account no chart holds", wrong, http.StatusUnprocessableEntity)
}

// TestMrpRunsStubbed: the runs' list by status and plant with a next
// page; a completed run's lines with their requisitions linked and the
// requisitions it replaced; a failed run's problem in the person's
// words; a queued run asks for its status, answered 204 while it waits
// and with the way back to its page once it has ended.
func TestMrpRunsStubbed(t *testing.T) {
	t.Parallel()
	x := newMrpStub()
	st := mrpStubbed(t, x, mrpPermissions...)
	_, b, _ := stubStack(t, st)
	r := b.get("/planning/runs?status=completed&plant_id=" + x.plant.String() + "&page=r1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Planning runs", "Completed", "P100 Toronto", "Avery", "paused", "Start a planning run")
	if want := "/planning/runs?page=r2&plant_id=" + x.plant.String() + "&status=completed"; nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	asked := st.queries[len(st.queries)-2]
	for name, want := range map[string]string{"plant_id": x.plant.String(), "status": "completed", "page_token": "r1", "order_by": "created_at desc"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listMrpRuns %s: got %q, want %q", name, got, want)
		}
	}

	done := b.get(mrpRunPath(x.run) + "?done=started")
	status(t, "a completed run", done, http.StatusOK)
	holds(t, "a completed run", done.page(t).mainText(), "Planning run", "Completed", "MA000009", "Hinge H30", "60", "Fixed lot size", "0010000001",
		"MA000010", "dynamic", "Earlier proposals cancelled", "0010000000", "The planning run is started.", "Not counted")
	for _, want := range []string{`href="/purchasing/requisitions/` + x.requisition.String() + `"`, `href="/purchasing/requisitions/` + x.replaced.String() + `"`} {
		if !strings.Contains(done.body, want) {
			t.Errorf("a completed run: got no %s", want)
		}
	}
	failed := b.get(mrpRunPath(x.failed))
	holds(t, "a failed run", failed.page(t).mainText(), "The planning run failed", "more than 100 lots", "mrp.too_many_lots")

	queued := b.get(mrpRunPath(x.queued))
	holds(t, "a queued run", queued.page(t).mainText(), "Waiting to be carried out", "updates on its own")
	if !strings.Contains(queued.body, `hx-get="/planning/runs/`+x.queued.String()+`?part=status"`) {
		t.Error("a queued run: got no poll of its status")
	}
	wait := b.get(mrpRunPath(x.queued)+"?part=status", "HX-Request", "true")
	if wait.status != http.StatusNoContent || wait.header.Get("HX-Redirect") != "" {
		t.Errorf("polled while queued: got %d, HX-Redirect %q, want 204 and none", wait.status, wait.header.Get("HX-Redirect"))
	}
	ended := b.get(mrpRunPath(x.run)+"?part=status", "HX-Request", "true")
	if ended.status != http.StatusOK || ended.header.Get("HX-Redirect") != mrpRunPath(x.run) {
		t.Errorf("polled once ended: got %d, HX-Redirect %q, want its page", ended.status, ended.header.Get("HX-Redirect"))
	}

	_, reader, _ := stubStack(t, mrpStubbed(t, x, permMrpPlanRead))
	rr := reader.get(mrpRunPath(x.run))
	holds(t, "a run for a person who may not read requisitions", rr.page(t).mainText(), "0010000001")
	if strings.Contains(rr.body, "/purchasing/requisitions/") || strings.Contains(reader.get("/planning/runs").body, "/planning/runs/new") {
		t.Error("a person who may only read plans: got a requisition linked or a run offered")
	}
}

// TestMrpRunStartStubbed: the form of a run of the plant the address
// names starts it with the S&OP plan as asked and goes to the run's
// page; no plant chosen is said on its field; the API's refusal on the
// form; an Operation without the run goes to the list. A person who may
// not start runs is answered 403 with no form.
func TestMrpRunStartStubbed(t *testing.T) {
	t.Parallel()
	x := newMrpStub()
	st := mrpStubbed(t, x, mrpPermissions...)
	var sent sentCall
	st.routes["POST /v1/mrp-runs"] = receive(&sent, 202, operationJSON(uuid.New(), "mrp.run", "queued", `"/v1/mrp-runs/`+x.queued.String()+`"`, ""))
	_, b, token := stubStack(t, st)
	form := b.get("/planning/runs/new?plant_id=" + x.plant.String())
	status(t, "the form", form, http.StatusOK)
	holds(t, "the form", form.page(t).mainText(), "Start a planning run", "Count the approved S&OP plan as demand")
	key := field(form.page(t).form("/planning/runs/new"), "idempotency_key")
	r := b.do(http.MethodPost, "/planning/runs/new", url.Values{"csrf_token": {token}, "idempotency_key": {key}, "plant_id": {x.plant.String()},
		"sop_plan_demand": {"true"}})
	if r.status != http.StatusSeeOther || r.location() != mrpRunPath(x.queued)+"?done=started" {
		t.Fatalf("started: got %d to %q, want 303 to the run's page", r.status, r.location())
	}
	if want := fmt.Sprintf(`{"plant_id":%q,"sop_plan_demand":true}`, x.plant); sent.body != want || sent.key != key {
		t.Errorf("startMrpRun: got %s with %q, want %s with the form's key", sent.body, sent.key, want)
	}
	none := b.do(http.MethodPost, "/planning/runs/new", url.Values{"csrf_token": {token}, "idempotency_key": {key}})
	status(t, "no plant", none, http.StatusUnprocessableEntity)
	holds(t, "no plant", none.page(t).mainText(), "Choose a plant.")

	st.routes["POST /v1/mrp-runs"] = answer(202, operationJSON(uuid.New(), "mrp.run", "queued", `null`, ""))
	lost := b.do(http.MethodPost, "/planning/runs/new", url.Values{"csrf_token": {token}, "idempotency_key": {key}, "plant_id": {x.plant.String()}})
	if lost.location() != "/planning/runs" {
		t.Errorf("an Operation without its run: got to %q, want the list", lost.location())
	}
	st.routes["POST /v1/mrp-runs"] = answer(409, problemJSON(409, "mrp.run_in_progress"))
	refused := b.do(http.MethodPost, "/planning/runs/new", url.Values{"csrf_token": {token}, "idempotency_key": {key}, "plant_id": {x.plant.String()},
		"sop_plan_demand": {"true"}})
	status(t, "refused", refused, http.StatusConflict)
	holds(t, "refused", refused.page(t).mainText(), "A run of this plant is already waiting.")
	if !strings.Contains(refused.body, "checked") {
		t.Error("refused: got the S&OP plan asked for lost")
	}

	_, barred, bt := stubStack(t, mrpStubbed(t, x, permMrpPlanRead))
	for _, r := range []response{barred.get("/planning/runs/new"), barred.do(http.MethodPost, "/planning/runs/new", url.Values{"csrf_token": {bt},
		"idempotency_key": {uuid.NewString()}})} {
		status(t, "barred", r, http.StatusForbidden)
		holds(t, "barred", r.page(t).mainText(), "You may not start planning runs.")
	}
}

// TestMrpUnavailable: an API that cannot answer, limits the rate or
// fails makes each page unavailable, never a half page; its 401 signs
// the person in again; a run refused is said on a page of its own, one
// it does not know is not found; a form that is not the page's is
// refused.
func TestMrpUnavailable(t *testing.T) {
	t.Parallel()
	x := newMrpStub()
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	challenge := answer(401, problemJSON(401, "identity.unauthenticated"))
	edit := ui.MaterialPlanEditPath(x.plan.String())
	for name, tc := range map[string]struct {
		route, method, path string
		status              int
	}{
		"plans: who am I":    {"GET /v1/me", http.MethodGet, "/planning/plans", http.StatusSeeOther},
		"plans":              {"GET /v1/material-plans", http.MethodGet, "/planning/plans", http.StatusServiceUnavailable},
		"plan":               {"GET /v1/material-plans/", http.MethodGet, mrpPlanPath(x.plan), http.StatusServiceUnavailable},
		"plan: stock":        {"GET /v1/stock", http.MethodGet, mrpPlanPath(x.plan), http.StatusServiceUnavailable},
		"plan: runs":         {"GET /v1/mrp-runs", http.MethodGet, mrpPlanPath(x.plan), http.StatusServiceUnavailable},
		"plan: who am I":     {"GET /v1/me", http.MethodGet, mrpPlanPath(x.plan), http.StatusSeeOther},
		"new: who am I":      {"GET /v1/me", http.MethodGet, "/planning/plans/new", http.StatusSeeOther},
		"create: who am I":   {"GET /v1/me", http.MethodPost, "/planning/plans/new", http.StatusSeeOther},
		"create":             {"POST /v1/material-plans", http.MethodPost, "/planning/plans/new", http.StatusServiceUnavailable},
		"edit: who am I":     {"GET /v1/me", http.MethodGet, edit, http.StatusSeeOther},
		"edit: plan":         {"GET /v1/material-plans/", http.MethodGet, edit, http.StatusServiceUnavailable},
		"save: who am I":     {"GET /v1/me", http.MethodPost, edit, http.StatusSeeOther},
		"save: plan":         {"GET /v1/material-plans/", http.MethodPost, edit, http.StatusServiceUnavailable},
		"save":               {"PATCH /v1/material-plans/", http.MethodPost, edit, http.StatusServiceUnavailable},
		"runs: who am I":     {"GET /v1/me", http.MethodGet, "/planning/runs", http.StatusSeeOther},
		"runs":               {"GET /v1/mrp-runs", http.MethodGet, "/planning/runs", http.StatusServiceUnavailable},
		"run: who am I":      {"GET /v1/me", http.MethodGet, mrpRunPath(x.run), http.StatusSeeOther},
		"run":                {"GET /v1/mrp-runs/", http.MethodGet, mrpRunPath(x.run), http.StatusServiceUnavailable},
		"run form: who am I": {"GET /v1/me", http.MethodGet, "/planning/runs/new", http.StatusSeeOther},
		"start: who am I":    {"GET /v1/me", http.MethodPost, "/planning/runs/new", http.StatusSeeOther},
		"start":              {"POST /v1/mrp-runs", http.MethodPost, "/planning/runs/new", http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := mrpStubbed(t, x, mrpPermissions...)
			st.routes["POST /v1/material-plans"] = answer(201, mrpPlanJSON(t, x, nil))
			st.routes["PATCH /v1/material-plans/"] = answer(200, mrpPlanJSON(t, x, nil))
			delete(st.routes, "GET /v1/mrp-runs/"+x.run.String())
			st.routes["GET /v1/mrp-runs/"] = answer(200, mrpRunJSON(t, x, x.run, "completed", nil))
			st.routes[tc.route] = unavailable
			if strings.HasSuffix(name, "who am I") {
				st.routes[tc.route] = challenge
			}
			_, b, token := stubStack(t, st)
			var r response
			if tc.method == http.MethodGet {
				r = b.get(tc.path)
			} else {
				r = b.do(tc.method, tc.path, url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()},
					"plant_id": {x.plant.String()}, "material": {"MA000009"}, "mrp_type": {"reorder_point"}, "reorder_point": {"31"},
					"lot_size": {"lot_for_lot"}, "period_lot_date": {"first_requirement"}, "account": {"150000"}})
			}
			if r.status != tc.status {
				t.Errorf("got %d, want %d", r.status, tc.status)
			}
		})
	}
	for name, tc := range map[string]struct {
		route, path string
		status      int
	}{
		"run refused":   {"GET /v1/mrp-runs/", mrpRunPath(x.run), http.StatusForbidden},
		"run not found": {"GET /v1/mrp-runs/", mrpRunPath(x.run), http.StatusNotFound},
		"run no id":     {"", "/planning/runs/x", http.StatusNotFound},
		"edit no id":    {"", "/planning/plans/x/edit", http.StatusNotFound},
		"runs refused":  {"GET /v1/mrp-runs", "/planning/runs", http.StatusForbidden},
		"runs plant":    {"", "/planning/runs?plant_id=x", http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := mrpStubbed(t, x, mrpPermissions...)
			delete(st.routes, "GET /v1/mrp-runs/"+x.run.String())
			if tc.route != "" {
				st.routes[tc.route] = answer(tc.status, problemJSON(tc.status, "identity.permission_missing"))
			}
			_, b, _ := stubStack(t, st)
			status(t, name, b.get(tc.path), tc.status)
		})
	}
	_, b, token := stubStack(t, mrpStubbed(t, x, mrpPermissions...))
	for _, path := range []string{edit, "/planning/plans/new", "/planning/runs/new"} {
		status(t, "a form without its key at "+path, b.do(http.MethodPost, path, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	}
	status(t, "a change without its version", b.do(http.MethodPost, edit, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}),
		http.StatusBadRequest)
	status(t, "a change of no id", b.do(http.MethodPost, "/planning/plans/x/edit", url.Values{"csrf_token": {token}}), http.StatusNotFound)
}
