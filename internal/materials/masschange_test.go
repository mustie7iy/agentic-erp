package materials_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

const massPath = "/v1/material-mass-changes"

// massLists are the plant statuses NP and BL (statuses) and the groups
// BRACKETS and SHEETS.
var massLists = config.Materials{PlantStatuses: statuses.PlantStatuses,
	MaterialGroups: []config.MaterialGroup{{Code: "BRACKETS", Name: "Brackets"}, {Code: "SHEETS", Name: "Sheets"}}}

// mass is a mass change's body naming the materials, with the fields
// given.
func mass(t *testing.T, ids []string, fields map[string]any) string {
	t.Helper()
	body := map[string]any{"material_ids": ids}
	for k, v := range fields {
		body[k] = v
	}
	return mustJSON(t, body)
}

// activeMaterials creates n approved materials of company 2000 at P1 in S1,
// described "Bracket i", and answers their ids.
func (e env) activeMaterials(t *testing.T, n int) []string {
	t.Helper()
	out := make([]string, n)
	for i := range n {
		m := e.create(t, map[string]any{"description": fmt.Sprintf("Bracket %d", i), "confirm_duplicate": true})
		e.Approve(t, m["pending_change_id"].(string))
		out[i] = m["id"].(string)
	}
	return out
}

// groupsAndStatuses reads the materials' groups and P1 statuses, as
// "group/status" in the order given.
func (e env) groupsAndStatuses(t *testing.T, ids []string) string {
	t.Helper()
	var out []string
	for _, id := range ids {
		m, _ := e.Must(200, "GET", path+"/"+id, "", "")
		status := plantStatus(t, m, "P1")
		out = append(out, fmt.Sprint(m["material_group"], "/", strings.Fields(status + " -")[0]))
	}
	return strings.Join(out, " ")
}

// TestMassChange (V342; ADR-0082 As built V342): a mass change sets the
// group and a plant's status of three materials, leaving out a fourth
// already so; each changed material gets a pending update change naming
// the mass change, listed by it, and one approval request decides them
// all: approved, every material is changed; the requester's materials
// take no other change while it is pending.
func TestMassChange(t *testing.T) {
	e := setup(t)
	e.configure(t, massLists)
	ids := e.activeMaterials(t, 4)
	e.Must(201, "POST", massPath, mass(t, ids[3:], map[string]any{"material_group": "SHEETS",
		"plant_status": map[string]any{"plant_id": e.p1, "status": "NP", "status_valid_from": "2027-01-01"}}), "")
	e.Approve(t, e.lastMass(t))
	mc, tag := e.Must(201, "POST", massPath, mass(t, ids, map[string]any{"material_group": "SHEETS",
		"plant_status": map[string]any{"plant_id": e.p1, "status": "NP", "status_valid_from": "2027-01-01"}, "reason": "Range at P1"}), "")
	fields(t, mc, map[string]any{"status": "pending", "materials_changed": 3.0, "material_group": "SHEETS", "reason": "Range at P1", "version": 2.0})
	if tag != `"2"` {
		t.Errorf("ETag: got %s, want \"2\"", tag)
	}
	if got, want := fmt.Sprint(mc["plant_status"]), "map[company_code:2000 legal_entity_id:"+e.DE.String()+" plant_code:P1 plant_id:"+e.p1.String()+
		" plant_name:Unit P1 status:NP status_valid_from:2027-01-01]"; got != want {
		t.Errorf("plant_status: got %s, want %s", got, want)
	}
	if got := fmt.Sprint(mc["unchanged"]); !strings.Contains(got, ids[3]) {
		t.Errorf("unchanged: got %s, want the fourth material", got)
	}
	page, _ := e.Must(200, "GET", "/v1/material-changes?mass_change_id="+mc["id"].(string), "", "")
	changes := page["items"].([]any)
	if len(changes) != 3 {
		t.Fatalf("its changes: got %d, want 3", len(changes))
	}
	for _, c := range changes {
		fields(t, c.(map[string]any), map[string]any{"kind": "update", "status": "pending", "mass_change_id": mc["id"]})
	}
	e.Problem(409, "materials.change_pending", "PATCH", path+"/"+ids[0], `{"description": "Another"}`, `"2"`)
	if got, want := e.groupsAndStatuses(t, ids), "BRACKETS/- BRACKETS/- BRACKETS/- SHEETS/NP"; got != want {
		t.Errorf("before the approval: got %s, want %s", got, want)
	}
	e.Approve(t, mc["id"].(string))
	if got, want := e.groupsAndStatuses(t, ids), "SHEETS/NP SHEETS/NP SHEETS/NP SHEETS/NP"; got != want {
		t.Errorf("after the approval: got %s, want %s", got, want)
	}
	got, _ := e.Must(200, "GET", massPath+"/"+mc["id"].(string), "", "")
	fields(t, got, map[string]any{"status": "applied"})
	if got["applied_at"] == nil {
		t.Error("applied_at: got none, want the time it was applied")
	}
	page, _ = e.Must(200, "GET", "/v1/material-changes?status=applied&mass_change_id="+mc["id"].(string), "", "")
	if n := len(page["items"].([]any)); n != 3 {
		t.Errorf("applied changes: got %d, want 3", n)
	}
	list, _ := e.Must(200, "GET", massPath+"?status=applied", "", "")
	if n := len(list["items"].([]any)); n != 2 {
		t.Errorf("applied mass changes: got %d, want 2", n)
	}
	if got := e.audits(t, mc["id"].(string), "materials.mass_change.apply"); len(got) != 1 {
		t.Errorf("the apply's audit: got %v, want one", got)
	}
	steps := e.events(t, "material_change_changed", ids[0])
	if len(steps) == 0 {
		t.Fatalf("no material_change_changed for %s", ids[0])
	}
	if last := steps[len(steps)-1]; last["status"] != "applied" || last["mass_change_id"] != mc["id"] {
		t.Errorf("the change's last event: got %v, want applied naming mass change %v", last, mc["id"])
	}
}

