package payments_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/payments"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

func TestLookupHouseBanks(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(4)
	pgtest.Unguarded(t, `INSERT INTO payments.house_bank (tenant_id, id, legal_entity_id, code, name, iban_cipher, iban_last4, bic, currency, gl_account_id, active_gl_account_id, status,
			created_by, updated_by)
		SELECT $1, b.id::uuid, b.company, b.code, b.name, '\x00', '0000', 'DEUTDEFF', 'EUR', b.id::uuid, CASE WHEN b.status = 'active' THEN b.id::uuid END, b.status, $2, $2
		FROM unnest($3::text[], $4::uuid[], $5::text[], $6::text[], $7::text[]) AS b(id, company, code, name, status)`, ten.ID, ten.Human.ID, id,
		[]uuid.UUID{ten.First, ten.First, ten.First, ten.Second}, []string{"CITI", "DB01", "HSBC", "DB01"},
		[]string{"citibank", "Deutsche Bank", "HSBC 100%", "Other"}, []string{"inactive", "active", "active", "active"})
	apitest.Lookup(t, ten.Tenant, payments.LookupHouseBanks, apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent, Local: ten.Local,
		Want: []lookup.Entry{{ID: id[0], Code: "CITI", Name: "citibank", Inactive: true}, {ID: id[1], Code: "DB01", Name: "Deutsche Bank"},
			{ID: id[2], Code: "HSBC", Name: "HSBC 100%"}},
		Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{ID: id[3], Code: "DB01", Name: "Other"}}})
}
