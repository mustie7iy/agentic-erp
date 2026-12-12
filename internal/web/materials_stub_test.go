package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// materialPerms are every permission the materials' pages hide by, with
// those of the plants' choice and the approvals.
var materialPerms = []string{permReadMaterials, permMaterialWrite, permMaterialApprove, permReadStock, permValuationRead, permValuationWrite,
	permMrpPlanRead, permReadCompanies, permReadApprovals}

// materialMeJSON is the signed-in person with the id and permissions.
func materialMeJSON(id uuid.UUID, permissions ...string) string {
	return fmt.Sprintf(`{"id":%q,"tenant_id":%q,"kind":"human","display_name":"x","email":null,"all_companies":true,"legal_entity_ids":[],
		"permissions":[%s],"barred_permissions":[],"autonomy_level":null}`, id, uuid.NewString(), quoted(permissions))
}

// materialMasterJSON is a trading good kept at the plant: active with a
// change waiting, at a status that blocks sales, with an alternative unit
// and its measures.
func materialMasterJSON(id, plant uuid.UUID) *gen.Material {
	return &gen.Material{ID: id, Version: 3, CreatedAt: stubDay, CreatedBy: uuid.New(), UpdatedAt: stubDay, Number: "MA1", LegalEntityID: uuid.New(),
		CompanyCode: "2000", Description: "Bolt M8", DescriptionLanguage: "en", DefaultLanguage: "en",
		Descriptions: []gen.MaterialDescription{{Language: "en", Description: "Bolt M8"}, {Language: "fr", Description: "Boulon M8"}}, BaseUnit: "EA",
		BaseUnitName: "Each", BaseUnitMeasures: gen.MaterialUnitMeasures{Gtin: gen.NewOptString("4006381333931"), GrossWeight: gen.NewOptString("0.12"),
			WeightUnit: gen.NewOptString("KG")}, MaterialType: "trading_good", MaterialGroup: "BOLTS", Status: "active",
		PendingChangeID: gen.NewOptUUID(uuid.New()), PendingChangeNumber: gen.NewOptString("MC00000002"),
		Plants: []gen.MaterialPlant{{PlantID: plant, PlantCode: "P100", PlantName: "Main plant", LegalEntityID: uuid.New(), CompanyCode: "2000",
			StorageLocations: []gen.MaterialStorageLocation{{StorageLocationID: uuid.New(), Code: "SL01", Name: "Main store"}},
			Status: gen.NewOptMaterialPlantStatus(gen.MaterialPlantStatus{Code: "Z1", Description: "Phase-out", ValidFrom: gen.NewOptDate(stubDay),
				Blocks: []string{"sales", "teleport"}}), PlannedDeliveryDays: gen.NewOptInt32(5), ReceiptsToQualityInspection: true}},
		AlternativeUnits: []gen.MaterialUnit{{Unit: "BOX", UnitName: "Box", Numerator: 20, Denominator: 1, Measures: gen.MaterialUnitMeasures{
			Length: gen.NewOptString("0.3"), Height: gen.NewOptString("0.2"), DimensionUnit: gen.NewOptString("M")}}}}
}

