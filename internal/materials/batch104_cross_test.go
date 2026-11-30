package materials_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
)

// Batch 104S's cross-lane checks of the material duplicate check (S1b2)
// against the create's other checks and a material's status at a plant
// (S1a5, batch 103S).

// TestExactChecksWithSimilarity: with the check for similar descriptions
// off and on, a material of another's very description is refused unless
// confirmed (409 materials.duplicate_description) and one with another's
// GTIN is refused (409 materials.gtin_taken), as before S1b2.
func TestExactChecksWithSimilarity(t *testing.T) {
	for name, check := range map[string]config.Materials{"the check off": {}, "the check on": similarity(70)} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			e.configure(t, check)
			e.active(t, map[string]any{"base_unit_measures": map[string]any{"gtin": eachGTIN}, "alternative_units": nil})
			e.Problem(409, "materials.duplicate_description", "POST", path, e.bracket(t, map[string]any{"description": "machined  BRACKET m10"}), "")
			e.Problem(409, "materials.gtin_taken", "POST", path, e.bracket(t, map[string]any{"description": "Copper wire",
				"base_unit_measures": map[string]any{"gtin": eachGTIN0}, "alternative_units": nil}), "")
		})
	}
}

// TestPlantStatusChangeNeedsNoConfirmation: with the check for similar
// descriptions on, a change of a material's status at a plant, a material
// with a similar one beside it, asks for no confirmation that it is no
// duplicate, and its approval is not refused as unconfirmed: the status
// is set.
func TestPlantStatusChangeNeedsNoConfirmation(t *testing.T) {
	e := setup(t)
	e.configure(t, config.Materials{PlantStatuses: statuses.PlantStatuses, DuplicateCheck: similarity(70).DuplicateCheck})
	e.active(t, map[string]any{"description": "Machined bracket M10, zinc plated"})
	similar := e.create(t, map[string]any{"description": nearly, "alternative_units": nil})
	c, tag := e.pendingChange(t, similar)
	if c["duplicate_confirmation_required"] != true {
		t.Fatalf("the similar material's create: got confirmation required %v, want true", c["duplicate_confirmation_required"])
	}
	e.Must(200, "POST", "/v1/material-changes/"+apitest.String(t, c, "id")+":confirmNotDuplicate", "", tag)
	e.Approve(t, apitest.String(t, c, "id"))
	ch := e.change(t, apitest.String(t, similar, "id"), mustJSON(t, map[string]any{"plants": e.atP1("NP", "")}))
	if ch["duplicate_confirmation_required"] != false {
		t.Errorf("the plant status change: got confirmation required %v, want false", ch["duplicate_confirmation_required"])
	}
	e.Approve(t, apitest.String(t, ch, "id"))
	m, _ := e.Must(200, "GET", path+"/"+apitest.String(t, similar, "id"), "", "")
	if got, want := plantStatus(t, m, "P1"), "NP Not purchased here <nil> [purchasing]"; got != want {
		t.Errorf("status at P1: got %s, want %s", got, want)
	}
}
