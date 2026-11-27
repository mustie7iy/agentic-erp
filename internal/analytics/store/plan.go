package store

import (
	"fmt"
	"maps"
	"slices"

	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/analytics/wire"
)

// Plans is the reader plan of each base metric q's measures need: the
// metric's dataset and aggregate, grouped by the query's breakdown, the
// metric's filter, the plan category and the query's as filters, in one
// ledger (the dataset keyed by ledger is read in it alone) and with the
// model's calendar. The
// semantic dimensions are the contract's column names (datasets_test), so
// they pass as they are.
func Plans(m *analytics.Model, q analytics.Query, ledger string) (map[string]wire.Plan, error) {
	plans := map[string]wire.Plan{}
	for _, name := range q.Measures {
		bases := m.BaseMetrics(name)
		if bases == nil {
			return nil, fmt.Errorf("unknown metric %q", name)
		}
		for _, b := range bases {
			met := m.Metric(b)
			p := wire.Plan{Dataset: met.Source, Aggregate: met.Aggregate, By: q.By, Ledger: ledger,
				FiscalYearStartMonth: m.Calendar.FiscalYearStartMonth, Where: planWhere(met, q)}
			plans[b] = p
		}
	}
	return plans, nil
}

// planWhere is a plan's filters: the metric's, in the order of their
// dimensions, then the plan category of a metric read from the plans,
// then the query's, so a figure's plan and its documents' select the same
// lines.
func planWhere(met *analytics.Metric, q analytics.Query) []wire.Filter {
	var where []wire.Filter
	for _, d := range slices.Sorted(maps.Keys(met.Filter)) {
		where = append(where, wire.Filter{Column: d, Op: "in", Values: met.Filter[d]})
	}
	if f, ok := analytics.PlanFilter(met, q); ok {
		where = append(where, wire.Filter{Column: f.Dim, Op: f.Op, Values: f.Values})
	}
	for _, f := range q.Where {
		where = append(where, wire.Filter{Column: f.Dim, Op: f.Op, Values: f.Values})
	}
	return where
}
