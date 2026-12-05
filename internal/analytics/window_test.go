package analytics

import (
	"fmt"
	"strings"
	"testing"
)

// turnoverAnswers: the stock's turnover and range of coverage over a
// look-back period (V553), of movementPages' company 1000. Over the 30
// days to 2 April, P1's bracket opens at 25.00 (the receipt of 2 March)
// and closes at 28.00, an average of 26.50; 10.00 was consumed on 5 March
// and 2.50 of it given back on 2 April, 7.50 issued: a turnover of
// 0.283..., 0.28. It holds 10 pieces at the end, 3 issued in 30 days a
// tenth of a piece a day: 100 days. Nothing of the steel was issued, a
// turnover of 0 and no range; P2's bracket, its stock below zero, has
// neither. Without a key date the period ends on the day erp-server takes
// as today (Query.Today), a year long: the bracket's 7.50 over 14.00.
func turnoverAnswers(t *testing.T, m *Model, f *Facts) {
	t.Helper()
	pr := Principal{Companies: []string{"1000"}}
	both := []string{"stock_turnover", "range_of_coverage"}
	p1Bracket := []Filter{{Dim: "plant", Op: "in", Values: []string{"P1"}}, {Dim: "material", Op: "in", Values: []string{"MA1"}}}
	for name, c := range map[string]struct {
		q    Query
		want string
	}{
		"over 30 days by plant and material": {Query{Measures: both, By: []string{"plant", "material"}, KeyDate: "2026-04-02", LookbackDays: 30},
			"[[P1 MA1 0.28 100.00] [P1 MA2 0.00 <nil>] [P2 MA1 <nil> <nil>]]"},
		"its inputs": {Query{Measures: []string{"stock_value_opening", "stock_value_as_at", "average_stock_value", "period_issue_value", "period_issue_quantity"},
			Where: p1Bracket, KeyDate: "2026-04-02", LookbackDays: 30}, "[[25.00 28.00 26.50 7.50 3.000000]]"},
		"a year to today": {Query{Measures: []string{"stock_turnover"}, Where: p1Bracket, Today: "2026-04-03"}, "[[0.54]]"},
		"the key date over today": {Query{Measures: []string{"stock_turnover"}, Where: p1Bracket, KeyDate: "2026-04-02", LookbackDays: 30, Today: "2026-04-03"},
			"[[0.28]]"},
		"a day of no issue": {Query{Measures: both, Where: p1Bracket, KeyDate: "2026-03-04", LookbackDays: 1}, "[[0.00 <nil>]]"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := Execute(m, f, pr, c.q)
			if err != nil {
				t.Fatalf("got %v, want an answer", err)
			}
			if got := fmt.Sprint(res.Rows); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	if res, err := Execute(m, f, pr, Query{Measures: []string{"stock_turnover"}, KeyDate: "2026-04-02"}); err != nil || res.Columns[0].Type != Number {
		t.Errorf("turnover's column: got %v, %v; want of type number", res, err)
	}
	for name, c := range map[string]struct {
		q    Query
		want string
	}{
		"a look-back period too long":  {Query{Measures: both, KeyDate: "2026-04-02", LookbackDays: 3661}, "lookback_days 3661 is out of range: 1 to 3660"},
		"a look-back period below one": {Query{Measures: both, KeyDate: "2026-04-02", LookbackDays: -1}, "lookback_days -1 is out of range"},
		"a look-back period of nothing it changes": {Query{Measures: []string{"stock_value_as_at"}, LookbackDays: 30},
			"which none of stock_value_as_at reads"},
		"no day to end on":             {Query{Measures: []string{"stock_turnover"}}, "stock_turnover count back over a look-back period from a day: name key_date"},
		"by storage location":          {Query{Measures: []string{"stock_turnover"}, By: []string{"storage_location"}, KeyDate: "2026-04-02"}, "kept per material and plant"},
		"coverage of two units":        {Query{Measures: []string{"range_of_coverage"}, By: []string{"plant"}, KeyDate: "2026-04-02"}, "would add quantities in EA and KG"},
		"turnover over a fiscal month": {Query{Measures: []string{"stock_turnover"}, By: []string{"fiscal_month"}, KeyDate: "2026-04-02"}, "fiscal_month"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Execute(m, f, pr, c.q); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

// TestWindowFilter: an opening counts what was posted before the
// look-back period's first day, a period what was posted from it to its
// last, the key date's or today's; a metric without a window, or a query
// of no last day, has none.
func TestWindowFilter(t *testing.T) {
	opening, period, plain := &Metric{Window: WindowOpening}, &Metric{Window: WindowPeriod}, &Metric{}
	for name, c := range map[string]struct {
		met  *Metric
		q    Query
		want string
	}{
		"an opening of a year":    {opening, Query{KeyDate: "2026-03-31"}, "{posting_date <= [2025-03-31]} true"},
		"a period of a year":      {period, Query{KeyDate: "2026-03-31"}, "{posting_date between [2025-04-01 2026-03-31]} true"},
		"a period of a day":       {period, Query{Today: "2026-03-31", LookbackDays: 1}, "{posting_date between [2026-03-31 2026-03-31]} true"},
		"an opening over a leap":  {opening, Query{KeyDate: "2024-03-01", LookbackDays: 30}, "{posting_date <= [2024-01-31]} true"},
		"no window":               {plain, Query{KeyDate: "2026-03-31"}, "{  []} false"},
		"no day to end on":        {period, Query{}, "{  []} false"},
		"the key date over today": {period, Query{KeyDate: "2026-01-31", Today: "2026-03-31", LookbackDays: 31}, "{posting_date between [2026-01-01 2026-01-31]} true"},
	} {
		t.Run(name, func(t *testing.T) {
			f, ok := WindowFilter(c.met, c.q)
			if got := fmt.Sprint(f, " ", ok); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// TestWindowModel: a model holds a window and the ops of the turnover and
// the coverage to what they mean: a window counts the stock's movements
// over a period, so it is of a metric read from them and broken down by no
// date; a mean is of two like figures and of their type, a rate or days a
// number of two like figures, days at a period's rate; a number is
// nothing else.
func TestWindowModel(t *testing.T) {
	base := `version: 1
dimensions: [{name: company, label: Company}, {name: posting_date, label: Day}, {name: fiscal_year, label: Year}]
metrics:
  - {name: open, label: O, description: O., type: money, source: stock_movement_values, aggregate: sum, window: opening, dimensions: [company]}
  - {name: issued, label: I, description: I., type: money, source: stock_movement_values, aggregate: sum, window: period, dimensions: [company]}
  - {name: val, label: V, description: V., type: money, source: stock_movement_values, aggregate: sum, dimensions: [company]}
  - {name: qty, label: Q, description: Q., type: quantity, source: stock_movement_quantities, aggregate: sum, dimensions: [company]}
  - {name: used, label: U, description: U., type: quantity, source: stock_movement_quantities, aggregate: sum, window: period, dimensions: [company]}
`
	for name, c := range map[string]struct{ metric, want string }{
		"a mean of amounts":        {`{name: m, label: M, description: M., type: money, derived: {op: mean, left: open, right: val}}`, ""},
		"a mean of quantities":     {`{name: m, label: M, description: M., type: quantity, derived: {op: mean, left: qty, right: used}}`, ""},
		"a rate of amounts":        {`{name: m, label: M, description: M., type: number, derived: {op: rate, left: issued, right: val}}`, ""},
		"days of quantities":       {`{name: m, label: M, description: M., type: number, derived: {op: days, left: qty, right: used}}`, ""},
		"an unknown window":        {`{name: m, label: M, description: M., type: money, source: stock_movement_values, aggregate: sum, window: week}`, `m has unknown window "week"`},
		"a window of the stock":    {`{name: m, label: M, description: M., type: money, source: stock_values, aggregate: sum, window: period}`, "a window counts the stock's movements"},
		"a window by day":          {`{name: m, label: M, description: M., type: money, source: stock_movement_values, aggregate: sum, window: period, dimensions: [posting_date]}`, "not broken down or filtered by posting_date"},
		"a window of one year":     {`{name: m, label: M, description: M., type: money, source: stock_movement_values, aggregate: sum, window: period, filter: {fiscal_year: ["2026"]}}`, "not broken down or filtered by fiscal_year"},
		"a derived window":         {`{name: m, label: M, description: M., type: money, window: period, derived: {op: subtract, left: val, right: open}}`, "m is derived: its inputs count a look-back period"},
		"a mean of unlike figures": {`{name: m, label: M, description: M., type: money, derived: {op: mean, left: val, right: qty}}`, `m is a mean of type "money"`},
		"a mean as a number":       {`{name: m, label: M, description: M., type: number, derived: {op: mean, left: val, right: open}}`, `m is a mean of type "number"`},
		"a rate as money":          {`{name: m, label: M, description: M., type: money, derived: {op: rate, left: issued, right: val}}`, `m is a rate of type "money"`},
		"a rate of unlike figures": {`{name: m, label: M, description: M., type: number, derived: {op: rate, left: qty, right: val}}`, `m is a rate of type "number"`},
		"days at no period's rate": {`{name: m, label: M, description: M., type: number, derived: {op: days, left: qty, right: qty}}`, "at qty's daily rate, which is no look-back period's"},
		"a quotient as a number":   {`{name: m, label: M, description: M., type: number, derived: {op: divide, left: val, right: open}}`, "m is a number: want a rate or days"},
		"a number summed":          {`{name: m, label: M, description: M., type: number, source: stock_movement_values, aggregate: sum}`, "m is a sum of type number"},
		"an unknown op":            {`{name: m, label: M, description: M., type: number, derived: {op: median, left: val, right: open}}`, `m has unknown op "median"`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseModel([]byte(base + "  - " + c.metric + "\n"))
			switch {
			case c.want == "" && err != nil:
				t.Errorf("got %v, want the model", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

// TestNumberNotAdded: a number, as a turnover, is shown plainly to its two
// digits and is not added across rows: a tile over two of them is refused,
// as a ratio's is, and a pivot of them has no total.
func TestNumberNotAdded(t *testing.T) {
	col := Column{Name: "stock_turnover", Kind: "measure", Type: Number}
	r := &Result{Columns: []Column{{Name: "plant", Kind: "dimension"}, col},
		Rows: []Row{{"P1", Value{Units: 50, Scale: 2}}, {"P2", Value{Units: 427, Scale: 2}}}}
	if _, n, err := r.sum("stock_turnover", nil); err == nil || !strings.Contains(err.Error(), "number stock_turnover matches 2 rows, which do not add up") {
		t.Errorf("a tile over both plants: got %d rows, %v; want it refused", n, err)
	}
	v, _, err := r.sum("stock_turnover", map[string]string{"plant": "P2"})
	if err != nil {
		t.Fatalf("a tile of P2: got %v, want its figure", err)
	}
	if got := formatValue(v, col) + " " + formatFull(v, col); got != "4.27 4.27" {
		t.Errorf("P2's figure: got %s, want 4.27 in a tile and a table", got)
	}
	if !additive(Money) || additive(Number) || additive(Ratio) {
		t.Errorf("additive: got money %v, number %v, ratio %v; want only money", additive(Money), additive(Number), additive(Ratio))
	}
}
