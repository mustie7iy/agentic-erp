package sales

import (
	"math/big"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// A quantity change keeps the promise (S2j5; product owner 2026-11-30;
// ADR-0082 As built S2j5). A change that raises a confirmed item's
// quantity keeps what the item was promised, each schedule line on its
// day, since a customer plans on the dates already given, and checks
// only the quantity added (with any part its last check left
// unconfirmed) for availability, by the existing rules: the stock the
// item's promise does not take, then the lead time where it decides
// (S2j2, S2j3). A change that lowers it takes the quantity off the latest
// line first, so the earliest promises stand. A change of the requested
// date alone keeps S2j4's rule (redated).

// keptPromise is what an item checked again keeps of its promise, at its
// quantity now: what it confirmed, up to that quantity, and its part on
// the lead time (nil: none) on its day, less what a lower quantity takes
// off, which is taken from that part first, as it is the latest schedule
// line or, not later, the part no stock holds. A part on the requested
// date's line (not later, or later on a day the order's requested date,
// requested, has since reached, as OrderItem.later reads it, so it is
// treated as not later from here on) rests on the lead time only as far as the stock
// does not reach (reach, nil: not known) what is kept, so stock that
// arrived since takes its place, as S2j2 has it; a later line stays as it
// is, since bringing it forward as stock arrives is a recheck, Later.
// What is delivered stays confirmed: the quantity is never below it
// (notBelowDelivered), and it is taken from the earliest line.
func keptPromise(it OrderItem, quantity, reach *big.Rat, requested *time.Time) (*big.Rat, *LeadPart) {
	if it.Confirmed == nil {
		return new(big.Rat), nil
	}
	confirmed := money.ParseRat(*it.Confirmed)
	kept := new(big.Rat).Set(money.MinRat(confirmed, quantity))
	l := it.LeadTime
	if l == nil {
		return kept, nil
	}
	later := it.later(requested) != nil
	part := new(big.Rat).Sub(money.ParseRat(l.Quantity), new(big.Rat).Sub(confirmed, kept))
	if !later && reach != nil {
		part = money.MinRat(part, new(big.Rat).Sub(kept, reach))
	}
	if part.Sign() <= 0 {
		return kept, nil
	}
	return kept, &LeadPart{Quantity: money.PlainQuantity(part), Date: l.Date, Later: later}
}

// rest confirms what of the item's quantity its kept promise (kept, with
// its part on the lead time) does not hold: first from the stock (reach,
// nil: not known) that promise does not take, all of which it takes
// first, and, when the lead time decides (full), the rest on it from the
// check's day, as the item's one part on the lead time (joined). A rest
// that would need a second part is left unconfirmed, as a shortage is.
func rest(kept, quantity, reach *big.Rat, part *LeadPart, lt leadTime, full bool) (*big.Rat, *LeadPart) {
	open := new(big.Rat).Sub(quantity, kept)
	if open.Sign() <= 0 {
		return kept, part
	}
	confirmed := new(big.Rat).Set(kept)
	if reach != nil {
		confirmed.Add(confirmed, money.MinRat(open, money.MaxRat(new(big.Rat), new(big.Rat).Sub(reach, kept))))
	}
	short := new(big.Rat).Sub(quantity, confirmed)
	if !full || short.Sign() == 0 {
		return confirmed, part
	}
	if j := joined(part, short, lt); j != nil {
		return quantity, j
	}
	return confirmed, part
}

// joined is the item's part on the lead time with short added to it,
// confirmed on the lead time lt: a part of its own, until lt ends, where
// the item has none; with a part not later, when lt is not later either,
// one part until the later of their days (both are on the requested
// date's line); with a later part, when lt ends on its day, one later
// line. Nil otherwise: the item would rest two parts on the lead time,
// and so need three schedule lines or lose which part is later, which
// neither the item (one part, sales_order_item_lead_time) nor the
// contract (two lines) holds (Later).
func joined(part *LeadPart, short *big.Rat, lt leadTime) *LeadPart {
	if part == nil {
		return &LeadPart{Quantity: money.PlainQuantity(short), Date: lt.ends, Later: lt.later}
	}
	sum := money.PlainQuantity(new(big.Rat).Add(money.ParseRat(part.Quantity), short))
	switch {
	case !part.Later && !lt.later:
		day := part.Date
		if lt.ends.After(day) {
			day = lt.ends
		}
		return &LeadPart{Quantity: sum, Date: day}
	case part.Later && lt.later && part.Date.Equal(lt.ends):
		return &LeadPart{Quantity: sum, Date: part.Date, Later: true}
	}
	return nil
}
