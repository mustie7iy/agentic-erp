package ledger

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// The pick lists of the ledger's master data (ADR-0087): code and name
// only, for the forms that name an account, a center, a segment or a
// posting period. Each is one query in the request's transaction; an
// account number and a center's code are kept in capitals, so their
// prefix is compared in capitals on the column itself.

// LookupAccounts is the accounts of a company's chart by number, an
// account that is not active or is blocked for posting in the company
// marked inactive. A company's accounts are its own chart's (the
// configuration writes no other), where a number is one account.
func LookupAccounts(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "accounts", Company: lookup.CompanyRequired,
		SQL: `SELECT a.id::text, a.number, a.name, a.status <> 'active' OR ca.is_posting_blocked
			FROM ledger.company_account ca JOIN ledger.gl_account a ON a.tenant_id = ca.tenant_id AND a.id = ca.account_id
			WHERE ca.legal_entity_id = $3 AND ($1 OR $3 = ANY($2)) AND (a.number ^@ upper($5) OR lower(a.name) LIKE lower($4))`})
}

// LookupCostCenters is a company's cost centers by code: a rejected one is
// left out (its code is free again), one awaiting approval marked inactive.
func LookupCostCenters(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "cost centers", Company: lookup.CompanyRequired,
		SQL: `SELECT c.id::text, c.code, c.name, c.status <> 'active' FROM ledger.cost_center c
			WHERE c.legal_entity_id = $3 AND ($1 OR $3 = ANY($2)) AND c.status <> 'rejected'
				AND (c.code ^@ upper($5) OR lower(c.name) LIKE lower($4))`})
}

// LookupProfitCenters is the tenant's profit centers by code, those
// assigned to the company when one is given; rejected and pending ones as
// LookupCostCenters has them.
func LookupProfitCenters(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "profit centers", Company: lookup.CompanyOptional,
		SQL: `SELECT c.id::text, c.code, c.name, c.status <> 'active' FROM ledger.profit_center c
			WHERE ($3::uuid IS NULL OR (($1 OR $3 = ANY($2)) AND EXISTS (SELECT FROM ledger.profit_center_company pc
					WHERE pc.tenant_id = c.tenant_id AND pc.profit_center_id = c.id AND pc.legal_entity_id = $3)))
				AND c.status <> 'rejected' AND (c.code ^@ upper($5) OR lower(c.name) LIKE lower($4))`})
}

// LookupSegments is the tenant's segments by code.
func LookupSegments(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "segments",
		SQL: `SELECT id::text, code, name, false FROM ledger.segment
			WHERE (code ^@ upper($5) OR lower(name) LIKE lower($4))`})
}

// LookupFiscalYears is the fiscal years a company has posting periods
// for: the year as the code, its first and last day as the name (an ISO
// 8601 interval, which no language needs translated), inactive when no
// period of it is open in any ledger.
func LookupFiscalYears(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "fiscal years", Company: lookup.CompanyRequired,
		SQL: `SELECT '', y.code, y.name, y.inactive FROM (SELECT s.fiscal_year::text AS code, min(f.start_date) || '/' || max(f.end_date) AS name,
				NOT bool_or(s.status = 'open') AS inactive ` + periodsOfCompany + ` GROUP BY s.fiscal_year) y
			WHERE (y.code LIKE $4 OR y.name LIKE $4)`})
}

// LookupFiscalPeriods is a company's posting periods, special periods
// included: year and period as the code (2026-03, so that a year's
// periods share a prefix and sort), the period's first and last day as
// the name, inactive when it is open in no ledger.
func LookupFiscalPeriods(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "fiscal periods", Company: lookup.CompanyRequired,
		SQL: `SELECT '', p.code, p.name, p.inactive FROM (SELECT s.fiscal_year || '-' || lpad(s.period::text, 2, '0') AS code,
				min(f.start_date) || '/' || max(f.end_date) AS name, NOT bool_or(s.status = 'open') AS inactive ` + periodsOfCompany + `
				GROUP BY s.fiscal_year, s.period) p
			WHERE (p.code LIKE $4 OR p.name LIKE $4)`})
}

// LookupLeadingFiscalYears is the fiscal years a company has regular
// periods of in the leading ledger: what a consolidation run of a group
// whose parent the company is may name (ADR-0059 §4a; ADR-0087 As built,
// lane lkk), coded and named as LookupFiscalYears names a year. A run
// consolidates a closed period as well as an open one, so no year is
// marked inactive.
func LookupLeadingFiscalYears(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "fiscal years of the leading ledger", Company: lookup.CompanyRequired,
		SQL: `SELECT '', y.code, y.name, false FROM (SELECT s.fiscal_year::text AS code, min(f.start_date) || '/' || max(f.end_date) AS name ` +
			leadingPeriodsOfCompany + ` GROUP BY s.fiscal_year) y
			WHERE (y.code LIKE $4 OR y.name LIKE $4)`})
}

// LookupLeadingFiscalPeriods is a company's regular periods in the
// leading ledger, the special periods left out as a consolidation run
// refuses them: coded and named as LookupFiscalPeriods names a period,
// none marked inactive.
func LookupLeadingFiscalPeriods(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "fiscal periods of the leading ledger", Company: lookup.CompanyRequired,
		SQL: `SELECT '', p.code, p.name, false FROM (SELECT s.fiscal_year || '-' || lpad(s.period::text, 2, '0') AS code,
				f.start_date || '/' || f.end_date AS name ` + leadingPeriodsOfCompany + `) p
			WHERE (p.code LIKE $4 OR p.name LIKE $4)`})
}

// LookupCurrencies is the currencies the system posts in, as ref.currency
// holds them for every tenant (ISO 4217 code and name): what a document's
// currency is checked against, so a form offers no currency the API then
// refuses. A currency has no id a form sends and none is retired; no
// company narrows the list.
func LookupCurrencies(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "currencies",
		SQL: `SELECT '', code::text, name, false FROM ref.currency
			WHERE (code::text ^@ upper($5) OR lower(name) LIKE lower($4))`})
}

// periodsOfCompany is the posting periods of the company asked for, of
// every ledger, each with its dates.
const periodsOfCompany = `FROM ledger.period_status s JOIN ledger.fiscal_period f ON f.tenant_id = s.tenant_id AND f.calendar_id = s.calendar_id
		AND f.fiscal_year = s.fiscal_year AND f.period = s.period
	WHERE s.legal_entity_id = $3 AND ($1 OR $3 = ANY($2))`

// leadingPeriodsOfCompany is the regular periods (1 to 12, as a
// consolidation run takes them) of the company asked for in the leading
// ledger, each once, with its dates.
const leadingPeriodsOfCompany = `FROM ledger.period_status s JOIN ledger.fiscal_period f ON f.tenant_id = s.tenant_id AND f.calendar_id = s.calendar_id
		AND f.fiscal_year = s.fiscal_year AND f.period = s.period
	JOIN ledger.ledger l ON l.tenant_id = s.tenant_id AND l.id = s.ledger_id AND l.is_leading
	WHERE s.legal_entity_id = $3 AND ($1 OR $3 = ANY($2)) AND s.period <= 12`
