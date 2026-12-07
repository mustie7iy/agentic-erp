package controlling_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// versions is setup's tenant with two planning versions of company 2000's
// 2026 plan (T93b): PLAN, the first, and REV, compared with it. By cost
// center: Admin's office supplies (520000) 100.00 in May and 50.00 in
// June in PLAN, 120.00 (changed) and 50.00 (the same) in REV; Sales'
// office supplies 20.00 in June in PLAN only (missing in REV); Sales'
// revenue (400000) -30.00 in July in REV only (missing in PLAN) and 0.00
// in August in PLAN against 10.00 in REV (a line of zero is a line). By
// profit center: PC1's office supplies 200.00 in May in PLAN, 150.00 in
// REV, and PC1's revenue -40.00 in June in REV only. Without a center
// (V169), in neither comparison by center: revenue -500.00 in May in PLAN
// against -550.00 in REV, office supplies 80.00 in June in PLAN only and
// revenue -10.00 in September in REV only.
type versions struct {
	plan
	first, second string
}

func setupVersions(t *testing.T) versions {
	t.Helper()
	v := versions{plan: setup(t)}
	v.first, v.second = v.category(t, "PLAN"), v.category(t, "REV")
	v.batch(t, v.first, "cost", line(v.c.Admin, v.office, 5, "100.00"), line(v.c.Admin, v.office, 6, "50.00"), line(v.c.Sales, v.office, 6, "20.00"),
		line(v.c.Sales, v.revenue, 8, "0.00"))
	v.batch(t, v.first, "profit", pcLine(v.c.Profit, v.office, 5, "200.00"))
	v.batch(t, v.second, "cost", line(v.c.Admin, v.office, 5, "120.00"), line(v.c.Admin, v.office, 6, "50.00"), line(v.c.Sales, v.revenue, 7, "-30.00"),
		line(v.c.Sales, v.revenue, 8, "10.00"))
	v.batch(t, v.second, "profit", pcLine(v.c.Profit, v.office, 5, "150.00"), pcLine(v.c.Profit, v.revenue, 6, "-40.00"))
	v.batch(t, v.first, "account", acctLine(v.revenue, 5, "-500.00"), acctLine(v.office, 6, "80.00"))
	v.batch(t, v.second, "account", acctLine(v.revenue, 5, "-550.00"), acctLine(v.revenue, 9, "-10.00"))
	return v
}

// comparison is a page of a comparison as the test reads it: its rows as
// "center/account/period amount compare difference percent missing", its
// totals as "account amount compare difference" and "total amount compare
// difference" (none when the page has none), and the next page's token.
type comparison struct {
	rows, totals []string
	next         string
}

// comparisonPath is the path of the comparison by cost center, profit
// center or, for kind account, on accounts without a center (V169).
func comparisonPath(kind string) string {
	if kind == "account" {
		return "/v1/account-plan-comparison"
	}
	return "/v1/" + kind + "-center-plan-comparison"
}

// compare reads a page of the cost or profit center comparison of PLAN
// and REV, or the one on accounts without a center, with the query,
// checking that its rows are in key order and name their centers and
// accounts; a row without a center reads "-" as its center.
func (v versions) compare(t *testing.T, kind, query string) comparison {
	t.Helper()
	page, _ := v.Must(200, "GET", comparisonPath(kind)+"?plan_category_id="+v.first+"&compare_plan_category_id="+v.second+
		"&legal_entity_id="+v.DE.String()+"&fiscal_year=2026"+query, "", "")
	var out comparison
	var last []byte
	for _, it := range page["items"].([]any) {
		r := it.(map[string]any)
		center, code := uuid.Nil, any("-")
		if id, ok := r[kind+"_center_id"].(string); ok {
			center, code = uuid.MustParse(id), r[kind+"_center_code"]
		}
		key := []byte(fmt.Sprintf("%s/%s/%02.0f", center, uuid.MustParse(r["account_id"].(string)), r["fiscal_period"]))
		if bytes.Compare(last, key) >= 0 {
			t.Errorf("row order: got %s after %s, want rows in the order of center, account and period", key, last)
		}
		last = key
		v.namedRow(t, kind, r)
		pct, ok := r["difference_percent"].(string)
		if !ok {
			pct = "-"
		}
		missing, ok := r["missing_in"].(string)
		if !ok {
			missing = "-"
		}
		out.rows = append(out.rows, fmt.Sprintf("%s/%s/%v %s %s %s %s %s", code, r["account_number"], r["fiscal_period"],
			amountOf(r, "amount"), amountOf(r, "compare_amount"), amountOf(r, "difference"), pct, missing))
	}
	if totals, ok := page["totals"].(map[string]any); ok {
		for _, a := range totals["accounts"].([]any) {
			a := a.(map[string]any)
			if name, _ := a["account_name"].(string); name == "" {
				t.Errorf("account name of the totals: got none for %v", a["account_number"])
			}
			out.totals = append(out.totals, fmt.Sprintf("%s %s %s %s", a["account_number"], amountOf(a, "amount"), amountOf(a, "compare_amount"),
				amountOf(a, "difference")))
		}
		out.totals = append(out.totals, fmt.Sprintf("total %s %s %s", amountOf(totals, "amount"), amountOf(totals, "compare_amount"),
			amountOf(totals, "difference")))
	}
	out.next, _ = page["next_page_token"].(string)
	return out
}

