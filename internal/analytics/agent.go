package analytics

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/toolrunner"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/llm"
)

// Alias is the model alias the analytics agent names unless ERP_AGENT_MODEL
// says otherwise.
const Alias = "erp-analytics"

// Agent turns a plain-language question into semantic queries and a
// dashboard. Its tools can only read governed metrics and compose specs;
// all arithmetic happens in the engine.
type Agent struct {
	// LLM calls the models: the cell's model gateway with the person's
	// token, naming its analytics alias (ADR-0036).
	LLM *llm.Runner
	// Days is the date a question is asked on: the asked company's in its
	// time zone when the session reads one company, else UTC's
	// (coordinator 2026-11-17, ERP practice); without an API, UTC's.
	Days apitools.Days
}

// NewAgent calls models through r, taking the date from days.
func NewAgent(r *llm.Runner, days apitools.Days) *Agent {
	return &Agent{LLM: r, Days: days}
}

// MaxIterations bounds the model's requests in one answer.
const MaxIterations = 12

const analystPrompt = `You are the analytics agent of an ERP system. People ask business questions in plain language; you answer each one with a dashboard built from governed data.

How to work:
1. Call list_metrics to see the governed metrics, their meaning, dimensions and the defaults for everyday words (for example "sales" means the metric listed under defaults).
2. Interpret the question. When a term is ambiguous, use the governed default and record the assumption instead of asking. Comparisons like "vs last year this time" mean the same months of the previous fiscal year, up to the last complete month in the data (see data_through in query results and today's date).
3. Call run_query for the data you need. Prefer a few well-shaped queries (for example measures by fiscal_year and fiscal_month) over many small ones.
4. Call build_dashboard once with a spec: a title, the question, your assumptions, 2-4 tiles, one or two charts, a comparison table where it helps, short commentary, and 2-4 follow-up questions. Tiles, charts and tables reference query results by query_id; never type numbers into them.
5. Commentary must only use numbers present in the results, their subtotals, or changes between two results that differ in one dimension (e.g. the same month in two years). The tool rejects any other figure; if it does, fix the commentary and call build_dashboard again.
6. If the data can't answer the question (a metric or breakdown doesn't exist), say so plainly in the assumptions and answer the closest question the data supports.

When build_dashboard succeeds, reply with one or two sentences summarizing the answer.`

type listArgs struct{}

type queryArgs struct {
	Measures []string     `json:"measures" jsonschema:"required,description=Metric names from list_metrics"`
	By       []string     `json:"by,omitempty" jsonschema:"description=Dimensions to break down by"`
	Where    []filterArgs `json:"where,omitempty" jsonschema:"description=Filters on dimensions"`
	OrderBy  string       `json:"order_by,omitempty" jsonschema:"description=A measure or dimension in the query"`
	Desc     bool         `json:"desc,omitempty"`
	Limit    int          `json:"limit,omitempty"`
	// PlanCategory is the query's plan category, which a metric read from
	// a plan needs (ADR-0044 As built, the plan category in the agent).
	PlanCategory string `json:"plan_category,omitempty" jsonschema:"description=The plan category's code (for example PLAN or FC) the question names; required when a measure reads a plan (reads_plan in list_metrics); one category per query"`
	// KeyDate is the day a metric read from the stock's movements counts
	// up to (ADR-0044 As built V549).
	KeyDate string `json:"key_date,omitempty" jsonschema:"description=The day (YYYY-MM-DD) the question asks the stock as at, or the receipts, issues or consumption up to; only for a measure that reads the stock's movements (reads_movements in list_metrics); never after today"`
	// LookbackDays is the look-back period of the turnover and the range
	// of coverage (ADR-0044 As built V553).
	LookbackDays int `json:"lookback_days,omitempty" jsonschema:"description=The days the question's turnover or range of coverage looks back over, ending on key_date or today; only for a measure that counts a look-back period (reads_lookback in list_metrics); 365 when the question names none"`
}

type filterArgs struct {
	Dim    string   `json:"dim" jsonschema:"required"`
	Op     string   `json:"op" jsonschema:"required,enum=in,enum=not_in,enum=<=,enum=>=,enum=between"`
	Values []string `json:"values" jsonschema:"required"`
}

