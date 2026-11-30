package materials_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// nearly is a description 84 percent similar to the zinc-plated bracket
// and to its reordering, as pg_trgm measures it.
const nearly = "Machined braket M10 zinc plated"

// similarity is the duplicate check finding materials at least threshold
// percent similar (ADR-0082 As built S1b2).
func similarity(threshold int) config.Materials {
	return config.Materials{DuplicateCheck: config.DuplicateCheck{SimilarityThreshold: threshold}}
}

// pendingChange is the material's pending change.
func (e env) pendingChange(t *testing.T, m map[string]any) (map[string]any, string) {
	t.Helper()
	return e.Must(200, "GET", "/v1/material-changes/"+apitest.String(t, m, "pending_change_id"), "", "")
}

// listed are a change's possible duplicates as "number reason score
// matched", each.
func listed(t *testing.T, c map[string]any) []string {
	t.Helper()
	var out []string
	for _, d := range rows(t, c, "possible_duplicates") {
		out = append(out, fmt.Sprintf("%v %v %v %v", d["number"], d["reason"], d["score"], d["matched_description"]))
	}
	return out
}

// viewer is a person of the tenant who reads materials and holds nothing
// else: neither the requester nor an approver of a change.
func (e env) viewer(t *testing.T) pgtest.Actor {
	t.Helper()
	a := pgtest.Actor{ID: uuid.Must(uuid.NewV7()), Kind: "human"}
	a.Subject = "human|" + a.ID.String()
	role := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, $2, 'viewer', 'viewer', 'active', $3, $3)`,
		e.Tenant.ID, role, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'materials.material.read', current_date - 1, $3)`, e.Tenant.ID, role, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, all_companies, status, created_by, updated_by)
		VALUES ($1, $2, 'human', $3, $4, 'viewer', true, 'active', $2, $2)`, e.Tenant.ID, a.ID, pgtest.Issuer(t), a.Subject)
	pgtest.Exec(t, `INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, current_date - 1, $2)`, e.Tenant.ID, a.ID, role)
	return a
}

// TestSimilarOff: without the configuration's similarity threshold a
// nearly equal description lists nothing and the change is approved as
// before; a material of the same description is listed as such.
func TestSimilarOff(t *testing.T) {
	e := setup(t)
	first := e.active(t, map[string]any{"description": "Machined bracket M10, zinc plated"})
	c, _ := e.pendingChange(t, e.create(t, map[string]any{"description": nearly}))
	if got := listed(t, c); len(got) != 0 || c["duplicate_confirmation_required"] != false {
		t.Errorf("possible duplicates: got %v, confirmation required %v; want none and false", got, c["duplicate_confirmation_required"])
	}
	e.Approve(t, c["id"].(string))
	same, _ := e.pendingChange(t, e.create(t, map[string]any{"description": "machined bracket m10,  zinc plated", "confirm_duplicate": true}))
	if got, want := strings.Join(listed(t, same), "; "), first["number"].(string)+" same_description 100 Machined bracket M10, zinc plated"; got != want {
		t.Errorf("same description: got %q, want %q", got, want)
	}
	if same["duplicate_confirmation_required"] != false {
		t.Errorf("confirmation of a same description: got %v, want false (confirmed when requested)", same["duplicate_confirmation_required"])
	}
	pgtest.Exec(t, `UPDATE materials.material_change SET possible_duplicates = jsonb_build_array((possible_duplicates->0) - 'reason' - 'score'
		- 'matched_description'), version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, same["id"])
	before, _ := e.Must(200, "GET", "/v1/material-changes/"+same["id"].(string), "", "")
	if got, want := strings.Join(listed(t, before), "; "), first["number"].(string)+" same_description 100 Machined bracket M10, zinc plated"; got != want {
		t.Errorf("a duplicate listed before S1b2: got %q, want %q", got, want)
	}
}

