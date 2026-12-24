package controlling_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The margin report's levels (V163, ADR-0075 As built V163).

// levelSection is the margined tenant's margin report section with three
// account groups and two levels on company 2000's chart.
const levelSection = `[{"chart": "2000", "cost_of_sales_accounts": [{"from": "510000"}, {"from": "530000", "to": "540000"}],
	"account_groups": [{"code": "REVENUE", "name": "Net revenue", "accounts": [{"from": "400000"}]},
		{"code": "COGS", "name": "Cost of goods sold", "accounts": [{"from": "510000", "to": "530000"}], "level": {"code": "CM1", "name": "Contribution margin I"}},
		{"code": "WAGES", "name": "Wages", "accounts": [{"from": "610000"}], "level": {"code": "CM2", "name": "Contribution margin II"}}]}]`

// levels reads a company's 2026 margin levels as lines: each group as
// "code name revenue [accounts]: amount", each level as "= code name:
// amount", then not_grouped and period_result.
func (p plan) levels(t *testing.T, query string) []string {
	t.Helper()
	r, _ := p.Must(200, "GET", "/v1/margin-level-report?legal_entity_id="+p.DE.String()+"&fiscal_year=2026"+query, "", "")
	money := func(v any) string {
		m := v.(map[string]any)
		return fmt.Sprint(m["amount"], " ", m["currency"])
	}
	out := []string{fmt.Sprintf("periods %v-%v in %v, levels named %v", r["fiscal_period_from"], r["fiscal_period_to"], r["currency"], r["levels_named"])}
	for _, l := range r["lines"].([]any) {
		line := l.(map[string]any)
		if line["kind"] == "level" {
			out = append(out, fmt.Sprintf("= %v %v: %s", line["code"], line["name"], money(line["amount"])))
			continue
		}
		var numbers []string
		for _, n := range line["accounts"].([]any) {
			numbers = append(numbers, n.(string))
		}
		out = append(out, fmt.Sprintf("%v %v %v [%s]: %s", line["code"], line["name"], line["revenue"], strings.Join(numbers, " "), money(line["amount"])))
	}
	return append(out, "not grouped: "+money(r["not_grouped"]), "result: "+money(r["period_result"]))
}

// TestMarginLevelReport: the groups' amounts, revenue as credits less
// debits and costs as debits less credits, the levels their running
// margin, what no group holds and the period's result, exact from the
// projected balances and the entries still queued.
func TestMarginLevelReport(t *testing.T) {
	m := setupMargined(t)
	m.nameCostOfSales(t, levelSection)
	year := []string{"periods 1-16 in EUR, levels named true",
		"REVENUE Net revenue true [400000]: 200.00 EUR",
		"COGS Cost of goods sold false [510000 520000 530000]: 100.00 EUR",
		"= CM1 Contribution margin I: 100.00 EUR",
		"WAGES Wages false [610000]: 7.00 EUR",
		"= CM2 Contribution margin II: 93.00 EUR",
		"not grouped: 0.00 EUR", "result: 93.00 EUR"}
	wantList(t, "the year, queued entries included", m.levels(t, ""), year)
	fixture.Project(t)
	wantList(t, "the year, every entry projected", m.levels(t, ""), year)
	wantList(t, "May alone", m.levels(t, "&fiscal_period_from=5&fiscal_period_to=5"), []string{"periods 5-5 in EUR, levels named true",
		"REVENUE Net revenue true [400000]: 100.00 EUR",
		"COGS Cost of goods sold false [510000 520000 530000]: 60.00 EUR",
		"= CM1 Contribution margin I: 40.00 EUR",
		"WAGES Wages false [610000]: 0.00 EUR",
		"= CM2 Contribution margin II: 40.00 EUR",
		"not grouped: 0.00 EUR", "result: 40.00 EUR"})
	t.Run("an account no group holds", func(t *testing.T) {
		m.nameCostOfSales(t, strings.Replace(levelSection, `{"from": "610000"}`, `{"from": "540000"}`, 1))
		got := m.levels(t, "")
		if want := "not grouped: -7.00 EUR"; got[len(got)-2] != want {
			t.Errorf("got %s, want %s", got[len(got)-2], want)
		}
		if want := "= CM2 Contribution margin II: 100.00 EUR"; got[5] != want {
			t.Errorf("got %s, want %s", got[5], want)
		}
	})
}

// TestMarginLevelReportWithoutGroups: a chart the section names no
// groups for has no lines, and the period's result alone.
func TestMarginLevelReportWithoutGroups(t *testing.T) {
	m := setupMargined(t)
	wantList(t, "no groups", m.levels(t, ""), []string{"periods 1-16 in EUR, levels named false", "not grouped: 93.00 EUR", "result: 93.00 EUR"})
}

// TestMarginLevelReportRefusals: periods out of order, a legal entity
// the caller cannot see and a reader without either permission are
// refused.
func TestMarginLevelReportRefusals(t *testing.T) {
	m := setupMargined(t)
	path := "/v1/margin-level-report?fiscal_year=2026&legal_entity_id="
	m.Problem(400, "request.invalid_parameter", "GET", path+m.DE.String()+"&fiscal_period_from=6&fiscal_period_to=5", "", "")
	m.Problem(422, "request.reference_not_found", "GET", path+uuid.NewString(), "", "")
	m.as(m.Reader(t, "us-only", m.US)).Problem(422, "request.reference_not_found", "GET", path+m.DE.String(), "", "")
	for _, perm := range []string{"controlling.margin.read", "ledger.entry.read"} {
		t.Run("without "+perm, func(t *testing.T) {
			p := setup(t)
			pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = $2`, p.Tenant.ID, perm)
			p.Problem(403, "identity.permission_missing", "GET", path+p.DE.String(), "", "")
		})
	}
}

// TestMarginLevelDatabaseFailures: every statement of the read failing in
// turn fails it.
func TestMarginLevelDatabaseFailures(t *testing.T) {
	m := setupMargined(t)
	m.nameCostOfSales(t, levelSection)
	h := endpoints(t)
	apitest.EveryFailure(t, m.Tenant, m.Tenant.Human, "margin levels", func(ctx context.Context) error {
		_, err := h.GetMarginLevelReport(ctx, gen.GetMarginLevelReportParams{LegalEntityID: m.DE, FiscalYear: 2026})
		return err
	})
}

// TestMarginLevelReportIsExactOrFails: a sum beyond what an amount holds
// fails the read; it is never shown wrapped.
func TestMarginLevelReportIsExactOrFails(t *testing.T) {
	m := setupMargined(t)
	m.nameCostOfSales(t, levelSection)
	fixture.Project(t)
	pgtest.Exec(t, `UPDATE ledger.period_balance SET credit_lc = 9223372036854775807 WHERE tenant_id = $1 AND account_id = ANY($2) AND fiscal_period = 5`,
		m.Tenant.ID, []uuid.UUID{m.revenue, m.materials})
	h := endpoints(t)
	err := apitest.InRequest(t, m.Tenant, m.Tenant.Human, func(ctx context.Context) error {
		_, err := h.GetMarginLevelReport(ctx, gen.GetMarginLevelReportParams{LegalEntityID: m.DE, FiscalYear: 2026})
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		t.Fatalf("a sum that does not fit: got %v, want the database's out-of-range error", err)
	}
	want(t, "the database's error code", pg.Code, "22003")
}
