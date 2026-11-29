package mrp_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestPlanningRunPlantStatus (ADR-0082 As built S1a5): a run leaves out a
// material whose status at the plant refuses planning on the company's
// day, as it does an inactive one, and its earlier open proposal is
// withdrawn as any is; a status that refuses purchasing alone, or one in
// force from a later day, leaves it planned.
func TestPlanningRunPlantStatus(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Materials.PlantStatuses = []config.PlantStatus{{Code: "NP", Description: "Not purchased here", Purchasing: config.BlockRefuse},
			{Code: "NM", Description: "Not planned here", Planning: config.BlockRefuse}}
	})
	e.plan(t, e.bracket, "250")
	status := func(code, from string) {
		pgtest.Exec(t, `UPDATE materials.plant_data SET status = nullif($3, ''), status_valid_from = nullif($4, '')::date
			WHERE material_id = $1 AND plant_id = $2`, e.bracket, e.p1, code, from)
	}
	for _, c := range []struct{ name, code, from, want string }{
		{"a status refusing purchasing alone", "NP", "", "0 200 0 50 PR100000"},
		{"a planning status from a later day", "NM", "2099-01-01", "0 200 0 50 PR100001"},
		{"a planning status in force", "NM", "", "none"},
		{"the status lifted", "", "", "0 200 0 50 PR100002"},
	} {
		t.Run(c.name, func(t *testing.T) {
			status(c.code, c.from)
			r := e.run(t)
			if got := line(t, r, e.bracket); got != c.want {
				t.Errorf("the bracket's line: got %s, want %s", got, c.want)
			}
		})
	}
	status("NM", "")
	r := e.run(t)
	if got := fmt.Sprint(r["materials_planned"], " ", r["proposals_created"], " ", r["proposals_replaced"]); got != "0 0 1" {
		t.Errorf("a run after the status: got planned, created and replaced %s, want 0 0 1 (the open proposal withdrawn)", got)
	}
}
