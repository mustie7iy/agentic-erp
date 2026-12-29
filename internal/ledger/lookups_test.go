package ledger_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

func TestLookupAccounts(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(6)
	pgtest.Exec(t, `WITH c AS (INSERT INTO ledger.chart_of_accounts (tenant_id, id, code, name, created_by)
			VALUES ($1, gen_random_uuid(), 'US', 'US', $2), ($1, gen_random_uuid(), 'DE', 'DE', $2) RETURNING id, code)
		INSERT INTO ledger.gl_account (tenant_id, id, chart_id, number, name, account_type, status, created_by, updated_by)
		SELECT $1, a.id::uuid, c.id, a.number, a.name, 'asset', a.status, $2, $2 FROM c JOIN unnest($3::text[], $4::text[], $5::text[], $6::text[], $7::text[])
			AS a(id, chart, number, name, status) ON a.chart = c.code`, ten.ID, ten.Human.ID, id,
		[]string{"US", "US", "US", "US", "US", "DE"}, []string{"100000", "1000A", "400000", "500000", "999999", "100000"},
		[]string{"Bank", "bank charges 100%", "Revenue", "Travel", "Not the company's", "Bank DE"},
		[]string{"active", "active", "blocked", "active", "active", "active"})
	pgtest.Exec(t, `INSERT INTO ledger.company_account (tenant_id, legal_entity_id, account_id, is_posting_blocked, created_by, updated_by)
		SELECT $1, CASE WHEN a.number = '100000' AND a.name = 'Bank DE' THEN $3::uuid ELSE $2::uuid END, a.id, a.number = '500000', $4, $4
		FROM ledger.gl_account a WHERE a.tenant_id = $1 AND a.number <> '999999'`, ten.ID, ten.First, ten.Second, ten.Human.ID)
	apitest.Lookup(t, ten.Tenant, ledger.LookupAccounts, apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent, Local: ten.Local,
		Want: []lookup.Entry{{ID: id[0], Code: "100000", Name: "Bank"}, {ID: id[1], Code: "1000A", Name: "bank charges 100%"},
			{ID: id[2], Code: "400000", Name: "Revenue", Inactive: true}, {ID: id[3], Code: "500000", Name: "Travel", Inactive: true}},
		Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{ID: id[5], Code: "100000", Name: "Bank DE"}}})
}

// lookupCenters inserts cost centers (company, code, name, status) or, without
// companies, profit centers. Active centers sit in a standard hierarchy by
// a rule checked at commit, which a pick list does not read: the rows are
// inserted with the triggers off.
func lookupCenters(t *testing.T, ten apitest.LookupTenant, id []string, companies []uuid.UUID, codes, names, statuses []string) {
	t.Helper()
	if companies == nil {
		pgtest.Unguarded(t, `INSERT INTO ledger.profit_center (tenant_id, id, code, name, responsible, status, created_by, updated_by)
			SELECT $1, c.id::uuid, c.code, c.name, 'J', c.status, $2, $2 FROM unnest($3::text[], $4::text[], $5::text[], $6::text[]) AS c(id, code, name, status)`,
			ten.ID, ten.Human.ID, id, codes, names, statuses)
		return
	}
	pgtest.Unguarded(t, `INSERT INTO ledger.cost_center (tenant_id, id, legal_entity_id, code, name, responsible, status, created_by, updated_by)
		SELECT $1, c.id::uuid, c.company, c.code, c.name, 'J', c.status, $2, $2
		FROM unnest($3::text[], $4::uuid[], $5::text[], $6::text[], $7::text[]) AS c(id, company, code, name, status)`,
		ten.ID, ten.Human.ID, id, companies, codes, names, statuses)
}

