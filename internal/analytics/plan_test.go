package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
)

// planPages are centerPages with two plan categories, PLAN and FC, and the
// company's periods of 2026 and 2027 (two ledgers' copies of March 2026,
// the earlier first day taken), and plan lines of each year: PLAN's on
// cost center c1 and profit center p1 in March 2026, FC's on c1 in March
// 2026 and PLAN's on c1 in January 2027. The fake answers a path whatever
// its query, so planAPI routes a year's lines to a path of their own.
func planPages() map[string][]string {
	pages := centerPages()
	pages["/v1/plan-categories"] = []string{items(map[string]any{"id": "plan", "code": "PLAN"}, map[string]any{"id": "fc", "code": "FC"})}
	pages["/v1/fiscal-periods"] = []string{items(map[string]any{"fiscal_year": 2026, "period": 3, "start_date": "2026-03-02"},
		map[string]any{"fiscal_year": 2026, "period": 3, "start_date": "2026-03-01"}, map[string]any{"fiscal_year": 2027, "period": 1, "start_date": "2027-01-01"})}
	line := func(id, category string, year, period int, center, value string) map[string]any {
		l := map[string]any{"id": id, "plan_category_id": category, "fiscal_year": year, "fiscal_period": period, "account_number": "520000",
			"account_name": "Office", "amount": map[string]any{"amount": value, "currency": "USD"}}
		switch center {
		case "p1":
			l["profit_center_id"], l["profit_center_code"] = "p1", "PC-MTL"
		case "c1":
			l["cost_center_id"], l["cost_center_code"] = "c1", "1100"
		}
		return l
	}
	pages["/v1/plan-lines/2026"] = []string{items(line("l1", "plan", 2026, 3, "c1", "8.00"), line("l2", "plan", 2026, 3, "p1", "5.00"),
		line("l3", "fc", 2026, 3, "c1", "9.00"), line("l5", "plan", 2026, 3, "", "4.00"))}
	pages["/v1/plan-lines/2027"] = []string{items(line("l4", "plan", 2027, 1, "c1", "7.00"))}
	return pages
}

// planAPI is the fake API of pages, a year's plan lines answered from
// /v1/plan-lines/<year>; asked records each plan lines read's query.
func planAPI(t *testing.T, pages map[string][]string, asked *[]string) *Source {
	t.Helper()
	api := fakeAPI(t, pages)
	api.HTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/plan-lines" {
			*asked = append(*asked, r.URL.Query().Get("legal_entity_id")+" "+r.URL.Query().Get("fiscal_year"))
			r.URL.Path += "/" + r.URL.Query().Get("fiscal_year")
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	return &Source{API: api, Datasets: []string{"gl_lines", PlanLines}, Centers: true}
}

// TestSourceReadsPlans: the plans are read for every fiscal year of the
// company's calendar, each line dated the first day of its period (the
// earliest of the ledgers'), named by its category's code, its kind of
// center and its centers' codes, names and nodes; their dates leave
// DataThrough at the journal's (T56i3).
func TestSourceReadsPlans(t *testing.T) {
	m, _ := DefaultModel()
	var asked []string
	f, err := planAPI(t, planPages(), &asked).Facts(context.Background(), m, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"le 2026", "le 2027"}; !slices.Equal(asked, want) {
		t.Errorf("plan lines read: got %q, want %q", asked, want)
	}
	var got []string
	for _, l := range f.Tables[PlanLines] {
		d := l.Dims
		got = append(got, strings.Join([]string{l.ID, d["company"], d["plan_category"], d["center_kind"], d["fiscal_year"], d["fiscal_month"], d["fiscal_quarter"],
			d["account"], d["account_name"], d["cost_center"], d["cost_center_name"], d["cost_center_node"], d["profit_center"], d["profit_center_name"],
			d["profit_center_node"], l.Amount.Plain(2), l.Currency}, "|"))
	}
	want := []string{
		"l1|1000|PLAN|cost_center|2026|3|1|520000|Office|1100|Finance office|ADMIN||||8.00|USD",
		"l2|1000|PLAN|profit_center|2026|3|1|520000|Office||||PC-MTL|Montreal office|EAST|5.00|USD",
		"l3|1000|FC|cost_center|2026|3|1|520000|Office|1100|Finance office|ADMIN||||9.00|USD",
		"l5|1000|PLAN|account|2026|3|1|520000|Office|||||||4.00|USD",
		"l4|1000|PLAN|cost_center|2027|1|1|520000|Office|1100|Finance office|ADMIN||||7.00|USD",
	}
	if !slices.Equal(got, want) {
		t.Errorf("plan lines:\n got %q\nwant %q", got, want)
	}
	if f.DataThrough != "2026-03-02" {
		t.Errorf("data through: got %s, want the journal's 2026-03-02", f.DataThrough)
	}
}

