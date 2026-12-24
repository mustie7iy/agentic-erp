package sales

import (
	"context"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Planned receipts in the availability check (V445; ADR-0082 As built
// V445). A company may have its check count, beside the plant's stock,
// what the plant's purchase orders have open of the material and due on
// or before the date each item is checked for: the day it is asked for,
// its own or its order's (V253, Order.requestedOf), or the company's date
// today for one asked for no date (companies[].availability.planned_receipts,
// off by default; SAP's checking rule with purchase orders, from memory).
// A receipt due later is not counted, so what the check confirms of an
// item is available on its requested date: an item asked for sooner
// than its order's other items does not count what is due only for
// them. Everything else is as S2j-S2j5 check: what the stock
// and the receipts reach is confirmed first, the rest on the lead time
// where its rules say so, and all that is confirmed counts as promised
// for later checks. A delivery still takes stock whenever it is made and
// is not checked against other orders' promises, so an order confirmed on
// a later receipt and delivered early can leave a sooner promise short
// until the receipt arrives (ADR-0082 As built V445; Later).

// PlannedReceipts is what the availability check reads of a plant's
// purchase orders (the procurement context's published API, through a
// port the composition root wires): the open quantities due on or before
// a day, by material and unit, held until the check's transaction ends so
// that a goods receipt posted meanwhile is not counted twice, as a
// receipt and as stock.
type PlannedReceipts interface {
	ReceiptsDueBy(ctx context.Context, plant uuid.UUID, materials []uuid.UUID, by time.Time) ([]PlannedReceipt, error)
}

// PlannedReceipt is an open quantity of a material on order, in one unit.
type PlannedReceipt struct {
	MaterialID uuid.UUID
	Unit       string
	Quantity   string
}

// counted is what a check counted of planned receipts: by each day an
// item is checked for (its date, keyed as a date), each material's
// quantity due by then in its base unit; today is the day for an item
// asked for no date.
type counted struct {
	today time.Time
	by    map[string]map[uuid.UUID]*big.Rat
}

// dayOf is the day the receipts of an item asked for requested (nil:
// none) are counted by.
func (c *counted) dayOf(requested *time.Time) time.Time {
	if requested != nil {
		return *requested
	}
	return c.today
}

// on is what of the material is due by the day the item asked for
// requested is checked for; nothing where the company counts no
// receipts (nil) or none are due.
func (c *counted) on(material uuid.UUID, requested *time.Time) *big.Rat {
	if c == nil {
		return new(big.Rat)
	}
	if q, ok := c.by[c.dayOf(requested).Format(time.DateOnly)][material]; ok {
		return q
	}
	return new(big.Rat)
}

// detail is the audit record's account of what the check counted of
// the material's receipts for the item asked for requested, in its base
// unit; nil when it counts none.
func (c *counted) detail(m materials.Material, requested *time.Time) map[string]any {
	if c == nil {
		return nil
	}
	return map[string]any{"due_by": c.dayOf(requested).Format(time.DateOnly), "quantity": money.PlainQuantity(c.on(m.ID, requested)), "unit": m.BaseUnit}
}

// addReceipts reads what the plant's purchase orders have due by each
// day the order's checked items are asked for, its own or the order's
// (V253; today for none), where the company counts planned receipts, and
// returns it (nil where it does not): once per day, for the materials of
// the items asked for that day, earliest first. A receipt in a unit the
// material no longer has cannot be put in its base unit, so it is not
// counted. The caller reads the stock afterwards (availability), so a
// receipt posted meanwhile is counted once: ReceiptsDueBy holds what it
// counts.
func (e *Endpoints) addReceipts(ctx context.Context, o Order, le tenancy.Entity, p plan) (*counted, error) {
	cfg, _, err := e.Settings.Document(ctx)
	if err != nil {
		return nil, fmt.Errorf("sales: availability settings of company %s: %w", le.Code, err)
	}
	if !cfg.Company(le.Code).CountsReceipts() {
		return nil, nil
	}
	c := &counted{by: map[string]map[uuid.UUID]*big.Rat{}}
	days, of, err := e.receiptDays(ctx, o, le, p, c)
	if err != nil {
		return nil, err
	}
	for _, k := range slices.Sorted(maps.Keys(days)) {
		rs, err := e.Receipts.ReceiptsDueBy(ctx, *o.PlantID, of[k], days[k])
		if err != nil {
			return nil, fmt.Errorf("sales: purchase orders due by %s at plant %s: %w", k, *o.PlantID, err)
		}
		c.by[k] = map[uuid.UUID]*big.Rat{}
		for _, r := range rs {
			q := inBase(p.materials[r.MaterialID], money.ParseRat(r.Quantity), r.Unit)
			if q == nil {
				continue // a unit the material no longer has: not counted, so nothing is promised on it
			}
			if c.by[k][r.MaterialID] == nil {
				c.by[k][r.MaterialID] = new(big.Rat)
			}
			c.by[k][r.MaterialID].Add(c.by[k][r.MaterialID], q)
		}
	}
	return c, nil
}

// receiptDays are the days the checked items are asked for, keyed as
// dates, and the materials asked for on each, in item order; an item
// asked for no date is checked for the company's date today, which it
// keeps in c.
func (e *Endpoints) receiptDays(ctx context.Context, o Order, le tenancy.Entity, p plan, c *counted) (map[string]time.Time, map[string][]uuid.UUID, error) {
	days, of := map[string]time.Time{}, map[string][]uuid.UUID{}
	for _, it := range p.checked {
		requested := o.requestedOf(it)
		if requested == nil && c.today.IsZero() {
			today, err := e.today(ctx, le.Code)
			if err != nil {
				return nil, nil, err
			}
			c.today = today.Date
		}
		day := c.dayOf(requested)
		k := day.Format(time.DateOnly)
		days[k] = day
		if !slices.Contains(of[k], *it.MaterialID) {
			of[k] = append(of[k], *it.MaterialID)
		}
	}
	return days, of, nil
}