// TestMassNoApprovalNeeded: a mass change the configuration needs no
// approval for is applied when it is requested, with no approval request
// (the request's transaction, rolled back after it, is read).
func TestMassNoApprovalNeeded(t *testing.T) {
	e := setup(t)
	e.configure(t, massLists)
	id := e.activeMaterials(t, 1)[0]
	h := endpoints(t)
	h.Approvals = noApproval{}
	group := "SHEETS"
	err := e.inRequest(t, func(ctx context.Context) error {
		mc, err := h.RequestMass(ctx, materials.MassInput{Materials: []uuid.UUID{uuid.MustParse(id)}, Group: &group})
		if err != nil {
			return err
		}
		if mc.Status != materials.ChangeApplied || mc.WorkflowRequestID != nil || mc.AppliedAt == nil {
			t.Errorf("requested: got %s, request %v, applied at %v; want applied at once, no request", mc.Status, mc.WorkflowRequestID, mc.AppliedAt)
		}
		tx, _, err := reqctx.Request(ctx)
		if err != nil {
			return err
		}
		var got string
		if err := tx.QueryRow(ctx, `SELECT material_group FROM materials.material WHERE id = $1`, id).Scan(&got); err != nil {
			return err
		}
		if got != "SHEETS" {
			t.Errorf("the material's group: got %s, want SHEETS", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestMassChangeKeepsOtherCompanies (ADR-0082 §9 company access): a
// person who may act in company 2000 alone sets a status at P1 on a
// material also at company 1000's P2, whose plant they may not name;
// approved, P2 and its status are kept; a reader of company 1000 alone
// sees the mass change without the plant it sets a status at.
func TestMassChangeKeepsOtherCompanies(t *testing.T) {
	e := setup(t)
	e.configure(t, massLists)
	m := e.create(t, map[string]any{"plants": append(e.atP1("", ""), map[string]any{"plant_id": e.p2, "storage_location_ids": []any{e.s3},
		"status": "BL"})})
	e.Approve(t, m["pending_change_id"].(string))
	id := m["id"].(string)
	de := e.As(e.Reader(t, "Dana", e.DE))
	de.Problem(422, "materials.plant_invalid", "POST", massPath, mass(t, []string{id}, map[string]any{"plant_status": map[string]any{"plant_id": e.p2,
		"status": "NP"}}), "")
	mc, _ := de.Must(201, "POST", massPath, mass(t, []string{id}, map[string]any{"plant_status": map[string]any{"plant_id": e.p1, "status": "NP"}}), "")
	e.Approve(t, mc["id"].(string))
	got, _ := e.Must(200, "GET", path+"/"+id, "", "")
	if p1, p2 := plantStatus(t, got, "P1"), plantStatus(t, got, "P2"); !strings.HasPrefix(p1, "NP ") || !strings.HasPrefix(p2, "BL ") {
		t.Errorf("statuses: got P1 %q, P2 %q; want NP at P1 and BL kept at P2", p1, p2)
	}
	us, _ := e.As(e.Reader(t, "Uma", e.US)).Must(200, "GET", massPath+"/"+mc["id"].(string), "", "")
	if ps, ok := us["plant_status"]; ok {
		t.Errorf("company 1000's view: got plant_status %v, want none", ps)
	}
}

// lastMass is the id of the newest mass change.
func (e env) lastMass(t *testing.T) string {
	t.Helper()
	list, _ := e.Must(200, "GET", massPath, "", "")
	return list["items"].([]any)[0].(map[string]any)["id"].(string)
}

// TestMassChangeRejected: a rejected mass change rejects each of its
// material changes and leaves the materials as they were; a withdrawn one
// cancels them; a decided one is not decided again.
func TestMassChangeRejected(t *testing.T) {
	e := setup(t)
	ids := e.activeMaterials(t, 2)
	for _, c := range []struct{ action, status string }{{"reject", "rejected"}, {"cancel", "cancelled"}} {
		t.Run(c.action, func(t *testing.T) {
			mc, _ := e.Must(201, "POST", massPath, mass(t, ids, map[string]any{"material_group": "SHEETS"}), "")
			r := e.Pending(t, mc["id"].(string))
			who := e.As(e.Approver)
			if c.action == "cancel" {
				who = e.Client
			}
			who.Must(200, "POST", "/v1/approval-requests/"+r["id"].(string)+":"+c.action, `{"comment": "No"}`, fmt.Sprintf(`"%v"`, r["version"]))
			got, _ := e.Must(200, "GET", massPath+"/"+mc["id"].(string), "", "")
			fields(t, got, map[string]any{"status": c.status})
			page, _ := e.Must(200, "GET", "/v1/material-changes?status="+c.status+"&mass_change_id="+mc["id"].(string), "", "")
			if n := len(page["items"].([]any)); n != 2 {
				t.Errorf("its changes %s: got %d, want 2", c.status, n)
			}
			if got, want := e.groupsAndStatusesNoPlant(t, ids), "BRACKETS BRACKETS"; got != want {
				t.Errorf("the materials: got %s, want %s", got, want)
			}
			h := endpoints(t)
			err := e.inRequest(t, func(ctx context.Context) error {
				return materials.MassApprovals{Endpoints: h}.Approved(ctx, uuid.MustParse(mc["id"].(string)), uuid.Nil)
			})
			if code := problem.From(err).Code; code != "materials.invalid_status" {
				t.Errorf("approved again: got %v, want materials.invalid_status", err)
			}
		})
	}
}

// groupsAndStatusesNoPlant reads the materials' groups in order.
func (e env) groupsAndStatusesNoPlant(t *testing.T, ids []string) string {
	t.Helper()
	var out []string
	for _, id := range ids {
		m, _ := e.Must(200, "GET", path+"/"+id, "", "")
		out = append(out, fmt.Sprint(m["material_group"]))
	}
	return strings.Join(out, " ")
}

// TestMassChangeRefusals: each refusal names what it refuses, the
// material by its index in material_ids, and writes nothing.
func TestMassChangeRefusals(t *testing.T) {
	e := setup(t)
	e.configure(t, massLists)
	ids := e.activeMaterials(t, 2)
	pending := e.create(t, map[string]any{"description": "Pending one", "confirm_duplicate": true})["id"].(string)
	elsewhere := e.create(t, map[string]any{"description": "At P2", "confirm_duplicate": true,
		"plants": []any{map[string]any{"plant_id": e.p2, "storage_location_ids": []any{e.s3}}}})
	e.Approve(t, elsewhere["pending_change_id"].(string))
	busy := e.activeMaterials(t, 1)[0]
	e.Must(200, "PATCH", path+"/"+busy, `{"description": "Renamed"}`, `"2"`)
	at := func(status any) map[string]any { return map[string]any{"plant_id": e.p1, "status": status} }
	for name, c := range map[string]struct {
		body                string
		status              int
		code, detail, field string
	}{
		"twice":          {mass(t, []string{ids[0], ids[1], ids[0]}, map[string]any{"material_group": "SHEETS"}), 422, "materials.material_listed_twice", "", "material_ids[2]"},
		"nothing set":    {mass(t, ids, nil), 422, "materials.nothing_to_change", "", ""},
		"unknown group":  {mass(t, ids, map[string]any{"material_group": "NOPE"}), 422, "materials.unknown_material_group", "", "material_group"},
		"unknown status": {mass(t, ids, map[string]any{"plant_status": at("XX")}), 422, "materials.unknown_plant_status", "", "plant_status.status"},
		"valid-from alone": {mass(t, ids, map[string]any{"plant_status": map[string]any{"plant_id": e.p1, "status": nil, "status_valid_from": "2027-01-01"}}),
			422, "materials.invalid_plant_status", "", "plant_status.status_valid_from"},
		"plant unknown":    {mass(t, ids, map[string]any{"plant_status": map[string]any{"plant_id": e.p9, "status": "NP"}}), 422, "materials.plant_invalid", "", "plant_status.plant_id"},
		"material unknown": {mass(t, []string{ids[0], uuid.NewString()}, map[string]any{"material_group": "SHEETS"}), 422, "request.reference_not_found", "", "material_ids[1]"},
		"material pending": {mass(t, []string{pending}, map[string]any{"material_group": "SHEETS"}), 409, "materials.invalid_status", "material_ids[0]: ", ""},
		"change pending":   {mass(t, []string{ids[0], busy}, map[string]any{"material_group": "SHEETS"}), 409, "materials.change_pending", "material_ids[1]: ", ""},
		"not at the plant": {mass(t, []string{elsewhere["id"].(string)}, map[string]any{"plant_status": at("NP")}), 422, "materials.not_at_plant", "material_ids[0]: ", ""},
		"already all so":   {mass(t, ids, map[string]any{"material_group": "BRACKETS"}), 422, "materials.nothing_to_change", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := e.Problem(c.status, c.code, "POST", massPath, c.body, "")
			if !strings.HasPrefix(fmt.Sprint(got["detail"]), c.detail) {
				t.Errorf("detail: got %v, want it to lead with %q", got["detail"], c.detail)
			}
			if c.field != "" {
				if errs, _ := got["errors"].([]any); len(errs) != 1 || errs[0].(map[string]any)["field"] != c.field {
					t.Errorf("errors: got %v, want one naming %s", got["errors"], c.field)
				}
			}
		})
	}
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM materials.material_mass_change WHERE tenant_id = $1`, []any{e.Tenant.ID}, &n)
	if n != 0 {
		t.Errorf("mass changes written: got %d, want 0", n)
	}
}

// TestMassChangeRemovesStatus: a status null removes the materials'
// status at the plant, their other fields and plants as they were.
func TestMassChangeRemovesStatus(t *testing.T) {
	e := setup(t)
	e.configure(t, massLists)
	m := e.create(t, map[string]any{"plants": append(e.atP1("NP", ""), map[string]any{"plant_id": e.p2, "storage_location_ids": []any{e.s3},
		"status": "BL"})})
	e.Approve(t, m["pending_change_id"].(string))
	id := m["id"].(string)
	mc, _ := e.Must(201, "POST", massPath, mass(t, []string{id}, map[string]any{"plant_status": map[string]any{"plant_id": e.p1, "status": nil}}), "")
	if _, ok := mc["plant_status"].(map[string]any)["status"]; ok {
		t.Errorf("plant_status: got %v, want no status", mc["plant_status"])
	}
	e.Approve(t, mc["id"].(string))
	got, _ := e.Must(200, "GET", path+"/"+id, "", "")
	if p1, p2 := plantStatus(t, got, "P1"), plantStatus(t, got, "P2"); p1 != "" || !strings.HasPrefix(p2, "BL ") {
		t.Errorf("statuses: got P1 %q, P2 %q; want none at P1 and BL kept at P2", p1, p2)
	}
}

// TestMassChangesConcurrent (ADR-0008): two mass changes of the same
// materials named in opposite orders, requested at once, neither deadlock
// nor both pass: one is created and the other refused, its materials
// having a pending change.
func TestMassChangesConcurrent(t *testing.T) {
	e := setup(t)
	ids := e.activeMaterials(t, 3)
	reversed := []string{ids[2], ids[1], ids[0]}
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	for i, order := range [][]string{ids, reversed} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i], _, _ = e.Do("POST", massPath, mass(t, order, map[string]any{"material_group": "SHEETS"}), "")
		}()
	}
	wg.Wait()
	if got := fmt.Sprint(statuses); got != "[201 409]" && got != "[409 201]" {
		t.Errorf("statuses: got %s, want one 201 and one 409", got)
	}
}

// TestMassChangeFailures: each operation needs a unit of work and reports
// each statement's failure.
func TestMassChangeFailures(t *testing.T) {
	e := setup(t)
	e.configure(t, massLists)
	ids := e.activeMaterials(t, 2)
	h := endpoints(t)
	mc, _ := e.Must(201, "POST", massPath, mass(t, ids[:1], map[string]any{"material_group": "SHEETS"}), "")
	pending := uuid.MustParse(mc["id"].(string))
	decide := materials.MassApprovals{Endpoints: h}
	group := "SHEETS"
	calls := map[string]func(ctx context.Context) error{
		"create": func(ctx context.Context) error {
			_, err := h.CreateMaterialMassChange(ctx, &gen.MaterialMassChangeCreate{MaterialIds: []uuid.UUID{uuid.MustParse(ids[1])},
				MaterialGroup: gen.NewOptString(group), PlantStatus: gen.NewOptMaterialMassPlantStatus(gen.MaterialMassPlantStatus{PlantID: e.p1,
					Status: gen.NewNilString("NP")})}, gen.CreateMaterialMassChangeParams{})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetMaterialMassChange(ctx, gen.GetMaterialMassChangeParams{ID: pending})
			return err
		},
		"list": func(ctx context.Context) error {
			_, err := h.ListMaterialMassChanges(ctx, gen.ListMaterialMassChangesParams{})
			return err
		},
		"approved":  func(ctx context.Context) error { return decide.Approved(ctx, pending, uuid.Nil) },
		"rejected":  func(ctx context.Context) error { return decide.Rejected(ctx, pending, uuid.Nil, "No") },
		"cancelled": func(ctx context.Context) error { return decide.Cancelled(ctx, pending, uuid.Nil, "No") },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}

// TestMassChangeList: mass changes newest first, paged; one read by an id
// no mass change has is not found, and a page token not the list's is
// refused.
func TestMassChangeList(t *testing.T) {
	e := setup(t)
	e.configure(t, massLists)
	ids := e.activeMaterials(t, 2)
	var made []string
	for _, id := range ids {
		mc, _ := e.Must(201, "POST", massPath, mass(t, []string{id}, map[string]any{"material_group": "SHEETS"}), "")
		made = append(made, mc["id"].(string))
	}
	first, _ := e.Must(200, "GET", massPath+"?page_size=1", "", "")
	token, _ := first["next_page_token"].(string)
	second, _ := e.Must(200, "GET", massPath+"?page_size=1&page_token="+token, "", "")
	got := []any{rows(t, first, "items")[0]["id"], rows(t, second, "items")[0]["id"], second["next_page_token"]}
	if want := []any{made[1], made[0], nil}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("pages: got %v, want %v", got, want)
	}
	e.Problem(404, "request.not_found", "GET", massPath+"/"+uuid.NewString(), "", "")
	e.Problem(400, "request.invalid_page_token", "GET", massPath+"?page_token=nope", "", "")
}

// TestMassChangeWithoutAuditBuffer: a mass change requested outside the
// unit of work's audit buffer is refused before any material change is
// written (ADR-0011: no step unaudited).
func TestMassChangeWithoutAuditBuffer(t *testing.T) {
	e := setup(t)
	e.configure(t, massLists)
	id := e.activeMaterials(t, 1)[0]
	ctx := context.Background()
	tx, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: e.Tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := database.SetActor(ctx, tx, e.Tenant.Human.ID); err != nil {
		t.Fatal(err)
	}
	bare := reqctx.WithPrincipal(reqctx.WithTx(ctx, tx), reqctx.Principal{ID: e.Tenant.Human.ID, Kind: e.Tenant.Human.Kind, TenantID: e.Tenant.ID})
	group := "SHEETS"
	if _, err := endpoints(t).RequestMass(bare, materials.MassInput{Materials: []uuid.UUID{uuid.MustParse(id)}, Group: &group}); !errors.Is(err, audit.ErrNoBuffer) {
		t.Fatalf("without an audit buffer: got %v, want %v", err, audit.ErrNoBuffer)
	}
}
