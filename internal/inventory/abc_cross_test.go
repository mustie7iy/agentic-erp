package inventory_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
)

// withRepairs is withReasons with an issue to a cost center (201)
// requiring a reason, REPAIR, and a cost of goods sold account for a
// delivery's goods issue (601) of class 3000.
func withRepairs(c *config.Config) {
	withReasons(c)
	c.Inventory.MovementTypes = append(c.Inventory.MovementTypes, config.MovementTypeReasons{MovementType: "201", ReasonRequired: true,
		Reasons: []config.MovementReason{{Code: "REPAIR", Description: "Repair job"}}})
	c.Company("2000").AccountDetermination.Inventory[0].CostOfGoodsSold = "515000"
}

// TestABCConsumptionReasonsAndParts (batch 101S integration: the count
// planning agent classes by the ABC analysis's rule, S2e2, beside batch
// 100S's movement reasons, S1c2, and a delivery's partial goods issues,
// S2b5): the analysis counts each posted movement once, an issue naming
// a reason as any other, and a delivery's parts, each its own material
// document (601, as shipping posts them through IssueForDelivery), once
// each, a part's reversal (602) taking it out. The analysis reads no
// reason today: the reasoned issue guards against a join or filter on
// reasons counting it twice or not at all later. At 2.00 an EA: 10 issued
// for a repair (20.00), parts of 6 and 4 (12.00, 8.00), the 4 reversed:
// 32.00.
func TestABCConsumptionReasonsAndParts(t *testing.T) {
	s := abcScene{env: setupConfigured(t, withRepairs, abcPerms...)}
	s.a, s.b, s.c = s.indicator(t, s.p1, "A", 90), s.indicator(t, s.p1, "B", 180), s.indicator(t, s.p1, "C", 365)
	s.post(t, "561", s.item("100", "EA", nil))
	s.post(t, "201", s.item("10", "EA", map[string]any{"cost_center_id": s.c1, "reason_code": "REPAIR"}))
	h := endpoints(t)
	part := []inventory.DeliveryItem{{MaterialID: uuid.MustParse(s.bracket), PlantID: s.p1, StorageLocationID: s.s1, Quantity: "6", Unit: "EA"}}
	if err := apitest.Committed(t, s.Tenant, s.Tenant.Human, func(ctx context.Context) error {
		if _, err := h.IssueForDelivery(ctx, "OD1", part); err != nil {
			return err
		}
		part[0].Quantity = "4"
		second, err := h.IssueForDelivery(ctx, "OD1", part)
		if err != nil {
			return err
		}
		_, err = h.ReverseForDelivery(ctx, second.ID, "OD1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Must(200, "GET", abcAnalysis+s.window(), "", "")
	if lines, want := s.abcLines(t, got), "bracket A A create 32.00"; lines != want {
		t.Errorf("the bracket's line: got %q, want %q", lines, want)
	}
	if total := got["total_consumption"].(map[string]any)["amount"]; total != "32.00" {
		t.Errorf("the plant's consumption: got %v, want 32.00", total)
	}
}
