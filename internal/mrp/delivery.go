package mrp

import (
	"math/big"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// Dating a proposal back by a planned delivery time (S2l2; ADR-0084 As
// built S2l2): a material whose plant data names a planned delivery time
// at the run's plant (materials' Plant.PlannedDeliveryDays, SAP MARC's
// PLIFZ, from memory) has each lot the run proposes of it dated back from
// the day it is needed by that many calendar days, the day it must be
// ordered by; never before the run's day, so a lot whose day is nearer
// than the delivery time is to be ordered on the run's day and counts as
// late (Line.ProposedLate), as receipts due after the demand do
// (Line.ReceiptsLate). The run has no factory calendar, so the days are
// calendar days, as a period's are (period.go). The requisition is still
// needed by the lot's day and is of the same lots: only its dating is
// added. The replenishment lead time of a material's planning data (S2j2,
// leadtime.go) is the availability check's, not read here.

// dateBack dates the line's lots back by the planned delivery time in
// days (nil: none, the line as before) from the run's day: the line
// keeps the days, its first lot's order-by day (the requisition's, which
// is needed by its first lot's day), each period lot's own, and what of
// the lots is late, rounded down to a quantity's decimals as receipts
// due late are, so it is never more than was proposed.
func (l *Line) dateBack(lots []lot, days *int32, day time.Time) {
	if days == nil {
		return
	}
	d := *days
	l.PlannedDeliveryDays = &d
	late := new(big.Rat)
	for i, x := range lots {
		by := x.due.AddDate(0, 0, -int(d))
		if by.Before(day) {
			by = day
			late.Add(late, x.quantity)
		}
		if i == 0 {
			l.OrderBy = &by
		}
		if i < len(l.Schedule) { // a period procedure's lot, in the order of the line's schedule
			l.Schedule[i].OrderBy = &by
		}
	}
	if late = money.FloorQuantity(late); late.Sign() > 0 {
		q := money.PlainQuantity(late)
		l.ProposedLate = &q
	}
}
