package partner_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestLookupPartners: suppliers and customers set up in one company or
// the other, a partner with no role, one awaiting approval, and one whose
// personal data is blocked, which no list shows.
func TestLookupPartners(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(8)
	numbers := []string{"BP-001", "BP-002", "BP-003", "BP-004", "BP-005", "BP-006", "BP-007", "BP-008"}
	pgtest.Unguarded(t, `INSERT INTO partner.business_partner (tenant_id, id, number, kind, name, country_code, status, personal_data_blocked_at, created_by, updated_by)
		SELECT $1, p.id::uuid, p.number, 'organization', p.name, 'US', p.status, CASE WHEN p.number = 'BP-004' THEN now() END, $2, $2
		FROM unnest($3::text[], $4::text[], $5::text[], $6::text[]) AS p(id, number, name, status)`, ten.ID, ten.Human.ID, id, numbers,
		[]string{"Acme Supplies", "acme Customer", "Both Ltd", "Blocked Person", "Pending 100%", "No Role", "Zeta Supplier", "Yankee Customer"},
		[]string{"active", "active", "active", "blocked", "pending", "active", "active", "active"})
	// Each partner's roles, and the company it is set up in under each.
	pgtest.Unguarded(t, `WITH r AS (SELECT p.id, x.role, x.company FROM unnest($3::text[], $4::text[], $5::uuid[]) AS x(number, role, company)
			JOIN partner.business_partner p ON p.tenant_id = $1 AND p.number = x.number),
		roles AS (INSERT INTO partner.partner_role (tenant_id, partner_id, role, created_by) SELECT $1, id, role, $2 FROM r),
		s AS (INSERT INTO partner.supplier_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
			SELECT $1, id, company, gen_random_uuid(), 'NT30', $2, $2 FROM r WHERE role = 'supplier')
		INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		SELECT $1, id, company, gen_random_uuid(), 'NT30', $2, $2 FROM r WHERE role = 'customer'`, ten.ID, ten.Human.ID,
		[]string{"BP-001", "BP-002", "BP-003", "BP-003", "BP-004", "BP-005", "BP-007", "BP-008"},
		[]string{"supplier", "customer", "supplier", "customer", "supplier", "supplier", "supplier", "customer"},
		[]uuid.UUID{ten.First, ten.First, ten.Second, ten.First, ten.First, ten.First, ten.First, ten.First})
	e := map[string]lookup.Entry{}
	for i, name := range []string{"Acme Supplies", "acme Customer", "Both Ltd", "", "Pending 100%", "No Role", "Zeta Supplier", "Yankee Customer"} {
		e[numbers[i]] = lookup.Entry{ID: id[i], Code: numbers[i], Name: name, Inactive: numbers[i] == "BP-005"}
	}
	first, second := ten.First.String(), ten.Second.String()
	for _, c := range []struct {
		name, role, company string
		want, elsewhere     []string
	}{
		{"every partner", "", "", []string{"BP-001", "BP-002", "BP-003", "BP-005", "BP-006", "BP-007", "BP-008"}, nil},
		{"a company's partners", "", first, []string{"BP-001", "BP-002", "BP-003", "BP-005", "BP-007", "BP-008"}, []string{"BP-003"}},
		{"suppliers", "supplier", "", []string{"BP-001", "BP-003", "BP-005", "BP-007"}, nil},
		{"a company's suppliers", "supplier", first, []string{"BP-001", "BP-005", "BP-007"}, []string{"BP-003"}},
		{"a company's customers", "customer", first, []string{"BP-002", "BP-003", "BP-008"}, []string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := apitest.LookupFixture{Company: c.company}
			for _, n := range c.want {
				f.Want = append(f.Want, e[n])
			}
			if c.company != "" {
				f.Outsider, f.Local, f.Elsewhere, f.WantElsewhere = ten.Agent, ten.Local, second, []lookup.Entry{}
				for _, n := range c.elsewhere {
					f.WantElsewhere = append(f.WantElsewhere, e[n])
				}
			}
			apitest.Lookup(t, ten.Tenant, partner.LookupPartners(c.role), f)
		})
	}
	t.Run("a name typed with other spaces", func(t *testing.T) {
		apitest.LookupIs(t, ten.Tenant, ten.Human, partner.LookupPartners(""), lookup.Query{Prefix: "both \t ltd", Limit: 10}, []lookup.Entry{e["BP-003"]})
	})
}