// materialChangeJSON is a creation of the material asked for by the
// person, waiting with a similar material to confirm no duplicate of.
func materialChangeJSON(id, material, by uuid.UUID, status string) *gen.MaterialChange {
	return &gen.MaterialChange{ID: id, Version: 2, CreatedAt: stubDay, CreatedBy: by, UpdatedAt: stubDay, UpdatedBy: gen.NewOptUUID(by), Number: "MC00000002",
		Kind: "create", MaterialID: material, MaterialNumber: "MA1", MaterialDescription: "Bolt M8", Status: status, Reason: "New supplier part",
		Requested: gen.MaterialChangeRequested{Description: gen.NewOptString("Bolt M8"), DescriptionLanguage: gen.NewOptString("en"),
			BaseUnit: gen.NewOptString("EA"), MaterialType: gen.NewOptString("trading_good"), MaterialGroup: gen.NewOptString("BOLTS"),
			Status: gen.NewOptString("active"), BatchManaged: gen.NewOptBool(false), SerialManaged: gen.NewOptBool(true),
			Descriptions:     []gen.MaterialDescription{{Language: "fr", Description: "Boulon M8"}},
			BaseUnitMeasures: gen.NewOptMaterialMeasures(gen.MaterialMeasures{Gtin: gen.NewOptString("4006381333931")}),
			Plants: []gen.MaterialChangePlant{{PlantID: uuid.New(), PlantCode: "P100", LegalEntityID: uuid.New(), CompanyCode: "2000",
				StorageLocations: []gen.MaterialStorageLocation{{StorageLocationID: uuid.New(), Code: "SL01", Name: "Main store"}}, Status: gen.NewOptString("Z1"),
				PlannedDeliveryDays: gen.NewOptInt32(3)}},
			AlternativeUnits: []gen.MaterialUnitInput{{Unit: "BOX", Numerator: 20, Denominator: 1}}},
		PossibleDuplicates: []gen.MaterialDuplicate{{MaterialID: uuid.New(), Number: "MA3", Description: "Bolt M8 zinc", Reason: "similar_description",
			Score: 72, MatchedDescription: "Bolt M8 zinc"}}, DuplicateConfirmationRequired: true, WorkflowRequestID: gen.NewOptUUID(uuid.New()), RequestedBy: by}
}

// materialStubs are the API's answers to the materials' pages.
func materialStubs(t *testing.T, me uuid.UUID, id, plant, change uuid.UUID) *stubbed {
	t.Helper()
	list := gen.MaterialPage{Items: []gen.Material{*materialMasterJSON(id, plant), {ID: uuid.New(), Version: 1, CreatedAt: stubDay, UpdatedAt: stubDay, Number: "MA2", Description: "Kit", BaseUnit: "EA",
		MaterialType: "kit", MaterialGroup: "KITS", Status: "frozen", Descriptions: []gen.MaterialDescription{}, Plants: []gen.MaterialPlant{},
		AlternativeUnits: []gen.MaterialUnit{}}}, NextPageToken: gen.NewOptString("p2")}
	stock := gen.StockPage{Items: []gen.Stock{{MaterialID: id, MaterialNumber: "MA1", PlantID: plant, PlantCode: "P100", PlantName: "Main plant",
		StorageLocationCode: "SL01", StorageLocationName: "Main store", CompanyCode: "2000", Quantity: gen.Quantity{Value: "40", Unit: "EA"},
		QualityInspectionQuantity: gen.Quantity{Value: "2", Unit: "EA"}, BlockedQuantity: gen.Quantity{Value: "0", Unit: "EA"}}}, NextPageToken: gen.NewOptString("s2")}
	valuations := gen.MaterialValuationPage{Items: []gen.MaterialValuation{{ID: uuid.New(), Version: 1, CreatedAt: stubDay, CreatedBy: me, UpdatedAt: stubDay,
		MaterialID: id, PlantID: plant, PlantCode: "P100", PlantName: "Main plant", CompanyCode: "2000", ValuationClass: "3000", PriceControl: "moving_average",
		Price: eur("1.50"), PriceUnit: 1, Quantity: gen.Quantity{Value: "40", Unit: "EA"}, Value: eur("60.00")}}}
	plans := gen.MaterialPlanPage{Items: []gen.MaterialPlan{{ID: uuid.New(), Version: 1, CreatedAt: stubDay, CreatedBy: me, UpdatedAt: stubDay, PlantID: plant,
		PlantCode: "P100", PlantName: "Main plant", CompanyCode: "2000", MaterialID: id, MrpType: "reorder_point", ReorderPoint: gen.Quantity{Value: "10", Unit: "EA"},
		LotSize: "lot_for_lot"}}}
	changes := gen.MaterialChangePage{Items: []gen.MaterialChange{*materialChangeJSON(change, id, me, "pending")}, NextPageToken: gen.NewOptString("c2")}
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                                  answer(200, materialMeJSON(me, materialPerms...)),
		"GET /v1/org-units":                           answer(200, fmt.Sprintf(`{"items":[{"id":%q,"legal_entity_id":%q,"kind":"plant","code":"P100","name":"Main plant","status":"active","version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z"}]}`, plant, uuid.New(), me)),
		"GET /v1/materials":                           answerOf(t, &list),
		"GET /v1/materials/" + id.String():            answerOf(t, materialMasterJSON(id, plant)),
		"GET /v1/stock":                               answerOf(t, &stock),
		"GET /v1/material-valuations":                 answerOf(t, &valuations),
		"GET /v1/material-plans":                      answerOf(t, &plans),
		"GET /v1/material-changes":                    answerOf(t, &changes),
		"GET /v1/material-changes/" + change.String(): answerOf(t, materialChangeJSON(change, id, me, "pending")),
		"GET /v1/principal-names":                     answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Avery Stone","kind":"human"}]}`, me)),
		"POST /v1/material-changes/":                  answerOf(t, materialChangeJSON(change, id, me, "pending")),
	}}
}