// namedRow checks that a row names its versions, company, year, center
// and account as the fixture has them.
func (v versions) namedRow(t *testing.T, kind string, r map[string]any) {
	t.Helper()
	for field, want := range map[string]string{"plan_category_id": v.first, "compare_plan_category_id": v.second, "legal_entity_id": v.DE.String()} {
		if r[field] != want {
			t.Errorf("%s: got %v, want %s", field, r[field], want)
		}
	}
	if r["fiscal_year"] != float64(2026) {
		t.Errorf("fiscal year: got %v, want 2026", r["fiscal_year"])
	}
	// The fixture's centers and accounts by their codes; others (the
	// budget's) by their names alone. A row without a center names none.
	if kind != "account" {
		if id := r[kind+"_center_id"].(string); v.code(id) != id && r[kind+"_center_code"] != v.code(id) {
			t.Errorf("center code: got %v, want %s", r[kind+"_center_code"], v.code(id))
		}
		if name, _ := r[kind+"_center_name"].(string); name == "" {
			t.Errorf("center name: got none for %v", r[kind+"_center_code"])
		}
	}
	if id := r["account_id"].(string); v.code(id) != id && r["account_number"] != v.code(id) {
		t.Errorf("account number: got %v, want %s", r["account_number"], v.code(id))
	}
	if name, _ := r["account_name"].(string); name == "" {
		t.Errorf("account name: got none for %v", r["account_number"])
	}
}

// amountOf is an amount field's amount and currency.
func amountOf(m map[string]any, field string) string {
	a := m[field].(map[string]any)
	return fmt.Sprintf("%v %v", a["amount"], a["currency"])
}

var (
	costRows = []string{
		"1000/520000/5 100.00 EUR 120.00 EUR 20.00 EUR 20.00 -",
		"1000/520000/6 50.00 EUR 50.00 EUR 0.00 EUR 0.00 -",
		"2000/400000/7 0.00 EUR -30.00 EUR -30.00 EUR - plan_category",
		"2000/400000/8 0.00 EUR 10.00 EUR 10.00 EUR - -",
		"2000/520000/6 20.00 EUR 0.00 EUR -20.00 EUR -100.00 compare_plan_category",
	}
	costTotals = []string{"400000 0.00 EUR -20.00 EUR -20.00 EUR", "520000 170.00 EUR 170.00 EUR 0.00 EUR", "total 170.00 EUR 150.00 EUR -20.00 EUR"}
)

