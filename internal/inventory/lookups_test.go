package inventory_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestLookupBatches: a number two materials share is listed once.
func TestLookupBatches(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	pgtest.Unguarded(t, `INSERT INTO inventory.batch (tenant_id, id, material_id, number, manufacture_date, created_by)
		SELECT $1, gen_random_uuid(), gen_random_uuid(), n, date '2026-01-01', $2 FROM unnest($3::text[]) AS n`,
		ten.ID, ten.Human.ID, []string{"LOT-1", "LOT-1", "LOT_2", "M77"})
	apitest.Lookup(t, ten.Tenant, inventory.LookupBatches, apitest.LookupFixture{Want: []lookup.Entry{{Code: "LOT-1"}, {Code: "LOT_2"}, {Code: "M77"}}})
}

func TestLookupSerialNumbers(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	pgtest.Unguarded(t, `INSERT INTO inventory.serial (tenant_id, id, legal_entity_id, material_id, number, created_by)
		SELECT $1, gen_random_uuid(), s.company, gen_random_uuid(), s.number, $2 FROM unnest($3::uuid[], $4::text[]) AS s(company, number)`,
		ten.ID, ten.Human.ID, []uuid.UUID{ten.First, ten.First, ten.First, ten.First, ten.Second, ten.Second},
		[]string{"SN-001", "SN-001", "SN_002", "TX9", "SN-001", "ZZ1"})
	first := []lookup.Entry{{Code: "SN-001"}, {Code: "SN_002"}, {Code: "TX9"}}
	t.Run("every company the caller may act in", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, inventory.LookupSerialNumbers, apitest.LookupFixture{Want: append(first[:3:3], lookup.Entry{Code: "ZZ1"})})
		apitest.LookupEmpty(t, ten.Tenant, ten.Agent, inventory.LookupSerialNumbers, lookup.Query{Limit: 10})
	})
	t.Run("a company", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, inventory.LookupSerialNumbers, apitest.LookupFixture{Company: ten.First.String(), Outsider: ten.Agent, Want: first,
			Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{Code: "SN-001"}, {Code: "ZZ1"}}})
	})
}
