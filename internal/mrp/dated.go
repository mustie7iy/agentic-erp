package mrp

import (
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// Dated receipts (ADR-0084 As built, dated receipts; SAP MD04's dated
// receipts and its rescheduling messages, from memory): a run counts
// each open receipt from the day it is due, a purchase order item's
// delivery date (else its order's date) and a proposal a person took
// over by the day it is needed by, and each demand on its day; overdue
// receipts and demand count on the run's day, and a stock transport
// order, which carries no delivery date, on the run's day too. A
// requirement is covered only by the stock and the receipts due on or
// before its day, so a receipt due later does not cover it and the run
// proposes for the earlier need; the later receipt stays on order, and
// the line reports it as one a buyer could bring forward
// (Line.ReceiptsLate). The reorder point keeps its meaning: it is
// compared with the stock and every open receipt less the demand
// (reorder point planning counts what is on order whenever it is due),
// so a plant waiting for its order does not order again before it comes.

// event is a receipt or a demand of a material in its base unit on a
// day, the run's day when it is due before (due keeps that day), from
// its source.
type event struct {
	day      time.Time
	quantity *big.Rat
	receipt  bool
	due      time.Time
	src      Source
}

// timeline is a material's receipts and demand by day from the run's
// day, what is overdue on the run's day, each day's receipts before its
// demand (a receipt due on a requirement's day covers it). The run's day
// leads with a demand of nothing, so a plant already short before any
// demand needs its first lot that day.
func timeline(day time.Time, receipts, demand []dated) []event {
	out := make([]event, 0, len(receipts)+len(demand)+1)
	out = append(out, event{day: day, quantity: new(big.Rat), due: day, src: Source{Kind: FromStock}})
	for _, x := range receipts {
		out = append(out, event{day: notBefore(x.day, day), quantity: x.quantity, receipt: true, due: x.day, src: x.src})
	}
	for _, x := range demand {
		out = append(out, event{day: notBefore(x.day, day), quantity: x.quantity, due: x.day, src: x.src})
	}
	slices.SortStableFunc(out, func(a, b event) int {
		if c := a.day.Compare(b.day); c != 0 {
			return c
		}
		switch {
		case a.receipt == b.receipt:
			return 0
		case a.receipt:
			return -1
		}
		return 1
	})
	return out
}

// notBefore is day, or from when it is earlier.
func notBefore(day, from time.Time) time.Time {
	if day.Before(from) {
		return from
	}
	return day
}

// cover projects a material's stock through its timeline, receipts in
// and demand out on their days: what of the demand the stock and the
// receipts due by each demand's day do not cover, the most the
// projection falls below zero by (zero when it never does), and the
// receipts due after the first day it does, which brought forward to
// that day could cover it (zero when it never does).
func cover(stock *big.Rat, events []event) (uncovered, late *big.Rat) {
	projected := new(big.Rat).Set(stock)
	uncovered, late = new(big.Rat), new(big.Rat)
	short := false
	for _, x := range events {
		if x.receipt {
			projected.Add(projected, x.quantity)
			if short {
				late.Add(late, x.quantity)
			}
			continue
		}
		projected.Sub(projected, x.quantity)
		if projected.Sign() < 0 {
			short = true
			uncovered = money.MaxRat(uncovered, new(big.Rat).Neg(projected))
		}
	}
	return uncovered, late
}

// eventsOf is the timeline of a planned material's counts from the run's
// day.
func eventsOf(c counts, material uuid.UUID, day time.Time) []event {
	return timeline(day, c.arriving[material], c.due[material])
}