// TestMaterialListStubbed: the list sends every filter to the API, shows a
// material with its waiting change and values it does not know as they
// are, offers the next page, the changes and the new material's form, and
// refuses a filter of no valid form before the API; a refusal is said in
// the table's place.
func TestMaterialListStubbed(t *testing.T) {
	t.Parallel()
	me, id, plant, change := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := materialStubs(t, me, id, plant, change)
	s, b, _ := stubStack(t, st)
	defer func() {
		if t.Failed() {
			t.Log(s.logs.String())
		}
	}()
	q := url.Values{ui.FieldStatus: {"active"}, ui.FieldPlant: {plant.String()}, ui.FieldMaterialType: {"trading_good"}, ui.FieldMaterialGroup: {"BOLTS"},
		ui.FieldMaterial: {"MA1"}, ui.FieldMaterialGtin: {"4006381333931"}, ui.FieldPage: {"p1"}}
	l := b.get(ui.MaterialsFor(q)).page(t)
	holds(t, "the list", l.mainText(), "Materials", "MA1 Bolt M8 Trading good BOLTS EA P100 Active A change waits for approval", "MA2 Kit kit KITS EA – frozen",
		"New material", "Material changes")
	sent := st.asked("gtin")
	for k, want := range map[string]string{"status": "active", "plant_id": plant.String(), "material_type": "trading_good", "material_group": "BOLTS",
		"number": "MA1", "page_token": "p1", "order_by": "number"} {
		if got := sent.Get(k); got != want {
			t.Errorf("the list's query %s: got %q, want %q", k, got, want)
		}
	}
	links := linksOf(l)
	for _, want := range []string{materialPath(id), ui.NewMaterialPath, ui.MaterialChangesPath, ui.MaterialsFor(with(q, ui.FieldPage, "p2"))} {
		if !links[want] {
			t.Errorf("link %q: not on the list", want)
		}
	}
	st.routes["GET /v1/materials"] = answer(400, problemJSON(400, "config.not_bootstrapped"))
	r := b.get(ui.MaterialsPath)
	status(t, "refused", r, http.StatusBadRequest)
	holds(t, "refused", r.page(t).mainText(), "The materials could not be read", "Materials are not set up for this tenant yet")
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(me, permReadMaterials))
	st.routes["GET /v1/materials"] = answer(200, `{"items":[]}`)
	reader := b.get(ui.MaterialsPath).page(t).mainText()
	holds(t, "a reader", reader, "No material matches.")
	for _, absent := range []string{"New material", "Every plant"} {
		if strings.Contains(reader, absent) {
			t.Errorf("a reader: the list holds %q", absent)
		}
	}
}

