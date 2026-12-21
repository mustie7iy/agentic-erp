package controlling_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// The margin levels by hierarchy node (V164, ADR-0075 As built V164): the
// groups and levels of levelSection per node of a profit center
// hierarchy of the margined tenant (setupMargined).

// managed is the margined tenant with levelSection and an alternative
// profit center hierarchy MGMT: its root, EAST holding PC1 with EAST_A
// below it holding nothing, and WEST holding PC2.
type managed struct {
	margined
	hierarchy, root, east, eastA, west uuid.UUID
}

func setupManaged(t *testing.T) managed {
	t.Helper()
	m := managed{margined: setupMargined(t)}
	m.nameCostOfSales(t, levelSection)
	m.hierarchy, m.root = uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO ledger.hierarchy (tenant_id, id, kind, code, name, is_standard, created_by, updated_by)
		VALUES ($1, $2, 'profit_center', 'MGMT', 'Management', false, $3, $3)`, m.Tenant.ID, m.hierarchy, m.Tenant.Human.ID)
	m.node(t, m.root, nil, "MGMT", 0)
	m.east, m.eastA, m.west = m.node(t, uuid.Must(uuid.NewV7()), &m.root, "EAST", 1), uuid.Must(uuid.NewV7()), m.node(t, uuid.Must(uuid.NewV7()), &m.root, "WEST", 2)
	m.node(t, m.eastA, &m.east, "EAST_A", 1)
	m.place(t, m.east, m.c.Profit)
	m.place(t, m.west, m.pc2)
	return m
}

// node writes a node of MGMT and returns its id.
func (m managed) node(t *testing.T, id uuid.UUID, parent *uuid.UUID, code string, position int) uuid.UUID {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO ledger.hierarchy_node (tenant_id, id, hierarchy_id, parent_id, code, name, position, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, 'Node ' || $5, $6, $7, $7)`, m.Tenant.ID, id, m.hierarchy, parent, code, position, m.Tenant.Human.ID)
	return id
}

