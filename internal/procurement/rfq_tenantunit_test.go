package procurement_test

import (
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestRFQReferencesInTenantUnit (batch 114 S: T82l x V336): an RFQ item
// in one of the tenant's own units (a carton of twelve, ADR-0082 As built
// V336), quoted in USD: the bracket's contract in USD by the piece is
// converted to the carton and to EUR as a standard unit's would be (2.00
// USD each, 24.00 USD a carton, 21.60 EUR at 0.9), and the quotation's
// 25.00 USD a carton is set against it in their shared currency, 4.17%
// above (no last purchase).
func TestRFQReferencesInTenantUnit(t *testing.T) {
	e := setupIn2026(t)
	e.nameSuppliers(t)
	e.rates(t)
	bracket := e.material(t, "MA-CNV-T", "active")
	// The unit and the bracket's conversion to it are written in the
	// tenant's session, as the API writes them: materials.unit_known
	// reads a tenant's units under row-level security.
	pgtest.Exec(t, `WITH s AS (SELECT set_config('app.tenant_id', $1::text, true)),
		u AS (INSERT INTO materials.unit_of_measure (tenant_id, id, code, name, decimals, created_by, updated_by)
			SELECT $1::uuid, gen_random_uuid(), 'CT12', 'Carton of 12', 0, $3, $3 FROM s)
		INSERT INTO materials.unit_conversion (tenant_id, material_id, uom_code, numerator, denominator, created_by)
		SELECT $1::uuid, $2::uuid, 'CT12', 12, 1, $3 FROM s`, e.Tenant.ID, bracket, e.Tenant.Human.ID)
	_, contract := e.refContract(t, e.Vendor, "USD", bracket, "EA", "2.00", 1)
	r, _ := e.Must(201, "POST", "/v1/rfqs", e.rfqBody("2026-07-31", items(e.rfqOfMaterial(bracket, "10 CT12", "")), e.Vendor), "")
	path := "/v1/rfqs/" + id(r)
	e.act(t, path, "publish", "")
	e.Must(201, "POST", path+"/quotations", quotationIn(e.Vendor, "CB-1", "USD", price(1, "25.00", "USD", "")), "")
	got, _ := e.Must(200, "GET", path+"/comparison", "", "")
	want := "last: - | contract: " + contract + " 1 BP90000002 " + cabot + " 2.00 USD/1 EA 2026-01-01-2026-12-31 = 21.60 EUR/1 CT12 at USD/EUR 0.900000000000"
	if refs := references(t, got); refs["1"] != want {
		t.Errorf("item 1:\n got %s\nwant %s", refs["1"], want)
	}
	if d := differences(t, got); !slices.Equal(d, []string{"BP90000002 1: -/4.17"}) {
		t.Errorf("differences: got %v, want [BP90000002 1: -/4.17]", d)
	}
}
