package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// massChangeStub is a stub API holding two mass changes (one pending its
// approval request with a status at plant P100, one applied that set a
// group), a plant P100 and the materials MA1 and MA2; sent keeps the last
// request's body.
type massChangeStub struct {
	st              *stubbed
	plant, request  uuid.UUID
	ma1, ma2, asker uuid.UUID
	mu              sync.Mutex
	sent            string
}

// massChangePerms are every permission the screens hide by.
var massChangePerms = []string{permReadMaterials, permMaterialWrite, permReadCompanies}

// newMassChangeStub is the stub behind a signed-in browser with the
// permissions, and its CSRF token.
func newMassChangeStub(t *testing.T, perms ...string) (*massChangeStub, *browser, string) {
	t.Helper()
	ms := &massChangeStub{plant: uuid.New(), request: uuid.New(), ma1: uuid.New(), ma2: uuid.New(), asker: uuid.New()}
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	from := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	pending := gen.MaterialMassChange{ID: uuid.New(), Version: 1, CreatedAt: at, CreatedBy: ms.asker, UpdatedAt: at, Number: "MM00000002",
		Status: "pending", PlantStatus: gen.NewOptMaterialMassChangePlant(gen.MaterialMassChangePlant{PlantID: ms.plant, PlantCode: "P100",
			PlantName: "Toronto", Status: gen.NewOptString("NP"), StatusValidFrom: gen.NewOptDate(from)}), Reason: "Range rationalised",
		MaterialsChanged: 2, Unchanged: []gen.MaterialMassChangeMaterial{{MaterialID: ms.ma2, MaterialNumber: "MA2"}},
		WorkflowRequestID: gen.NewOptUUID(ms.request), RequestedBy: ms.asker}
	applied := gen.MaterialMassChange{ID: uuid.New(), Version: 2, CreatedAt: at, CreatedBy: ms.asker, UpdatedAt: at, Number: "MM00000001",
		Status: "applied", MaterialGroup: gen.NewOptString("ELEC"), MaterialsChanged: 1, Unchanged: []gen.MaterialMassChangeMaterial{},
		RequestedBy: ms.asker, AppliedAt: gen.NewOptDateTime(at)}
	materials := map[string]uuid.UUID{"MA1": ms.ma1, "MA2": ms.ma2}
	ms.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(perms...)),
		"GET /v1/principal-names": answerOf(t, &gen.PrincipalNames{Items: []gen.PrincipalName{{ID: ms.asker, DisplayName: "Ana Ruiz", Kind: "human"}}}),
		"GET /v1/org-units":       answerOf(t, &gen.OrgUnitPage{Items: []gen.OrgUnit{stubbedUnit(ms.plant, uuid.New(), "plant", "P100", "active")}}),
		"GET /v1/material-mass-changes": answerOf(t, &gen.MaterialMassChangePage{Items: []gen.MaterialMassChange{pending, applied},
			NextPageToken: gen.NewOptString("m2")}),
		"POST /v1/material-mass-changes": func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
			ms.mu.Lock()
			ms.sent = string(body)
			ms.mu.Unlock()
			answer(201, mustJSON(t, &pending))(w, r)
		},
		"GET /v1/materials": func(w http.ResponseWriter, r *http.Request) {
			id, ok := materials[r.URL.Query().Get("number")]
			page := gen.MaterialPage{Items: []gen.Material{}}
			if ok {
				m := materialMasterJSON(id, ms.plant)
				page.Items = append(page.Items, *m)
			}
			answerOf(t, &page)(w, r)
		},
	}}
	_, b, token := stubStack(t, ms.st)
	return ms, b, token
}

// sentBody is the last request's body.
func (ms *massChangeStub) sentBody() string {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	return ms.sent
}

// TestMassChangesStubbed: the list shows each mass change's number,
// status, what it sets, who asked and its approval request, with the way
// to request one; the form sends the materials typed, by id, the group,
// the plant status from its day and the reason, and the list then says
// it was requested.
func TestMassChangesStubbed(t *testing.T) {
	t.Parallel()
	ms, b, token := newMassChangeStub(t, massChangePerms...)
	list := b.get(ui.MassChangesPath).page(t)
	for _, want := range []string{"MM00000002", "Waiting for approval", "P100: NP from 2027-01-01", "ELEC", "Applied", "Ana Ruiz", "Request a mass change"} {
		holds(t, "the list", list.mainText(), want)
	}
	for _, want := range []string{ui.ApprovalsPath + "/" + ms.request.String(), ui.NewMassChangePath, "page=m2"} {
		if !strings.Contains(list.raw, want) {
			t.Errorf("the list: got no %q, want it linked", want)
		}
	}
	holds(t, "the form", b.get(ui.NewMassChangePath).page(t).mainText(), "P100")
	r := b.do(http.MethodPost, ui.NewMassChangePath, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()},
		"materials": {"MA1,\nMA2"}, "material_group": {" ELEC "}, "plant_id": {ms.plant.String()}, "plant_status": {"NP"},
		"status_valid_from": {"2027-01-01"}, "reason": {"Range rationalised"}})
	if r.status != http.StatusSeeOther || r.location() != ui.MassChangesPath+"?done=requested" {
		t.Fatalf("the request: got %d to %q, want 303 to the list saying it was requested", r.status, r.location())
	}
	holds(t, "the list after", b.get(r.location()).page(t).mainText(), "The mass change was requested")
	sent := ms.sentBody()
	for _, want := range []string{ms.ma1.String(), ms.ma2.String(), `"material_group":"ELEC"`, `"status":"NP"`, `"status_valid_from":"2027-01-01"`,
		`"reason":"Range rationalised"`} {
		if !strings.Contains(sent, want) {
			t.Errorf("the request sent: got %s, want %s in it", sent, want)
		}
	}
	b.do(http.MethodPost, ui.NewMassChangePath, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()},
		"materials": {"MA1"}, "plant_id": {ms.plant.String()}})
	if sent := ms.sentBody(); !strings.Contains(sent, `"status":null`) || strings.Contains(sent, "material_group") {
		t.Errorf("the status removed: got %s, want a null status and no group", sent)
	}
}