// TestMaterialPageStubbed: a material's page shows its plants with their
// ways on, its descriptions, its units and its waiting change; each part
// reads its own list narrowed to the material with a page more; a reader
// without the parts' permissions is offered none and reads only the
// material; a part's refusal is said in its place, the material's on a
// page of its own.
func TestMaterialPageStubbed(t *testing.T) {
	t.Parallel()
	me, id, plant, change := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := materialStubs(t, me, id, plant, change)
	_, b, _ := stubStack(t, st)
	p := b.get(materialPath(id)).page(t)
	holds(t, "the material", p.mainText(), "Material MA1 Active", "Bolt M8", "Trading good", "EA Each", "Change MC00000002 waits for approval",
		"P100 Main plant 2000 SL01 Main store Z1 Phase-out from", "Blocks sales teleport", "en Bolt M8", "fr Boulon M8")
	links := linksOf(p)
	for _, want := range []string{ui.MaterialEditPath(id.String()), ui.StockFor("MA1", plant.String()), ui.MovementsFor("MA1", plant.String()),
		ui.NewValuationFor("MA1", plant.String()), ui.MaterialTabPath(id.String(), ui.MaterialTabStock), ui.MaterialTabPath(id.String(), ui.MaterialTabChanges)} {
		if !links[want] {
			t.Errorf("link %q: not on the material's page", want)
		}
	}
	more := nextPageOf(b.get(ui.MaterialPartPath(id.String(), url.Values{ui.FieldMaterialTab: {ui.MaterialTabStock}, ui.FieldPage: {"t1"}})).page(t), 0)
	if got := st.asked("material_id"); got.Get("material_id") != id.String() || got.Get("page_token") != "t1" {
		t.Errorf("a part's query: got %v, want the material at page t1", got)
	}
	if want := ui.MaterialPartPath(id.String(), url.Values{ui.FieldMaterialTab: {ui.MaterialTabStock}, ui.FieldPage: {"s2"}}); more != want {
		t.Errorf("the stock's next page: got %q, want %q", more, want)
	}

	st.routes["GET /v1/stock"] = answer(403, problemJSON(403, "identity.permission_missing"))
	holds(t, "the stock refused", b.get(ui.MaterialTabPath(id.String(), ui.MaterialTabStock)).page(t).mainText(),
		"This part of the material could not be read")

	st.routes["GET /v1/me"] = answer(200, materialMeJSON(me, permReadMaterials))
	asked := len(st.queries)
	reader := b.get(ui.MaterialTabPath(id.String(), ui.MaterialTabStock)).page(t)
	holds(t, "a reader", reader.mainText(), "P100 Main plant")
	for _, absent := range []string{ui.MaterialEditPath(id.String()), ui.MaterialTabPath(id.String(), ui.MaterialTabStock),
		ui.MaterialTabPath(id.String(), ui.MaterialTabValuation), ui.StockFor("MA1", plant.String())} {
		if linksOf(reader)[absent] {
			t.Errorf("a reader: the page links to %q", absent)
		}
	}
	if got := len(st.queries) - asked; got != 2 { // who the person is, the material
		t.Errorf("a reader: %d calls, want 2", got)
	}
}

