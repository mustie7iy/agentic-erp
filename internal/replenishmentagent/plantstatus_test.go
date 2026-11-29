package replenishmentagent_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
	"github.com/mustie7iy/agentic-erp/internal/recommend"
	"github.com/mustie7iy/agentic-erp/internal/replenishmentagent"
)

// TestReviewPlantStatus (ADR-0082 As built S1a5): the check reads the
// proposal's material itself and refuses a recommendation on it while its
// status at the run's plant refuses purchasing on the run's day, telling
// why; a status at another plant, one in force from a later day, one that
// refuses sales alone, or none, lets the order through; a material the
// check cannot read refuses it too.
func TestReviewPlantStatus(t *testing.T) {
	order := rec(ra, "order", "Order 30 EA from supplier "+s2+" by 2026-11-21: contract "+con1+" item 1\n"+measures+"\nWhy: the contract's 1.05 CAD.")
	other := `{"id": "` + hinge + `", "plants": [{"plant_id": "01a1aa00-0000-7000-8000-0000000000ff", "status": {"code": "NP", "blocks": ["purchasing"]}}]}`
	for name, c := range map[string]struct {
		hinge   string
		refused string // what the refusal says; "" when the order is made
	}{
		"refusing purchasing at the plant": {material(hinge, `{"code": "NP", "description": "Not purchased here", "blocks": ["purchasing"]}`), "status NP"},
		"from the run's day":               {material(hinge, `{"code": "NP", "valid_from": "2026-11-20", "blocks": ["purchasing", "planning"]}`), "status NP"},
		"from a later day":                 {material(hinge, `{"code": "NP", "valid_from": "2026-11-21", "blocks": ["purchasing"]}`), ""},
		"refusing sales alone":             {material(hinge, `{"code": "NS", "blocks": ["sales"]}`), ""},
		"at another plant":                 {other, ""},
		"none":                             {material(hinge, ""), ""},
		"a material read not in its shape": {`{"plants": 7}`, "material " + hinge + " of the proposal"},
	} {
		t.Run(name, func(t *testing.T) {
			a := &fakeAPI{hinge: c.hinge}
			model := llmtest.New(t, llmtest.Tool("getRequisition", map[string]any{"id": ra}), llmtest.Tool("getContract", map[string]any{"id": con1}),
				llmtest.Tool("getBusinessPartner", map[string]any{"id": s2}), order, llmtest.Final("Done."))
			res, err := (&replenishmentagent.Agent{LLM: model.Runner(), API: client(t, a)}).Review(context.Background(), run)
			if err != nil {
				t.Fatal(err)
			}
			if c.refused == "" {
				if want := []recommend.Made{{ID: "r1", ObjectType: "requisition", ObjectID: ra, Kind: "order"}}; !slices.Equal(res.Recommendations, want) || res.Refused != 0 {
					t.Errorf("got %v, refused %d, want %v", res.Recommendations, res.Refused, want)
				}
				return
			}
			if len(res.Recommendations) != 0 || res.Refused != 1 {
				t.Errorf("got %v, refused %d, want none made and one refused", res.Recommendations, res.Refused)
			}
			if last := model.Requests[len(model.Requests)-1]; !strings.Contains(last, c.refused) {
				t.Errorf("the refusal: got %s, want it to say %q", last, c.refused)
			}
		})
	}
}
