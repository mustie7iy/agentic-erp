package procurement_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/procurement"
)

// TestLookupItemKeys: the item keys of the active catalog items, each
// once however many suppliers offer it, named by the key and not by one
// supplier's description, a retired item's key left out, of the company
// asked for or of the companies the caller may act in.
func TestLookupItemKeys(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	pgtest.Exec(t, `INSERT INTO procurement.catalog_item (tenant_id, id, legal_entity_id, supplier_id, item_key, description, uom_code, currency, unit_price, status,
			created_by, updated_by)
		SELECT $1, gen_random_uuid(), c.company, gen_random_uuid(), c.key, c.description, 'EA', 'USD', 100, c.status, $2, $2
		FROM unnest($3::uuid[], $4::text[], $5::text[], $6::text[]) AS c(company, key, description, status)`, ten.ID, ten.Human.ID,
		[]uuid.UUID{ten.First, ten.First, ten.First, ten.First, ten.First, ten.Second, ten.Second},
		[]string{"PEN-BLUE", "PEN-BLUE", "paper a4 100%", "Toner_X", "OLD-ITEM", "PEN-BLUE", "ONLY-2000"},
		[]string{"Blue pen", "Ballpoint, blue", "Paper", "Toner", "Retired", "Blue pen", "Elsewhere"},
		[]string{"active", "active", "active", "active", "retired", "active", "active"})
	keys := func(codes ...string) []lookup.Entry {
		out := make([]lookup.Entry, len(codes))
		for i, c := range codes {
			out[i] = lookup.Entry{Code: c, Name: c}
		}
		return out
	}
	first := keys("PEN-BLUE", "Toner_X", "paper a4 100%")
	t.Run("the companies the caller may act in", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, procurement.LookupItemKeys, apitest.LookupFixture{Local: ten.Local, WantLocal: first,
			Want: keys("ONLY-2000", "PEN-BLUE", "Toner_X", "paper a4 100%")})
	})
	t.Run("a company's", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, procurement.LookupItemKeys, apitest.LookupFixture{Company: ten.First.String(), Outsider: ten.Agent, Local: ten.Local,
			Want: first, Elsewhere: ten.Second.String(), WantElsewhere: keys("ONLY-2000", "PEN-BLUE")})
	})
	t.Run("a person who may act in no company", func(t *testing.T) {
		apitest.LookupEmpty(t, ten.Tenant, ten.Agent, procurement.LookupItemKeys, lookup.Query{Limit: 10})
	})
}
