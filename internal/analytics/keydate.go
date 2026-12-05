package analytics

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// The key date (ADR-0044 As built V549): a query of a metric read from the
// stock's movements may name a day (Query.KeyDate), and the metric then
// counts the movements and revaluations posted on or before it alone: the
// stock as at the end of that day. Without one it counts every one posted,
// the stock now. erp-server refuses a day after the company's date today
// (endpoint), whose stock is not known yet.

// movementDatasets are the fact tables of the stock's movements, which a
// query's key date counts up to (KeyDateFilter).
var movementDatasets = []string{movementValues, movementQuantities}

// KeyDateFilter is the key date q names as a filter of a metric read from
// the stock's movements, on their posting date; ok is false for any other
// metric and for a query of no key date.
// A query that counts a look-back period and names no key date counts up
// to the day erp-server took as today (Query.Today), so its stock at the
// period's end and what was issued in it are of the same day.
func KeyDateFilter(met *Metric, q Query) (Filter, bool) {
	if q.end() == "" || !slices.Contains(movementDatasets, met.Source) {
		return Filter{}, false
	}
	return Filter{Dim: "posting_date", Op: "<=", Values: []string{q.end()}}, true
}

// MetricFilters are the filters q sets on base metric met besides its
// where: the plan category of a metric read from the plans (PlanFilter),
// the key date of one read from the stock's movements (KeyDateFilter) and
// the look-back period of one with a window (WindowFilter). Both paths
// apply them, so a figure's plan and its documents select the same facts.
func MetricFilters(met *Metric, q Query) []Filter {
	var out []Filter
	for _, filter := range []func(*Metric, Query) (Filter, bool){PlanFilter, KeyDateFilter, WindowFilter} {
		if f, ok := filter(met, q); ok {
			out = append(out, f)
		}
	}
	return out
}

// ReadsMovements reports whether metric name of m is read from the
// stock's movements, or derived from one that is: a key date counts it.
func ReadsMovements(m *Model, name string) bool {
	return slices.ContainsFunc(m.BaseMetrics(name), func(b string) bool { return slices.Contains(movementDatasets, m.Metric(b).Source) })
}

// checkKeyDate refuses a key date that is no day, written YYYY-MM-DD, and
// one of a query none of whose measures it counts: it would read as the
// day of figures it does not change.
func checkKeyDate(m *Model, q Query) error {
	if q.KeyDate == "" {
		return nil
	}
	if day, err := time.Parse(time.DateOnly, q.KeyDate); err != nil || day.Format(time.DateOnly) != q.KeyDate {
		return fmt.Errorf("key date %q is not a day (YYYY-MM-DD)", q.KeyDate)
	}
	if !slices.ContainsFunc(q.Measures, func(name string) bool { return ReadsMovements(m, name) }) {
		return fmt.Errorf("key date %s counts the stock's movements up to a day, which none of %s reads: leave it out", q.KeyDate,
			strings.Join(q.Measures, ", "))
	}
	return nil
}