// TestCostCenterPlanComparison: two versions compared by cost center
// (T93b): a row per cost center, account and period of either, the
// missing side named, the totals of every row selected on the first page,
// the filters, paging and refusals.
func TestCostCenterPlanComparison(t *testing.T) {
	v := setupVersions(t)
	var root, pcRoot string
	pgtest.Scan(t, `SELECT n.id::text FROM ledger.hierarchy h JOIN ledger.hierarchy_node n ON n.tenant_id = h.tenant_id AND n.hierarchy_id = h.id
		WHERE h.tenant_id = $1 AND h.kind = 'cost_center' AND h.is_standard AND n.parent_id IS NULL`, []any{v.Tenant.ID}, &root)
	pgtest.Scan(t, `SELECT n.id::text FROM ledger.hierarchy h JOIN ledger.hierarchy_node n ON n.tenant_id = h.tenant_id AND n.hierarchy_id = h.id
		WHERE h.tenant_id = $1 AND h.kind = 'profit_center' AND h.is_standard AND n.parent_id IS NULL`, []any{v.Tenant.ID}, &pcRoot)
	for name, q := range map[string]struct {
		query        string
		rows, totals []string
	}{
		"every cost center": {"", costRows, costTotals},
		"June": {"&fiscal_period_from=6&fiscal_period_to=6", []string{costRows[1], costRows[4]},
			[]string{"520000 70.00 EUR 50.00 EUR -20.00 EUR", "total 70.00 EUR 50.00 EUR -20.00 EUR"}},
		"the cost center": {"&cost_center_id=" + v.c.Admin.String(), costRows[:2],
			[]string{"520000 150.00 EUR 170.00 EUR 20.00 EUR", "total 150.00 EUR 170.00 EUR 20.00 EUR"}},
		"the account": {"&account_id=" + v.revenue.String(), costRows[2:4],
			[]string{"400000 0.00 EUR -20.00 EUR -20.00 EUR", "total 0.00 EUR -20.00 EUR -20.00 EUR"}},
		"the standard hierarchy's root":  {"&hierarchy_node_id=" + root, costRows, costTotals},
		"a center without lines":         {"&cost_center_id=" + v.c.Locked.String(), nil, []string{"total 0.00 EUR 0.00 EUR 0.00 EUR"}},
		"a profit center hierarchy node": {"&hierarchy_node_id=" + pcRoot, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := v.with(v.in(t)).compare(t, "cost", q.query)
			wantList(t, "rows", sorted(got.rows), q.rows)
			wantList(t, "totals", got.totals, q.totals)
		})
	}
	t.Run("pages", func(t *testing.T) {
		var rows []string
		query := "&page_size=2"
		for page := 0; ; page++ {
			got := v.compare(t, "cost", query)
			rows = append(rows, got.rows...)
			if page == 0 {
				wantList(t, "the first page's totals, of every row", got.totals, costTotals)
			} else {
				wantList(t, fmt.Sprintf("page %d's totals", page+1), got.totals, nil)
			}
			if got.next == "" {
				break
			}
			query = "&page_size=2&page_token=" + got.next
		}
		wantList(t, "pages of two rows", sorted(rows), costRows)
	})
	t.Run("refusals", func(t *testing.T) {
		path := "/v1/cost-center-plan-comparison?legal_entity_id=" + v.DE.String() + "&fiscal_year=2026&plan_category_id=" + v.first
		v.Problem(422, "controlling.plan_comparison_same_version", "GET", path+"&compare_plan_category_id="+v.first, "", "")
		v.Problem(400, "request.invalid_parameter", "GET", path+"&compare_plan_category_id="+v.second+"&fiscal_period_from=7&fiscal_period_to=6", "", "")
		v.Problem(400, "request.invalid_page_token", "GET", path+"&compare_plan_category_id="+v.second+"&page_token=x", "", "")
		profitToken := v.compare(t, "profit", "&page_size=1").next
		v.Problem(400, "request.invalid_page_token", "GET", path+"&compare_plan_category_id="+v.second+"&page_token="+profitToken, "", "")
	})
	v.noComparison(t, "cost")
}

// noComparison: an unknown category, or a company the caller cannot act
// in, has no rows and no totals; a locked category is read as an open
// one; plan figures need the plan's read permission alone.
func (v versions) noComparison(t *testing.T, kind string) {
	t.Helper()
	unknown := v
	unknown.second = uuid.NewString()
	want(t, "an unknown category", fmt.Sprint(unknown.compare(t, kind, "")), fmt.Sprint(comparison{}))
	unknown = v
	unknown.first = uuid.NewString()
	want(t, "an unknown first category", fmt.Sprint(unknown.compare(t, kind, "")), fmt.Sprint(comparison{}))
	outsider := v
	outsider.plan = v.as(v.Reader(t, "outsider"))
	want(t, "a company the reader cannot act in", fmt.Sprint(outsider.compare(t, kind, "")), fmt.Sprint(comparison{}))
	before := v.compare(t, kind, "")
	v.Must(200, "POST", "/v1/plan-categories/"+v.second+":lock", "", `"1"`)
	pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = 'ledger.entry.read'`, v.Tenant.ID)
	want(t, "a locked category, read without the ledger's permission", fmt.Sprint(v.compare(t, kind, "")), fmt.Sprint(before))
	pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = 'controlling.plan.read'`, v.Tenant.ID)
	v.Problem(403, "identity.permission_missing", "GET", comparisonPath(kind)+"?plan_category_id="+v.first+"&compare_plan_category_id="+
		v.second+"&legal_entity_id="+v.DE.String()+"&fiscal_year=2026", "", "")
}

