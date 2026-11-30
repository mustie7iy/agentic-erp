package mrp

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// date is a day as dates are held, at midnight UTC.
func date(t *testing.T, v string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, v)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// due is demand or receipts as "quantity@day ...".
func due(t *testing.T, v string) []dated {
	t.Helper()
	var out []dated
	for _, f := range strings.Fields(v) {
		q, d, _ := strings.Cut(f, "@")
		out = append(out, dated{day: date(t, d), quantity: money.ParseRat(q)})
	}
	return out
}

// runDay is the tests' run day, a Wednesday: its ISO week runs from
// Monday 23 to Sunday 29 November 2026.
const runDay = "2026-11-25"

// periodOf sizes the demand of a material with the stock and dated
// receipts ("quantity@day ...") by the procedure from the run's day.
func periodOf(t *testing.T, l LotSizing, reorderPoint, stock, receipts, demand string) ([]lot, error) {
	t.Helper()
	in := due(t, receipts)
	total := new(big.Rat)
	for _, x := range in {
		total.Add(total, x.quantity)
	}
	return l.periodLots(money.ParseRat(reorderPoint), money.ParseRat(stock), total, timeline(date(t, runDay), in, due(t, demand)), "MA1")
}

// lotsAt is lots as "quantity@day ...".
func lotsAt(lots []lot) string {
	out := make([]string, len(lots))
	for i, x := range lots {
		out[i] = money.PlainQuantity(x.quantity) + "@" + x.due.Format(time.DateOnly)
	}
	return strings.Join(out, " ")
}

