package analytics

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The look-back period (ADR-0044 As built V553): the stock's turnover and
// its range of coverage are of a period of days that ends on the query's
// key date or, without one, on the company's date today (Query.Today, set
// by erp-server), lookback_days long (DefaultLookbackDays without one). A
// base metric over the stock's movements with a window counts the
// movements posted before the period's first day (WindowOpening: the
// stock at its start) or within it (WindowPeriod: what was issued in it);
// one without counts up to the key date, as V549's (the stock at its
// end). As SAP's Inventory Controlling has them, the turnover is the
// usage over the average of the stock at the period's start and end, and
// the range of coverage the stock over the average usage per day.

const (
	WindowOpening = "opening"
	WindowPeriod  = "period"

	// DefaultLookbackDays is the look-back period of a query naming none:
	// a year, so a turnover is the year's, as it is usually compared.
	DefaultLookbackDays = 365
	// maxLookbackDays bounds a look-back period to ten years.
	maxLookbackDays = 3660
)

// lookback is q's look-back period in days.
func (q Query) lookback() int { return cmp.Or(q.LookbackDays, DefaultLookbackDays) }

// end is the last day q counts the stock's movements to: its key date,
// else the day erp-server took as today; "" when it names neither.
func (q Query) end() string { return cmp.Or(q.KeyDate, q.Today) }

// WindowFilter is the look-back period q sets on base metric met with a
// window, on the movements' posting date: before the period's first day
// for an opening, from it to the period's last for a period; ok is false
// for a metric without one and for a query of no last day, which Execute
// refuses (checkEnd).
func WindowFilter(met *Metric, q Query) (Filter, bool) {
	last, err := time.Parse(time.DateOnly, q.end())
	if met.Window == "" || err != nil {
		return Filter{}, false
	}
	first := last.AddDate(0, 0, 1-q.lookback())
	if met.Window == WindowOpening {
		return Filter{Dim: "posting_date", Op: "<=", Values: []string{first.AddDate(0, 0, -1).Format(time.DateOnly)}}, true
	}
	return Filter{Dim: "posting_date", Op: "between", Values: []string{first.Format(time.DateOnly), q.end()}}, true
}

// ReadsWindow reports whether metric name of m counts a look-back period:
// a metric with a window, or one derived from one.
func ReadsWindow(m *Model, name string) bool {
	return slices.ContainsFunc(m.BaseMetrics(name), func(b string) bool { return m.Metric(b).Window != "" })
}

// QueryReadsWindow reports whether any of q's measures counts a look-back
// period: erp-server then ends it today when q names no key date.
func QueryReadsWindow(m *Model, q Query) bool {
	return slices.ContainsFunc(q.Measures, func(name string) bool { return ReadsWindow(m, name) })
}

// checkLookback refuses a look-back period out of range, and one of a
// query none of whose measures counts it: it would read as the period of
// figures it does not change.
func checkLookback(m *Model, q Query) error {
	if q.LookbackDays == 0 {
		return nil
	}
	if q.LookbackDays < 1 || q.LookbackDays > maxLookbackDays {
		return fmt.Errorf("lookback_days %d is out of range: 1 to %d", q.LookbackDays, maxLookbackDays)
	}
	if !QueryReadsWindow(m, q) {
		return fmt.Errorf("lookback_days %d is the period turnover and range of coverage count back over, which none of %s reads: leave it out",
			q.LookbackDays, strings.Join(q.Measures, ", "))
	}
	return nil
}

// checkEnd refuses a query that counts a look-back period and names no
// day it ends on: erp-server sets today (Query.Today) when the query names
// no key date, so only a query run elsewhere meets this.
func checkEnd(m *Model, q Query) error {
	if q.end() != "" || !QueryReadsWindow(m, q) {
		return nil
	}
	return fmt.Errorf("%s count back over a look-back period from a day: name key_date", strings.Join(q.Measures, ", "))
}

// checkWindow holds a metric's window to what it means: a window counts
// the stock's movements by their posting date, so it is of a metric read
// from them, and that metric is a period's figure in itself, so it is
// neither broken down nor filtered by a date or fiscal period.
func checkWindow(met *Metric) error {
	switch {
	case met.Window == "":
		return nil
	case met.Window != WindowOpening && met.Window != WindowPeriod:
		return fmt.Errorf("semantic model: %s has unknown window %q, want opening or period", met.Name, met.Window)
	case !slices.Contains(movementDatasets, met.Source):
		return fmt.Errorf("semantic model: %s has a window and reads %s: a window counts the stock's movements", met.Name, met.Source)
	}
	for _, d := range append([]string{"posting_date"}, periodNames...) {
		if _, filtered := met.Filter[d]; filtered || slices.Contains(met.Dimensions, d) {
			return fmt.Errorf("semantic model: %s counts a look-back period: it is not broken down or filtered by %s", met.Name, d)
		}
	}
	return nil
}
