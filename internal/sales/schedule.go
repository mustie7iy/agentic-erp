package sales

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// Schedule lines (S2j3; ADR-0082 As built S2j3). What the availability
// check confirmed of an item is delivered on one day or two: the
// requested delivery date, and, for an item its company confirmed on a
// later date than asked for, the day its part on the lead time is
// confirmed for (LeadPart.Later). The existing rule computes at most
// these two, both stored on the item (confirmed_quantity and the part on
// the lead time), so the lines are read from them rather than kept as
// rows of their own; planned receipts in the check, which could give more
// lines, are Later.

// ScheduleLine is a quantity of an item confirmed for delivery on a day,
// in the item's unit; Date is nil on an order asked for no date.
type ScheduleLine struct {
	Date     *time.Time
	Quantity string
}

// later is the item's part confirmed for a day later than the order's
// requested date (requested, nil for none), nil when it has none: a part
// on the lead time the check confirmed Later, while its day is still
// after the requested date (a change of that date checks the item again
// only while its material has a lead time at the plant, rechecked, so for
// an item not checked again a date asked for after it takes the part onto
// that date's line).
func (it OrderItem) later(requested *time.Time) *LeadPart {
	l := it.LeadTime
	if l == nil || !l.Later || (requested != nil && !l.Date.After(*requested)) {
		return nil
	}
	return l
}

// ScheduleLines are what the availability check confirmed of the item by
// day on an order asked for requested: what is confirmed less its later
// part on the requested date, and the later part on its day, each when
// more than zero; none for an item not checked.
func (it OrderItem) ScheduleLines(requested *time.Time) []ScheduleLine {
	if it.Confirmed == nil {
		return nil
	}
	first := money.ParseRat(*it.Confirmed)
	var out []ScheduleLine
	l := it.later(requested)
	if l != nil {
		first.Sub(first, money.ParseRat(l.Quantity))
	}
	if first.Sign() > 0 {
		out = append(out, ScheduleLine{Date: requested, Quantity: money.PlainQuantity(first)})
	}
	if l != nil {
		out = append(out, ScheduleLine{Date: &l.Date, Quantity: l.Quantity})
	}
	return out
}

// notYet is the item's later part that a delivery made on day cannot take
// yet, its day being after it (S2j3), nil for none; day nil takes all.
func (it OrderItem) notYet(requested, day *time.Time) *LeadPart {
	l := it.later(requested)
	if l == nil || day == nil || !day.Before(l.Date) {
		return nil
	}
	return l
}

// openOn is what is open of the item to deliver (open) for a delivery
// made on day of an order asked for requested: less its later part while
// that part's day is still to come, never below zero.
func (it OrderItem) openOn(requested, day *time.Time) *big.Rat {
	open := it.open()
	if l := it.notYet(requested, day); l != nil {
		open = money.MaxRat(new(big.Rat), open.Sub(open, money.ParseRat(l.Quantity)))
	}
	return open
}

// deliveryDay is the day an outbound delivery of the order is made on,
// the company's date today, which decides whether a later part is due
// (notYet); nil, read from nothing, for an order with no later part.
func (e *Endpoints) deliveryDay(ctx context.Context, o Order) (*time.Time, error) {
	if !slices.ContainsFunc(o.Standing(), func(it OrderItem) bool { return it.later(o.requestedOf(it)) != nil }) {
		return nil, nil
	}
	le, _, err := e.LegalEntities.Entity(ctx, o.LegalEntityID) // a stored order's legal entity exists
	if err != nil {
		return nil, fmt.Errorf("sales: company of sales order %s: %w", o.DocumentNumber, err)
	}
	day, err := e.today(ctx, le.Code)
	if err != nil {
		return nil, err
	}
	return &day.Date, nil
}