// with is v calling as p's principal.
func (v versions) with(p plan) versions {
	v.plan = p
	return v
}

// TestProfitCenterPlanComparison: the profit center comparison as the
// cost center one, by the profit center a line names, the cost center
// lines left out of its rows and totals.
func TestProfitCenterPlanComparison(t *testing.T) {
	v := setupVersions(t)
	var root, ccRoot string
	pgtest.Scan(t, `SELECT n.id::text FROM ledger.hierarchy h JOIN ledger.hierarchy_node n ON n.tenant_id = h.tenant_id AND n.hierarchy_id = h.id
		WHERE h.tenant_id = $1 AND h.kind = 'profit_center' AND h.is_standard AND n.parent_id IS NULL`, []any{v.Tenant.ID}, &root)
	pgtest.Scan(t, `SELECT n.id::text FROM ledger.hierarchy h JOIN ledger.hierarchy_node n ON n.tenant_id = h.tenant_id AND n.hierarchy_id = h.id
		WHERE h.tenant_id = $1 AND h.kind = 'cost_center' AND h.is_standard AND n.parent_id IS NULL`, []any{v.Tenant.ID}, &ccRoot)
	rows := []string{"PC1/400000/6 0.00 EUR -40.00 EUR -40.00 EUR - plan_category", "PC1/520000/5 200.00 EUR 150.00 EUR -50.00 EUR -25.00 -"}
	totals := []string{"400000 0.00 EUR -40.00 EUR -40.00 EUR", "520000 200.00 EUR 150.00 EUR -50.00 EUR", "total 200.00 EUR 110.00 EUR -90.00 EUR"}
	for name, q := range map[string]struct {
		query            string
		rows, wantTotals []string
	}{
		"every profit center":           {"", rows, totals},
		"May":                           {"&fiscal_period_to=5", rows[1:], []string{totals[1], "total 200.00 EUR 150.00 EUR -50.00 EUR"}},
		"the profit center":             {"&profit_center_id=" + v.c.Profit.String(), rows, totals},
		"the standard hierarchy's root": {"&hierarchy_node_id=" + root, rows, totals},
		"a cost center hierarchy node":  {"&hierarchy_node_id=" + ccRoot, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := v.with(v.in(t)).compare(t, "profit", q.query)
			wantList(t, "rows", sorted(got.rows), q.rows)
			wantList(t, "totals", got.totals, q.wantTotals)
		})
	}
	first := v.compare(t, "profit", "&page_size=1")
	second := v.compare(t, "profit", "&page_size=1&page_token="+first.next)
	wantList(t, "pages of one row", sorted(append(first.rows, second.rows...)), rows)
	wantList(t, "the second page's totals", second.totals, nil)
	want(t, "the last page's token", second.next, "")
	path := "/v1/profit-center-plan-comparison?legal_entity_id=" + v.DE.String() + "&fiscal_year=2026&plan_category_id=" + v.second
	v.Problem(422, "controlling.plan_comparison_same_version", "GET", path+"&compare_plan_category_id="+v.second, "", "")
	costToken := v.compare(t, "cost", "&page_size=1").next
	v.Problem(400, "request.invalid_page_token", "GET", path+"&compare_plan_category_id="+v.first+"&page_token="+costToken, "", "")
	v.noComparison(t, "profit")
}

