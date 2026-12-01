package mrp

import (
	"fmt"
	"math/big"
	"testing"
	"time"
)

// TestDateBack: a line's lots dated back by a planned delivery time from
// the run's day, in calendar days: a lot whose order-by day would be
// before the run's day is ordered on it and late, one whose day falls on
// it is not; without the days, or without lots, nothing is dated.
func TestDateBack(t *testing.T) {
	day := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	on := func(n int) time.Time { return day.AddDate(0, 0, n) }
	five, ten := int32(5), int32(10)
	cases := []struct {
		name     string
		lots     []lot
		periodic bool
		days     *int32
		want     string // "days order_by late [lot order_bys]"
	}{
		{"no planned delivery time", []lot{{big.NewRat(4, 1), on(0)}}, false, nil, "<nil> <nil> <nil> []"},
		{"a lot needed today", []lot{{big.NewRat(4, 1), on(0)}}, false, &five, "5 2026-11-30 4 []"},
		{"lots in time and late", []lot{{big.NewRat(3, 2), on(7)}, {big.NewRat(2, 1), on(14)}}, true, &ten,
			"10 2026-11-30 1.5 [2026-11-30 2026-12-04]"},
		{"a lot whose order-by day is the run's", []lot{{big.NewRat(2, 1), on(5)}}, true, &five, "5 2026-11-30 <nil> [2026-11-30]"},
		{"every lot in time", []lot{{big.NewRat(2, 1), on(8)}, {big.NewRat(2, 1), on(15)}}, true, &five, "5 2026-12-03 <nil> [2026-12-03 2026-12-10]"},
		{"nothing proposed", nil, false, &five, "5 <nil> <nil> []"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var l Line
			if c.periodic {
				for _, x := range c.lots {
					l.Schedule = append(l.Schedule, LotDue{NeededBy: x.due})
				}
			}
			l.dateBack(c.lots, c.days, day)
			var lots []string
			for _, x := range l.Schedule {
				lots = append(lots, show(x.OrderBy))
			}
			if got := fmt.Sprintf("%s %s %s %v", show(l.PlannedDeliveryDays), show(l.OrderBy), show(l.ProposedLate), lots); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// show is a pointer's value, a day as a date, "<nil>" for none.
func show[T any](p *T) string {
	if p == nil {
		return "<nil>"
	}
	if d, ok := any(*p).(time.Time); ok {
		return d.Format(time.DateOnly)
	}
	return fmt.Sprint(*p)
}
