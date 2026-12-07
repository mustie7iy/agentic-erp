package inventory_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// refusedByStatus checks err is movable's refusal.
func refusedByStatus(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "refuses its goods movements") {
		t.Errorf("%s: got %v, want it refused by the plant status", what, err)
	}
}

// stepRefused posts the order's goods issue or receipt at its version and
// checks it is refused by the plant status.
func (e env) stepRefused(t *testing.T, o map[string]any, action string) {
	t.Helper()
	_, tag := e.Must(200, "GET", transports+"/"+o["id"].(string), "", "")
	e.Problem(422, "inventory.material_blocked_at_plant", "POST", transports+"/"+o["id"].(string)+":"+action, "", tag)
}

// TestPlantStatusEntryPoints (ADR-0082 As built V330): the entry points
// besides a person's movement, a delivery's goods issue and a purchase
// order's receipt and return are refused under a status refusing goods
// movements too, each through write or lock: a stock transport order's
// issue at the supplying plant and its receipt at the receiving plant, a
// customer's return (653) and an SAP migration's initial entry (561); with
// the status lifted the same step is posted.
func TestPlantStatusEntryPoints(t *testing.T) {
	e := setupConfigured(t, withMovementStatuses, transportPerms...)
	h := endpoints(t)
	e.post(t, "561", e.item("10", "EA", nil))
	o := e.transport(t, e.transportItem(e.bracket, "1", "EA", nil))
	plantStatus(t, e.bracket, e.p1, "NM", "")
	e.stepRefused(t, o, "postGoodsIssue")
	plantStatus(t, e.bracket, e.p1, "", "")
	e.step(t, o, "postGoodsIssue")
	plantStatus(t, e.bracket, e.p2, "NM", "")
	e.stepRefused(t, o, "postGoodsReceipt")
	plantStatus(t, e.bracket, e.p2, "", "")
	e.step(t, o, "postGoodsReceipt")

	plantStatus(t, e.bracket, e.p1, "NM", "")
	back := []inventory.DeliveryItem{{MaterialID: uuid.MustParse(e.bracket), PlantID: e.p1, StorageLocationID: e.s1, Quantity: "1", Unit: "EA"}}
	costs := func(context.Context) ([]*money.Minor, error) { return []*money.Minor{nil}, nil }
	refusedByStatus(t, "a customer's return", apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		_, err := h.ReceiveForReturn(ctx, "RO1", time.Now(), back, costs)
		return err
	}))
	migrated := e.material(t, "Migrated bracket", "trading_good", true)
	plantStatus(t, migrated, e.p1, "NM", "")
	refusedByStatus(t, "an SAP migration's initial entry", apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		_, err := h.TakeOver(ctx, e.takeOver(migrated, inventory.MovingAverage, "2.00", inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "5"}))
		return err
	}))
}

// TestPlantStatusRefusesIntercompanyIssue (As built V330): an
// intercompany order's goods issue (643) at the supplying plant is
// refused under a status refusing goods movements there.
func TestPlantStatusRefusesIntercompanyIssue(t *testing.T) {
	e := setupIntercompanyWith(t, func(c *config.Config) {
		intercompany(c)
		movementStatuses(c)
	})
	o := e.released(t)
	plantStatus(t, e.widget, e.p3, "NM", "")
	e.issueRefused(t, o, 422, "inventory.material_blocked_at_plant")
	plantStatus(t, e.widget, e.p3, "", "")
	e.issue(t, o, 200)
}