// place puts a profit center at a node of MGMT.
func (m managed) place(t *testing.T, node, center uuid.UUID) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO ledger.hierarchy_member (tenant_id, id, hierarchy_id, kind, node_id, profit_center_id, created_by, updated_by)
		VALUES ($1, gen_random_uuid(), $2, 'profit_center', $3, $4, $5, $5)`, m.Tenant.ID, m.hierarchy, node, center, m.Tenant.Human.ID)
}

// nodeLevels reads the company's 2026 margin levels by node of MGMT as
// lines: the selection, the company's figures, outside the node, each row
// as "code@level parent" and its figures, and the next page's token last
// as "next:...".
func (m managed) nodeLevels(t *testing.T, query string) []string {
	t.Helper()
	r, _ := m.Must(200, "GET", "/v1/hierarchy-margin-level-report?legal_entity_id="+m.DE.String()+"&fiscal_year=2026&hierarchy_id="+m.hierarchy.String()+query, "", "")
	outside := r["outside_node"].(map[string]any)
	codes := map[any]any{m.root.String(): "MGMT", m.east.String(): "EAST", m.eastA.String(): "EAST_A", m.west.String(): "WEST"}
	out := []string{fmt.Sprintf("%v %v of %v at %v, periods %v-%v in %v, levels named %v", r["hierarchy_code"], r["hierarchy_name"], r["hierarchy_id"] == m.hierarchy.String(),
		codes[r["hierarchy_node_id"]], r["fiscal_period_from"], r["fiscal_period_to"], r["currency"], r["levels_named"]),
		"company: " + levelFigures(r["lines"].([]any), r["not_grouped"], r["period_result"]),
		"outside: " + levelFigures(outside["lines"].([]any), outside["not_grouped"], outside["period_result"])}
	for _, it := range r["items"].([]any) {
		row := it.(map[string]any)
		parent := "-"
		if p, ok := row["parent_node_id"]; ok {
			parent = fmt.Sprint(codes[p])
		}
		if code, ok := codes[row["hierarchy_node_id"]]; ok {
			want(t, "the row's node", code, row["code"])
		}
		out = append(out, fmt.Sprintf("%v@%v %s: %s", row["code"], row["level"], parent, levelFigures(row["lines"].([]any), row["not_grouped"], row["period_result"])))
	}
	if tok, ok := r["next_page_token"].(string); ok {
		out = append(out, "next:"+tok)
	}
	return out
}

// nodeLevelYear is the managed tenant's 2026 by MGMT's nodes: PC1's
// revenue less a credit note, its materials and office in the cost of
// goods sold group; PC2's revenue; outside the root the lines without a
// profit center, the wages among them.
var nodeLevelYear = []string{"MGMT Management of true at MGMT, periods 1-16 in EUR, levels named true",
	"company: REVENUE 200.00 COGS 100.00 CM1 100.00 WAGES 7.00 CM2 93.00 | not grouped 0.00 | result 93.00 EUR",
	"outside: REVENUE 80.00 COGS 30.00 CM1 50.00 WAGES 7.00 CM2 43.00 | not grouped 0.00 | result 43.00 EUR",
	"MGMT@1 -: REVENUE 120.00 COGS 70.00 CM1 50.00 WAGES 0.00 CM2 50.00 | not grouped 0.00 | result 50.00 EUR",
	"EAST@2 MGMT: REVENUE 95.00 COGS 70.00 CM1 25.00 WAGES 0.00 CM2 25.00 | not grouped 0.00 | result 25.00 EUR",
	"EAST_A@3 EAST: REVENUE 0.00 COGS 0.00 CM1 0.00 WAGES 0.00 CM2 0.00 | not grouped 0.00 | result 0.00 EUR",
	"WEST@2 MGMT: REVENUE 25.00 COGS 0.00 CM1 25.00 WAGES 0.00 CM2 25.00 | not grouped 0.00 | result 25.00 EUR"}

// TestHierarchyMarginLevelReport: per node the groups' amounts and the
// levels of the profit centers at it and below it, in tree order, exact
// from the projected balances and the entries still queued; every node a
// row; the company's figures the margin level report's; the node asked
// for and what it does not hold add up to them.
func TestHierarchyMarginLevelReport(t *testing.T) {
	m := setupManaged(t)
	wantList(t, "the root, June's entries queued", m.nodeLevels(t, ""), nodeLevelYear)
	company := m.levels(t, "")
	want(t, "the company's result beside the margin level report's", nodeLevelYear[1][strings.LastIndex(nodeLevelYear[1], "result"):],
		"result "+strings.TrimPrefix(company[len(company)-1], "result: "))
	fixture.Project(t)
	wantList(t, "the root, every entry projected", m.nodeLevels(t, ""), nodeLevelYear)
	wantList(t, "EAST", m.nodeLevels(t, "&hierarchy_node_id="+m.east.String()), []string{
		strings.Replace(nodeLevelYear[0], "at MGMT", "at EAST", 1), nodeLevelYear[1],
		"outside: REVENUE 105.00 COGS 30.00 CM1 75.00 WAGES 7.00 CM2 68.00 | not grouped 0.00 | result 68.00 EUR", nodeLevelYear[4], nodeLevelYear[5]})
	wantList(t, "May alone", m.nodeLevels(t, "&fiscal_period_from=5&fiscal_period_to=5")[3:], []string{
		"MGMT@1 -: REVENUE 100.00 COGS 60.00 CM1 40.00 WAGES 0.00 CM2 40.00 | not grouped 0.00 | result 40.00 EUR",
		"EAST@2 MGMT: REVENUE 100.00 COGS 60.00 CM1 40.00 WAGES 0.00 CM2 40.00 | not grouped 0.00 | result 40.00 EUR",
		nodeLevelYear[5],
		"WEST@2 MGMT: REVENUE 0.00 COGS 0.00 CM1 0.00 WAGES 0.00 CM2 0.00 | not grouped 0.00 | result 0.00 EUR"})
}

// TestHierarchyMarginLevelReportPages: the nodes in tree order, never more
// rows than asked for, the figures on every page; a page starts after the
// last page's node even when the tree changed between them.
func TestHierarchyMarginLevelReportPages(t *testing.T) {
	m := setupManaged(t)
	rows := nodeLevelYear[3:]
	for size, pages := range map[int][][]string{
		1: {{rows[0]}, {rows[1]}, {rows[2]}, {rows[3]}},
		3: {{rows[0], rows[1], rows[2]}, {rows[3]}},
		4: {rows},
	} {
		t.Run(fmt.Sprintf("pages of %d", size), func(t *testing.T) {
			token := ""
			for i, page := range pages {
				got := m.nodeLevels(t, fmt.Sprintf("&page_size=%d%s", size, token))
				next := ""
				if last := got[len(got)-1]; strings.HasPrefix(last, "next:") {
					got, next = got[:len(got)-1], last[len("next:"):]
				}
				wantList(t, fmt.Sprintf("page %d", i+1), got, append(slices.Clone(nodeLevelYear[:3]), page...))
				if (next != "") != (i < len(pages)-1) {
					t.Fatalf("page %d: next page token %q, want one only before the last page", i+1, next)
				}
				token = "&page_token=" + next
			}
		})
	}
	t.Run("a node added before the next page", func(t *testing.T) {
		first := m.nodeLevels(t, "&page_size=2")
		m.node(t, uuid.Must(uuid.NewV7()), &m.east, "EAST_0", 0)
		got := m.nodeLevels(t, "&page_size=2&page_token="+strings.TrimPrefix(first[len(first)-1], "next:"))
		want(t, "the next page's first node", strings.SplitN(got[3], ":", 2)[0], "EAST_0@3 EAST")
		want(t, "the next page's second node", got[4], rows[2])
	})
	t.Run("siblings at one position by code in byte order", func(t *testing.T) {
		// The database's collation ignores '_', so it lists EAST_A before
		// EASTB; byte order, the cursor's, puts EASTB first. One order for
		// both, every sibling on exactly one page.
		m.node(t, uuid.Must(uuid.NewV7()), &m.east, "EASTB", 1)
		var codes []string
		token := ""
		for range 6 {
			got := m.nodeLevels(t, "&hierarchy_node_id="+m.east.String()+"&page_size=1"+token)
			codes = append(codes, strings.SplitN(got[3], ":", 2)[0])
			last := got[len(got)-1]
			if !strings.HasPrefix(last, "next:") {
				break
			}
			token = "&page_token=" + strings.TrimPrefix(last, "next:")
		}
		wantList(t, "EAST's nodes one a page", codes, []string{"EAST@2 MGMT", "EAST_0@3 EAST", "EASTB@3 EAST", "EAST_A@3 EAST"})
	})
}

// TestHierarchyMarginLevelReportRefusals: a hierarchy that is none of the
// tenant's profit center hierarchies, a node outside it, a token of
// another selection, a company the caller may not act in and a caller
// without either permission.
func TestHierarchyMarginLevelReportRefusals(t *testing.T) {
	m := setupManaged(t)
	path := "/v1/hierarchy-margin-level-report?fiscal_year=2026&legal_entity_id=" + m.DE.String() + "&hierarchy_id="
	var costRoot, costHierarchy string
	pgtest.Scan(t, `SELECT h.id::text, n.id::text FROM ledger.hierarchy h JOIN ledger.hierarchy_node n ON n.tenant_id = h.tenant_id AND n.hierarchy_id = h.id
		WHERE h.tenant_id = $1 AND h.kind = 'cost_center' AND h.is_standard AND n.parent_id IS NULL`, []any{m.Tenant.ID}, &costHierarchy, &costRoot)
	for name, c := range map[string]struct{ query, field string }{
		"an unknown hierarchy":        {uuid.NewString(), "hierarchy_id"},
		"a cost center hierarchy":     {costHierarchy, "hierarchy_id"},
		"a node of another hierarchy": {m.hierarchy.String() + "&hierarchy_node_id=" + costRoot, "hierarchy_node_id"},
		"a node that does not exist":  {m.hierarchy.String() + "&hierarchy_node_id=" + uuid.NewString(), "hierarchy_node_id"},
	} {
		t.Run(name, func(t *testing.T) {
			p := m.Problem(422, "request.reference_not_found", "GET", path+c.query, "", "")
			want(t, "the field", p["errors"].([]any)[0].(map[string]any)["field"], any(c.field))
		})
	}
	m.Problem(400, "request.invalid_parameter", "GET", path+m.hierarchy.String()+"&fiscal_period_from=6&fiscal_period_to=5", "", "")
	first := m.nodeLevels(t, "&page_size=1")
	token := strings.TrimPrefix(first[len(first)-1], "next:")
	m.Problem(400, "request.invalid_page_token", "GET", path+m.hierarchy.String()+"&hierarchy_node_id="+m.east.String()+"&page_size=1&page_token="+token, "", "")
	m.Problem(422, "request.reference_not_found", "GET", strings.Replace(path, m.DE.String(), uuid.NewString(), 1)+m.hierarchy.String(), "", "")
	m.as(m.Reader(t, "us-only", m.US)).Problem(422, "request.reference_not_found", "GET", path+m.hierarchy.String(), "", "")
	for _, perm := range []string{"controlling.margin.read", "ledger.entry.read"} {
		t.Run("without "+perm, func(t *testing.T) {
			p := setup(t)
			pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = $2`, p.Tenant.ID, perm)
			p.Problem(403, "identity.permission_missing", "GET", "/v1/hierarchy-margin-level-report?fiscal_year=2026&legal_entity_id="+p.DE.String()+
				"&hierarchy_id="+uuid.NewString(), "", "")
		})
	}
	h := endpoints(t)
	err := apitest.InRequest(t, m.Tenant, m.Tenant.Human, func(ctx context.Context) error {
		_, err := h.GetHierarchyMarginLevelReport(ctx, gen.GetHierarchyMarginLevelReportParams{LegalEntityID: m.DE, FiscalYear: 2026,
			HierarchyID: m.hierarchy, PageSize: gen.NewOptInt32(0)})
		return err
	})
	want(t, "page size 0", problem.From(err).Code, "request.invalid_page_size")
}