func TestLookupCostCenters(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(5)
	lookupCenters(t, ten, id, []uuid.UUID{ten.First, ten.First, ten.First, ten.First, ten.Second},
		[]string{"CC-100", "CC-200", "DD_1", "ZZ9", "CC-100"}, []string{"Marketing", "marketing EU", "Sales", "Rejected", "Other"},
		[]string{"active", "pending", "active", "rejected", "active"})
	apitest.Lookup(t, ten.Tenant, ledger.LookupCostCenters, apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent, Local: ten.Local,
		Want: []lookup.Entry{{ID: id[0], Code: "CC-100", Name: "Marketing"}, {ID: id[1], Code: "CC-200", Name: "marketing EU", Inactive: true},
			{ID: id[2], Code: "DD_1", Name: "Sales"}},
		Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{ID: id[4], Code: "CC-100", Name: "Other"}}})
}

func TestLookupProfitCenters(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(5)
	lookupCenters(t, ten, id, nil, []string{"PC1", "PC2", "PC3", "QQ", "RJ"}, []string{"Alpha", "alpha two", "Gamma", "Beta", "Rejected"},
		[]string{"active", "pending", "active", "active", "rejected"})
	pgtest.Exec(t, `INSERT INTO ledger.profit_center_company (tenant_id, profit_center_id, legal_entity_id, created_by)
		SELECT $1, p.id, c.company, $2 FROM ledger.profit_center p JOIN unnest($3::text[], $4::uuid[]) AS c(code, company) ON c.code = p.code
		WHERE p.tenant_id = $1`, ten.ID, ten.Human.ID, []string{"PC1", "PC2", "PC3", "PC2", "QQ"},
		[]uuid.UUID{ten.First, ten.First, ten.First, ten.Second, ten.Second})
	first := []lookup.Entry{{ID: id[0], Code: "PC1", Name: "Alpha"}, {ID: id[1], Code: "PC2", Name: "alpha two", Inactive: true}, {ID: id[2], Code: "PC3", Name: "Gamma"}}
	beta := lookup.Entry{ID: id[3], Code: "QQ", Name: "Beta"}
	t.Run("the tenant's", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, ledger.LookupProfitCenters, apitest.LookupFixture{Want: append(first[:3:3], beta)})
	})
	t.Run("a company's", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, ledger.LookupProfitCenters, apitest.LookupFixture{Company: ten.First.String(), Outsider: ten.Agent, Local: ten.Local, Want: first,
			Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{first[1], beta}})
	})
}

func TestLookupSegments(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(3)
	pgtest.Exec(t, `INSERT INTO ledger.segment (tenant_id, id, code, name, created_by, updated_by)
		SELECT $1, s.id::uuid, s.code, s.name, $2, $2 FROM unnest($3::text[], $4::text[], $5::text[]) AS s(id, code, name)`,
		ten.ID, ten.Human.ID, id, []string{"IND", "RET", "RE_2"}, []string{"Industry", "retail", "Real estate"})
	apitest.Lookup(t, ten.Tenant, ledger.LookupSegments, apitest.LookupFixture{
		Want: []lookup.Entry{{ID: id[0], Code: "IND", Name: "Industry"}, {ID: id[2], Code: "RE_2", Name: "Real estate"}, {ID: id[1], Code: "RET", Name: "retail"}}})
}