// TestSimilarListed: with the threshold set, a material whose default
// description, or further description, in the new one's language is
// similar enough is listed by score, then number; one below it, one in
// another language, one by a description removed and one whose creation
// was rejected are not; the request is not refused.
func TestSimilarListed(t *testing.T) {
	e := setup(t)
	first := e.active(t, map[string]any{"description": "Machined bracket M10, zinc plated"})
	reordered := e.active(t, map[string]any{"description": "Zinc plated bracket M10, machined"})
	e.active(t, map[string]any{"description": "Machined bracket M10 zinc"})                    // 66 percent
	e.active(t, map[string]any{"description": nearly + " Ausf", "description_language": "de"}) // 85 percent, in German
	further := e.active(t, map[string]any{"description": "Halter M10", "description_language": "de",
		"descriptions": []any{map[string]any{"language": "en", "description": "Bracket, machined, M10 zinc plated"}}})
	removed := e.active(t, map[string]any{"description": "Winkel M10", "description_language": "de",
		"descriptions": []any{map[string]any{"language": "en", "description": "Machined bracket M10 zinc-plated"}}})
	e.changed(t, removed["id"].(string), `{"descriptions": []}`)
	e.configure(t, similarity(70))
	rejected := e.create(t, map[string]any{"description": "Machined bracket M10 zinc plated!"})
	r := e.Pending(t, rejected["pending_change_id"].(string))
	e.As(e.Approver).Must(200, "POST", "/v1/approval-requests/"+r["id"].(string)+":reject", `{"comment": "Not needed"}`, `"1"`)
	c, _ := e.pendingChange(t, e.create(t, map[string]any{"description": nearly}))
	want := []string{first["number"].(string) + " similar_description 84 Machined bracket M10, zinc plated",
		reordered["number"].(string) + " similar_description 84 Zinc plated bracket M10, machined",
		further["number"].(string) + " similar_description 84 Bracket, machined, M10 zinc plated"}
	if got := listed(t, c); strings.Join(got, "; ") != strings.Join(want, "; ") {
		t.Errorf("possible duplicates:\n got %v\nwant %v", got, want)
	}
	if c["duplicate_confirmation_required"] != true || c["duplicates_confirmed_by"] != nil {
		t.Errorf("confirmation: got required %v by %v, want required and nobody yet", c["duplicate_confirmation_required"], c["duplicates_confirmed_by"])
	}
	if got := rows(t, c, "possible_duplicates")[2]["description"]; got != "Halter M10" {
		t.Errorf("a further description's material: got description %v, want its default, Halter M10", got)
	}
	audit := e.audits(t, c["material_id"].(string), "materials.material.create")
	if len(audit) != 1 || audit[0]["possible_duplicates"] != float64(3) || audit[0]["duplicate_confirmation_required"] != true {
		t.Errorf("the create's audit: got %v, want three duplicates and the confirmation required", audit)
	}
	e.configure(t, similarity(60))
	lower, _ := e.pendingChange(t, e.create(t, map[string]any{"description": "Machined braket M10, zinc plated"}))
	if got := len(listed(t, lower)); got != 4+1 { // and the pending material of nearly, 100 percent similar
		t.Errorf("at 60 percent: got %d duplicates (%v), want 5", got, listed(t, lower))
	}
}

// TestSimilarFirst: materials of the same description come first, then the
// similar ones, at most twenty in all; a material of the same description
// is listed once, as such.
func TestSimilarFirst(t *testing.T) {
	e := setup(t)
	e.configure(t, similarity(50))
	same := e.create(t, map[string]any{"description": "Spacer ring 20 mm"})
	for i := range 22 {
		e.create(t, map[string]any{"description": fmt.Sprintf("Spacer ring 20 mm type %c", 'A'+i)})
	}
	c, _ := e.pendingChange(t, e.create(t, map[string]any{"description": "spacer ring 20 MM", "confirm_duplicate": true}))
	got := listed(t, c)
	if len(got) != 20 {
		t.Fatalf("possible duplicates: got %d %v, want 20", len(got), got)
	}
	if want := apitest.String(t, same, "number") + " same_description 100 Spacer ring 20 mm"; got[0] != want {
		t.Errorf("the first possible duplicate: got %q, want %q, the same description first", got[0], want)
	}
	for i := 1; i < len(got); i++ {
		if !strings.Contains(got[i], " similar_description ") {
			t.Errorf("duplicate %d: got %q, want a similar one", i, got[i])
		}
	}
}