// TestPlanComparisonBeyondAnAmount: a difference or a total an amount
// cannot hold fails the read (500) rather than wrap: a line's difference,
// an account's, a version's total, the overall difference and an
// account's sum, each of a pair of versions written directly.
func TestPlanComparisonBeyondAnAmount(t *testing.T) {
	v := setup(t)
	h := endpoints(t)
	const big, bigger = 1 << 62, 1<<62 + 1<<61
	type raw struct {
		second  bool
		account uuid.UUID
		period  int
		amount  int64
	}
	n := 0
	for name, lines := range map[string][]raw{
		"a line's difference":        {{false, v.office, 1, -1 << 63}},
		"an account's difference":    {{false, v.office, 1, big}, {false, v.office, 2, 1 << 61}, {true, v.office, 3, -bigger}},
		"the first version's total":  {{false, v.office, 1, big}, {false, v.revenue, 1, big}},
		"the second version's total": {{true, v.office, 1, big}, {true, v.revenue, 1, big}},
		"the overall difference":     {{false, v.office, 1, bigger}, {true, v.revenue, 1, -bigger}},
		"an account's sum":           {{false, v.office, 1, bigger}, {false, v.office, 2, bigger}},
	} {
		t.Run(name, func(t *testing.T) {
			n++
			categories := []uuid.UUID{uuid.MustParse(v.category(t, fmt.Sprint("A", n))), uuid.MustParse(v.category(t, fmt.Sprint("B", n)))}
			for _, c := range categories {
				pgtest.Exec(t, `INSERT INTO controlling.plan_batch (tenant_id, id, category_id, legal_entity_id, fiscal_year, batch_key, digest, line_count,
						replaced_count, created_by)
					VALUES ($1, gen_random_uuid(), $2, $3, 2026, 'raw', repeat('0', 64), 1, 0, $4)`, v.Tenant.ID, c, v.DE, v.Tenant.Human.ID)
			}
			for _, l := range lines {
				pgtest.Exec(t, `INSERT INTO controlling.plan_line (tenant_id, id, batch_id, category_id, legal_entity_id, fiscal_year, fiscal_period,
						cost_center_id, account_id, amount, created_by)
					SELECT tenant_id, gen_random_uuid(), id, category_id, legal_entity_id, fiscal_year, $3, $4, $5, $6, created_by
					FROM controlling.plan_batch WHERE tenant_id = $1 AND category_id = $2`,
					v.Tenant.ID, categories[map[bool]int{false: 0, true: 1}[l.second]], l.period, v.c.Admin, l.account, l.amount)
			}
			err := apitest.InRequest(t, v.Tenant, v.Tenant.Human, func(ctx context.Context) error {
				_, err := h.ListCostCenterPlanComparison(ctx, gen.ListCostCenterPlanComparisonParams{PlanCategoryID: categories[0],
					ComparePlanCategoryID: categories[1], LegalEntityID: v.DE, FiscalYear: 2026})
				return err
			})
			if err == nil || problem.From(err).Status != 500 {
				t.Errorf("got %v, want an internal error", err)
			}
		})
	}
}

// TestPlanComparisonDatabaseFailures calls the comparison outside a unit
// of work and with each of its database statements failing in turn: the
// first page with its totals, a later page, and by a node.
func TestPlanComparisonDatabaseFailures(t *testing.T) {
	v := setupVersions(t)
	h := endpoints(t)
	var pcRoot uuid.UUID
	pgtest.Scan(t, `SELECT n.id FROM ledger.hierarchy h JOIN ledger.hierarchy_node n ON n.tenant_id = h.tenant_id AND n.hierarchy_id = h.id
		WHERE h.tenant_id = $1 AND h.kind = 'profit_center' AND h.is_standard AND n.parent_id IS NULL`, []any{v.Tenant.ID}, &pcRoot)
	first, second := uuid.MustParse(v.first), uuid.MustParse(v.second)
	byCenter := gen.ListCostCenterPlanComparisonParams{PlanCategoryID: first, ComparePlanCategoryID: second, LegalEntityID: v.DE, FiscalYear: 2026,
		CostCenterID: gen.NewOptUUID(v.c.Admin), PageSize: gen.NewOptInt32(1)}
	for name, call := range map[string]func(ctx context.Context) error{
		"compare by cost center": func(ctx context.Context) error {
			_, err := h.ListCostCenterPlanComparison(ctx, gen.ListCostCenterPlanComparisonParams{PlanCategoryID: first, ComparePlanCategoryID: second,
				LegalEntityID: v.DE, FiscalYear: 2026})
			return err
		},
		"compare by cost center, a page after the first": func(ctx context.Context) error {
			res, err := h.ListCostCenterPlanComparison(ctx, byCenter)
			if err != nil {
				return err
			}
			next := byCenter
			next.PageToken = gen.NewOptString(res.(*gen.CostCenterPlanComparisonPage).NextPageToken.Or("none"))
			_, err = h.ListCostCenterPlanComparison(ctx, next)
			return err
		},
		"compare on accounts without a center": func(ctx context.Context) error {
			_, err := h.ListAccountPlanComparison(ctx, gen.ListAccountPlanComparisonParams{PlanCategoryID: first, ComparePlanCategoryID: second,
				LegalEntityID: v.DE, FiscalYear: 2026})
			return err
		},
		"compare by a profit center node": func(ctx context.Context) error {
			_, err := h.ListProfitCenterPlanComparison(ctx, gen.ListProfitCenterPlanComparisonParams{PlanCategoryID: first, ComparePlanCategoryID: second,
				LegalEntityID: v.DE, FiscalYear: 2026, HierarchyNodeID: gen.NewOptUUID(pcRoot)})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got no error, want one")
			}
			apitest.EveryFailure(t, v.Tenant, v.Tenant.Human, name, call)
		})
	}
}

