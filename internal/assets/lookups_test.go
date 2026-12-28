package assets_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/assets"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

func TestLookupAssets(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(5)
	pgtest.Unguarded(t, `INSERT INTO assets.asset (tenant_id, id, legal_entity_id, asset_number, class_code, description, status, capitalised_on, last_seq, created_by, updated_by,
			asset_number_norm, description_norm)
		SELECT $1, a.id::uuid, a.company, a.number, 'IT', a.description, a.status, CASE WHEN a.status IN ('active', 'retired') THEN date '2026-01-01' END, 1, $2, $2,
			upper(a.number), upper(a.description)
		FROM unnest($3::text[], $4::uuid[], $5::text[], $6::text[], $7::text[]) AS a(id, company, number, description, status)`, ten.ID, ten.Human.ID, id,
		[]uuid.UUID{ten.First, ten.First, ten.First, ten.First, ten.Second}, []string{"A-100", "a-200", "B-300", "C-400", "A-100"},
		[]string{"Laptop", "laptop dock", "Van 100%", "Cancelled order", "Other"}, []string{"active", "planned", "retired", "cancelled", "active"})
	apitest.Lookup(t, ten.Tenant, assets.LookupAssets, apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent, Local: ten.Local,
		Want: []lookup.Entry{{ID: id[0], Code: "A-100", Name: "Laptop"}, {ID: id[1], Code: "a-200", Name: "laptop dock"},
			{ID: id[2], Code: "B-300", Name: "Van 100%", Inactive: true}, {ID: id[3], Code: "C-400", Name: "Cancelled order", Inactive: true}},
		Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{ID: id[4], Code: "A-100", Name: "Other"}}})
}

// TestLookupAssetsReadsItsPrefix: a prefix few of a company's assets
// match is found through the prefix indexes on the stored capitals
// (asset_number_prefix, asset_description_prefix), not by reading the
// company's assets; and a page without a prefix reads its own rows in the
// order of asset_number_order, not every asset of the company to sort
// them.
func TestLookupAssetsReadsItsPrefix(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(3)
	pgtest.Unguarded(t, `INSERT INTO assets.asset (tenant_id, id, legal_entity_id, asset_number, class_code, description, status, last_seq, created_by, updated_by,
			asset_number_norm, description_norm)
		SELECT $1, a.id::uuid, $3, a.number, 'IT', a.description, 'planned', 1, $2, $2, upper(a.number), upper(a.description)
		FROM unnest($4::text[], $5::text[], $6::text[]) AS a(id, number, description)`, ten.ID, ten.Human.ID, ten.First, id,
		[]string{"LT-1", "X-2", "FILL"}, []string{"Zebra printer", "lt dock", "Filler"})
	pgtest.CopyRows(t, pgx.Identifier{"assets", "asset"}, id[2], 5000, map[string]string{"asset_number": "'F' || g", "asset_number_norm": "'F' || g",
		"description": "'Filler ' || g", "description_norm": "'FILLER ' || g"})
	apitest.LookupReadsAtMost(t, ten.Tenant, ten.Human, assets.LookupAssets, lookup.Query{Company: ten.First.String(), Prefix: "lt", Limit: 20}, "assets.asset", 20)
	apitest.LookupReadsAtMost(t, ten.Tenant, ten.Human, assets.LookupAssets, lookup.Query{Company: ten.First.String(), After: "F2", Limit: 20}, "assets.asset", 60)
}