// TestConfirmNotDuplicate: an unconfirmed change's approval is refused; its
// requester confirms the material is no duplicate, audited and published,
// and the approver then approves it. An approver may confirm another.
func TestConfirmNotDuplicate(t *testing.T) {
	e := setup(t)
	e.active(t, map[string]any{"description": "Machined bracket M10, zinc plated"})
	e.configure(t, similarity(70))
	m := e.create(t, map[string]any{"description": nearly})
	c, tag := e.pendingChange(t, m)
	r := e.Pending(t, c["id"].(string))
	e.As(e.Approver).Problem(409, "materials.duplicate_unconfirmed", "POST", "/v1/approval-requests/"+r["id"].(string)+":approve", `{"comment": "ok"}`, `"1"`)
	done, doneTag := e.Must(200, "POST", "/v1/material-changes/"+c["id"].(string)+":confirmNotDuplicate", "", tag)
	fields(t, done, map[string]any{"status": "pending", "duplicate_confirmation_required": true, "duplicates_confirmed_by": e.Tenant.Human.ID,
		"version": 3})
	if done["duplicates_confirmed_at"] == nil || doneTag != `"3"` {
		t.Errorf("confirmed: got at %v, ETag %s; want a time and \"3\"", done["duplicates_confirmed_at"], doneTag)
	}
	audit := e.audits(t, c["id"].(string), "materials.change.confirm_not_duplicate")
	if len(audit) != 1 || audit[0]["confirmed_as"] != "requester" || audit[0]["possible_duplicates"] != float64(1) {
		t.Errorf("audit: got %v, want one, by the requester, of one duplicate", audit)
	}
	events := e.events(t, "material_change_changed", m["id"].(string))
	var steps []string
	for _, ev := range events {
		steps = append(steps, fmt.Sprintf("%v>%v:%v", ev["status_before"], ev["status"], ev["duplicate_confirmation"]))
	}
	if got, want := strings.Join(steps, " "), "<nil>>pending:required pending>pending:confirmed"; got != want {
		t.Errorf("events: got %q, want %q", got, want)
	}
	e.Approve(t, c["id"].(string))
	if got, _ := e.Must(200, "GET", path+"/"+m["id"].(string), "", ""); got["status"] != "active" {
		t.Errorf("after the approval: got %v, want active", got["status"])
	}
	other, _ := e.pendingChange(t, e.create(t, map[string]any{"description": nearly + " A"}))
	byApprover, _ := e.As(e.Approver).Must(200, "POST", "/v1/material-changes/"+other["id"].(string)+":confirmNotDuplicate", "", `"2"`)
	if byApprover["duplicates_confirmed_by"] != e.Approver.ID.String() {
		t.Errorf("by an approver: got %v, want %s", byApprover["duplicates_confirmed_by"], e.Approver.ID)
	}
	if a := e.audits(t, other["id"].(string), "materials.change.confirm_not_duplicate"); len(a) != 1 || a[0]["confirmed_as"] != "approver" {
		t.Errorf("an approver's audit: got %v, want one, as approver", a)
	}
}

// TestConfirmRefused: nothing to confirm, confirmed already, a stale
// version, someone neither requester nor approver and a change decided are
// each refused and change nothing; an unconfirmed change is still
// rejected.
func TestConfirmRefused(t *testing.T) {
	e := setup(t)
	e.active(t, map[string]any{"description": "Machined bracket M10, zinc plated"})
	e.configure(t, similarity(70))
	plain, _ := e.pendingChange(t, e.create(t, map[string]any{"description": "Copper wire"}))
	c, _ := e.pendingChange(t, e.create(t, map[string]any{"description": nearly}))
	confirm := func(id string) string { return "/v1/material-changes/" + id + ":confirmNotDuplicate" }
	viewer := e.viewer(t)
	for name, r := range map[string]struct {
		as            pgtest.Actor
		change        map[string]any
		status        int
		code, ifMatch string
	}{
		"nothing to confirm":             {e.Tenant.Human, plain, 409, "materials.nothing_to_confirm", `"2"`},
		"a stale version":                {e.Tenant.Human, c, 412, "request.version_mismatch", `"1"`},
		"neither requester nor approver": {viewer, c, 403, "materials.confirmation_not_allowed", `"2"`},
	} {
		t.Run(name, func(t *testing.T) {
			e.As(r.as).In(t).Problem(r.status, r.code, "POST", confirm(r.change["id"].(string)), "", r.ifMatch)
		})
	}
	if got, _ := e.Must(200, "GET", "/v1/material-changes/"+c["id"].(string), "", ""); got["version"] != float64(2) || got["duplicates_confirmed_by"] != nil {
		t.Errorf("after the refusals: got version %v, confirmed by %v; want 2 and nobody", got["version"], got["duplicates_confirmed_by"])
	}
	e.Must(200, "POST", confirm(c["id"].(string)), "", `"2"`)
	e.Problem(409, "materials.nothing_to_confirm", "POST", confirm(c["id"].(string)), "", `"3"`)
	unconfirmed, _ := e.pendingChange(t, e.create(t, map[string]any{"description": nearly + " B"}))
	r := e.Pending(t, unconfirmed["id"].(string))
	e.As(e.Approver).Must(200, "POST", "/v1/approval-requests/"+r["id"].(string)+":reject", `{"comment": "A duplicate"}`, `"1"`)
	e.Problem(409, "materials.invalid_status", "POST", confirm(unconfirmed["id"].(string)), "", `"3"`)
}