// TestLookupPartnersReadsItsPrefix: among five thousand partners, the two
// whose number or name starts with what was typed are found through the
// prefix indexes (000694, 000695), not by reading the tenant's partners;
// so is a company's supplier. A page without a prefix reads its own rows
// in the order of the number index, not every partner to sort them.
func TestLookupPartnersReadsItsPrefix(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(3)
	pgtest.Unguarded(t, `INSERT INTO partner.business_partner (tenant_id, id, number, kind, name, country_code, status, created_by, updated_by)
		SELECT $1, p.id::uuid, p.number, 'organization', p.name, 'US', 'active', $2, $2 FROM unnest($3::text[], $4::text[], $5::text[]) AS p(id, number, name)`,
		ten.ID, ten.Human.ID, id, []string{"AC-1", "BP-2", "FILL"}, []string{"Zenith", "acme Works", "Filler"})
	pgtest.Unguarded(t, `WITH r AS (INSERT INTO partner.partner_role (tenant_id, partner_id, role, created_by) VALUES ($1, $3, 'supplier', $2))
		INSERT INTO partner.supplier_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $3, $4, gen_random_uuid(), 'NT30', $2, $2)`, ten.ID, ten.Human.ID, id[1], ten.First)
	pgtest.CopyRows(t, pgx.Identifier{"partner", "business_partner"}, id[2], 5000, map[string]string{"number": "'F' || g", "name": "'Filler ' || g"})
	for name, c := range map[string]struct {
		role, company string
	}{"every partner": {}, "a company's suppliers": {"supplier", ten.First.String()}} {
		t.Run(name, func(t *testing.T) {
			apitest.LookupReadsAtMost(t, ten.Tenant, ten.Human, partner.LookupPartners(c.role), lookup.Query{Company: c.company, Prefix: "ac", Limit: 20},
				"partner.business_partner", 20)
		})
	}
	t.Run("a page without a prefix, in the order of the number index", func(t *testing.T) {
		apitest.LookupReadsAtMost(t, ten.Tenant, ten.Human, partner.LookupPartners(""), lookup.Query{After: "F2", Limit: 20}, "partner.business_partner", 60)
	})
}

// TestLookupTaxNumberSchemes: the active schemes of the tenant's list, of
// the country asked for when one is, each with its country, its region and
// whether it is the country's default; a deactivated one is left out.
func TestLookupTaxNumberSchemes(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	pgtest.Exec(t, `UPDATE partner.tax_number_scheme SET is_active = false, version = version + 1 WHERE tenant_id = $1 AND code IN ('AE_CT_TRN', 'CA_PST_BC', 'CA_PST_SK', 'CA_RST_MB')`,
		ten.ID)
	uae := []lookup.Entry{{Code: "AE_EXCISE_TRN", Name: "Excise Tax TRN", Country: "AE"}, {Code: "AE_TIN", Name: "TIN (e-invoicing)", Country: "AE"},
		{Code: "AE_VAT_TRN", Name: "VAT TRN", Country: "AE", Default: true}}
	canada := []lookup.Entry{{Code: "CA_BN", Name: "Business Number", Country: "CA"}, {Code: "CA_GST_HST", Name: "GST/HST number", Country: "CA", Default: true},
		{Code: "CA_QST", Name: "QST number", Country: "CA", Region: "QC"}}
	all := slices.Concat(uae, canada)
	apitest.Lookup(t, ten.Tenant, partner.LookupTaxNumberSchemes, apitest.LookupFixture{Shared: all, Want: all})
	apitest.LookupIs(t, ten.Tenant, ten.Human, partner.LookupTaxNumberSchemes, lookup.Query{Country: "CA", Limit: 10}, canada)
	apitest.LookupIs(t, ten.Tenant, ten.Human, partner.LookupTaxNumberSchemes, lookup.Query{Country: "DE", Limit: 10}, nil)
}
