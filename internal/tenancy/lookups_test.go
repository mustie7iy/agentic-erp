package tenancy_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

func TestLookupLegalEntities(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	third := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO tenancy.legal_entity (tenant_id, id, code, name, country_code, local_currency, fiscal_calendar_id, status, created_by, updated_by)
		VALUES ($1, $2, '3000', 'acme Ltd', 'GB', 'GBP', gen_random_uuid(), 'blocked', $3, $3)`, ten.ID, third, ten.Human.ID)
	second := lookup.Entry{ID: ten.Second.String(), Code: "2000", Name: "Acme GmbH"}
	apitest.Lookup(t, ten.Tenant, tenancy.LookupLegalEntities, apitest.LookupFixture{
		Want:      []lookup.Entry{{ID: ten.First.String(), Code: "1000", Name: "Acme Corp US"}, second, {ID: third.String(), Code: "3000", Name: "acme Ltd", Inactive: true}},
		Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{second},
		Local: ten.Local, WantLocal: []lookup.Entry{{ID: ten.First.String(), Code: "1000", Name: "Acme Corp US"}}})
	t.Run("a person with no company", func(t *testing.T) {
		apitest.LookupEmpty(t, ten.Tenant, ten.Agent, tenancy.LookupLegalEntities, lookup.Query{Limit: 10})
	})
}

// lookupOrgUnits inserts organisational units of the tenant; parent names a
// unit's plant by its place in the arrays, -1 for none.
func lookupOrgUnits(t *testing.T, ten apitest.LookupTenant, id []string, companies []uuid.UUID, kinds, codes, names, statuses []string, parent []int32) {
	t.Helper()
	pgtest.Unguarded(t, `INSERT INTO tenancy.org_unit (tenant_id, id, legal_entity_id, kind, code, name, parent_id, status, created_by, updated_by)
		SELECT $1, u.id::uuid, u.company, u.kind, u.code, u.name, ($3::text[])[u.parent + 1]::uuid, u.status, $2, $2
		FROM unnest($3::text[], $4::uuid[], $5::text[], $6::text[], $7::text[], $8::text[], $9::int[]) AS u(id, company, kind, code, name, status, parent)`,
		ten.ID, ten.Human.ID, id, companies, kinds, codes, names, statuses, parent)
}

func TestLookupOrgUnits(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(5)
	lookupOrgUnits(t, ten, id, []uuid.UUID{ten.First, ten.First, ten.First, ten.Second, ten.First},
		[]string{"plant", "plant", "plant", "plant", "purchasing_org"}, []string{"P100", "P200", "P_3", "P100", "P100"},
		[]string{"Hamburg", "hanover", "Berlin 100%", "Other", "Purchasing"}, []string{"active", "blocked", "active", "active", "active"}, []int32{-1, -1, -1, -1, -1})
	apitest.Lookup(t, ten.Tenant, tenancy.LookupOrgUnits("plant"), apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent, Local: ten.Local,
		Want: []lookup.Entry{{ID: id[0], Code: "P100", Name: "Hamburg"}, {ID: id[1], Code: "P200", Name: "hanover", Inactive: true},
			{ID: id[2], Code: "P_3", Name: "Berlin 100%"}},
		Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{ID: id[3], Code: "P100", Name: "Other"}}})
}

// TestLookupStorageLocations: two plants with a location S1 each, the
// second plant blocked, and a location of no plant.
func TestLookupStorageLocations(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(7)
	lookupOrgUnits(t, ten, id, []uuid.UUID{ten.First, ten.First, ten.First, ten.First, ten.First, ten.First, ten.Second},
		[]string{"plant", "plant", "storage_location", "storage_location", "storage_location", "storage_location", "storage_location"},
		[]string{"P100", "P200", "S1", "S2", "S1", "X9", "S1"}, []string{"Hamburg", "Hanover", "Raw", "finished", "Returns", "Yard", "Other"},
		[]string{"active", "blocked", "active", "inactive", "active", "active", "active"}, []int32{-1, -1, 0, 0, 1, -1, -1})
	want := []lookup.Entry{{ID: id[2], Code: "P100/S1", Name: "Raw"}, {ID: id[3], Code: "P100/S2", Name: "finished", Inactive: true},
		{ID: id[4], Code: "P200/S1", Name: "Returns", Inactive: true}, {ID: id[5], Code: "X9", Name: "Yard"}}
	apitest.Lookup(t, ten.Tenant, tenancy.LookupStorageLocations, apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent, Local: ten.Local,
		Want: want, Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{ID: id[6], Code: "S1", Name: "Other"}}})
	t.Run("asked for as a kind of unit", func(t *testing.T) {
		apitest.LookupIs(t, ten.Tenant, ten.Human, tenancy.LookupOrgUnits("storage_location"), lookup.Query{Company: ten.First.String(), Limit: 10}, want)
	})
	t.Run("a location's own code", func(t *testing.T) {
		apitest.LookupIs(t, ten.Tenant, ten.Human, tenancy.LookupStorageLocations, lookup.Query{Company: ten.First.String(), Prefix: "s1", Limit: 10},
			[]lookup.Entry{want[0], want[2]})
	})
}