type buildArgs struct {
	Spec Spec `json:"spec" jsonschema:"required,description=Dashboard spec: title; question; assumptions; tiles [{label query_id measure where compare_where compare_label}]; charts [{title type(bar|line) query_id x series measure}]; tables [{title query_id compare{dim baseline current measure}}]; commentary; follow_ups"`
}

// catalog is what list_metrics returns.
func (m *Model) catalog() map[string]any {
	type metricInfo struct {
		Name        string     `json:"name"`
		Label       string     `json:"label"`
		Description string     `json:"description"`
		Synonyms    []string   `json:"synonyms,omitempty"`
		Type        MetricType `json:"type"`
		Dimensions  []string   `json:"dimensions"`
		// ReadsPlan says the metric is a plan's, or derived from one: a
		// query of it names its plan category (plan_category).
		ReadsPlan bool `json:"reads_plan,omitempty"`
		// ReadsMovements says a query of it may name a key date
		// (key_date), the day it counts the stock's movements up to.
		ReadsMovements bool `json:"reads_movements,omitempty"`
		// ReadsLookback says a query of it may name a look-back period
		// (lookback_days), which it counts back over from its key date.
		ReadsLookback bool `json:"reads_lookback,omitempty"`
	}
	var metrics []metricInfo
	for _, met := range m.Metrics {
		metrics = append(metrics, metricInfo{met.Name, met.Label, met.Description, met.Synonyms, met.Type, m.AllowedDimensions(met.Name),
			ReadsPlan(m, met.Name), ReadsMovements(m, met.Name), ReadsWindow(m, met.Name)})
	}
	return map[string]any{
		"metrics": metrics, "dimensions": m.Dimensions, "defaults": m.Defaults,
		"calendar": map[string]int{"fiscal_year_start_month": m.Calendar.FiscalYearStartMonth},
		"units": "money in major units with exactly its currency's digits (1234.567 for BHD, 5000 for JPY); ratio as a fraction to 4 digits (0.25 = 25%); count as whole numbers; " +
			"quantity as {\"value\": 4.000000, \"unit\": \"EA\"}, to 6 digits in its unit of measure, never two units added",
	}
}

// toolHandler answers a call of a tool with input T.
type toolHandler[T any] func(context.Context, T) (anthropic.BetaToolResultBlockParamContentUnion, error)

// exclusive runs a tool's calls one at a time under mu: the runner
// executes the tool calls of one turn concurrently, and the tools share
// the session's results and the dashboard built (review:batch77), as
// apitools.Tool.Exclusive does for API tools.
func exclusive[T any](mu *sync.Mutex, fn toolHandler[T]) toolHandler[T] {
	return func(ctx context.Context, in T) (anthropic.BetaToolResultBlockParamContentUnion, error) {
		mu.Lock()
		defer mu.Unlock()
		return fn(ctx, in)
	}
}