// TestSimilarAtOnce: two similar materials requested at once wait for one
// another, so exactly one of them lists the other.
func TestSimilarAtOnce(t *testing.T) {
	e := setup(t)
	e.configure(t, similarity(70))
	created, statuses := make([]map[string]any, 2), make([]int, 2)
	var wg sync.WaitGroup
	for i, d := range []string{"Spacer ring 20 mm, steel", "Spacer ring 20mm steel"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i], created[i], _ = e.Do("POST", path, e.bracket(t, map[string]any{"description": d}), "")
		}()
	}
	wg.Wait()
	for i, status := range statuses {
		if status != 201 {
			t.Fatalf("create %d: got %d %v, want 201", i, status, created[i])
		}
	}
	listing := 0
	for _, m := range created {
		if c, _ := e.pendingChange(t, m); len(listed(t, c)) == 1 {
			listing++
		}
	}
	if listing != 1 {
		t.Errorf("changes listing the other: got %d, want 1", listing)
	}
}

// TestConfirmWhileApproving: an approval applied while the change's
// confirmation is being given waits for it under the change's locks and
// applies the change once it is committed, rather than refusing it as
// unconfirmed; approved or applied again, it is refused.
func TestConfirmWhileApproving(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	e.active(t, map[string]any{"description": "Machined bracket M10, zinc plated"})
	e.configure(t, similarity(70))
	m := e.create(t, map[string]any{"description": nearly})
	c, _ := e.pendingChange(t, m)
	id := uuid.MustParse(apitest.String(t, c, "id"))
	decide := materials.Approvals{Endpoints: h}
	confirmErr, approveErr := apitest.Serialized(t, e.Tenant, e.Tenant.Human,
		func(ctx context.Context) error {
			_, err := h.ConfirmNotDuplicate(ctx, id, func(int32) error { return nil })
			return err
		},
		func(ctx context.Context) error { return decide.Approved(ctx, id, uuid.Nil) })
	if confirmErr != nil || approveErr != nil {
		t.Fatalf("confirm, approve: got %v, %v; want both nil", confirmErr, approveErr)
	}
	if got, _ := e.Must(200, "GET", path+"/"+apitest.String(t, m, "id"), "", ""); got["status"] != "active" {
		t.Errorf("the material: got %v, want active", got["status"])
	}
	for name, again := range map[string]func(ctx context.Context) error{
		"approved again": func(ctx context.Context) error { return decide.Approved(ctx, id, uuid.Nil) },
		"applied again": func(ctx context.Context) error {
			_, err := h.Apply(ctx, id)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if p := problem.From(apitest.InRequest(t, e.Tenant, e.Tenant.Human, again)); p == nil || p.Code != "materials.invalid_status" {
				t.Errorf("got %v, want materials.invalid_status", p)
			}
		})
	}
}

// TestSimilarDatabaseFailures: the create's similarity check and the
// confirmation, by the requester and by an approver, fail with each of
// their statements.
func TestSimilarDatabaseFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	e.active(t, map[string]any{"description": "Machined bracket M10, zinc plated"})
	e.configure(t, similarity(70))
	c, _ := e.pendingChange(t, e.create(t, map[string]any{"description": nearly}))
	id := uuid.MustParse(c["id"].(string))
	confirm := func(ctx context.Context) error {
		_, err := h.ConfirmMaterialChangeNotDuplicate(ctx, gen.ConfirmMaterialChangeNotDuplicateParams{ID: id, IfMatch: `"2"`})
		return err
	}
	calls := map[string]func(ctx context.Context) error{
		"create": func(ctx context.Context) error {
			_, err := h.CreateMaterial(ctx, &gen.MaterialCreate{LegalEntityID: e.DE, Description: nearly + " C", BaseUnit: "EA",
				MaterialType: "trading_good", MaterialGroup: "B"}, gen.CreateMaterialParams{})
			return err
		},
		"confirm": confirm,
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
	t.Run("confirm as an approver", func(t *testing.T) { apitest.EveryFailure(t, e.Tenant, e.Approver, "confirm as an approver", confirm) })
	t.Run("outside a unit of work", func(t *testing.T) {
		if _, err := h.ConfirmNotDuplicate(context.Background(), id, func(int32) error { return nil }); err == nil {
			t.Error("confirm: got nil error, want an error")
		}
		if _, err := h.Apply(context.Background(), id); err == nil {
			t.Error("apply: got nil error, want an error")
		}
		if err := (materials.Approvals{Endpoints: h}).Approved(context.Background(), id, uuid.Nil); err == nil {
			t.Error("approved: got nil error, want an error")
		}
	})
}