// TestMaterialChangesStubbed: the changes' list asks for the waiting ones
// first, every status on its tab and the kind chosen, with who asked by
// name; a change's page shows what it asks for, its possible duplicates
// and the way to its approval request, and offers its requester the
// confirmation, which is sent with the change's ETag and comes back done,
// or refused with the API's reason and the page drawn again.
func TestMaterialChangesStubbed(t *testing.T) {
	t.Parallel()
	me, id, plant, change := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := materialStubs(t, me, id, plant, change)
	_, b, token := stubStack(t, st)
	l := b.get(ui.MaterialChangesPath).page(t)
	holds(t, "the list", l.mainText(), "Material changes", "MC00000002 Bolt M8 MA1 Creation Waiting for approval Duplicate check open New supplier part Avery Stone")
	if got := st.asked("order_by"); got.Get("status") != "pending" || got.Get("order_by") != "created_at desc" {
		t.Errorf("the list's query: got %v, want the waiting ones, the latest first", got)
	}
	b.get(ui.MaterialChangesFor(url.Values{ui.FieldStatus: {ui.MaterialChangeAll}, ui.FieldMaterialKind: {"create"}}))
	if got := st.asked("kind"); got.Has("status") || got.Get("kind") != "create" {
		t.Errorf("every status: got %v, want no status and the kind", got)
	}
	b.get(ui.MaterialChangesFor(url.Values{ui.FieldStatus: {"applied"}}))
	if got := st.asked("order_by"); got.Get("status") != "applied" {
		t.Errorf("applied: got %v", got)
	}
	r := b.get(ui.MaterialChangesFor(url.Values{ui.FieldMaterialKind: {strings.Repeat("k", 21)}}))
	status(t, "a kind too long", r, http.StatusBadRequest)

	path := materialChangePath(change)
	holds(t, "the change saved", b.get(path+"?done=saved").page(t).mainText(), "The material was saved as this change")
	p := b.get(path + "?done=confirmed").page(t)
	holds(t, "the change", p.mainText(), "Material change MC00000002 Waiting for approval", "Avery Stone", "The new material was confirmed no duplicate.",
		"Confirm it is no duplicate", "Description Bolt M8", "Serial numbers Yes", "fr Boulon M8", "P100 2000 SL01 Main store Z1", "EA Base unit 4006381333931",
		"BOX 20 base units for 1", "MA3 Bolt M8 zinc Similar description 72 % Bolt M8 zinc", "Open the approval request")
	form := p.form(ui.MaterialChangeConfirmPath(change.String()))
	if form == nil {
		t.Fatal("the confirmation: not offered to its requester")
	}
	v := url.Values{"csrf_token": {token}, "if_match": {field(form, "if_match")}, "idempotency_key": {field(form, "idempotency_key")}}
	r = b.do(http.MethodPost, ui.MaterialChangeConfirmPath(change.String()), v)
	if r.status != http.StatusSeeOther || r.location() != path+"?done=confirmed" {
		t.Fatalf("confirmed: got %d to %q", r.status, r.location())
	}
	st.routes["POST /v1/material-changes/"] = answer(403, problemJSON(403, "materials.confirmation_not_allowed"))
	r = b.do(http.MethodPost, ui.MaterialChangeConfirmPath(change.String()), v)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The material could not be confirmed no duplicate", "Only the person who asked for the material")
	r = b.do(http.MethodPost, ui.MaterialChangeConfirmPath(change.String()), url.Values{"csrf_token": {token}, "idempotency_key": {"k"}})
	status(t, "no ETag", r, http.StatusBadRequest)

	st.routes["GET /v1/me"] = answer(200, materialMeJSON(uuid.New(), permReadMaterials))
	other := b.get(path).page(t)
	if offeredForm(other, ui.MaterialChangeConfirmPath(change.String())) != nil || strings.Contains(other.mainText(), "Open the approval request") {
		t.Error("another reader: offered the confirmation or the approval request")
	}
	st.routes["GET /v1/material-changes"] = answer(400, problemJSON(400, "request.invalid_page_token"))
	status(t, "the list refused", b.get(ui.MaterialChangesPath), http.StatusBadRequest)
}

// TestMaterialListRefusesFilters: a filter of no form the contract takes
// is refused before the API, with the list's notice.
func TestMaterialListRefusesFilters(t *testing.T) {
	t.Parallel()
	_, b, _ := stubStack(t, materialStubs(t, uuid.New(), uuid.New(), uuid.New(), uuid.New()))
	for name, query := range map[string]string{"a GTIN": "gtin=123", "a plant": "plant_id=x", "a group": "material_group=bolts",
		"a number": "material=" + strings.Repeat("9", 41)} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := b.get(ui.MaterialsPath + "?" + query)
			status(t, name, r, http.StatusBadRequest)
			holds(t, name, r.page(t).mainText(), "A filter is not valid")
		})
	}
}

