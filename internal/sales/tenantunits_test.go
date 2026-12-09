package sales_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestTenantUnits (As built V336): an order item in a unit of measure of
// the tenant's own is taken as one in a standard unit; another tenant's
// is unknown.
func TestTenantUnits(t *testing.T) {
	e := setup(t)
	pgtest.Exec(t, `INSERT INTO materials.unit_of_measure (tenant_id, id, code, name, decimals, created_by, updated_by)
		VALUES ($1, gen_random_uuid(), 'CT12', 'Carton of 12', 0, $1, $1)`, e.Tenant.ID)
	got, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.item(line{unit: "CT12"})), "")
	items, _ := got["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("the items: got %d, want 1", len(items))
	}
	item, _ := items[0].(map[string]any)
	quantity, _ := item["quantity"].(map[string]any)
	if unit := quantity["unit"]; unit != "CT12" {
		t.Errorf("the item's unit: got %v, want CT12", unit)
	}
	other := setup(t)
	other.Problem(422, "sales.unknown_unit", "POST", "/v1/sales-orders", other.direct(other.customer, "", other.item(line{unit: "CT12"})), "")
}
