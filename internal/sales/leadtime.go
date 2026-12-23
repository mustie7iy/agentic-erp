package sales

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Checking with the replenishment lead time (S2j2; ADR-0082 As built
// S2j2). A material's planning data at a plant may name its replenishment
// lead time, the calendar days the plant takes to have more of it (the
// mrp context's, SAP MARC-WZEIT, from memory). An order asked for on or
// after the company's date today plus that lead time is in time for the
// plant to replenish what it lacks, so the availability check confirms
// such an item in full: what the stock covers first, and the rest on the
// lead time, which the item names with the day the lead time ends. An
// order asked for sooner, or for no date, is checked against the stock
// alone, and so is a material without a lead time at the plant, unless
// its company confirms on a later date than asked for (S2j3; ADR-0082 As
// built S2j3, companies[].availability.later_confirmation): then such an
// item is confirmed in two schedule lines, what the stock covers on the
// requested date and the rest on the day the lead time ends, which is
// later. The rest is the item's part on the lead time, marked Later, and
// its outbound deliveries take it only from that day (OrderItem.open).

// LeadTimes is what the availability check reads of materials'
// replenishment lead times at a plant, in days: the mrp context's
// planning data, through a port the composition root wires, so neither
// context imports the other.
type LeadTimes interface {
	LeadTimes(ctx context.Context, plant uuid.UUID, materials []uuid.UUID) (map[uuid.UUID]int32, error)
}

// LeadPart is the part of an item's confirmed quantity that rests on its
// material's replenishment lead time: what the plant's stock did not
// cover when the check confirmed it, in the item's unit, and the day the
// lead time ends. Later is set when the check confirmed it for that day
// because it is later than the requested delivery date (S2j3): the
// item's second schedule line.
type LeadPart struct {
	Quantity string    `json:"quantity"`
	Date     time.Time `json:"date"`
	Later    bool      `json:"later,omitempty"`
}

// leadTime is a material's lead time at the plant as a check counts it:
// its days, the day it ends from the company's date today, and whether
// the order, asked for on requested, is asked for on or after that day
// (reached), so its items of the material are confirmed in full; later
// when it is not reached but the company confirms on a later date than
// asked for (confirmsLater, S2j3), so they are confirmed in full all the
// same, the rest on that later day.
type leadTime struct {
	days          int32
	ends          time.Time
	requested     time.Time
	reached       bool
	later         bool
	confirmsLater bool
}

// judged is a lead time of days judged on today for an order asked for
// on requested; both are dates at midnight UTC, as every date of the
// context is.
func judged(today, requested time.Time, days int32) leadTime {
	ends := today.AddDate(0, 0, int(days))
	return leadTime{days: days, ends: ends, requested: requested, reached: !requested.Before(ends)}
}

// endingOn is the lead time judged as ending on day instead.
func (lt leadTime) endingOn(day time.Time) leadTime {
	lt.ends, lt.reached = day, !lt.requested.Before(day)
	lt.later = !lt.reached && lt.confirmsLater
	return lt
}

// held is the lead time an item checked again for its requested date
// alone (S2j4) is confirmed on: its part already on the lead time keeps
// its day where that is sooner than the lead time counted from today and
// what would rest on the lead time (rest, in the item's unit) is no more
// than that part, so a change of the date never moves a promise later
// (ADR-0082 As built S2j4); a part that would grow is judged from today,
// as any check judges it.
func (lt leadTime) held(it OrderItem, rest *big.Rat) leadTime {
	l := it.LeadTime
	if l == nil || !l.Date.Before(lt.ends) || rest.Cmp(money.ParseRat(l.Quantity)) > 0 {
		return lt
	}
	return lt.endingOn(l.Date)
}

// decides reports whether the lead time decides what an item of a
// material with one (hasLead) confirms: the order's date reaches it, or
// its company confirms on a later date than asked for (S2j3), so the item
// is confirmed in full; never for an item whose unit the material lacks
// (valued false), whose stock cannot be counted.
func (lt leadTime) decides(hasLead, valued bool) bool {
	return hasLead && (lt.reached || lt.later) && valued
}

// leadDays are the replenishment lead times of the materials at an
// order's plant, in days, read once per check, with the company's date
// today they are counted from and whether the company confirms on a later
// date than asked for (S2j3). Each item's is judged on the day the item
// is asked to be delivered on (of; V253: its own, else its order's).
type leadDays struct {
	days          map[uuid.UUID]int32
	today         time.Time
	confirmsLater bool
}

// of is the lead time of the item's material judged on requested, the
// day the item is asked for, later where that day does not reach it and
// the company confirms on a later date than asked for (S2j3); none
// (false) for a material without one at the plant and for an item asked
// for no day, which is checked against the stock alone, as for today.
func (l leadDays) of(it OrderItem, requested *time.Time) (leadTime, bool) {
	d, ok := l.days[*it.MaterialID]
	if !ok || requested == nil {
		return leadTime{}, false
	}
	lt := judged(l.today, *requested, d)
	lt.confirmsLater = l.confirmsLater
	return lt.endingOn(lt.ends), true
}

// leadTimesOf reads the lead times of the materials (ids) at the order's
// plant, for the items a check confirms; none are read when no item is
// asked for a day, its own or the order's (V253).
func (e *Endpoints) leadTimesOf(ctx context.Context, o Order, le tenancy.Entity, items []OrderItem, ids []uuid.UUID) (leadDays, error) {
	if !slices.ContainsFunc(items, func(it OrderItem) bool { return o.requestedOf(it) != nil }) {
		return leadDays{}, nil
	}
	days, err := e.LeadTimes.LeadTimes(ctx, *o.PlantID, ids)
	if err != nil || len(days) == 0 {
		return leadDays{}, errs.Wrapf(err, "sales: lead times at plant %s", *o.PlantID) // nil for none
	}
	today, err := e.today(ctx, le.Code)
	if err != nil {
		return leadDays{}, err
	}
	cfg, _, err := e.Settings.Document(ctx)
	if err != nil {
		return leadDays{}, fmt.Errorf("sales: availability settings of company %s: %w", le.Code, err)
	}
	return leadDays{days: days, today: today.Date, confirmsLater: cfg.Company(le.Code).ConfirmsLater()}, nil
}

// onLead is the part of what an item confirms that rests on the lead
// time, nil for none. beyond is what the stock does not reach of what it
// confirms. An item confirmed in full on its lead time (full) rests all
// of that on it, until lt ends, Later when lt is later than the order's
// date (S2j3); any other keeps as much of that as rested on the lead time
// before, until the day that did and as Later as it was: a check of stock
// alone never moves a promise onto the lead time, and stock that arrived
// since takes its place.
func onLead(it OrderItem, beyond *big.Rat, full bool, lt leadTime) *LeadPart {
	var part *big.Rat
	var ends time.Time
	later := false
	switch {
	case full:
		part, ends, later = beyond, lt.ends, lt.later
	case it.LeadTime != nil:
		part, ends, later = money.MinRat(beyond, money.ParseRat(it.LeadTime.Quantity)), it.LeadTime.Date, it.LeadTime.Later
	default:
		return nil
	}
	if part.Sign() <= 0 {
		return nil
	}
	return &LeadPart{Quantity: money.PlainQuantity(part), Date: ends, Later: later}
}
