package mrp

import (
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// TestTimeline (ADR-0084 As built, dated receipts): a material's
// receipts and demand are in the order of their days from the run's day,
// what is overdue on the run's day, each day's receipts before its
// demand, led by the run's day with nothing due.
func TestTimeline(t *testing.T) {
	events := timeline(date(t, runDay), due(t, "5@2026-12-01 7@2026-11-02"), due(t, "3@2026-12-01 4@2026-11-30 2@2026-11-01"))
	got := make([]string, len(events))
	for i, x := range events {
		kind := "out"
		if x.receipt {
			kind = "in"
		}
		got[i] = kind + " " + money.PlainQuantity(x.quantity) + "@" + x.day.Format(time.DateOnly)
	}
	if want := "in 7@2026-11-25, out 0@2026-11-25, out 2@2026-11-25, out 4@2026-11-30, in 5@2026-12-01, out 3@2026-12-01"; strings.Join(got, ", ") != want {
		t.Errorf("got %s, want %s", strings.Join(got, ", "), want)
	}
}

// TestCover (ADR-0084 As built, dated receipts): by hand, what of the
// demand the stock and the receipts due by its day do not cover, the most
// the projection falls below zero by, and the receipts due after the
// first day it does, which could be brought forward to it.
func TestCover(t *testing.T) {
	for _, c := range []struct {
		name, stock, receipts, demand, uncovered, late string
	}{
		{"no receipts, the stock covers the demand", "50", "", "30@2026-12-01 20@2026-12-08", "0", "0"},
		{"no receipts, the stock falls short", "40", "", "30@2026-12-01 20@2026-12-08", "10", "0"},
		{"a receipt due before the demand covers it", "0", "50@2026-11-30", "30@2026-12-01 20@2026-12-08", "0", "0"},
		{"a receipt due on the demand's day covers it", "0", "30@2026-12-01", "30@2026-12-01", "0", "0"},
		{"a receipt due after the demand covers none of it", "0", "50@2026-12-15", "30@2026-12-01 20@2026-12-08", "50", "50"},
		{"a receipt between two demands covers the second", "0", "20@2026-12-05", "30@2026-12-01 20@2026-12-08", "30", "20"},
		{"the most the projection falls short by", "10", "15@2026-12-03", "20@2026-12-01 30@2026-12-04", "25", "15"},
		{"an overdue receipt on the run's day", "0", "40@2026-11-01", "30@2026-12-01", "0", "0"},
		{"receipts on the first short day are not late", "0", "10@2026-12-01 30@2026-12-09", "20@2026-12-01", "10", "30"},
	} {
		t.Run(c.name, func(t *testing.T) {
			uncovered, late := cover(money.ParseRat(c.stock), timeline(date(t, runDay), due(t, c.receipts), due(t, c.demand)))
			if got := money.PlainQuantity(uncovered); got != c.uncovered {
				t.Errorf("uncovered: got %s, want %s", got, c.uncovered)
			}
			if got := money.PlainQuantity(late); got != c.late {
				t.Errorf("late: got %s, want %s", got, c.late)
			}
		})
	}
}

// TestShortage: the shortage is what brings the available quantity back
// to the reorder point or, when more, the uncovered demand, rounded up to
// six decimals; zero when neither falls short.
func TestShortage(t *testing.T) {
	for _, c := range []struct{ name, reorderPoint, available, uncovered, want string }{
		{"below the reorder point", "50", "20", "0", "30"},
		{"the uncovered demand, more", "50", "40", "25", "25"},
		{"the reorder point's, more", "50", "10", "25", "40"},
		{"neither", "50", "60", "0", "0"},
		{"rounded up", "0", "0", "0.3333333", "0.333334"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := money.PlainQuantity(shortage(money.ParseRat(c.reorderPoint), money.ParseRat(c.available), money.ParseRat(c.uncovered))); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}