// TestHierarchyMarginLevelDatabaseFailures: every statement's failure
// fails the report, every page of it, and the ledger's read.
func TestHierarchyMarginLevelDatabaseFailures(t *testing.T) {
	m := setupManaged(t)
	h := endpoints(t)
	calls := map[string]func(ctx context.Context) error{
		"read the margin levels by node, every page": func(ctx context.Context) error {
			page := gen.GetHierarchyMarginLevelReportParams{LegalEntityID: m.DE, FiscalYear: 2026, HierarchyID: m.hierarchy, PageSize: gen.NewOptInt32(2)}
			for {
				res, err := h.GetHierarchyMarginLevelReport(ctx, page)
				if err != nil {
					return err
				}
				next, more := res.(*gen.HierarchyMarginLevelReport).NextPageToken.Get()
				if !more {
					return nil
				}
				page.PageToken = gen.NewOptString(next)
			}
		},
		"the ledger's account groups by node": func(ctx context.Context) error {
			_, err := ledger.AssignmentBalances{}.NodeGroupBalances(ctx, ledger.NodeGroupsQuery{
				GroupsQuery: ledger.GroupsQuery{LegalEntityID: m.DE, FiscalYear: 2026, PeriodFrom: 1, PeriodTo: 16}, HierarchyID: m.hierarchy, Limit: 9})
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

// TestHierarchyMarginLevelReportIsExactOrFails: a node's figures beyond
// what an amount holds fail the read; they are never shown wrapped.
func TestHierarchyMarginLevelReportIsExactOrFails(t *testing.T) {
	m := setupManaged(t)
	fixture.Project(t)
	pgtest.Exec(t, `UPDATE ledger.assignment_balance SET credit_lc = 9223372036854775807 WHERE tenant_id = $1 AND profit_center_id = $2 AND account_id = ANY($3)`,
		m.Tenant.ID, m.c.Profit, []uuid.UUID{m.revenue, m.materials})
	h := endpoints(t)
	err := apitest.InRequest(t, m.Tenant, m.Tenant.Human, func(ctx context.Context) error {
		_, err := h.GetHierarchyMarginLevelReport(ctx, gen.GetHierarchyMarginLevelReportParams{LegalEntityID: m.DE, FiscalYear: 2026, HierarchyID: m.hierarchy})
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		t.Fatalf("a sum that does not fit: got %v, want the database's out-of-range error", err)
	}
	want(t, "the database's error code", pg.Code, "22003")
}