// TestMaterialPartsStubbed: each part of a material's page shows its
// list's rows; a material the API does not find is not found, one it
// refuses is explained on a page of its own.
func TestMaterialPartsStubbed(t *testing.T) {
	t.Parallel()
	me, id, plant, change := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := materialStubs(t, me, id, plant, change)
	missing, refused := uuid.New(), uuid.New()
	st.routes["GET /v1/materials/"+missing.String()] = answer(404, problemJSON(404, "request.not_found"))
	st.routes["GET /v1/materials/"+refused.String()] = answer(403, problemJSON(403, "identity.permission_missing"))
	_, b, _ := stubStack(t, st)
	for name, tc := range map[string]struct {
		path   string
		status int
		wants  []string
	}{
		"units":     {ui.MaterialTabPath(id.String(), ui.MaterialTabUnits), http.StatusOK, []string{"EA Each Base unit 4006381333931 0.12 KG", "BOX Box 20 base units for 1", "0.3 × – × 0.2 M"}},
		"stock":     {ui.MaterialTabPath(id.String(), ui.MaterialTabStock), http.StatusOK, []string{"P100 Main plant SL01 Main store 2000 40 EA 2 EA 0 EA Movements"}},
		"valuation": {ui.MaterialTabPath(id.String(), ui.MaterialTabValuation), http.StatusOK, []string{"P100 Main plant 2000 3000 Moving average price 1.50 EUR 1 40 EA 60.00 EUR"}},
		"planning":  {ui.MaterialTabPath(id.String(), ui.MaterialTabPlanning), http.StatusOK, []string{"P100 Main plant 2000 reorder_point 10 EA lot_for_lot"}},
		"changes":   {ui.MaterialTabPath(id.String(), ui.MaterialTabChanges), http.StatusOK, []string{"MC00000002 Creation Waiting for approval Duplicate check open New supplier part"}},
		"not found": {materialPath(missing), http.StatusNotFound, nil},
		"refused":   {materialPath(refused), http.StatusForbidden, []string{"The material could not be read"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			holds(t, name, r.page(t).mainText(), tc.wants...)
		})
	}
}

// TestMaterialPartRefused: a part whose list the API refuses is said in
// the part's place, the material's page drawn around it.
func TestMaterialPartRefused(t *testing.T) {
	t.Parallel()
	for tab, route := range map[string]string{ui.MaterialTabStock: "GET /v1/stock", ui.MaterialTabValuation: "GET /v1/material-valuations",
		ui.MaterialTabPlanning: "GET /v1/material-plans", ui.MaterialTabChanges: "GET /v1/material-changes"} {
		t.Run(tab, func(t *testing.T) {
			t.Parallel()
			id := uuid.New()
			st := materialStubs(t, uuid.New(), id, uuid.New(), uuid.New())
			st.routes[route] = answer(403, problemJSON(403, "identity.permission_missing"))
			_, b, _ := stubStack(t, st)
			r := b.get(ui.MaterialTabPath(id.String(), tab))
			status(t, tab, r, http.StatusOK)
			holds(t, tab, r.page(t).mainText(), "Material MA1 Active", "This part of the material could not be read")
		})
	}
}