// TestPlanMetrics: a plan metric reads the query's plan category alone, a
// cost center's plan or a profit center's, and its variance is the actual
// of the expense and revenue lines that carry that kind of center (debit
// positive) less it: the journal's line of no center (-4.00) is in
// neither, nor is the plan's line without a center (V169, 4.00).
func TestPlanMetrics(t *testing.T) {
	m, _ := DefaultModel()
	var asked []string
	f, err := planAPI(t, planPages(), &asked).Facts(context.Background(), m, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	year := Filter{Dim: "fiscal_year", Op: "in", Values: []string{"2026"}}
	for name, c := range map[string]struct {
		q    Query
		want string
	}{
		"the budget by cost center": {Query{Measures: []string{"plan_amount"}, By: []string{"cost_center"}, PlanCategory: "PLAN"}, "[[1100 15.00]]"},
		"the forecast by cost center": {Query{Measures: []string{"plan_amount"}, By: []string{"cost_center"}, PlanCategory: "FC"},
			"[[1100 9.00]]"},
		"a category without a plan": {Query{Measures: []string{"plan_amount"}, PlanCategory: "NONE"}, "[]"},
		"the budget's variance by cost center": {Query{Measures: []string{"cost_center_actual_amount", "plan_amount", "plan_variance"}, By: []string{"cost_center"},
			Where: []Filter{year}, PlanCategory: "PLAN"}, "[[1100 10.00 8.00 2.00]]"},
		"by the centers' names and nodes": {Query{Measures: []string{"plan_variance"}, By: []string{"cost_center_name", "cost_center_node"},
			Where: []Filter{year}, PlanCategory: "FC"}, "[[Finance office ADMIN 1.00]]"},
		"the profit centers' variance": {Query{Measures: []string{"profit_center_plan_amount", "profit_center_plan_variance"}, By: []string{"profit_center"},
			PlanCategory: "PLAN"}, "[[PC-MTL 5.00 5.00]]"},
		"by fiscal month": {Query{Measures: []string{"plan_amount"}, By: []string{"fiscal_year", "fiscal_month"}, PlanCategory: "PLAN"},
			"[[2026 3 8.00] [2027 1 7.00]]"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Execute(m, f, Principal{}, c.q)
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprint(res.Rows); got != c.want {
				t.Errorf("rows: got %s, want %s", got, c.want)
			}
		})
	}
}

