package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// materialFormData is what materialFormStack adds to the tenant.
type materialFormData struct {
	f               fixture.Env
	writer, viewer  pgtest.Actor
	plant, location uuid.UUID
	bolt            string // the id of "Bolt M8", approved and kept at P100S
}

// materialFormStack is the workspace in front of a configured tenant
// whose writer creates and changes materials of company 2000: plant P100
// with its storage location P100S, and the material "Bolt M8" kept there;
// a viewer may read materials but not write them.
func materialFormStack(t *testing.T) (*stack, *materialFormData) {
	t.Helper()
	d := &materialFormData{}
	s := newStack(t, stackOptions{permissions: fixture.InventoryPermissions, extend: fixture.Inventory, seed: func(f fixture.Env) {
		d.f = f
		d.plant, d.location = f.Plant(t, f.DE, "P100")
		d.bolt, _ = f.Stock(t, f.DE, d.plant, d.location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
			Price: "2.50", Currency: "EUR", Quantity: "100"})
		d.writer = f.Person(t, "writer")
		d.viewer = roleHolder(t, f, "viewer", permReadMaterials, permReadCompanies)
	}})
	return s, d
}

// TestMaterialFormCreatesAndChanges: the writer creates a material of
// company 2000 kept at P100S with a box of 100 and a French description;
// saved, the person goes to its creation's change, the material waiting
// for approval as typed. A description another material has is refused,
// naming it, until confirmed. The approved bolt's change shows it as it
// is; sent, the person goes to its change, which waits for approval, and
// the bolt's form says so until it is decided.
func TestMaterialFormCreatesAndChanges(t *testing.T) {
	t.Parallel()
	s, d := materialFormStack(t)
	b := s.as(d.writer)
	path := ui.NewMaterialPath + "?" + ui.FieldCompany + "=" + d.f.DE.String()
	holds(t, "the new form", b.get(path).page(t).mainText(), "New material", "P100 Unit P100", "P100S Unit P100S")
	nut := url.Values{ui.FieldMaterialFormDescription: {"Hex nut M6"}, ui.FieldMaterialFormBaseUnit: {"EA"}, ui.FieldMaterialFormGroup: {"NUTS"},
		ui.FieldMaterialFormLocation: {ui.MaterialFormLocationValue(d.plant.String(), d.location.String())}, ui.FieldMaterialFormBase + "gross_weight": {"0.01"},
		ui.FieldMaterialFormBase + "weight_unit": {"KG"}, ui.FieldMaterialFormTextLang: {"fr"}, ui.FieldMaterialFormText: {"Écrou M6"},
		ui.FieldMaterialFormUnitCode: {"BOX"}, ui.FieldMaterialFormNumerator: {"100"}, ui.FieldMaterialFormDenominator: {"1"}}
	change := wentTo(t, b.do(http.MethodPost, ui.NewMaterialPath, materialSent(t, b, path, nut)), ui.MaterialChangesPath+"/", "?done=saved")
	var got string
	pgtest.Scan(t, `SELECT concat_ws('|', m.status, m.material_group, (SELECT count(*) FROM materials.storage_location_data l WHERE l.material_id = m.id),
		(SELECT numerator FROM materials.unit_conversion u WHERE u.material_id = m.id)) FROM materials.material m
		JOIN materials.material_change c ON c.material_id = m.id WHERE c.id = $1`, []any{change}, &got)
	if want := "pending|NUTS|1|100"; got != want {
		t.Errorf("the material created: got %s, want %s", got, want)
	}
	bolt := url.Values{ui.FieldMaterialFormDescription: {"Bolt M8"}, ui.FieldMaterialFormBaseUnit: {"EA"}, ui.FieldMaterialFormGroup: {"BOLTS"}}
	dup := b.do(http.MethodPost, ui.NewMaterialPath, materialSent(t, b, path, bolt))
	status(t, "a description another has", dup, http.StatusConflict)
	dp := dup.page(t)
	holds(t, "a description another has", dp.mainText(), "Bolt M8", "It is another material")
	again := formValues(dp.form(ui.NewMaterialPath))
	again.Set(ui.FieldMaterialFormConfirm, "true")
	wentTo(t, b.do(http.MethodPost, ui.NewMaterialPath, again), ui.MaterialChangesPath+"/", "?done=saved")

	edit := ui.MaterialEditPath(d.bolt)
	ep := b.get(edit).page(t)
	holds(t, "the bolt's change", ep.mainText(), "Change the material", "Trading good")
	ev := formValues(ep.form(edit))
	if ev.Get(ui.FieldMaterialFormGroup) != "BOLTS" || ev.Get(ui.FieldMaterialFormPlant) != d.plant.String() {
		t.Errorf("the bolt's change: got group %q and plant %q, want BOLTS at P100", ev.Get(ui.FieldMaterialFormGroup), ev.Get(ui.FieldMaterialFormPlant))
	}
	ev.Set(ui.FieldMaterialFormDescription, "Bolt M8 zinc")
	waits := wentTo(t, b.do(http.MethodPost, edit, ev), ui.MaterialChangesPath+"/", "?done=saved")
	var pending string
	pgtest.Scan(t, `SELECT status FROM materials.material_change WHERE id = $1 AND material_id = $2 AND kind = 'update'`, []any{waits, d.bolt}, &pending)
	if pending != "pending" {
		t.Errorf("the bolt's change: got %q, want it pending", pending)
	}
	holds(t, "the bolt waiting", b.get(edit).page(t).mainText(), "Waiting for approval", "Open the waiting change")
}

