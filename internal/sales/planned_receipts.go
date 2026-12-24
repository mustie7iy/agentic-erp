package sales

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Planned receipts in the availability check (V445; ADR-0082 As built
// V445). A company may have its check count, beside the plant's stock,
// what the plant's purchase orders have open of the material and due on
// or before the date the check is for: the order's requested delivery
// date, or the company's date today for an order asked for no date
// (companies[].availability.planned_receipts, off by default; SAP's
// checking rule with purchase orders, from memory). A receipt due later
// is not counted, so what the check confirms is available on the
// requested date. Everything else is as S2j-S2j5 check: what the stock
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

// counted is what a check counted of planned receipts: the day they are
// due by, and each material's quantity in its base unit.
type counted struct {
	by time.Time
	of map[uuid.UUID]*big.Rat
}

// detail is the audit record's account of what the check counted of
// the material's receipts, in its base unit; nil when it counts none.
func (c *counted) detail(m materials.Material) map[string]any {
	if c == nil {
		return nil
	}
	q := new(big.Rat)
	if r, ok := c.of[m.ID]; ok {
		q = r
	}
	return map[string]any{"due_by": c.by.Format(time.DateOnly), "quantity": money.PlainQuantity(q), "unit": m.BaseUnit}
}

// addReceipts adds to what is available what the plant's purchase orders
// have due by the date the order is checked for, where the company
// counts planned receipts, and returns what it counted (nil where it
// does not). A receipt in a unit the material no longer has cannot be
// put in its base unit, so it is not counted. The caller reads the
// stock afterwards (availability), so a receipt posted meanwhile is
// counted once: ReceiptsDueBy holds what it counts.
func (e *Endpoints) addReceipts(ctx context.Context, o Order, le tenancy.Entity, p plan, s stockLeft) (*counted, error) {
	cfg, _, err := e.Settings.Document(ctx)
	if err != nil {
		return nil, fmt.Errorf("sales: availability settings of company %s: %w", le.Code, err)
	}
	if !cfg.Company(le.Code).CountsReceipts() {
		return nil, nil
	}
	c := &counted{of: map[uuid.UUID]*big.Rat{}}
	if o.DeliveryDate != nil {
		c.by = *o.DeliveryDate
	} else {
		today, err := e.today(ctx, le.Code)
		if err != nil {
			return nil, err
		}
		c.by = today.Date
	}
	rs, err := e.Receipts.ReceiptsDueBy(ctx, *o.PlantID, p.ids, c.by)
	if err != nil {
		return nil, fmt.Errorf("sales: purchase orders due by %s at plant %s: %w", c.by.Format(time.DateOnly), *o.PlantID, err)
	}
	for _, r := range rs {
		q := inBase(p.materials[r.MaterialID], money.ParseRat(r.Quantity), r.Unit)
		if q == nil {
			continue // a unit the material no longer has: not counted, so nothing is promised on it
		}
		if c.of[r.MaterialID] == nil {
			c.of[r.MaterialID] = new(big.Rat)
		}
		c.of[r.MaterialID].Add(c.of[r.MaterialID], q)
		s.left[r.MaterialID].Add(s.left[r.MaterialID], q)
	}
	return c, nil
}
