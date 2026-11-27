package fixture

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// PlanLine is a plan batch's line as POST /v1/plan-batches takes it (ADR-0050
// §8): on the cost center, or with profit on the profit center, the account,
// the period and the amount in the currency.
func PlanLine(center uuid.UUID, profit bool, account uuid.UUID, period int, amount, currency string) string {
	kind := "cost_center_id"
	if profit {
		kind = "profit_center_id"
	}
	return fmt.Sprintf(`{%q: %q, "account_id": %q, "fiscal_period": %d, "amount": {"amount": %q, "currency": %q}}`,
		kind, center, account, period, amount, currency)
}

// Plan applies a plan batch of the legal entity's year in the plan
// category of the code, which it creates open when the tenant has none,
// through the API, and returns the category's id. The tenant's human is
// given controlling.plan.read and .write, as CostCenters gives the
// centers' permissions; the centers and accounts the lines name must be
// ones a plan of the company may name.
func (e Env) Plan(tb testing.TB, code string, legalEntity uuid.UUID, year int, key string, lines ...string) uuid.UUID {
	tb.Helper()
	for _, p := range []string{"controlling.plan.read", "controlling.plan.write"} {
		pgtest.Exec(tb, `INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
			SELECT tenant_id, gen_random_uuid(), id, $2, current_date - 1, $3 FROM identity.role r WHERE tenant_id = $1 AND code = 'all'
				AND NOT EXISTS (SELECT FROM identity.role_permission p WHERE p.tenant_id = r.tenant_id AND p.role_id = r.id AND p.permission_code = $2)`,
			e.Tenant.ID, p, e.Tenant.Human.ID)
	}
	page, _ := e.Must(200, "GET", "/v1/plan-categories?code="+code, "", "")
	var id string
	if found, _ := page["items"].([]any); len(found) > 0 {
		id, _ = found[0].(map[string]any)["id"].(string)
	} else {
		c, _ := e.Must(201, "POST", "/v1/plan-categories", fmt.Sprintf(`{"code": %q, "name": "Category %s"}`, code, code), "")
		id, _ = c["id"].(string)
	}
	e.Must(200, "POST", "/v1/plan-batches", fmt.Sprintf(`{"plan_category_id": %q, "legal_entity_id": %q, "fiscal_year": %d, "batch_key": %q, "lines": [%s]}`,
		id, legalEntity, year, key, strings.Join(lines, ", ")), "")
	return uuid.MustParse(id)
}
