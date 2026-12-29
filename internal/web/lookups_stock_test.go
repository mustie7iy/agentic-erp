package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The pick lists of the Stock and supply screens (lookups_stock.go)
// against each screen's stub with the API's lookup: a person who holds
// the lookup's permissions, and not the read of the materials, the
// accounts or the units behind the lists, is offered each list and finds
// what was picked through it.

// stockLists answers the API's pick lists as the lookup stub does, the
// entries named in ids ("kind code") by their ids, and tells the lists
// asked for so far, each as "kind|company", sorted.
func stockLists(t *testing.T, ids map[string]uuid.UUID) (http.HandlerFunc, func() []string) {
	t.Helper()
	lists := newLookupStub(t)
	for kind, entries := range lists.lists {
		for i, e := range entries {
			if id, ok := ids[kind+" "+e.Code]; ok {
				entries[i].ID = gen.NewOptUUID(id)
			}
		}
	}
	var mu sync.Mutex
	var asked []string
	serve := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, strings.TrimPrefix(r.URL.Path, "/v1/lookups/")+"|"+r.URL.Query().Get("legal_entity_id"))
		mu.Unlock()
		lists.serve()(w, r)
	}
	return serve, func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Clone(asked)
		slices.Sort(out)
		asked = nil
		return out
	}
}

// offer serves the pick lists on a stub whose stack is built already.
func (st *stubbed) offer(t *testing.T, ids map[string]uuid.UUID) func() []string {
	t.Helper()
	serve, asked := stockLists(t, ids)
	st.mu.Lock()
	defer st.mu.Unlock()
	st.routes["GET /v1/lookups/"] = serve
	return asked
}

// picking are the permissions and the lookup's own.
func picking(permissions ...string) []string {
	return append(slices.Clone(permissions), lookupPermissions...)
}

// TestStockFiltersPickTheMaterial: the stock, the batches and the serial
// numbers are filtered by a material picked from the materials' list,
// found there by a person who may not read materials; a number that is
// no entry of the list is said so and nothing listed for it.
func TestStockFiltersPickTheMaterial(t *testing.T) {
	ss, b := newStockStub(t)
	ss.st.offer(t, map[string]uuid.UUID{"material M-100": ss.material})
	ss.perms.Store(picking(permReadStock))
	for path, id := range map[string]string{"/stock": "stock-material", "/stock/batches": "batches-material", "/stock/serial-numbers": "serials-material"} {
		r := b.get(path + "?material=m-100")
		status(t, path, r, http.StatusOK)
		wantPicks(t, path, r.body, map[string][]string{id: {`data-erp-pick="search"`, `hx-get="/lookups/material"`, `value="m-100"`}})
		if !ss.st.queried("material_id", ss.material.String()) {
			t.Errorf("%s: got no list asked for the material picked, want it by its id", path)
		}
		unlisted := b.get(path + "?material=NOPE")
		status(t, path+", a number not listed", unlisted, http.StatusUnprocessableEntity)
		holds(t, path+", a number not listed", unlisted.page(t).mainText(), "Choose an entry from the list.")
	}
}

// TestMovementPagesPick: the movements' list is filtered by a material
// picked and a reason chosen from the movement reasons, and a document's
// reversal chooses its reason from them, under the lookup's permissions.
func TestMovementPagesPick(t *testing.T) {
	t.Parallel()
	o := newMovementStub(t, picking(permReadStock, permMovementPost)...)
	serve, asked := stockLists(t, map[string]uuid.UUID{"material M-100": o.material})
	id := uuid.New()
	o.routes["GET /v1/lookups/"] = serve
	o.routes["GET /v1/material-documents"] = answer(200, `{"items":[]}`)
	o.routes["GET /v1/material-documents/"] = tagged(`"m1"`, movementDocJSON(t, id, "551", nil))
	_, b, _ := o.stack(t)
	r := b.get(ui.MovementsPath + "?material=M-100&reason=0010")
	status(t, "the list", r, http.StatusOK)
	wantPicks(t, "the list", r.body, map[string][]string{"movement-material": {`data-erp-pick="search"`}, "movement-reason": {`<select`, `data-erp-pick="list"`}})
	holds(t, "the list", r.body, `<option value="">All</option>`, `<option selected value="0010">0010 Damaged</option>`)
	if got := o.query("/v1/material-documents").Get("material_id"); got != o.material.String() {
		t.Errorf("the list: got the material %q asked, want the one picked", got)
	}
	if got, want := asked(), []string{"material|", "movement_reason|"}; !slices.Equal(got, want) {
		t.Errorf("the list: got the lists %v read, want %v", got, want)
	}
	status(t, "a number not listed", b.get(ui.MovementsPath+"?material=NOPE"), http.StatusUnprocessableEntity)
	doc := b.get(movementPath(id))
	status(t, "a document", doc, http.StatusOK)
	wantPicks(t, "a document", doc.body, map[string][]string{"movement-reverse-reason": {`<select`, `data-erp-pick="list"`}})
	holds(t, "a document", doc.body, "0020 Wrong count")
}

