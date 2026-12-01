package mrp

import (
	"fmt"
	"math/big"
	"testing"
	"time"
)

// TestConsumed (ADR-0084 As built, the S&OP plan as demand): the plan's
// months from the 23rd of November (its horizon's first day) to the end
// of December, the run's day as given. An order consumes the month its
// day falls in as the run counts it (an overdue one on the run's day, one
// before the horizon in its first month); one after the horizon consumes
// nothing; the goods issued count in the month of the run's day only once
// that month's horizon has begun, and never below nothing.
func TestConsumed(t *testing.T) {
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	months := []planMonth{{first: on(11, 23), last: on(11, 30)}, {first: on(12, 1), last: on(12, 31)}}
	order := func(m time.Month, d int, q int64) dated { return dated{day: on(m, d), quantity: big.NewRat(q, 1)} }
	cases := []struct {
		name   string
		day    time.Time
		orders []dated
		issued int64
		want   string
	}{
		{"orders in each month", on(11, 23), []dated{order(11, 25, 3), order(12, 5, 4), order(12, 31, 1)}, 0, "[3 5]"},
		{"an order overdue", on(12, 2), []dated{order(11, 25, 3)}, 0, "[0 3]"},
		{"an order before the horizon", on(11, 22), []dated{order(11, 20, 2)}, 7, "[2 0]"},
		{"an order after the horizon", on(11, 23), []dated{{day: time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), quantity: big.NewRat(9, 1)}}, 0, "[0 0]"},
		{"issued in the run's month", on(12, 10), nil, 6, "[0 6]"},
		{"issued before the horizon began", on(11, 22), nil, 6, "[0 0]"},
		{"more reversed than issued", on(12, 10), []dated{order(12, 12, 2)}, -4, "[0 2]"},
		{"the run's day after the horizon", time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), []dated{order(12, 1, 5)}, 6, "[0 0]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			used := consumed(months, c.orders, c.day, big.NewRat(c.issued, 1))
			got := make([]string, len(used))
			for i, u := range used {
				got[i] = u.RatString()
			}
			if s := fmt.Sprint(got); s != c.want {
				t.Errorf("got %s, want %s", s, c.want)
			}
		})
	}
}

// TestSopRefNone: a run that reads no plan names neither its id nor its
// number.
func TestSopRefNone(t *testing.T) {
	var none *sopRef
	if none.id() != nil || none.number() != nil {
		t.Errorf("got %v %v, want nil nil", none.id(), none.number())
	}
}