// TestPlanQueries: a query of a plan metric names one plan category by its
// code and no ledger; one of no plan metric may name a category, which
// changes nothing; a stock metric needs none and still refuses a period
// that a plan metric beside it takes.
func TestPlanQueries(t *testing.T) {
	m, _ := DefaultModel()
	for name, c := range map[string]struct {
		q    Query
		want string
	}{
		"no category":     {Query{Measures: []string{"expenses", "plan_variance"}}, "plan_variance read a plan: name its plan category (plan_category)"},
		"a ledger":        {Query{Measures: []string{"plan_amount"}, PlanCategory: "PLAN", Ledger: "0190d8b4-2b3c-7d4e-8f00-000000000001"}, "compared with the leading ledger"},
		"not a code":      {Query{Measures: []string{"plan_amount"}, PlanCategory: "plan"}, `plan category "plan" is not a plan category's code`},
		"a code too long": {Query{Measures: []string{"expenses"}, PlanCategory: "ABCDEFGHIJK"}, "is not a plan category's code"},
		"no plan metric":  {Query{Measures: []string{"expenses"}, PlanCategory: "PLAN"}, ""},
		"a plan metric":   {Query{Measures: []string{"profit_center_plan_variance"}, PlanCategory: "FC_2026"}, ""},
		// The stock metrics (invmetrics) beside the plans (ccplan): a stock
		// query names no plan category, and the plans' fiscal year does not
		// make today's stock a period's.
		"stock, no category": {Query{Measures: []string{"stock_value", "stock_quantity"}, By: []string{"plant", "material"}}, ""},
		"stock beside a plan by year": {Query{Measures: []string{"plan_amount", "stock_value"}, By: []string{"fiscal_year"}, PlanCategory: "PLAN"},
			"fiscal_year"},
		"a plan by year": {Query{Measures: []string{"plan_amount", "plan_variance"}, By: []string{"fiscal_year", "fiscal_month"}, PlanCategory: "PLAN"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			err := Validate(m, c.q)
			if c.want == "" {
				if err != nil {
					t.Errorf("got %v, want the query valid", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
	for metric, want := range map[string]bool{"plan_amount": true, "plan_variance": true, "profit_center_plan_variance": true, "cost_center_actual_amount": false,
		"operating_profit": false} {
		if got := ReadsPlan(m, metric); got != want {
			t.Errorf("ReadsPlan(%s): got %v, want %v", metric, got, want)
		}
	}
}

// TestAgentAsksAPlan: the analytics agent's run_query takes the plan
// category the question names and passes it to the query; a query of a
// plan metric without it goes back to the model refused with the
// endpoint's reason, so it asks again with the category (ADR-0044 As
// built, the plan category in the agent).
func TestAgentAsksAPlan(t *testing.T) {
	m, _ := DefaultModel()
	var asked []string
	f, err := planAPI(t, planPages(), &asked).Facts(context.Background(), m, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	variance := map[string]any{"measures": []string{"plan_variance"}, "by": []string{"cost_center"},
		"where": []map[string]any{{"dim": "fiscal_year", "op": "in", "values": []string{"2026"}}}}
	withFC := map[string]any{"plan_category": "FC"}
	for k, v := range variance {
		withFC[k] = v
	}
	srv := llmtest.New(t,
		llmtest.Tool("list_metrics", map[string]any{}),
		llmtest.Tool("run_query", variance),
		llmtest.Step{Tool: "run_query", Input: func(string) any { return withFC }, Expect: "error: plan_variance read a plan: name its plan category"},
		llmtest.ToolFn("build_dashboard", func(body string) any {
			return map[string]any{"spec": Spec{Title: "Variance against FC", Tables: []Table{{Title: "By cost center", QueryID: qidRe.FindString(body)}},
				Commentary: "The variance against the forecast FC is 1.00 USD."}}
		}),
		llmtest.Step{Text: "The variance against the forecast FC is 1.00 USD.", Expect: "Accepted as report"},
	)
	ans, err := llmAgent(srv).Ask(context.Background(), NewSession(m, f, Principal{ID: "user:test"}), "What is the variance against the forecast FC in 2026?")
	if err != nil {
		t.Fatalf("answer: %v", err)
	}
	var categories []string
	for _, q := range ans.Report.Queries {
		categories = append(categories, q.PlanCategory)
	}
	if !slices.Equal(categories, []string{"FC"}) {
		t.Errorf("the report's queries' plan categories: got %q, want [FC]", categories)
	}
	if ans.Summary != "The variance against the forecast FC is 1.00 USD." {
		t.Errorf("summary: got %q, want the variance of the query's answer", ans.Summary)
	}
}

// TestCatalogMarksPlans: list_metrics marks each metric read from a plan,
// or derived from one, as needing its plan category (reads_plan), and
// leaves the key out for any other.
func TestCatalogMarksPlans(t *testing.T) {
	m, _ := DefaultModel()
	b, err := json.Marshal(m.catalog()["metrics"])
	if err != nil {
		t.Fatal(err)
	}
	var metrics []map[string]any
	if err := json.Unmarshal(b, &metrics); err != nil {
		t.Fatal(err)
	}
	marked := map[string]any{}
	for _, met := range metrics {
		marked[met["name"].(string)] = met["reads_plan"]
	}
	for name, want := range map[string]any{"plan_amount": true, "plan_variance": true, "profit_center_plan_variance": true, "revenue": nil,
		"cost_center_actual_amount": nil, "stock_value": nil, "stock_quantity": nil} {
		got, ok := marked[name]
		if !ok {
			t.Errorf("%s: not in the catalog, want it listed", name)
			continue
		}
		if got != want {
			t.Errorf("%s reads_plan: got %v, want %v", name, got, want)
		}
	}
}