// TestCountPagesPick: the count documents are filtered by a material
// picked and a reason chosen, and a count's entry chooses each
// difference's reason from the movement reasons.
func TestCountPagesPick(t *testing.T) {
	t.Parallel()
	id, material := uuid.New(), uuid.New()
	serve, _ := stockLists(t, map[string]uuid.UUID{"material M-100": material})
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                            answer(200, meJSON(picking(permReadStock, permInvCountWrite)...)),
		"GET /v1/lookups/":                      serve,
		"GET /v1/physical-inventory-documents":  answer(200, `{"items":[]}`),
		"GET /v1/physical-inventory-documents/": tagged(`"3"`, invCountJSON(id, "counting", invCountItemJSON(1, "MA000001", ""), "")),
	}}
	_, b, _ := stubStack(t, st)
	r := b.get(ui.CountsPath + "?material=M-100&reason_code=0010")
	status(t, "the list", r, http.StatusOK)
	wantPicks(t, "the list", r.body, map[string][]string{"invcount-material": {`data-erp-pick="search"`}, "invcount-reason": {`<select`, `data-erp-pick="list"`}})
	if !st.queried("material_id", material.String()) {
		t.Error("the list: got no documents asked for the material picked, want them by its id")
	}
	unlisted := b.get(ui.CountsPath + "?material=NOPE")
	status(t, "a number not listed", unlisted, http.StatusOK) // the list says a filter's material on its field, as it always did
	holds(t, "a number not listed", unlisted.page(t).mainText(), "Choose an entry from the list.")
	doc := b.get(ui.CountPath(id.String()))
	status(t, "a count", doc, http.StatusOK)
	wantPicks(t, "a count", doc.body, map[string][]string{"invcount-reason-1": {`<select`, `data-erp-pick="list"`}})
	holds(t, "a count", doc.body, "0010 Damaged")
}

// TestMaterialListPicks: the materials are filtered by a number picked
// from the materials' list and a group chosen from the material groups;
// a number that is no entry of the list is said so and no material
// listed.
func TestMaterialListPicks(t *testing.T) {
	t.Parallel()
	me := uuid.New()
	st := materialStubs(t, me, uuid.New(), uuid.New(), uuid.New())
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(me, picking(materialPerms...)...))
	serve, _ := stockLists(t, nil)
	st.routes["GET /v1/lookups/"] = serve
	_, b, _ := stubStack(t, st)
	r := b.get("/materials?material=M-100&material_group=BOLTS")
	status(t, "the list", r, http.StatusOK)
	wantPicks(t, "the list", r.body, map[string][]string{"materials-number": {`data-erp-pick="search"`, `hx-get="/lookups/material"`},
		"materials-group": {`<select`, `data-erp-pick="list"`}})
	holds(t, "the list", r.body, `<option selected value="BOLTS">BOLTS Bolts</option>`, "Bolt M8")
	if !st.queried("number", "M-100") {
		t.Error("the list: got no materials asked by the number picked")
	}
	unlisted := b.get("/materials?material=NOPE")
	status(t, "a number not listed", unlisted, http.StatusUnprocessableEntity)
	holds(t, "a number not listed", unlisted.page(t).mainText(), "Choose an entry from the list.")
	if st.queried("number", "NOPE") {
		t.Error("a number not listed: got the materials asked for it, want nothing read")
	}
}