// massChangeCase is a request of the screens and what it answers.
type massChangeCase struct {
	perms  []string
	routes map[string]http.HandlerFunc
	path   string
	form   url.Values // nil for a GET
	status int
	says   string
}

// TestMassChangesRefused: what is typed wrong is said beside its field
// with what was typed kept; a lookup or a request refused or
// unavailable, and a list refused, are said in the page's own words.
func TestMassChangesRefused(t *testing.T) {
	t.Parallel()
	refused := func(status int, code string) map[string]http.HandlerFunc {
		return map[string]http.HandlerFunc{"POST /v1/material-mass-changes": answer(status, problemJSON(status, code))}
	}
	typed := func(kv ...string) url.Values {
		v := url.Values{"materials": {"MA1"}, "material_group": {"ELEC"}}
		for i := 0; i < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}
	many := strings.Repeat("MA1x ", ui.MassChangeMaxNumbers+1)
	cases := map[string]massChangeCase{
		"no materials":       {form: typed("materials", " "), status: 422, says: "Enter the numbers of the materials to change"},
		"too many":           {form: typed("materials", many), status: 422, says: "Enter at most 100 numbers"},
		"twice":              {form: typed("materials", "MA1 MA1"), status: 422, says: "The number MA1 is given twice"},
		"unknown":            {form: typed("materials", "MA1 MA9"), status: 422, says: "No material has the number MA9"},
		"nothing":            {form: typed("material_group", ""), status: 422, says: "Enter a material group, choose a plant, or both"},
		"status no plant":    {form: typed("plant_status", "NP"), status: 422, says: "Choose the plant whose status to set"},
		"plant not an id":    {form: typed("plant_id", "P100"), status: 422, says: "Choose the plant whose status to set"},
		"bad day":            {form: typed("plant_id", uuid.NewString(), "plant_status", "NP", "status_valid_from", "1 Jan"), status: 422, says: "Enter a date"},
		"day without status": {form: typed("plant_id", uuid.NewString(), "status_valid_from", "2027-01-01"), status: 422, says: "only with a status to set"},
		"barred":             {perms: []string{permReadMaterials}, path: ui.NewMassChangePath, status: 403, says: "needs the permission to change materials"},
		"barred send":        {perms: []string{permReadMaterials}, form: typed(), status: 403, says: "needs the permission to change materials"},
		"twice by the API":   {routes: refused(422, "materials.material_listed_twice"), form: typed(), status: 422, says: "A material is named twice"},
		"not at the plant":   {routes: refused(422, "materials.not_at_plant"), form: typed(), status: 422, says: "not extended to the plant"},
		"send unavailable":   {routes: refused(503, "platform.unavailable"), form: typed(), status: 503},
		"lookup refused": {routes: map[string]http.HandlerFunc{"GET /v1/materials": answer(403, problemJSON(403, "identity.permission_missing"))},
			form: typed(), status: 403, says: "The materials could not be looked up"},
		"lookup unavailable": {routes: map[string]http.HandlerFunc{"GET /v1/materials": answer(503, problemJSON(503, "platform.unavailable"))},
			form: typed(), status: 503},
		"list refused": {routes: map[string]http.HandlerFunc{"GET /v1/material-mass-changes": answer(403, problemJSON(403, "identity.permission_missing"))},
			path: ui.MassChangesPath, status: 403, says: "The mass changes could not be shown"},
		"list unavailable": {routes: map[string]http.HandlerFunc{"GET /v1/material-mass-changes": answer(503, problemJSON(503, "platform.unavailable"))},
			path: ui.MassChangesPath, status: 503},
		"list: me down":        {routes: map[string]http.HandlerFunc{"GET /v1/me": answer(500, problemJSON(500, "platform.internal"))}, path: ui.MassChangesPath, status: 503},
		"form: me down":        {routes: map[string]http.HandlerFunc{"GET /v1/me": answer(500, problemJSON(500, "platform.internal"))}, path: ui.NewMassChangePath, status: 503},
		"send: me down":        {routes: map[string]http.HandlerFunc{"GET /v1/me": answer(500, problemJSON(500, "platform.internal"))}, form: typed(), status: 503},
		"send: no key":         {form: typed(ui.FieldIdempotency, ""), status: 400},
		"list status too long": {path: ui.MassChangesPath + "?status=" + strings.Repeat("x", 21), status: 400, says: "could not be shown"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if c.perms == nil {
				c.perms = massChangePerms
			}
			ms, b, token := newMassChangeStub(t, c.perms...)
			wd := writeDownCase{routes: c.routes, method: http.MethodGet, path: c.path, status: c.status, says: c.says}
			if c.form != nil {
				wd.method, wd.path, wd.form = http.MethodPost, ui.NewMassChangePath, c.form
			}
			checkCase(t, ms.st, b, token, wd)
		})
	}
}

// TestMassChangesForAReader: a person who may only read materials sees
// the list without the way to request one, and a mass change the
// configuration applied at once has no approval request to open.
func TestMassChangesForAReader(t *testing.T) {
	t.Parallel()
	_, b, _ := newMassChangeStub(t, permReadMaterials)
	list := b.get(ui.MassChangesPath + "?status=applied&done=requested").page(t)
	if strings.Contains(list.raw, "mass-change-new") {
		t.Error("the reader's list: got the way to request one, want none")
	}
	holds(t, "the list's tabs", list.raw, "status=applied")
}
