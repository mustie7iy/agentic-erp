package inventory_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// movementStatuses are two plant statuses (ADR-0082 As built V330): NM
// refusing goods movements, NP refusing purchasing alone.
func movementStatuses(c *config.Config) {
	c.Materials.PlantStatuses = []config.PlantStatus{{Code: "NM", Description: "Not moved here", GoodsMovements: config.BlockRefuse},
		{Code: "NP", Description: "Not purchased here", Purchasing: config.BlockRefuse}}
}

// withMovementStatuses is valued with movementStatuses.
func withMovementStatuses(c *config.Config) {
	valued(c)
	movementStatuses(c)
}

// plantStatus gives the material the status at the plant from the day
// ("" for none, or at once), as an approved material change does.
func plantStatus(t *testing.T, material string, plant uuid.UUID, code, from string) {
	t.Helper()
	pgtest.Exec(t, `UPDATE materials.plant_data SET status = nullif($3, ''), status_valid_from = nullif($4, '')::date
		WHERE material_id = $1 AND plant_id = $2`, material, plant, code, from)
}

// TestPlantStatusRefusesGoodsMovements (ADR-0082 As built V330): while
// the bracket's status at P1 refuses goods movements, every movement a
// person posts of it there is refused naming the material, the plant and
// the status, a transfer into P1 too, and so is a delivery's goods issue
// (IssueForDelivery, which shipping posts); before the status's
// valid-from day, at another plant, and with a status refusing purchasing
// alone, the same movement is posted. A reversal of a movement posted
// before and a count's differences are posted under the status, and the
// stock stays visible.
func TestPlantStatusRefusesGoodsMovements(t *testing.T) {
	e := setupConfigured(t, withMovementStatuses, countPerms...)
	e.post(t, "561", e.item("10", "EA", nil))
	e.post(t, "561", e.item("5", "EA", map[string]any{"plant_id": e.p2, "storage_location_id": e.s3}))
	plantStatus(t, e.bracket, e.p1, "NM", "2099-01-01")
	before := e.post(t, "201", e.item("1", "EA", map[string]any{"cost_center_id": e.c1}))
	plantStatus(t, e.bracket, e.p1, "NM", "")
	refused := map[string]struct {
		movementType string
		over         map[string]any
	}{
		"an initial entry":                   {"561", nil},
		"an issue to a cost center":          {"201", map[string]any{"cost_center_id": e.c1}},
		"a scrapping":                        {"551", map[string]any{"cost_center_id": e.c1}},
		"a transfer between locations":       {"311", map[string]any{"to_storage_location_id": e.s2}},
		"a transfer into quality inspection": {"322", nil},
		"a transfer from P2 into P1":         {"301", map[string]any{"plant_id": e.p2, "storage_location_id": e.s3, "to_plant_id": e.p1, "to_storage_location_id": e.s1}},
	}
	for name, c := range refused {
		t.Run(name, func(t *testing.T) {
			got := e.Problem(422, "inventory.material_blocked_at_plant", "POST", docs, body(t, c.movementType, e.item("1", "EA", c.over)), "")
			detail, _ := got["detail"].(string)
			for _, want := range []string{"Material MA2000-", "status NM (Not moved here)", "at plant P1"} {
				if !strings.Contains(detail, want) {
					t.Errorf("detail: got %q, want it to name %q", detail, want)
				}
			}
		})
	}
	h := endpoints(t)
	issue := []inventory.DeliveryItem{{MaterialID: uuid.MustParse(e.bracket), PlantID: e.p1, StorageLocationID: e.s1, Quantity: "1", Unit: "EA"}}
	err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		_, err := h.IssueForDelivery(ctx, "OD1", issue)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "refuses its goods movements") {
		t.Errorf("a delivery's goods issue: got %v, want it refused", err)
	}
	e.post(t, "201", e.item("1", "EA", map[string]any{"plant_id": e.p2, "storage_location_id": e.s3, "cost_center_id": e.c1}))
	plantStatus(t, e.bracket, e.p1, "NP", "")
	e.post(t, "201", e.item("1", "EA", map[string]any{"cost_center_id": e.c1}))
	plantStatus(t, e.bracket, e.p1, "NM", "")
	e.reverse(t, before, "", 200)
	if got := e.stock(t, e.s1, ""); got != "9 EA" {
		t.Errorf("the stock at S1 after the issue's reversal: got %q, want 9 EA", got)
	}
	id := e.count(t, e.bracket)["id"].(string)
	e.enter(t, id, 200, [3]string{"1", "7", "EA"})
	e.postDiffs(t, id, 200)
	if got := e.stock(t, e.s1, ""); got != "7 EA" {
		t.Errorf("the stock at S1 after the count's difference: got %q, want 7 EA", got)
	}
}

// TestPlantStatusMovementFailures: a posting of a material with a status
// at its plant reads the configuration for it, and fails with each of its
// database statements in turn, that read among them.
func TestPlantStatusMovementFailures(t *testing.T) {
	e := setupConfigured(t, withMovementStatuses, perms...)
	e.post(t, "561", e.item("10", "EA", nil))
	plantStatus(t, e.bracket, e.p1, "NP", "")
	h := endpoints(t)
	call := func(ctx context.Context) error {
		_, err := h.CreateMaterialDocument(ctx, &gen.MaterialDocumentCreate{MovementType: "201", Items: []gen.MaterialDocumentItemInput{{
			MaterialID: uuid.MustParse(e.bracket), PlantID: e.p1, StorageLocationID: e.s1, Quantity: gen.Quantity{Value: "1", Unit: "EA"},
			CostCenterID: gen.NewOptUUID(e.c1)}}}, gen.CreateMaterialDocumentParams{})
		return err
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "post under a status", call)
}

// TestPlantStatusRefusesOrderReceipts (ADR-0082 As built V330): a
// purchase order's goods receipt of the bracket into P1 posted on a day
// before its status there refuses goods movements is received; from the
// status's day a receipt and a return to the supplier of an order made
// before are refused, the purchasing status notwithstanding, while the
// receipt posted before is still reversed.
func TestPlantStatusRefusesOrderReceipts(t *testing.T) {
	e := setupOrdersWith(t, func(c *config.Config) {
		receiving(c)
		movementStatuses(c)
	})
	po := e.stockOrder(t, "PO-1", "EUR")
	plantStatus(t, e.bracket, e.p1, "NM", "2026-11-03")
	gr := e.receive(t, po, 1, "10")
	plantStatus(t, e.bracket, e.p1, "NM", e.day)
	e.Problem(422, "inventory.material_blocked_at_plant", "POST", "/v1/goods-receipts", e.receipt(t, po, "", 1, "5"), "")
	e.Problem(422, "inventory.material_blocked_at_plant", "POST", "/v1/goods-receipts", e.receipt(t, po, "122", 1, "1"), "")
	e.Must(200, "POST", "/v1/goods-receipts/"+gr["id"].(string)+":reverse", "", e.receiptTag(t, gr))
}