// TestValuationPagesPick: the valuations are filtered by a material
// picked; a new valuation's form searches the materials and chooses the
// class from the valuation classes of the plant's company, and values
// the material picked by its id under the lookup's permissions; a
// material that is no entry of the list is said so and nothing sent; a
// valuation's class is changed from the same list.
func TestValuationPagesPick(t *testing.T) {
	vs, b, token := newValuationStub(t)
	asked := vs.st.offer(t, map[string]uuid.UUID{"material M-100": vs.material})
	vs.perms.Store(picking(permValuationRead, permValuationWrite, permReadCompanies))
	plant := vs.plant.String()
	r := b.get("/valuations?material=M-100")
	status(t, "the list", r, http.StatusOK)
	wantPicks(t, "the list", r.body, map[string][]string{"valuations-material": {`data-erp-pick="search"`}})
	if !vs.queried("material_id", vs.material.String()) {
		t.Error("the list: got no valuations asked for the material picked")
	}
	wantPicks(t, "a plant to choose", b.get("/valuations/new").body, map[string][]string{"valuation-plant-material": {`data-erp-pick="search"`}})
	asked()
	form := b.get("/valuations/new?plant_id=" + plant)
	status(t, "the form", form, http.StatusOK)
	wantPicks(t, "the form", form.body, map[string][]string{"valuation-material": {`data-erp-pick="search"`, `hx-get="/lookups/material"`},
		"valuation-class": {`<select`, `data-erp-pick="list"`}})
	holds(t, "the form", form.body, "3000 Raw materials")
	if got, want := asked(), []string{"valuation_class|" + vs.company.String()}; !slices.Equal(got, want) {
		t.Errorf("the form: got the lists %v read, want %v", got, want)
	}
	good := url.Values{"plant_id": {plant}, "material": {"m-100"}, "valuation_class": {"3000"}, "price_control": {"standard"}, "price": {"12.5"}}
	status(t, "valued", valuationPost(b, token, good), http.StatusSeeOther)
	holds(t, "valued", vs.body("createMaterialValuation"), `"material_id":"`+vs.material.String()+`"`)
	writes := vs.writes.Load()
	good.Set("material", "NOPE")
	unlisted := valuationPost(b, token, good)
	status(t, "a material not listed", unlisted, http.StatusUnprocessableEntity)
	holds(t, "a material not listed", unlisted.page(t).mainText(), "Choose an entry from the list.")
	if vs.writes.Load() != writes {
		t.Error("a material not listed: got a write, want none")
	}
	doc := b.get("/valuations/" + vs.moving.String())
	status(t, "a valuation", doc, http.StatusOK)
	wantPicks(t, "a valuation", doc.body, map[string][]string{"valuation-class-value": {`<select`, `data-erp-pick="list"`}})
}

// TestMrpPlanPagesPick: the plans are filtered by a material picked; a
// new plan's form searches the materials and the accounts of the
// plant's company, which it carries, reads no material of its own, and
// creates the plan with what was picked, by id, under the lookup's
// permissions; an account that is no entry of the list is said so; a
// plan's change searches the accounts of the plan's company.
func TestMrpPlanPagesPick(t *testing.T) {
	t.Parallel()
	x := newMrpStub()
	st := mrpStubbed(t, x, picking(permMrpPlanRead, permMrpPlanWrite, permReadCompanies)...)
	serve, _ := stockLists(t, map[string]uuid.UUID{"material M-100": x.material, "account 100001": x.account})
	st.routes["GET /v1/lookups/"] = serve
	st.routes["GET /v1/materials"] = answer(500, problemJSON(500, "platform.internal")) // never read
	var sent sentCall
	st.routes["POST /v1/material-plans"] = receive(&sent, 201, mrpPlanJSON(t, x, nil))
	_, b, _ := stubStack(t, st)
	list := b.get("/planning/plans?material=M-100")
	status(t, "the list", list, http.StatusOK)
	wantPicks(t, "the list", list.body, map[string][]string{"mrp-plans-material": {`data-erp-pick="search"`}})
	if !st.queried("material_id", x.material.String()) {
		t.Error("the list: got no plans asked for the material picked")
	}
	status(t, "a number not listed", b.get("/planning/plans?material=NOPE"), http.StatusUnprocessableEntity)

	for name, path := range map[string]string{"the plant chosen": "/planning/plans/new?plant_id=" + x.plant.String(), "no plant chosen": "/planning/plans/new"} {
		form := b.get(path)
		status(t, name, form, http.StatusOK)
		wantPicks(t, name, form.body, map[string][]string{"mrp-plan-material": {`data-erp-pick="search"`, `hx-get="/lookups/material"`},
			"mrp-plan-account": {`data-erp-pick="search"`, `hx-get="/lookups/account"`, `legal_entity_id`}})
		holds(t, name, form.body, `<input name="legal_entity_id" type="hidden" value="`+x.company.String()+`">`)
	}
	change := url.Values{"material": {"M-100"}, "reorder_point": {"30"}, "account": {"100001"}, "plant_id": {x.plant.String()}}
	r := b.do(http.MethodPost, "/planning/plans/new", mrpPlanValues(t, b, "/planning/plans/new", change))
	if r.status != http.StatusSeeOther {
		t.Fatalf("created: got %d, want 303 to the plan's page", r.status)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(sent.body), &body); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"material_id": x.material.String(), "account_id": x.account.String()} {
		if body[k] != want {
			t.Errorf("createMaterialPlan %s: got %v, want %v", k, body[k], want)
		}
	}
	change.Set("account", "999999")
	unlisted := b.do(http.MethodPost, "/planning/plans/new", mrpPlanValues(t, b, "/planning/plans/new", change))
	status(t, "an account not listed", unlisted, http.StatusUnprocessableEntity)
	holds(t, "an account not listed", unlisted.page(t).mainText(), "Choose an entry from the list.")
	holds(t, "an account not listed", unlisted.body, `<input name="legal_entity_id" type="hidden" value="`+x.company.String()+`">`)

	edit := b.get(ui.MaterialPlanEditPath(x.plan.String()))
	status(t, "a plan's change", edit, http.StatusOK)
	wantPicks(t, "a plan's change", edit.body, map[string][]string{"mrp-plan-account": {`data-erp-pick="search"`}})
}