// TestLookupFiscalPeriods: the company has two ledgers; 2024 is closed in
// both, 2025's one period is open in the second ledger only, and 2026 has
// an open period, a locked one and a special period sharing the last
// period's dates.
func TestLookupFiscalPeriods(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	pgtest.Exec(t, `WITH cal AS (INSERT INTO ledger.fiscal_calendar (tenant_id, id, code, name, normal_periods, special_periods, created_by)
			VALUES ($1, gen_random_uuid(), 'K4', 'Calendar', 12, 4, $2) RETURNING id),
		l AS (INSERT INTO ledger.ledger (tenant_id, id, code, name, is_leading, accounting_principle, created_by)
			VALUES ($1, gen_random_uuid(), '0L', 'Leading', true, 'IFRS', $2), ($1, gen_random_uuid(), '2L', 'Local', false, 'HGB', $2) RETURNING id, code),
		f AS (INSERT INTO ledger.fiscal_period (tenant_id, calendar_id, fiscal_year, period, start_date, end_date, is_special)
			SELECT $1, cal.id, p.y, p.p, p.s::date, p.e::date, p.p > 12 FROM cal, (VALUES (2024, 1, '2024-01-01', '2024-01-31'),
				(2025, 1, '2025-01-01', '2025-01-31'), (2026, 1, '2026-01-01', '2026-01-31'), (2026, 2, '2026-02-01', '2026-02-28'),
				(2026, 13, '2026-02-01', '2026-02-28')) AS p(y, p, s, e) RETURNING calendar_id, fiscal_year, period)
		INSERT INTO ledger.period_status (tenant_id, id, legal_entity_id, ledger_id, calendar_id, fiscal_year, period, status, updated_by)
		SELECT $1, gen_random_uuid(), c.id, l.id, f.calendar_id, f.fiscal_year, f.period, CASE
			WHEN f.fiscal_year = 2025 AND l.code = '2L' THEN 'open' WHEN f.fiscal_year = 2026 AND f.period = 1 THEN 'open'
			WHEN f.fiscal_year = 2026 AND f.period = 2 THEN 'locked' ELSE 'closed' END, $2
		FROM f, l, unnest($3::uuid[]) AS c(id) WHERE c.id = $4 OR f.fiscal_year = 2024`, ten.ID, ten.Human.ID, []uuid.UUID{ten.First, ten.Second}, ten.First)
	// The leading ledger's regular periods, as a consolidation run names
	// them: 2025, open in the local ledger alone, is a year of the leading
	// one too; the special period is left out; nothing is inactive.
	t.Run("the leading ledger's years", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, ledger.LookupLeadingFiscalYears, apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent,
			Local: ten.Local, Want: []lookup.Entry{{Code: "2024", Name: "2024-01-01/2024-01-31"}, {Code: "2025", Name: "2025-01-01/2025-01-31"},
				{Code: "2026", Name: "2026-01-01/2026-02-28"}},
			Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{Code: "2024", Name: "2024-01-01/2024-01-31"}}})
	})
	t.Run("the leading ledger's periods", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, ledger.LookupLeadingFiscalPeriods, apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent,
			Local: ten.Local, Want: []lookup.Entry{{Code: "2024-01", Name: "2024-01-01/2024-01-31"}, {Code: "2025-01", Name: "2025-01-01/2025-01-31"},
				{Code: "2026-01", Name: "2026-01-01/2026-01-31"}, {Code: "2026-02", Name: "2026-02-01/2026-02-28"}},
			Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{Code: "2024-01", Name: "2024-01-01/2024-01-31"}}})
	})
	t.Run("years", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, ledger.LookupFiscalYears, apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent, Local: ten.Local,
			Want: []lookup.Entry{{Code: "2024", Name: "2024-01-01/2024-01-31", Inactive: true}, {Code: "2025", Name: "2025-01-01/2025-01-31"},
				{Code: "2026", Name: "2026-01-01/2026-02-28"}},
			Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{Code: "2024", Name: "2024-01-01/2024-01-31", Inactive: true}}})
	})
	t.Run("periods", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, ledger.LookupFiscalPeriods, apitest.LookupFixture{Company: ten.First.String(), Required: true, Outsider: ten.Agent, Local: ten.Local,
			Want: []lookup.Entry{{Code: "2024-01", Name: "2024-01-01/2024-01-31", Inactive: true}, {Code: "2025-01", Name: "2025-01-01/2025-01-31"},
				{Code: "2026-01", Name: "2026-01-01/2026-01-31"}, {Code: "2026-02", Name: "2026-02-01/2026-02-28", Inactive: true},
				{Code: "2026-13", Name: "2026-02-01/2026-02-28", Inactive: true}},
			Elsewhere: ten.Second.String(), WantElsewhere: []lookup.Entry{{Code: "2024-01", Name: "2024-01-01/2024-01-31", Inactive: true}}})
	})
}
