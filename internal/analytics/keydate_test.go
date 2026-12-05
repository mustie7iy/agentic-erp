package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
)

// TestKeyDateQueries: a key date is a day written YYYY-MM-DD, named only
// by a query of a metric read from the stock's movements, or derived from
// one (ADR-0044 As built V549).
func TestKeyDateQueries(t *testing.T) {
	m, err := ParseModel([]byte(strings.Replace(string(defaultModelYAML), "metrics:\n", `metrics:
  - {name: stock_change, label: Change, description: The stock now less as at the key date., type: money, derived: {op: subtract, left: stock_value, right: stock_value_as_at}}
`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		q    Query
		want string
	}{
		"a day":                   {Query{Measures: []string{"stock_value_as_at", "stock_quantity_as_at"}, By: []string{"material"}, KeyDate: "2026-03-05"}, ""},
		"none":                    {Query{Measures: []string{"stock_value_as_at"}}, ""},
		"beside today's stock":    {Query{Measures: []string{"stock_value", "stock_value_as_at"}, KeyDate: "2026-03-05"}, ""},
		"a metric derived of one": {Query{Measures: []string{"stock_change"}, KeyDate: "2026-03-05"}, ""},
		"not written as a day":    {Query{Measures: []string{"stock_value_as_at"}, KeyDate: "2026-3-5"}, `key date "2026-3-5" is not a day (YYYY-MM-DD)`},
		"no day of the calendar":  {Query{Measures: []string{"stock_value_as_at"}, KeyDate: "2026-02-30"}, `key date "2026-02-30" is not a day`},
		"of no movement metric": {Query{Measures: []string{"stock_value", "revenue"}, KeyDate: "2026-03-05"},
			"key date 2026-03-05 counts the stock's movements up to a day, which none of stock_value, revenue reads: leave it out"},
		"as at a period": {Query{Measures: []string{"stock_value_as_at"}, By: []string{"fiscal_year"}, KeyDate: "2026-03-05"},
			`dimension "fiscal_year" is not available`},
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
	for metric, want := range map[string]bool{"stock_value_as_at": true, "stock_quantity_as_at": true, "stock_change": true, "consumption_quantity": true,
		"stock_value": false} {
		t.Run("reads movements: "+metric, func(t *testing.T) {
			if got := ReadsMovements(m, metric); got != want {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

// TestMetricFilters: a metric read from the plans takes the query's plan
// category, one read from the stock's movements its key date, any other
// neither; both paths apply them alike.
func TestMetricFilters(t *testing.T) {
	m, _ := DefaultModel()
	q := Query{PlanCategory: "PLAN", KeyDate: "2026-03-05"}
	for metric, want := range map[string]string{
		"plan_amount":          "[{plan_category in [PLAN]}]",
		"stock_value_as_at":    "[{posting_date <= [2026-03-05]}]",
		"stock_quantity_as_at": "[{posting_date <= [2026-03-05]}]",
		"goods_issue_value":    "[{posting_date <= [2026-03-05]}]",
		"stock_value":          "[]",
		"revenue":              "[]",
	} {
		t.Run(metric, func(t *testing.T) {
			if got := fmt.Sprint(MetricFilters(m.Metric(metric), q)); got != want {
				t.Errorf("got %s, want %s", got, want)
			}
		})
	}
	if got := MetricFilters(m.Metric("stock_value_as_at"), Query{}); got != nil {
		t.Errorf("no key date: got %v, want no filter", got)
	}
}

// TestCatalogMarksMovements: list_metrics marks each metric whose query
// may name a key date (reads_movements) and a look-back period
// (reads_lookback, V553), and leaves the key out for any other.
func TestCatalogMarksMovements(t *testing.T) {
	m, _ := DefaultModel()
	b, err := json.Marshal(m.catalog()["metrics"])
	if err != nil {
		t.Fatal(err)
	}
	var metrics []map[string]any
	if err := json.Unmarshal(b, &metrics); err != nil {
		t.Fatal(err)
	}
	marked := map[string]string{}
	for _, met := range metrics {
		marked[met["name"].(string)] = fmt.Sprint(met["reads_movements"], " ", met["reads_lookback"])
	}
	for name, want := range map[string]string{"stock_value_as_at": "true <nil>", "stock_quantity_as_at": "true <nil>", "goods_receipt_value": "true <nil>",
		"stock_value": "<nil> <nil>", "revenue": "<nil> <nil>", "stock_turnover": "true true", "range_of_coverage": "true true"} {
		t.Run(name, func(t *testing.T) {
			if got := marked[name]; got != want {
				t.Errorf("reads_movements, reads_lookback: got %v, want %v", got, want)
			}
		})
	}
}

// TestAgentAsksTheStockAsAt: the analytics agent's run_query passes the
// key date the question names to the query, which counts the movements up
// to it (V549).
func TestAgentAsksTheStockAsAt(t *testing.T) {
	m, _ := DefaultModel()
	f, err := Source{API: fakeAPI(t, movementPages()), Datasets: []string{movementValues}}.Facts(context.Background(), m, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	asAt := map[string]any{"measures": []string{"stock_value_as_at"}, "by": []string{"company", "material"}, "key_date": "2026-03-05"}
	srv := llmtest.New(t,
		llmtest.Tool("list_metrics", map[string]any{}),
		llmtest.Tool("run_query", asAt),
		llmtest.ToolFn("build_dashboard", func(body string) any {
			return map[string]any{"spec": Spec{Title: "Stock on 5 March", Tables: []Table{{Title: "By material", QueryID: qidRe.FindString(body)}},
				Commentary: "The bracket's stock was worth 15.00 USD on 5 March."}}
		}),
		llmtest.Step{Text: "The bracket's stock was worth 15.00 USD on 5 March.", Expect: "Accepted as report"},
	)
	ans, err := llmAgent(srv).Ask(context.Background(), NewSession(m, f, Principal{ID: "user:test"}), "What was our stock worth on 5 March 2026?")
	if err != nil {
		t.Fatalf("answer: %v", err)
	}
	var days []string
	for _, q := range ans.Report.Queries {
		days = append(days, q.KeyDate)
	}
	if !slices.Equal(days, []string{"2026-03-05"}) {
		t.Errorf("the report's queries' key dates: got %q, want [2026-03-05]", days)
	}
}
