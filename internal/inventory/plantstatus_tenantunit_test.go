package inventory_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestPlantStatusTenantUnit (batch 114 S: V330 x V336): the bracket
// moved in the tenant's own carton of twelve (ADR-0082 As built V336)
// under a status at P1 refusing goods movements: a receipt and a transfer
// in cartons are refused, while a receipt posted before is reversed and a
// count entered in cartons (two, 24 against a book of 25) posts its
// difference; with the status lifted the receipt and the transfer in
// cartons are posted, the stock kept in the base unit.
func TestPlantStatusTenantUnit(t *testing.T) {
	e := setupConfigured(t, withMovementStatuses, countPerms...)
	// Written in the tenant's session, as the API writes them:
	// materials.unit_known reads a tenant's units under row-level security.
	pgtest.Exec(t, `WITH s AS (SELECT set_config('app.tenant_id', $1::text, true)),
		u AS (INSERT INTO materials.unit_of_measure (tenant_id, id, code, name, decimals, created_by, updated_by)
			SELECT $1::uuid, gen_random_uuid(), 'CT12', 'Carton of 12', 0, $3::uuid, $3::uuid FROM s)
		INSERT INTO materials.unit_conversion (tenant_id, material_id, uom_code, numerator, denominator, created_by)
		SELECT $1::uuid, $2::uuid, 'CT12', 12, 1, $3::uuid FROM s`, e.Tenant.ID, e.bracket, e.Tenant.Human.ID)
	e.post(t, "561", e.item("2", "CT12", nil), e.item("1", "EA", nil))
	before := e.post(t, "561", e.item("1", "CT12", nil))
	plantStatus(t, e.bracket, e.p1, "NM", "")
	for name, c := range map[string]struct {
		movementType string
		over         map[string]any
	}{
		"a receipt in cartons":  {"561", nil},
		"a transfer in cartons": {"311", map[string]any{"to_storage_location_id": e.s2}},
	} {
		t.Run(name, func(t *testing.T) {
			e.Problem(422, "inventory.material_blocked_at_plant", "POST", docs, body(t, c.movementType, e.item("1", "CT12", c.over)), "")
		})
	}
	e.reverse(t, before, "", 200)
	id := e.count(t, e.bracket)["id"].(string)
	e.enter(t, id, 200, [3]string{"1", "2", "CT12"})
	e.postDiffs(t, id, 200)
	if got := e.stock(t, e.s1, ""); got != "24 EA" {
		t.Errorf("the stock at S1 after the reversal and the count under the status: got %q, want 24 EA", got)
	}
	plantStatus(t, e.bracket, e.p1, "", "")
	e.post(t, "561", e.item("1", "CT12", nil))
	e.post(t, "311", e.item("1", "CT12", map[string]any{"to_storage_location_id": e.s2}))
	if got, moved := e.stock(t, e.s1, ""), e.stock(t, e.s2, ""); got != "24 EA" || moved != "12 EA" {
		t.Errorf("the stock at S1 and S2 with the status lifted: got %q and %q, want 24 EA and 12 EA", got, moved)
	}
}

// TestTenantUnitErasedWithBatchCounts (batch 114 S: V336 x S2c5): the
// tenant's erasure deletes a unit of its own after the rows naming it, a
// count of a batch-managed material entered in it (batch 112 S's
// count_item.batch_id) and the movements its difference posted among
// them, as it erased a row referenced by a foreign key.
func TestTenantUnitErasedWithBatchCounts(t *testing.T) {
	e := batchCountSetup(t)
	pgtest.Exec(t, `WITH s AS (SELECT set_config('app.tenant_id', $1::text, true)),
		u AS (INSERT INTO materials.unit_of_measure (tenant_id, id, code, name, decimals, created_by, updated_by)
			SELECT $1::uuid, gen_random_uuid(), 'CT12', 'Carton of 12', 0, $3::uuid, $3::uuid FROM s)
		INSERT INTO materials.unit_conversion (tenant_id, material_id, uom_code, numerator, denominator, created_by)
		SELECT $1::uuid, $2::uuid, 'CT12', 12, 1, $3::uuid FROM s`, e.Tenant.ID, e.sealant, e.Tenant.Human.ID)
	id := e.count(t, e.sealant)["id"].(string)
	inCartons := countOf(1, "", "", "1")
	inCartons["quantity"].(map[string]any)["unit"] = "CT12"
	e.enterBatch(t, id, 200, inCartons, countOf(2, "", "", "5"))
	e.postDiffs(t, id, 200)
	var named int
	pgtest.Scan(t, `SELECT count(*) FROM inventory.count_item WHERE tenant_id = $1 AND entry_uom_code = 'CT12' AND batch_id IS NOT NULL`,
		[]any{e.Tenant.ID}, &named)
	if named != 1 {
		t.Fatalf("count items of a batch entered in cartons: got %d, want 1", named)
	}
	var erased map[string]int64
	pgtest.Scan(t, `SELECT platform.erase_tenant($1)`, []any{e.Tenant.ID}, &erased)
	if got := erased["materials.unit_of_measure"]; got != 1 {
		t.Errorf("the tenant's units erased: got %d, want 1 (counts %v)", got, erased)
	}
	if got := erased["inventory.count_item"]; got != 2 {
		t.Errorf("the count's items erased: got %d, want 2", got)
	}
}
