package web

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// materialPermissions are what the materials' pages need besides the
// stack's own and the inventory fixture's.
var materialPermissions = append([]string{permReadStock, permMrpPlanRead}, fixture.InventoryPermissions...)

// materialData is what the materials' tests find: the stocked material
// Bolt M8 by id and number, and the waiting creation of Bolt M8 zinc,
// similar to it, which its requester (the signed-in approver) must
// confirm no duplicate.
type materialData struct {
	bolt, number, zinc string
}

// materialsExtend gives the inventory fixture's configuration a duplicate
// check of similar descriptions (ADR-0082 As built S1b2), the lowest
// threshold the configuration takes.
func materialsExtend(c *config.Config) {
	fixture.Inventory(c)
	c.Materials.DuplicateCheck.SimilarityThreshold = config.MinSimilarityThreshold
}

// materialsStack is the workspace in front of a configured tenant whose
// approver reads and requests materials, reads their stock, valuation and
// planning: Bolt M8 kept at plant P100 of company 2000, and the waiting
// creation of Bolt M8 zinc the approver asked for.
func materialsStack(t *testing.T) (*stack, *materialData) {
	t.Helper()
	d := &materialData{}
	s := newStack(t, stackOptions{permissions: materialPermissions, extend: materialsExtend, seed: func(f fixture.Env) {
		plant, location := f.Plant(t, f.DE, "P100")
		d.bolt, d.number = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bolt M8", Unit: "EA", Group: "BOLTS", Control: "moving_average",
			Price: "2.50", Currency: "EUR", Quantity: "100"})
		m, _ := f.As(f.Approver).Must(201, "POST", "/v1/materials", fmt.Sprintf(`{"legal_entity_id": %q, "description": "Bolt M8 zinc", "base_unit": "EA",
			"material_type": "trading_good", "material_group": "BOLTS", "plants": [{"plant_id": %q}]}`, f.DE, plant), "")
		d.zinc = m["pending_change_id"].(string)
	}})
	return s, d
}

// TestMaterials: against the real API, the list finds the material; its
// page shows it with each part; the changes' list shows the waiting
// creation of a similar material, whose requester confirms it no
// duplicate on its page. Each route calls only the operations its
// inventory lists.
func TestMaterials(t *testing.T) {
	t.Parallel()
	s, d := materialsStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)

	l := b.get(ui.MaterialsFor(url.Values{ui.FieldStatus: {"active"}}))
	status(t, "the list", l, http.StatusOK)
	holds(t, "the list", l.page(t).mainText(), d.number+" Bolt M8 Trading good BOLTS EA P100 Active", "New material")
	inventoried(t, "GET /materials", rec.take())

	id := uuid.MustParse(d.bolt)
	for tab, want := range map[string]string{"": "P100 Unit P100 2000 P100S Unit P100S", ui.MaterialTabUnits: "EA",
		ui.MaterialTabStock: "100 EA", ui.MaterialTabValuation: "Moving average price 2.50 EUR", ui.MaterialTabPlanning: "no planning data",
		ui.MaterialTabChanges: "Creation Applied"} {
		r := b.get(ui.MaterialTabPath(d.bolt, tab))
		status(t, "the material "+tab, r, http.StatusOK)
		holds(t, "the material "+tab, r.page(t).mainText(), "Material "+d.number+" Active", want)
		inventoried(t, "GET /materials/{id}", rec.take())
	}
	_ = id
	holds(t, "the material saved", b.get(ui.MaterialPath(d.bolt)+"?done=saved").page(t).mainText(), "Done The material was saved.")
	inventoried(t, "GET /materials/{id}", rec.take())

	c := b.get(ui.MaterialChangesPath)
	status(t, "the changes", c, http.StatusOK)
	holds(t, "the changes", c.page(t).mainText(), "Bolt M8 zinc", "Creation Waiting for approval Duplicate check open")
	inventoried(t, "GET /material-changes", rec.take())

	path := ui.MaterialChangePath(d.zinc)
	p := b.get(path).page(t)
	holds(t, "the change", p.mainText(), "Similar description", "Confirm it is no duplicate")
	inventoried(t, "GET /material-changes/{id}", rec.take())
	form := p.form(ui.MaterialChangeConfirmPath(d.zinc))
	r := b.do(http.MethodPost, ui.MaterialChangeConfirmPath(d.zinc), url.Values{"csrf_token": {field(form, "csrf_token")},
		"if_match": {field(form, "if_match")}, "idempotency_key": {field(form, "idempotency_key")}})
	if r.status != http.StatusSeeOther || r.location() != path+"?done=confirmed" {
		t.Fatalf("confirmed: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /material-changes/{id}/confirm-not-duplicate", rec.take())
	done := b.get(r.location()).page(t)
	holds(t, "confirmed", done.mainText(), "The new material was confirmed no duplicate.", "Confirmed no duplicate")
	if offeredForm(done, ui.MaterialChangeConfirmPath(d.zinc)) != nil {
		t.Error("confirmed: the confirmation is still offered")
	}
}
