package sales_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// withPlantStatuses adds two plant statuses to setup's configuration
// (ADR-0082 As built S1a5): NS refuses sales, NP purchasing alone.
func withPlantStatuses(c *config.Config) {
	outputCodes(c)
	c.Materials.PlantStatuses = []config.PlantStatus{{Code: "NS", Description: "Not sold from here", Sales: config.BlockRefuse},
		{Code: "NP", Description: "Not purchased here", Purchasing: config.BlockRefuse}}
}

// atPlant extends the material to the plant with the status from the
// day, each "" for none, as an approved material change would.
func (e env) atPlant(t *testing.T, material, plant uuid.UUID, status, from string) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO materials.plant_data (tenant_id, material_id, plant_id, legal_entity_id, created_by, status, status_valid_from)
		VALUES ($1, $2, $3, $4, $5, nullif($6, ''), nullif($7, '')::date) ON CONFLICT (tenant_id, material_id, plant_id)
		DO UPDATE SET status = EXCLUDED.status, status_valid_from = EXCLUDED.status_valid_from`, e.Tenant.ID, material, plant, e.DE, e.Tenant.Human.ID, status, from)
}

// TestPlantStatusRefusesSales: a new sales order item of a material whose
// status at the order's plant refuses sales, in force on the company's
// day, is refused naming its material, directly, added by a change or
// taken from a quotation (naming the quotation); before the valid-from
// day, with a status refusing purchasing alone, or on a quotation, which
// has no plant, it is taken; an item the order kept from before is
// changed as before.
func TestPlantStatusRefusesSales(t *testing.T) {
	e := setupWith(t, withPlantStatuses)
	plant := e.plant(t, "P1", "")
	bracket := e.material(t, "100000001", "active")
	e.atPlant(t, bracket, plant, "", "")
	price := `, "unit_price": {"amount": "3.00", "currency": "EUR"}`
	item := e.ofMaterial(bracket, "2 EA", price)
	before, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", item), "")
	quoted := e.accepted(t, e.customer, item, e.item(line{}))
	e.atPlant(t, bracket, plant, "NS", "")
	got := e.Problem(422, "sales.material_blocked_at_plant", "POST", "/v1/sales-orders", e.direct(e.customer, "", item), "")
	if field(got) != "items[0].material_id" {
		t.Errorf("field: got %v, want items[0].material_id", field(got))
	}
	id := before["id"].(string)
	added := e.Problem(422, "sales.material_blocked_at_plant", "POST", changing(id), fmt.Sprintf(`{"new_items": [%s]}`, item), e.version(t, id))
	if field(added) != "new_items[0].material_id" {
		t.Errorf("the added item's field: got %v, want new_items[0].material_id", field(added))
	}
	e.Must(200, "POST", changing(id), changeBody("", itemChange("1 3 EA", "")), e.version(t, id))
	fromQuoted := e.Problem(422, "sales.material_blocked_at_plant", "POST", "/v1/sales-orders", fromQuotation(quoted), "")
	if field(fromQuoted) != "quotation_id" {
		t.Errorf("the order from the quotation's field: got %v, want quotation_id", field(fromQuoted))
	}
	e.Must(201, "POST", "/v1/quotations", e.body(e.customer, far, item), "")
	for name, c := range map[string]struct{ status, from string }{
		"before its valid-from day":    {"NS", "2099-01-01"},
		"a status refusing purchasing": {"NP", ""},
		"the status lifted":            {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			e.atPlant(t, bracket, plant, c.status, c.from)
			e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", item), "")
		})
	}
	e.Must(201, "POST", "/v1/sales-orders", fromQuotation(quoted), "")
}

// TestPlantStatusFromQuotationFailures: an order from a quotation whose
// material has a status at the order's plant, in force from a later day,
// fails rather than being taken unjudged with each of its database
// statements failing in turn.
func TestPlantStatusFromQuotationFailures(t *testing.T) {
	e := setupWith(t, withPlantStatuses)
	plant := e.plant(t, "P1", "")
	bracket := e.material(t, "100000001", "active")
	quoted := uuid.MustParse(e.accepted(t, e.customer, e.ofMaterial(bracket, "2 EA", `, "unit_price": {"amount": "3.00", "currency": "EUR"}`)))
	e.atPlant(t, bracket, plant, "NS", "2099-01-01")
	h := endpoints(t, time.Now())
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "an order from the quotation", func(ctx context.Context) error {
		_, err := h.CreateSalesOrder(ctx, &gen.SalesOrderCreate{QuotationID: gen.NewOptUUID(quoted)}, gen.CreateSalesOrderParams{})
		return err
	})
}