// TestMaterialFormRefusals: what the API refuses is said beside what was
// typed (a unit, a group it does not know, a material changed meanwhile,
// a change that changes nothing); a viewer gets neither form, on GET or
// POST, with 403; each route calls only what its inventory lists.
func TestMaterialFormRefusals(t *testing.T) {
	t.Parallel()
	s, d := materialFormStack(t)
	b := s.as(d.writer)
	path := ui.NewMaterialPath + "?" + ui.FieldCompany + "=" + d.f.DE.String()
	edit := ui.MaterialEditPath(d.bolt)
	rec := recordCalls(t, s)
	for route, from := range map[string]string{"GET " + ui.NewMaterialPath: path, "GET " + materialFormEditPattern: edit} {
		rec.take()
		status(t, route, b.get(from), http.StatusOK)
		inventoried(t, route, rec.take())
	}
	form := materialSent(t, b, path, url.Values{ui.FieldMaterialFormDescription: {"Washer"}, ui.FieldMaterialFormBaseUnit: {"ZZZ"}, ui.FieldMaterialFormGroup: {"X"}})
	rec.take()
	r := b.do(http.MethodPost, ui.NewMaterialPath, form)
	inventoried(t, "POST "+ui.NewMaterialPath, rec.take())
	status(t, "a unit the API does not know", r, http.StatusUnprocessableEntity)
	holds(t, "a unit the API does not know", r.page(t).mainText(), "The material was not saved", "not a unit of measure the ERP knows")
	same := materialSent(t, b, edit, nil)
	rec.take()
	nothing := b.do(http.MethodPost, edit, same)
	inventoried(t, "POST "+materialFormEditPattern, rec.take())
	status(t, "a change of nothing", nothing, http.StatusUnprocessableEntity)
	holds(t, "a change of nothing", nothing.page(t).mainText(), "would leave the material as it is")
	same.Set(ui.FieldIfMatch, `"999"`)
	same.Set(ui.FieldIdempotency, uuid.NewString())
	same.Set(ui.FieldMaterialFormGroup, "OTHER")
	stale := b.do(http.MethodPost, edit, same)
	status(t, "a change at an old version", stale, http.StatusPreconditionFailed)
	holds(t, "a change at an old version", stale.page(t).mainText(), "Someone changed the material meanwhile")
	status(t, "a material that is none", b.get(ui.MaterialEditPath(uuid.NewString())), http.StatusNotFound)
	v := s.as(d.viewer)
	sent := url.Values{"csrf_token": {v.csrf()}, ui.FieldIdempotency: {uuid.NewString()}}
	for name, r := range map[string]response{"the new form": v.get(ui.NewMaterialPath), "the change's form": v.get(edit),
		"a new material sent": v.do(http.MethodPost, ui.NewMaterialPath, sent), "a change sent": v.do(http.MethodPost, edit, sent)} {
		status(t, "a viewer, "+name, r, http.StatusForbidden)
		rp := r.page(t)
		holds(t, "a viewer, "+name, rp.mainText(), "You may not change materials")
		if byID(rp, "materialform") != nil {
			t.Errorf("a viewer, %s: the page holds the form", name)
		}
	}
	if strings.Contains(s.logs.String(), "Bolt") {
		t.Error("the logs hold a material's description")
	}
}
