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
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// The margin levels by profitability segment (V164, ADR-0075 As built
// V164): the groups and levels of levelSection per segment of the
// segmented tenant (setupSegmentedMargin).

// levelFigures are a row's or a report's figures as "CODE amount ...
// | not grouped amount | result amount currency".
func levelFigures(lines []any, notGrouped, result any) string {
	money := func(v any) map[string]any { return v.(map[string]any) }
	var parts []string
	for _, l := range lines {
		line := l.(map[string]any)
		parts = append(parts, fmt.Sprint(line["code"], " ", money(line["amount"])["amount"]))
	}
	return fmt.Sprintf("%s | not grouped %v | result %v %v", strings.Join(parts, " "), money(notGrouped)["amount"], money(result)["amount"],
		money(result)["currency"])
}

// segmentLevels reads the company's 2026 margin levels by segment as
// lines: the selection, the selection's figures, each row as
// segmentName's name and its figures, and the next page's token last as
// "next:...".
func (p plan) segmentLevels(t *testing.T, le uuid.UUID, query string) []string {
	t.Helper()
	r, _ := p.Must(200, "GET", "/v1/segment-margin-level-report?legal_entity_id="+le.String()+"&fiscal_year=2026"+query, "", "")
	out := []string{fmt.Sprintf("periods %v-%v in %v, levels named %v", r["fiscal_period_from"], r["fiscal_period_to"], r["currency"], r["levels_named"]),
		"selection: " + levelFigures(r["lines"].([]any), r["not_grouped"], r["period_result"])}
	for _, it := range r["items"].([]any) {
		row := it.(map[string]any)
		out = append(out, segmentName(t, row)+": "+levelFigures(row["lines"].([]any), row["not_grouped"], row["period_result"]))
	}
	if tok, ok := r["next_page_token"].(string); ok {
		out = append(out, "next:"+tok)
	}
	return out
}

// segmentLevelYear is the segmented tenant's 2026 by segment with
// levelSection: Northwind's BRACKET-M8 with its office cost in the cost
// of goods sold group, BRACKET-M10 and Contoso, then the lines without a
// segment (the margined tenant's, wages included).
var segmentLevelYear = []string{"periods 1-16 in EUR, levels named true",
	"selection: REVENUE 260.00 COGS 120.00 CM1 140.00 WAGES 7.00 CM2 133.00 | not grouped 0.00 | result 133.00 EUR",
	"BP70000001 Northwind Traders BRACKET-M8: REVENUE 30.00 COGS 15.00 CM1 15.00 WAGES 0.00 CM2 15.00 | not grouped 0.00 | result 15.00 EUR",
	"- BRACKET-M10: REVENUE 10.00 COGS 0.00 CM1 10.00 WAGES 0.00 CM2 10.00 | not grouped 0.00 | result 10.00 EUR",
	"BP70000002 Contoso Ltd -: REVENUE 20.00 COGS 5.00 CM1 15.00 WAGES 0.00 CM2 15.00 | not grouped 0.00 | result 15.00 EUR",
	"unassigned: REVENUE 200.00 COGS 100.00 CM1 100.00 WAGES 7.00 CM2 93.00 | not grouped 0.00 | result 93.00 EUR"}

// TestSegmentMarginLevelReport: per segment the groups' amounts and the
// levels of the lines carrying it, exact from the projected balances and
// the entries still queued; the lines without a segment are one last row;
// the selection's figures are the margin level report's, and the rows add
// up to them.
func TestSegmentMarginLevelReport(t *testing.T) {
	m := setupSegmentedMargin(t)
	m.nameCostOfSales(t, levelSection)
	wantList(t, "the year, June's entries queued", m.segmentLevels(t, m.DE, ""), segmentLevelYear)
	company := m.levels(t, "")
	want(t, "the selection beside the margin level report's result", segmentLevelYear[1][strings.LastIndex(segmentLevelYear[1], "result"):],
		"result "+strings.TrimPrefix(company[len(company)-1], "result: "))
	fixture.Project(t)
	wantList(t, "the year, every entry projected", m.segmentLevels(t, m.DE, ""), segmentLevelYear)
	wantList(t, "May alone", m.segmentLevels(t, m.DE, "&fiscal_period_from=5&fiscal_period_to=5"), []string{"periods 5-5 in EUR, levels named true",
		"selection: REVENUE 130.00 COGS 75.00 CM1 55.00 WAGES 0.00 CM2 55.00 | not grouped 0.00 | result 55.00 EUR", segmentLevelYear[2],
		"unassigned: REVENUE 100.00 COGS 60.00 CM1 40.00 WAGES 0.00 CM2 40.00 | not grouped 0.00 | result 40.00 EUR"})
	t.Run("a segment netting to zero has no row", func(t *testing.T) {
		m.post(t, "2026-06-25", m.segment(on(m.revenue, 1000, &m.c.Sales), nil, "BRACKET-M10"), on(m.bank, -1000, nil))
		got := m.segmentLevels(t, m.DE, "")
		want(t, "rows", len(got), len(segmentLevelYear)-1)
		want(t, "the selection", got[1], "selection: REVENUE 250.00 COGS 120.00 CM1 130.00 WAGES 7.00 CM2 123.00 | not grouped 0.00 | result 123.00 EUR")
	})
}