// tools builds the agent's three tools, each call whole under one mutex.
// Their schemas are reflected from the fixed argument types above, so
// construction either always succeeds or always fails;
// TestAgentToolSurface proves it succeeds, which is why the constructor
// errors are not handled at run time.
func (a *Agent) tools(s *Session, built **Report, createdBy string) []anthropic.BetaTool {
	var mu sync.Mutex
	list, _ := toolrunner.NewBetaToolFromJSONSchema("list_metrics",
		"List the governed metrics, dimensions, calendar and defaults for everyday words.",
		exclusive(&mu, func(_ context.Context, _ listArgs) (anthropic.BetaToolResultBlockParamContentUnion, error) {
			return llm.Result(s.Model.catalog())
		}))
	run, _ := toolrunner.NewBetaToolFromJSONSchema("run_query",
		"Run a semantic query. Returns query_id, columns, rows (money in major units, each quantity with its unit), data_through and the metric definitions used. "+
			"A measure that reads a plan (reads_plan in list_metrics: a plan amount or a variance against it) needs plan_category, the code of the plan category the question names; "+
			"two categories are never added together, so ask one query per category. Without it the query is refused. "+
			"A measure that reads the stock's movements (reads_movements) takes key_date, the day the question asks the stock as at (or the receipts, issues or consumption up to); without it, the stock now. For receipts, issues or consumption of a period, filter on posting_date or a fiscal period instead. "+
			"A measure that counts a look-back period (reads_lookback: turnover, range of coverage) takes lookback_days, the days it looks back over to key_date or today; without it, a year.",
		exclusive(&mu, func(ctx context.Context, in queryArgs) (anthropic.BetaToolResultBlockParamContentUnion, error) {
			q := Query{Measures: in.Measures, By: in.By, OrderBy: in.OrderBy, Desc: in.Desc, Limit: in.Limit, PlanCategory: in.PlanCategory,
				KeyDate: in.KeyDate, LookbackDays: in.LookbackDays}
			for _, f := range in.Where {
				q.Where = append(q.Where, Filter(f))
			}
			r, err := s.Run(ctx, q)
			if err != nil {
				return llm.Result("error: " + err.Error())
			}
			return llm.Result(withUnits(r))
		}))
	build, _ := toolrunner.NewBetaToolFromJSONSchema("build_dashboard",
		"Validate and publish the dashboard. Returns problems to fix, or the report id when it is accepted.",
		exclusive(&mu, func(_ context.Context, in buildArgs) (anthropic.BetaToolResultBlockParamContentUnion, error) {
			rep, problems := s.Build(in.Spec, createdBy)
			if len(problems) > 0 {
				return llm.Result("Not accepted. Fix these and call build_dashboard again:\n- " + strings.Join(problems, "\n- "))
			}
			*built = rep
			return llm.Result("Accepted as report " + rep.ID + ". Reply with a one or two sentence summary.")
		}))
	return []anthropic.BetaTool{list, run, build}
}

// Answer is the agent's result: the accepted report and a short summary.
type Answer struct {
	Report  *Report
	Summary string
}

// Ask answers a question for the session's principal. The report keeps
// the exchange: this question, the answer and the queries it used.
func (a *Agent) Ask(ctx context.Context, s *Session, question string) (*Answer, error) {
	ans, err := a.answer(ctx, s, analystPrompt, question, "")
	if err != nil {
		return nil, err
	}
	ans.Report.Exchange = []Turn{ans.turn(s, question)}
	return ans, nil
}

// answer runs the agent on a question, earlier the exchange it follows
// ("" for none), until it has built a dashboard.
func (a *Agent) answer(ctx context.Context, s *Session, prompt, question, earlier string) (*Answer, error) {
	var built *Report
	tools := a.tools(s, &built, "agent:analytics")
	day, err := a.Days.OfCompanies(ctx, s.Principal.Companies)
	if err != nil {
		return nil, fmt.Errorf("analytics: the date of the question: %w", err)
	}
	ask := fmt.Sprintf("Today is %s. Question from %s:\n%s", day, s.Principal.ID, question)
	if earlier != "" {
		ask = fmt.Sprintf("Today is %s.\n<earlier_exchange>\n%s\n</earlier_exchange>\nFollow-up question from %s:\n%s",
			day, earlier, s.Principal.ID, question)
	}
	msg, err := a.LLM.RunTools(ctx, tools, a.LLM.Params(prompt, anthropic.NewBetaTextBlock(ask)), MaxIterations)
	if err != nil {
		return nil, fmt.Errorf("analytics: run agent: %w", err)
	}
	if built == nil {
		return nil, fmt.Errorf("the agent did not produce a dashboard")
	}
	if built.Question == "" {
		built.Question = question
		built.Spec.Question = question
	}
	return &Answer{Report: built, Summary: checkedSummary(llm.Text(msg), built.Spec, s.Results)}, nil
}

// quantityCell is a quantity as the agent reads it: its value and its
// unit, since a column of materials kept in several units names none.
type quantityCell struct {
	Value Value  `json:"value"`
	Unit  string `json:"unit"`
}

// withUnits is the result as run_query answers it: each quantity cell
// with its unit, every other cell as it is. The session keeps the result
// itself, which the commentary is checked against.
func withUnits(r *Result) *Result {
	out := *r
	out.Rows = make([]Row, len(r.Rows))
	for i, row := range r.Rows {
		out.Rows[i] = slices.Clone(row)
		for j, cell := range row {
			if v, ok := cell.(Value); ok && v.Unit != "" {
				out.Rows[i][j] = quantityCell{Value: v, Unit: v.Unit}
			}
		}
	}
	return &out
}
