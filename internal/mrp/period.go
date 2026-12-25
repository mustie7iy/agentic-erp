package mrp

import (
	"fmt"
	"math/big"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Period lot sizes (ADR-0084 As built, period lot sizes; SAP MARC-DISLS
// TB, WB and MB, from memory): a run projects what the plant has, its
// stock and receipts, down by each demand on the day it is due, and
// wherever the projection falls below the reorder point it needs the
// difference; the needs of one period, a day, an ISO week (Monday to
// Sunday) or a calendar month of the company's days, are one lot, needed
// by the period's first requirement date: the first day the projection
// falls below the reorder point in it. The lot is bounded and rounded as
// lot for lot is (bounded), and what it brings counts towards the next
// periods. Demand overdue is needed on the run's day, the day a plant
// already below its reorder point needs its first lot. Since dated
// receipts (dated.go) the projection is twofold: against the reorder
// point every open receipt counts from the run's day, as the reorder
// point procedure counts them, and against the demand only the stock and
// the receipts due by its day, so a period whose demand a receipt due
// later leaves uncovered needs what is uncovered, whichever is more.
//
// A period lot's date (ADR-0084 As built, a period lot's date; SAP's
// scheduling of a period lot size, from memory): a plan dates its lots
// by the first requirement date (FirstRequirement, the default) or by
// the period's first day (PeriodStart), the day itself, the Monday of
// its week or the first of its month, and the run's day when that is
// later, since no lot is needed before the run. Only the day moves: the
// period's quantity, and the receipts due in it that cover its demand,
// are the same either way. The period's last day is not offered (it
// would be after the demand it covers; Later), nor a factory calendar.

// lot is a quantity a run proposes, needed by a day.
type lot struct {
	quantity *big.Rat
	due      time.Time
}

// dated is a demand or a receipt of a material in its base unit due on
// a day, from its source (the zero Source for none named).
type dated struct {
	day      time.Time
	quantity *big.Rat
	src      Source
}

// onDay is the lots of the quantities, each needed by the day.
func onDay(quantities []*big.Rat, day time.Time) []lot {
	out := make([]lot, len(quantities))
	for i, q := range quantities {
		out[i] = lot{quantity: q, due: day}
	}
	return out
}

// periodStart is the first day of the procedure's period that day falls
// in: the day itself, the Monday of its ISO week, or the first of its
// month. Days are dates at midnight UTC, as every date is held
// (clock.DayIn).
func periodStart(procedure string, day time.Time) time.Time {
	switch procedure {
	case Weekly:
		return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7)) // Monday is 0 days into its week, Sunday 6
	case Monthly:
		return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	return day
}

// projection is a material's quantity projected through its timeline,
// against its reorder point the stock and every receipt less the demand
// so far (projected) and against the demand the stock and the receipts
// due so far less it (dated), with the lots proposed so far in both,
// from the run's day (from).
type projection struct {
	reorderPoint, projected, dated *big.Rat
	lots                           []lot
	from                           time.Time
}

// need is what the projection lacks: what brings it back to the reorder
// point or the dated one back to zero, whichever is more; zero or less
// when neither falls short.
func (p *projection) need() *big.Rat {
	return money.MaxRat(new(big.Rat).Sub(p.reorderPoint, p.projected), new(big.Rat).Neg(p.dated))
}

// periodLots sizes a material's timeline (timeline, which leads with
// the run's day) by period from the run's day: the lots a run proposes,
// in the order of their days, none while the projection lacks nothing.
// More than MaxLots lots over the periods is 409 mrp.too_many_lots,
// naming the material.
func (l LotSizing) periodLots(reorderPoint, stock, receipts *big.Rat, events []event, material string) ([]lot, error) {
	p := projection{reorderPoint: reorderPoint, projected: new(big.Rat).Add(stock, receipts), dated: new(big.Rat).Set(stock), from: events[0].day}
	for i := 0; i < len(events); {
		n, err := l.period(&p, events[i:], material)
		if err != nil {
			return nil, err
		}
		i += n
	}
	return p.lots, nil
}

// period projects the receipts and demand of the period the first of
// events falls in and proposes its lots, of the most the projection
// lacks in it, needed by its first requirement date, the first day it
// lacks anything, or by its first day (not before the run's) for a plan
// dated at the period's start; it returns how many of events were the
// period's.
func (l LotSizing) period(p *projection, events []event, material string) (int, error) {
	start := periodStart(l.Procedure, events[0].day)
	var first *time.Time
	need := new(big.Rat)
	n := 0
	for ; n < len(events) && periodStart(l.Procedure, events[n].day).Equal(start); n++ {
		x := events[n]
		if x.receipt {
			p.dated.Add(p.dated, x.quantity)
			continue
		}
		p.projected.Sub(p.projected, x.quantity)
		p.dated.Sub(p.dated, x.quantity)
		if q := p.need(); q.Cmp(need) > 0 {
			need = q
			if first == nil {
				first = &events[n].day
			}
		}
	}
	if first == nil {
		return n, nil
	}
	quantities, err := l.bounded(money.CeilQuantity(need), material)
	if err != nil {
		return 0, err
	}
	for _, q := range quantities {
		p.projected.Add(p.projected, q)
		p.dated.Add(p.dated, q)
	}
	due := *first
	if l.LotDate == PeriodStart {
		due = notBefore(start, p.from)
	}
	if p.lots = append(p.lots, onDay(quantities, due)...); len(p.lots) > MaxLots {
		return 0, problem.Conflict("mrp.too_many_lots", fmt.Sprintf("Material %s needs more than %d lots over its %s periods, more than a run "+
			"proposes; size it by a longer period or a larger maximum lot size (updateMaterialPlan).", material, MaxLots, l.Procedure))
	}
	return n, nil
}
