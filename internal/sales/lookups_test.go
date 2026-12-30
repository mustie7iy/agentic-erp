package sales_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// TestLookupItemKeys: the item keys of the price records, each once
// however many records and customers price it, in their own case, of
// the company asked for or of the companies the caller may act in.
func TestLookupItemKeys(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	pgtest.Exec(t, `INSERT INTO sales.price (tenant_id, id, legal_entity_id, item_key, customer_id, uom_code, currency, unit_price, price_unit, valid_from, created_by)
		SELECT $1, gen_random_uuid(), p.company, p.key, CASE WHEN p.day = '2026-02-01' THEN gen_random_uuid() END, 'EA', 'USD', 100, 1, p.day::date, $2
		FROM unnest($3::uuid[], $4::text[], $5::text[]) AS p(company, key, day)`, ten.ID, ten.Human.ID,
		[]uuid.UUID{ten.First, ten.First, ten.First, ten.First, ten.First, ten.Second, ten.Second},
		[]string{"WIDGET", "WIDGET", "widget 100%", "Service_A", "FG-100", "WIDGET", "ONLY-2000"},
		[]string{"2026-01-01", "2026-02-01", "2026-01-01", "2026-01-01", "2026-01-01", "2026-01-01", "2026-01-01"})
	keys := func(codes ...string) []lookup.Entry {
		out := make([]lookup.Entry, len(codes))
		for i, c := range codes {
			out[i] = lookup.Entry{Code: c, Name: c}
		}
		return out
	}
	first := keys("FG-100", "Service_A", "WIDGET", "widget 100%")
	t.Run("the companies the caller may act in", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, sales.LookupItemKeys, apitest.LookupFixture{Local: ten.Local, WantLocal: first,
			Want: keys("FG-100", "ONLY-2000", "Service_A", "WIDGET", "widget 100%")})
	})
	t.Run("a company's", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, sales.LookupItemKeys, apitest.LookupFixture{Company: ten.First.String(), Outsider: ten.Agent, Local: ten.Local,
			Want: first, Elsewhere: ten.Second.String(), WantElsewhere: keys("ONLY-2000", "WIDGET")})
	})
	t.Run("a person who may act in no company", func(t *testing.T) {
		apitest.LookupEmpty(t, ten.Tenant, ten.Agent, sales.LookupItemKeys, lookup.Query{Limit: 10})
	})
}
