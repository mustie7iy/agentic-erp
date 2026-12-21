package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/procurement"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// salesReceipts answers the sales context's availability check, which
// does not import procurement (ADR-0082 As built V445): the plant's
// purchase orders due by a day, held for the check's transaction, in
// sales' own type.
type salesReceipts struct{}

func (salesReceipts) ReceiptsDueBy(ctx context.Context, plant uuid.UUID, ms []uuid.UUID, by time.Time) ([]sales.PlannedReceipt, error) {
	rs, err := procurement.Orders{}.ReceiptsDueBy(ctx, plant, ms, by)
	return opens(rs, func(r procurement.OnOrder) sales.PlannedReceipt {
		return sales.PlannedReceipt{MaterialID: r.MaterialID, Unit: r.Unit, Quantity: r.Quantity}
	}), err
}