// TestSegmentMarginLevelReportSelections: a customer's or an item key's
// segments, the selection's figures their sum and no unassigned row; a
// customer the tenant does not have selects nothing; a page token holds
// its selection.
func TestSegmentMarginLevelReportSelections(t *testing.T) {
	m := setupSegmentedMargin(t)
	m.nameCostOfSales(t, levelSection)
	head := segmentLevelYear[0]
	nothing := "selection: REVENUE 0.00 COGS 0.00 CM1 0.00 WAGES 0.00 CM2 0.00 | not grouped 0.00 | result 0.00 EUR"
	for name, c := range map[string]struct {
		query string
		want  []string
	}{
		"Northwind's": {"&customer_id=" + m.northwind.String(), []string{head,
			"selection: REVENUE 30.00 COGS 15.00 CM1 15.00 WAGES 0.00 CM2 15.00 | not grouped 0.00 | result 15.00 EUR", segmentLevelYear[2]}},
		"BRACKET-M10's": {"&item_key=BRACKET-M10", []string{head,
			"selection: REVENUE 10.00 COGS 0.00 CM1 10.00 WAGES 0.00 CM2 10.00 | not grouped 0.00 | result 10.00 EUR", segmentLevelYear[3]}},
		"a customer the tenant does not have": {"&customer_id=" + uuid.NewString(), []string{head, nothing}},
	} {
		t.Run(name, func(t *testing.T) { wantList(t, name, m.segmentLevels(t, m.DE, c.query), c.want) })
	}
	first := m.segmentLevels(t, m.DE, "&page_size=1")
	token := strings.TrimPrefix(first[len(first)-1], "next:")
	m.Problem(400, "request.invalid_page_token", "GET", "/v1/segment-margin-level-report?fiscal_year=2026&page_size=1&legal_entity_id="+m.DE.String()+
		"&customer_id="+m.northwind.String()+"&page_token="+token, "", "")
	segment := m.segmentReport(t, m.DE, "&page_size=1")
	m.Problem(400, "request.invalid_page_token", "GET", "/v1/segment-margin-level-report?fiscal_year=2026&page_size=1&legal_entity_id="+m.DE.String()+
		"&page_token="+strings.TrimPrefix(segment[len(segment)-1], "next:"), "", "")
}

// TestSegmentMarginLevelReportPages: segments by id, then the unassigned
// row, never more rows than asked for, with the selection's figures on
// every page.
func TestSegmentMarginLevelReportPages(t *testing.T) {
	m := setupSegmentedMargin(t)
	m.nameCostOfSales(t, levelSection)
	all := segmentLevelYear
	for size, pages := range map[int][][]string{
		1: {{all[2]}, {all[3]}, {all[4]}, {all[5]}},
		3: {{all[2], all[3], all[4]}, {all[5]}},
		4: {{all[2], all[3], all[4], all[5]}},
	} {
		t.Run(fmt.Sprintf("pages of %d", size), func(t *testing.T) {
			token := ""
			for i, rows := range pages {
				got := m.segmentLevels(t, m.DE, fmt.Sprintf("&page_size=%d%s", size, token))
				next := ""
				if last := got[len(got)-1]; strings.HasPrefix(last, "next:") {
					got, next = got[:len(got)-1], last[len("next:"):]
				}
				wantList(t, fmt.Sprintf("page %d", i+1), got, append([]string{all[0], all[1]}, rows...))
				if (next != "") != (i < len(pages)-1) {
					t.Fatalf("page %d: next page token %q, want one only before the last page", i+1, next)
				}
				token = "&page_token=" + next
			}
		})
	}
}

// TestSegmentMarginLevelReportWithoutGroups: a chart without account
// groups has no lines, rows with their result alone, and says so.
func TestSegmentMarginLevelReportWithoutGroups(t *testing.T) {
	m := setupSegmentedMargin(t)
	wantList(t, "no groups", m.segmentLevels(t, m.DE, "&customer_id="+m.contoso.String()), []string{"periods 1-16 in EUR, levels named false",
		"selection:  | not grouped 15.00 | result 15.00 EUR", "BP70000002 Contoso Ltd -:  | not grouped 15.00 | result 15.00 EUR"})
}

