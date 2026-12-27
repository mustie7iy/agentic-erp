package assets_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/assets"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

func TestLookupAssets(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(5)
	pgtest.Unguarded(t, `INSERT INTO assets.asset (tenant_id, id, legal_entity_id, asset_number, class_code, description, status, capitalised_on, last_seq, created_by, updated_by)
		SELECT $1, a.id::uuid, a.company, a.number, 'IT', a.description, a.status, CASE WHEN a.status IN ('active', 'retired') THEN date '2026-01-01' END, 1, $2, $2
		FROM unnest($3::text[], $4::uuid[], $5::text[], $6::text[], $7::text[]) AS a(id, company, number, description, status)`, ten.ID, ten.Human.ID, id,
		[]uuid.UUID{ten.First, ten.First, ten.First, ten.First, ten.Second}, []string{"A-100", "a-200", "B-300", "C-400", "A-100"},
		[]string{"Laptop", "laptop dock", "Van 100%", "Cancelled order", "Other"}, []string{"active", "planned", "retired", "cancelled", "active"})
	apitest.Lookup(t, ten.Tenant, assets.LookupAssets, apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent,
		Want: []lookup.Entry{{ID: id[0], Code: "A-100", Name: "Laptop"}, {ID: id[1], Code: "a-200", Name: "laptop dock"},
			{ID: id[2], Code: "B-300", Name: "Van 100%", Inactive: true}, {ID: id[3], Code: "C-400", Name: "Cancelled order", Inactive: true}},
		Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{ID: id[4], Code: "A-100", Name: "Other"}}})
}
