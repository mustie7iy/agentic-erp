package taxfiling_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/taxfiling"
)

// TestLookupTaxAuthorities: the first company is registered with CRA, with
// FTA twice (once ended) and with REVQ (ended), and is a member of the
// second company's HMRC group; the second alone is registered with ZATCA.
func TestLookupTaxAuthorities(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	pgtest.Unguarded(t, `INSERT INTO tax.registration (tenant_id, id, code, legal_entity_id, group_member_ids, authority, number_cipher, number_fingerprint, number_last4,
			return_type, frequency, first_period_start, is_active, created_by, updated_by)
		SELECT $1, gen_random_uuid(), 'R' || r.n, r.company, CASE WHEN r.authority = 'HMRC' THEN ARRAY[$3::uuid] ELSE '{}' END, r.authority, '\x00', repeat('0', 64), '0000',
			'VAT', 'monthly', date '2026-01-01', r.active, $2, $2
		FROM unnest($4::uuid[], $5::text[], $6::boolean[]) WITH ORDINALITY AS r(company, authority, active, n)`, ten.ID, ten.Human.ID, ten.First,
		[]uuid.UUID{ten.First, ten.First, ten.First, ten.First, ten.Second, ten.Second, ten.Second},
		[]string{"CRA", "FTA", "FTA", "REVQ", "FTA", "HMRC", "ZATCA"}, []bool{true, true, false, false, true, true, true})
	want := []lookup.Entry{{Code: "CRA"}, {Code: "FTA"}, {Code: "HMRC"}, {Code: "REVQ", Inactive: true}}
	t.Run("every company the caller may act in", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, taxfiling.LookupTaxAuthorities, apitest.LookupFixture{Want: append(want[:len(want):len(want)], lookup.Entry{Code: "ZATCA"}),
			Local: ten.Local, WantLocal: want})
		apitest.LookupEmpty(t, ten.Tenant, ten.Agent, taxfiling.LookupTaxAuthorities, lookup.Query{Limit: 10})
	})
	t.Run("a company", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, taxfiling.LookupTaxAuthorities, apitest.LookupFixture{Company: ten.First.String(), Outsider: ten.Agent, Local: ten.Local, Want: want,
			Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{Code: "FTA"}, {Code: "HMRC"}, {Code: "ZATCA"}},
			WantLocalElsewhere: []lookup.Entry{{Code: "HMRC"}}})
	})
}