// TestMaterialChangeStatesStubbed: a change applied or rejected is shown
// without the confirmation, with its decision in its history; one the
// API does not find is not found, one it refuses is explained.
func TestMaterialChangeStatesStubbed(t *testing.T) {
	t.Parallel()
	me, id, plant, change := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := materialStubs(t, me, id, plant, change)
	ids := map[string]uuid.UUID{}
	for name, answer := range map[string]http.HandlerFunc{"applied": nil, "rejected": nil, "not found": answer(404, problemJSON(404, "request.not_found")),
		"refused": answer(403, problemJSON(403, "identity.permission_missing"))} {
		c := uuid.New()
		ids[name] = c
		if answer == nil {
			answer = answerOf(t, materialChangeJSON(c, id, me, name))
		}
		st.routes["GET /v1/material-changes/"+c.String()] = answer
	}
	_, b, _ := stubStack(t, st)
	for name, tc := range map[string]struct {
		status int
		wants  []string
	}{
		"applied":   {http.StatusOK, []string{"Material change MC00000002 Applied"}},
		"rejected":  {http.StatusOK, []string{"Material change MC00000002 Rejected", "Avery Stone Rejected"}},
		"not found": {http.StatusNotFound, nil},
		"refused":   {http.StatusForbidden, []string{"The material change could not be read"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := b.get(materialChangePath(ids[name]))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.wants...)
			if offeredForm(p, ui.MaterialChangeConfirmPath(ids[name].String())) != nil {
				t.Errorf("%s: the confirmation is offered", name)
			}
		})
	}
}

// TestMaterialsUnavailable: an API that cannot answer, or answers 401,
// leaves each page unavailable or signs the person in again, and an id
// that is none is not found.
func TestMaterialsUnavailable(t *testing.T) {
	t.Parallel()
	me, id, plant, change := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	confirm := ui.MaterialChangeConfirmPath(change.String())
	for name, tc := range map[string]struct {
		route  string
		method string
		path   string
		status int
	}{
		"list: who am I":     {"GET /v1/me", http.MethodGet, ui.MaterialsPath, http.StatusServiceUnavailable},
		"list":               {"GET /v1/materials", http.MethodGet, ui.MaterialsPath, http.StatusServiceUnavailable},
		"material: who am I": {"GET /v1/me", http.MethodGet, materialPath(id), http.StatusServiceUnavailable},
		"material":           {"GET /v1/materials/" + id.String(), http.MethodGet, materialPath(id), http.StatusServiceUnavailable},
		"material: part":     {"GET /v1/material-plans", http.MethodGet, ui.MaterialTabPath(id.String(), ui.MaterialTabPlanning), http.StatusServiceUnavailable},
		"changes: who am I":  {"GET /v1/me", http.MethodGet, ui.MaterialChangesPath, http.StatusServiceUnavailable},
		"changes":            {"GET /v1/material-changes", http.MethodGet, ui.MaterialChangesPath, http.StatusServiceUnavailable},
		"change: who am I":   {"GET /v1/me", http.MethodGet, materialChangePath(change), http.StatusServiceUnavailable},
		"change":             {"GET /v1/material-changes/" + change.String(), http.MethodGet, materialChangePath(change), http.StatusServiceUnavailable},
		"confirm: who am I":  {"GET /v1/me", http.MethodPost, confirm, http.StatusServiceUnavailable},
		"confirm":            {"POST /v1/material-changes/", http.MethodPost, confirm, http.StatusServiceUnavailable},
		"material: no id":    {"", http.MethodGet, ui.MaterialPath("x"), http.StatusNotFound},
		"change: no id":      {"", http.MethodGet, ui.MaterialChangePath("x"), http.StatusNotFound},
		"confirm: no id":     {"", http.MethodPost, ui.MaterialChangeConfirmPath("x"), http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := materialStubs(t, me, id, plant, change)
			if tc.route != "" {
				st.routes[tc.route] = unavailable
			}
			_, b, token := stubStack(t, st)
			var r response
			if tc.method == http.MethodPost {
				r = b.do(http.MethodPost, tc.path, url.Values{"csrf_token": {token}, "if_match": {`"2"`}, "idempotency_key": {uuid.NewString()}})
			} else {
				r = b.get(tc.path)
			}
			status(t, name, r, tc.status)
		})
	}
}
