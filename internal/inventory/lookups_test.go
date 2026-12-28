package inventory_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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
		apitest.Lookup(t, ten.Tenant, inventory.LookupSerialNumbers, apitest.LookupFixture{Want: append(first[:3:3], lookup.Entry{Code: "ZZ1"}), Local: ten.Local, WantLocal: first})
		apitest.LookupEmpty(t, ten.Tenant, ten.Agent, inventory.LookupSerialNumbers, lookup.Query{Limit: 10})
	})
	t.Run("a company", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, inventory.LookupSerialNumbers, apitest.LookupFixture{Company: ten.First.String(), Outsider: ten.Agent, Local: ten.Local, Want: first,
			Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{Code: "SN-001"}, {Code: "ZZ1"}}})
	})
}

// TestLookupNumbersReadTheirPrefix: among five thousand batch numbers and
// as many serial numbers, those that start with what was typed are found
// through the prefix indexes (000692, 000693), and a page of every number
// reads a page.
func TestLookupNumbersReadTheirPrefix(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(2)
	pgtest.Unguarded(t, `INSERT INTO inventory.batch (tenant_id, id, material_id, number, manufacture_date, created_by)
		VALUES ($1, $3, gen_random_uuid(), 'LOT-1', date '2026-01-01', $2)`, ten.ID, ten.Human.ID, id[0])
	pgtest.Unguarded(t, `INSERT INTO inventory.serial (tenant_id, id, legal_entity_id, material_id, number, created_by)
		VALUES ($1, $3, $4, gen_random_uuid(), 'LOT-1', $2)`, ten.ID, ten.Human.ID, id[1], ten.First)
	pgtest.CopyRows(t, pgx.Identifier{"inventory", "batch"}, id[0], 5000, map[string]string{"number": "'F' || g"})
	pgtest.CopyRows(t, pgx.Identifier{"inventory", "serial"}, id[1], 5000, map[string]string{"number": "'F' || g"})
	for name, c := range map[string]struct {
		p     lookup.Provider
		table string
	}{"batches": {inventory.LookupBatches, "batch"}, "serial numbers": {inventory.LookupSerialNumbers, "serial"}} {
		t.Run(name, func(t *testing.T) {
			apitest.LookupReadsAtMost(t, ten.Tenant, ten.Human, c.p, lookup.Query{Prefix: "lot", Limit: 20}, "inventory."+c.table, 10)
			apitest.LookupReadsAtMost(t, ten.Tenant, ten.Human, c.p, lookup.Query{After: "F2", Limit: 20}, "inventory."+c.table, 60)
		})
	}
}
