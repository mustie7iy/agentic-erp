package controlling_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestTenantUnits (As built V336): a statistical key figure and a plan
// line take a unit of measure of the tenant's own as they take a standard
// one; another tenant's is unknown.
func TestTenantUnits(t *testing.T) {
	p := setup(t)
	pgtest.Exec(t, `INSERT INTO materials.unit_of_measure (tenant_id, id, code, name, dimension, decimals, created_by, updated_by)
		VALUES ($1, gen_random_uuid(), 'SQFT', 'Square foot', 'area', 2, $1, $1)`, p.Tenant.ID)
	k, _ := p.Must(201, "POST", "/v1/statistical-key-figures", keyFigureBody(p.DE, "AREA", "SQFT"), "")
	want(t, "the key figure's unit", k["unit"], any("SQFT"))
	cat := p.category(t, "PLAN")
	qty := fmt.Sprintf(`{"cost_center_id": %q, "account_id": %q, "fiscal_period": 1, "amount": {"amount": "1.00", "currency": "EUR"}, "quantity": {"value": "120", "unit": "SQFT"}}`,
		p.c.Admin, p.office)
	b := p.batch(t, cat, "k", qty)
	want(t, "the batch's lines", b["line_count"], any(float64(1)))
	other := setup(t)
	m := other.Problem(422, "controlling.statistical_key_figure_invalid", "POST", "/v1/statistical-key-figures", keyFigureBody(other.DE, "AREA", "SQFT"), "")
	want(t, "another tenant's unit", reason(t, m), "unit unknown")
}