// TestMrpCompanyOf: the company a new plan's form offers the accounts
// of before a send read its plant: the chosen plant's, else the one
// every plant belongs to, else none.
func TestMrpCompanyOf(t *testing.T) {
	t.Parallel()
	a, b := gen.OrgUnit{ID: uuid.New(), LegalEntityID: uuid.New()}, gen.OrgUnit{ID: uuid.New(), LegalEntityID: uuid.New()}
	for name, tc := range map[string]struct {
		plants []gen.OrgUnit
		chosen string
		want   string
	}{
		"the plant chosen":        {[]gen.OrgUnit{a, b}, b.ID.String(), b.LegalEntityID.String()},
		"one company's plants":    {[]gen.OrgUnit{a, a}, "", a.LegalEntityID.String()},
		"several companies, none": {[]gen.OrgUnit{a, b}, "", ""},
		"no plant":                {nil, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := mrpCompanyOf(tc.plants, tc.chosen); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestMassChangeFormPicks: a mass change chooses its material group and
// its plant status from their lists.
func TestMassChangeFormPicks(t *testing.T) {
	ms, b, _ := newMassChangeStub(t, picking(massChangePerms...)...)
	asked := ms.st.offer(t, nil)
	r := b.get(ui.NewMassChangePath)
	status(t, "the form", r, http.StatusOK)
	wantPicks(t, "the form", r.body, map[string][]string{"mass-group": {`<select`, `data-erp-pick="list"`}, "mass-status": {`<select`, `data-erp-pick="list"`}})
	holds(t, "the form", r.body, "BOLTS Bolts", "NP Not for purchase")
	if got, want := asked(), []string{"material_group|", "plant_status|"}; !slices.Equal(got, want) {
		t.Errorf("the form: got the lists %v read, want %v", got, want)
	}
}

// TestOutboundShortfallReasonPicks: a delivery closed short chooses its
// reason from the shortfall reasons.
func TestOutboundShortfallReasonPicks(t *testing.T) {
	os, b, _ := newOutboundStub(t)
	os.st.offer(t, nil)
	os.perms.Store(picking(outboundPerms...))
	r := b.get(ui.OutboundDeliveriesPath + "/" + os.open.String())
	status(t, "a delivery", r, http.StatusOK)
	wantPicks(t, "a delivery", r.body, map[string][]string{"outbound-close-short-code": {`<select`, `data-erp-pick="list"`}})
	holds(t, "a delivery", r.body, "DMG Damaged", "OOS Out of stock")
}

// TestMaterialFormPicks: a material's form chooses its base unit, its
// group, its measures' units and each alternative unit from their
// lists, and reads no units of its own.
func TestMaterialFormPicks(t *testing.T) {
	t.Parallel()
	o := newMaterialFormStub(t, picking(materialWriters...)...)
	serve, asked := stockLists(t, nil)
	o.routes["GET /v1/lookups/"] = serve
	o.routes["GET /v1/units-of-measure"] = answer(500, problemJSON(500, "platform.internal")) // never read
	_, b, _ := stubStack(t, o.stubbed)
	r := b.get(ui.NewMaterialPath)
	status(t, "the form", r, http.StatusOK)
	wantPicks(t, "the form", r.body, map[string][]string{"materialform-base-unit": {`<select`, `data-erp-pick="list"`},
		"materialform-group": {`<select`, `data-erp-pick="list"`}, "line-1-" + ui.FieldMaterialFormUnitCode: {`<select`, `data-erp-pick="list"`}})
	holds(t, "the form", r.body, "KG Kilogram", "NUTS Nuts")
	if got, want := asked(), []string{"material_group|", "unit_of_measure|"}; !slices.Equal(got, want) {
		t.Errorf("the form: got the lists %v read, want %v", got, want)
	}
}