// TestPeriodLots (ADR-0084 As built, period lot sizes and dated
// receipts): each period procedure sizes a material's demand by
// hand-computed figures from the run's day, in the base unit, exactly: a
// lot per period whose demand takes the projection (stock and receipts
// less the demand so far, plus the lots before) below the reorder point,
// or beyond what the stock, the receipts due by then and the lots before
// cover, of what brings it back, needed by the first day in the period
// it falls short; bounded and rounded as lot for lot, the surplus
// counting towards the next period; overdue demand and receipts and a
// plant already below its reorder point on the run's day. No period
// falling short proposes nothing.
func TestPeriodLots(t *testing.T) {
	weekly := func(minimum, maximum, rounding *string) LotSizing {
		return LotSizing{Procedure: Weekly, Minimum: minimum, Maximum: maximum, Rounding: rounding}
	}
	for _, c := range []struct {
		name                 string
		lots                 LotSizing
		reorderPoint, supply string
		demand               string
		want                 string
		receipts             string // dated, beside the supply on the run's day
	}{
		{"weekly: requirements in two weeks are two lots", weekly(nil, nil, nil), "0", "0", "30@2026-12-01 20@2026-12-08",
			"30@2026-12-01 20@2026-12-08", ""},
		{"weekly: requirements of one week, Monday to Sunday, are one lot", weekly(nil, nil, nil), "0", "0", "30@2026-11-30 20@2026-12-06",
			"50@2026-11-30", ""},
		{"weekly: the demand in any order", weekly(nil, nil, nil), "0", "0", "20@2026-12-08 30@2026-12-01", "30@2026-12-01 20@2026-12-08", ""},
		{"weekly: needed by the first day the projection falls below", weekly(nil, nil, nil), "0", "25", "20@2026-11-30 30@2026-12-02",
			"25@2026-12-02", ""},
		{"weekly: the run's own week, overdue demand on the run's day", weekly(nil, nil, nil), "0", "0", "10@2026-11-29 10@2026-11-23",
			"20@2026-11-25", ""},
		{"weekly: overdue demand of an earlier week on the run's day", weekly(nil, nil, nil), "0", "0", "15@2026-11-02", "15@2026-11-25", ""},
		{"weekly: below the reorder point before any demand", weekly(nil, nil, nil), "50", "30", "10@2026-12-10", "20@2026-11-25 10@2026-12-10", ""},
		{"weekly: above the reorder point throughout", weekly(nil, nil, nil), "10", "100", "50@2026-12-01 40@2026-12-08", "", ""},
		{"weekly: down to the reorder point exactly", weekly(nil, nil, nil), "10", "100", "90@2026-12-01", "", ""},
		{"weekly: no demand, at the reorder point", weekly(nil, nil, nil), "10", "10", "", "", ""},
		{"weekly: rounded, the surplus counting next week", weekly(nil, nil, s("10")), "0", "0", "25@2026-12-01 20@2026-12-08",
			"30@2026-12-01 20@2026-12-08", ""},
		{"weekly: rounded, the surplus covering next week", weekly(nil, nil, s("10")), "0", "0", "25@2026-12-01 5@2026-12-08", "30@2026-12-01", ""},
		{"weekly: raised to the minimum", weekly(s("40"), nil, nil), "0", "0", "25@2026-12-01 20@2026-12-08", "40@2026-12-01 40@2026-12-08", ""},
		{"weekly: split by the maximum", weekly(nil, s("20"), nil), "0", "0", "50@2026-12-01", "20@2026-12-01 20@2026-12-01 10@2026-12-01", ""},
		{"weekly: an ISO week across the year end", weekly(nil, nil, nil), "0", "0", "10@2026-12-31 10@2027-01-03 5@2027-01-04",
			"20@2026-12-31 5@2027-01-04", ""},
		{"weekly: a fraction of the base unit rounded up to six decimals", weekly(nil, nil, nil), "0", "0", "0.3333333@2026-12-01", "0.333334@2026-12-01", ""},
		{"daily: a lot per day", LotSizing{Procedure: Daily}, "0", "0", "10@2026-12-01 5@2026-12-01 7@2026-12-02", "15@2026-12-01 7@2026-12-02", ""},
		{"monthly: a lot per calendar month", LotSizing{Procedure: Monthly}, "0", "0", "10@2026-11-30 10@2026-12-01 10@2026-12-31 10@2027-01-01",
			"10@2026-11-30 20@2026-12-01 10@2027-01-01", ""},
		{"monthly: the run's month from the run's day", LotSizing{Procedure: Monthly}, "5", "5", "10@2026-11-01", "10@2026-11-25", ""},
		{"weekly: a receipt due after the demand covers none of it", weekly(nil, nil, nil), "0", "0", "30@2026-12-01 20@2026-12-08",
			"30@2026-12-01 20@2026-12-08", "50@2026-12-15"},
		{"weekly: a receipt due on the demand's day covers it", weekly(nil, nil, nil), "0", "0", "30@2026-12-01", "", "30@2026-12-01"},
		{"weekly: a receipt due before covers the later demand", weekly(nil, nil, nil), "0", "0", "30@2026-12-01 20@2026-12-08", "",
			"50@2026-11-30"},
		{"weekly: a receipt between two weeks covers the second", weekly(nil, nil, nil), "0", "0", "30@2026-12-01 20@2026-12-08",
			"30@2026-12-01", "20@2026-12-05"},
		{"weekly: a receipt within the week, its earlier demand uncovered", weekly(nil, nil, nil), "0", "0", "10@2026-12-01 20@2026-12-04",
			"10@2026-12-01", "20@2026-12-03"},
		{"weekly: an overdue receipt on the run's day", weekly(nil, nil, nil), "0", "0", "30@2026-12-01", "", "40@2026-11-01"},
		{"weekly: the reorder point counts a receipt due later", weekly(nil, nil, nil), "20", "30", "10@2026-12-01", "", "100@2026-12-15"},
		{"weekly: below the reorder point with every receipt counted", weekly(nil, nil, nil), "50", "0", "", "40@2026-11-25", "10@2026-12-15"},
		{"weekly: a receipt late, short of the reorder point by less", weekly(nil, nil, nil), "10", "5", "20@2026-12-01", "15@2026-12-01",
			"20@2026-12-15"},
	} {
		t.Run(c.name, func(t *testing.T) {
			lots, err := periodOf(t, c.lots, c.reorderPoint, c.supply, c.receipts, c.demand)
			if err != nil {
				t.Fatalf("got %v, want lots", err)
			}
			if got := lotsAt(lots); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// TestPeriodLotsAtPeriodStart (ADR-0084 As built, a period lot's date):
// a plan dated at the period's start needs each lot by its period's
// first day, the Monday of its ISO week or the first of its month, and
// by the run's day when that is later; the quantities, and the receipts
// due in a period that cover its demand, are those its first requirement
// dates give, and a plan dated by them (named or by default) dates its
// lots so.
func TestPeriodLotsAtPeriodStart(t *testing.T) {
	at := func(procedure string, rounding *string) LotSizing {
		return LotSizing{Procedure: procedure, LotDate: PeriodStart, Rounding: rounding}
	}
	for _, c := range []struct {
		name                         string
		lots                         LotSizing
		reorderPoint, supply, demand string
		receipts, want               string
	}{
		{"weekly: two weeks, each lot on its Monday", at(Weekly, nil), "0", "0", "30@2026-12-01 20@2026-12-08", "", "30@2026-11-30 20@2026-12-07"},
		{"weekly: by the first requirement date as named", LotSizing{Procedure: Weekly, LotDate: FirstRequirement}, "0", "0",
			"30@2026-12-01 20@2026-12-08", "", "30@2026-12-01 20@2026-12-08"},
		{"weekly: the run's own week on the run's day, not its Monday", at(Weekly, nil), "0", "0", "10@2026-11-29", "", "10@2026-11-25"},
		{"weekly: below the reorder point before any demand", at(Weekly, nil), "50", "30", "10@2026-12-10", "", "20@2026-11-25 10@2026-12-07"},
		{"weekly: rounded, the surplus counting next week", at(Weekly, s("10")), "0", "0", "25@2026-12-01 20@2026-12-08", "",
			"30@2026-11-30 20@2026-12-07"},
		{"weekly: an ISO week across the year end", at(Weekly, nil), "0", "0", "10@2026-12-31 10@2027-01-03 5@2027-01-04", "",
			"20@2026-12-28 5@2027-01-04"},
		{"weekly: a receipt within the week, its earlier demand uncovered", at(Weekly, nil), "0", "0", "10@2026-12-01 20@2026-12-04",
			"20@2026-12-03", "10@2026-11-30"},
		{"weekly: a receipt within the week covering its demand", at(Weekly, nil), "0", "0", "30@2026-12-04", "30@2026-12-02", ""},
		{"daily: the day itself", at(Daily, nil), "0", "0", "10@2026-12-01 7@2026-12-02", "", "10@2026-12-01 7@2026-12-02"},
		{"monthly: the first of the month, the run's month on the run's day", at(Monthly, nil), "0", "0",
			"10@2026-11-30 10@2026-12-15 10@2027-01-20", "", "10@2026-11-25 10@2026-12-01 10@2027-01-01"},
	} {
		t.Run(c.name, func(t *testing.T) {
			lots, err := periodOf(t, c.lots, c.reorderPoint, c.supply, c.receipts, c.demand)
			if err != nil {
				t.Fatalf("got %v, want lots", err)
			}
			if got := lotsAt(lots); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// TestPeriodTooManyLots: daily lots over more than MaxLots days are
// refused, naming the material and its periods; MaxLots are proposed.
func TestPeriodTooManyLots(t *testing.T) {
	demand := func(days int) []dated {
		out := make([]dated, days)
		for i := range out {
			out[i] = dated{day: date(t, runDay).AddDate(0, 0, i), quantity: big.NewRat(1, 1)}
		}
		return out
	}
	daily := LotSizing{Procedure: Daily}
	day := date(t, runDay)
	lots, err := daily.periodLots(new(big.Rat), new(big.Rat), new(big.Rat), timeline(day, nil, demand(MaxLots)), "MA1")
	if err != nil {
		t.Fatalf("MaxLots days: got %v, want lots", err)
	}
	if len(lots) != MaxLots {
		t.Errorf("MaxLots days: got %d lots, want %d", len(lots), MaxLots)
	}
	refused := func(name string, err error, detail string) {
		t.Helper()
		var p *problem.Problem
		if !errors.As(err, &p) {
			t.Fatalf("%s: got %v, want a problem", name, err)
		}
		if got := fmt.Sprint(p.Status, " ", p.Code); got != "409 mrp.too_many_lots" {
			t.Errorf("%s: got %s, want 409 mrp.too_many_lots", name, got)
		}
		if !strings.HasPrefix(p.Detail, detail) {
			t.Errorf("%s: got detail %q, want it to start %q", name, p.Detail, detail)
		}
	}
	_, err = daily.periodLots(new(big.Rat), new(big.Rat), new(big.Rat), timeline(day, nil, demand(MaxLots+1)), "MA1")
	refused("one day more", err, "Material MA1 needs more than 100 lots over its daily periods")
	_, err = periodOf(t, LotSizing{Procedure: Weekly, Maximum: s("0.01")}, "0", "0", "", "1.01@2026-12-01")
	refused("a period's own lots", err, "Material MA1 needs 101 lots of 0.01")
}

// TestPeriodStart: a day's period starts on the day itself, the Monday of
// its ISO week or the first of its month.
func TestPeriodStart(t *testing.T) {
	for _, c := range []struct{ procedure, day, want string }{
		{Daily, "2026-11-29", "2026-11-29"},
		{Weekly, "2026-11-23", "2026-11-23"}, // a Monday
		{Weekly, "2026-11-25", "2026-11-23"},
		{Weekly, "2026-11-29", "2026-11-23"}, // a Sunday
		{Weekly, "2027-01-01", "2026-12-28"},
		{Monthly, "2026-12-31", "2026-12-01"},
		{Monthly, "2026-12-01", "2026-12-01"},
	} {
		t.Run(c.procedure+" "+c.day, func(t *testing.T) {
			if got := periodStart(c.procedure, date(t, c.day)).Format(time.DateOnly); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}