// TestPlanComparisonPageSize: what only a direct call can send (the
// contract refuses it first).
func TestPlanComparisonPageSize(t *testing.T) {
	v := setupVersions(t)
	h := endpoints(t)
	err := apitest.InRequest(t, v.Tenant, v.Tenant.Human, func(ctx context.Context) error {
		_, err := h.ListCostCenterPlanComparison(ctx, gen.ListCostCenterPlanComparisonParams{PlanCategoryID: uuid.MustParse(v.first),
			ComparePlanCategoryID: uuid.MustParse(v.second), LegalEntityID: v.DE, FiscalYear: 2026, PageSize: gen.NewOptInt32(0)})
		return err
	})
	want(t, "page size 0", problem.From(err).Code, "request.invalid_page_size")
}

// TestAccountPlanComparison: two versions compared on accounts without a
// center (V169): a row per account and period of either version's lines
// without a center, none of a center's, the missing side named, the
// totals of every row selected on the first page, the filters, paging and
// refusals, as the comparisons by center.
func TestAccountPlanComparison(t *testing.T) {
	v := setupVersions(t)
	rows := []string{
		"-/400000/5 -500.00 EUR -550.00 EUR -50.00 EUR 10.00 -",
		"-/400000/9 0.00 EUR -10.00 EUR -10.00 EUR - plan_category",
		"-/520000/6 80.00 EUR 0.00 EUR -80.00 EUR -100.00 compare_plan_category",
	}
	totals := []string{"400000 -500.00 EUR -560.00 EUR -60.00 EUR", "520000 80.00 EUR 0.00 EUR -80.00 EUR", "total -420.00 EUR -560.00 EUR -140.00 EUR"}
	for name, q := range map[string]struct {
		query            string
		rows, wantTotals []string
	}{
		"every account": {"", rows, totals},
		"June to December": {"&fiscal_period_from=6", rows[1:],
			[]string{"400000 0.00 EUR -10.00 EUR -10.00 EUR", totals[1], "total 80.00 EUR -10.00 EUR -90.00 EUR"}},
		"the account": {"&account_id=" + v.revenue.String(), rows[:2], []string{totals[0], "total -500.00 EUR -560.00 EUR -60.00 EUR"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := v.with(v.in(t)).compare(t, "account", q.query)
			wantList(t, "rows", sorted(got.rows), q.rows)
			wantList(t, "totals", got.totals, q.wantTotals)
		})
	}
	var paged []string
	query := "&page_size=2"
	for page := 0; ; page++ {
		got := v.compare(t, "account", query)
		paged = append(paged, got.rows...)
		if page > 0 && got.totals != nil {
			t.Errorf("page %d's totals: got %v, want none", page+1, got.totals)
		}
		if got.next == "" {
			break
		}
		query = "&page_size=2&page_token=" + got.next
	}
	wantList(t, "pages of two rows", sorted(paged), rows)
	path := "/v1/account-plan-comparison?legal_entity_id=" + v.DE.String() + "&fiscal_year=2026&plan_category_id=" + v.first
	v.Problem(422, "controlling.plan_comparison_same_version", "GET", path+"&compare_plan_category_id="+v.first, "", "")
	costToken := v.compare(t, "cost", "&page_size=1").next
	v.Problem(400, "request.invalid_page_token", "GET", path+"&compare_plan_category_id="+v.second+"&page_token="+costToken, "", "")
	v.noComparison(t, "account")
}