// TestSegmentMarginLevelReportCharacteristics: a row names its segment's
// region, sales organization by its code, and product group.
func TestSegmentMarginLevelReportCharacteristics(t *testing.T) {
	m := setupSegmentedMargin(t)
	org, region, group, key := m.salesOrg, "CA-QC", "BRACKETS", "BRACKET-M8"
	line := on(m.revenue, -700, &m.c.Sales)
	line.Profitability = &ledger.Characteristics{CustomerID: &m.northwind, ItemKey: &key, Region: &region, SalesOrganizationID: &org, ProductGroup: &group}
	m.post(t, "2026-07-20", line, on(m.bank, 700, nil))
	r, _ := m.Must(200, "GET", "/v1/segment-margin-level-report?legal_entity_id="+m.DE.String()+"&fiscal_year=2026&fiscal_period_from=7&fiscal_period_to=7", "", "")
	items := r["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("rows: got %d, want 1", len(items))
	}
	row := items[0].(map[string]any)
	for field, w := range map[string]any{"customer_number": "BP70000001", "customer_name": "Northwind Traders", "item_key": key, "region": region,
		"sales_organization_id": org.String(), "sales_organization_code": "S100", "product_group": group} {
		want(t, field, row[field], w)
	}
}

// TestSegmentMarginLevelReportRefusals: a wrong selection, a company the
// caller may not act in, a caller without either permission and a page
// size only a direct call can send.
func TestSegmentMarginLevelReportRefusals(t *testing.T) {
	m := setupSegmentedMargin(t)
	path := "/v1/segment-margin-level-report?fiscal_year=2026&legal_entity_id="
	m.Problem(400, "request.invalid_parameter", "GET", path+m.DE.String()+"&fiscal_period_from=6&fiscal_period_to=5", "", "")
	m.Problem(400, "request.invalid_page_token", "GET", path+m.DE.String()+"&page_token=x", "", "")
	m.Problem(422, "request.reference_not_found", "GET", path+uuid.NewString(), "", "")
	m.as(m.Reader(t, "us-only", m.US)).Problem(422, "request.reference_not_found", "GET", path+m.DE.String(), "", "")
	for _, perm := range []string{"controlling.profitability.read", "ledger.entry.read"} {
		t.Run("without "+perm, func(t *testing.T) {
			p := setupWith(t, nil, "controlling.profitability.read")
			pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = $2`, p.Tenant.ID, perm)
			p.Problem(403, "identity.permission_missing", "GET", path+p.DE.String(), "", "")
		})
	}
	h := endpoints(t)
	err := apitest.InRequest(t, m.Tenant, m.Tenant.Human, func(ctx context.Context) error {
		_, err := h.GetSegmentMarginLevelReport(ctx, gen.GetSegmentMarginLevelReportParams{LegalEntityID: m.DE, FiscalYear: 2026, PageSize: gen.NewOptInt32(0)})
		return err
	})
	want(t, "page size 0", problem.From(err).Code, "request.invalid_page_size")
}

// TestSegmentMarginLevelDatabaseFailures: every statement's failure fails
// the report, every page of it, and the ledger's read.
func TestSegmentMarginLevelDatabaseFailures(t *testing.T) {
	m := setupSegmentedMargin(t)
	m.nameCostOfSales(t, levelSection)
	h := endpoints(t)
	calls := map[string]func(ctx context.Context) error{
		"read the margin levels by segment, every page": func(ctx context.Context) error {
			page := gen.GetSegmentMarginLevelReportParams{LegalEntityID: m.DE, FiscalYear: 2026, PageSize: gen.NewOptInt32(1)}
			for {
				res, err := h.GetSegmentMarginLevelReport(ctx, page)
				if err != nil {
					return err
				}
				next, more := res.(*gen.SegmentMarginLevelReport).NextPageToken.Get()
				if !more {
					return nil
				}
				page.PageToken = gen.NewOptString(next)
			}
		},
		"the ledger's account groups by segment": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.SegmentGroupBalances(ctx, ledger.SegmentGroupsQuery{
				GroupsQuery: ledger.GroupsQuery{LegalEntityID: m.DE, FiscalYear: 2026, PeriodFrom: 1, PeriodTo: 16}, Limit: 1})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got no error, want one")
			}
			apitest.EveryFailure(t, m.Tenant, m.Tenant.Human, name, call)
		})
	}
}

// TestSegmentMarginLevelReportIsExactOrFails: a sum beyond what an amount
// holds fails the read; it is never shown wrapped.
func TestSegmentMarginLevelReportIsExactOrFails(t *testing.T) {
	m := setupSegmentedMargin(t)
	m.nameCostOfSales(t, levelSection)
	fixture.Project(t)
	pgtest.Exec(t, `UPDATE ledger.profitability_segment_balance SET credit_lc = 9223372036854775807 WHERE tenant_id = $1 AND account_id = ANY($2)`,
		m.Tenant.ID, []uuid.UUID{m.revenue, m.materials})
	h := endpoints(t)
	err := apitest.InRequest(t, m.Tenant, m.Tenant.Human, func(ctx context.Context) error {
		_, err := h.GetSegmentMarginLevelReport(ctx, gen.GetSegmentMarginLevelReportParams{LegalEntityID: m.DE, FiscalYear: 2026})
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		t.Fatalf("a sum that does not fit: got %v, want the database's out-of-range error", err)
	}
	want(t, "the database's error code", pg.Code, "22003")
}
