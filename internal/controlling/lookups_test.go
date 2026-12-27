package controlling_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/controlling"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

func TestLookupInternalOrders(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(4)
	pgtest.Unguarded(t, `INSERT INTO controlling.internal_order (tenant_id, id, legal_entity_id, code, name, responsible_cost_center_id, status, created_by, updated_by)
		SELECT $1, o.id::uuid, o.company, o.code, o.name, gen_random_uuid(), o.status, $2, $2
		FROM unnest($3::text[], $4::uuid[], $5::text[], $6::text[], $7::text[]) AS o(id, company, code, name, status)`, ten.ID, ten.Human.ID, id,
		[]uuid.UUID{ten.First, ten.First, ten.First, ten.Second}, []string{"FAIR-26", "FAIR_27", "IT1", "FAIR-26"},
		[]string{"Trade fair", "trade fair 2027", "Laptops 100%", "Other"}, []string{"released", "created", "closed", "released"})
	apitest.Lookup(t, ten.Tenant, controlling.LookupInternalOrders, apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent, Local: ten.Local,
		Want: []lookup.Entry{{ID: id[0], Code: "FAIR-26", Name: "Trade fair"}, {ID: id[1], Code: "FAIR_27", Name: "trade fair 2027", Inactive: true},
			{ID: id[2], Code: "IT1", Name: "Laptops 100%", Inactive: true}},
		Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{ID: id[3], Code: "FAIR-26", Name: "Other"}}})
}

func TestLookupPlanCategories(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(3)
	pgtest.Unguarded(t, `INSERT INTO controlling.plan_category (tenant_id, id, code, name, locked, created_by, updated_by)
		SELECT $1, c.id::uuid, c.code, c.name, c.code = 'PLAN0', $2, $2 FROM unnest($3::text[], $4::text[], $5::text[]) AS c(id, code, name)`,
		ten.ID, ten.Human.ID, id, []string{"BUD1", "FC_2", "PLAN0"}, []string{"Budget", "forecast", "Plan"})
	apitest.Lookup(t, ten.Tenant, controlling.LookupPlanCategories, apitest.LookupFixture{
		Want: []lookup.Entry{{ID: id[0], Code: "BUD1", Name: "Budget"}, {ID: id[1], Code: "FC_2", Name: "forecast"}, {ID: id[2], Code: "PLAN0", Name: "Plan"}}})
}
