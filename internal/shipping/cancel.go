package shipping

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// Cancelling a delivery (S2b7; ADR-0083 As built S2b7; SAP's delivery
// deleted before its goods issue, or after the goods issue's reversal,
// from memory, for the specialist): a delivery of which nothing stands
// issued, no goods issue and every partial goods issue (S2b5) reversed,
// is cancelled with a reason and kept, for its audit trail and document
// flow. Nothing is posted and no stock moves; what it held goes back to
// the order, as closing short (S2b6) gives back what is not issued, so
// the order's items are open for another delivery. Picking reserves
// nothing (pick.go), so nothing is released; the picked quantities stay
// as recorded.

// Cancel cancels a delivery, once, with a reason (422
// request.validation_failed when it is white space alone): the delivery
// read under its row lock (ADR-0008) at the version the caller read,
// while it is created (409 shipping.goods_issued,
// shipping.goods_issue_reversed, shipping.closed_short,
// shipping.cancelled: open), with no partial goods issue not reversed
// (409 shipping.partly_issued, unissued). Sales then gives back what it
// holds of each order item under the order's lock (CancelDelivery), so
// that is open on the order again. The delivery is cancelled on the
// company's date today with the reason; its version moves, and its audit
// record and OutboundDeliveryChanged are written in the request's
// transaction. Locks are taken delivery, then order, as closing short
// takes them.
func (e *Endpoints) Cancel(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (Delivery, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Delivery{}, err
	}
	if err := problem.RequireText("reason", reason); err != nil {
		return Delivery{}, fmt.Errorf("shipping: reason of a cancellation: %w", err)
	}
	d, err := open(ctx, tx, id, ifMatch)
	if err != nil {
		return Delivery{}, err
	}
	if err := unissued(d); err != nil {
		return Delivery{}, err
	}
	_, today, err := e.today(ctx, d)
	if err != nil {
		return Delivery{}, err
	}
	back := heldBack(d)
	if err := e.Shipments.CancelDelivery(ctx, sales.DeliveryCancellation{OrderID: d.OrderID, DeliveryID: d.ID, DeliveryNumber: d.Number,
		PlantID: d.PlantID, Items: back}); err != nil {
		return Delivery{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE shipping.outbound_delivery SET status = $2, cancelled_date = $3, cancellation_reason = $4, version = version + 1,
			updated_by = $5 WHERE id = $1`, d.ID, Cancelled, today.Format(time.DateOnly), reason, p.ID); err != nil {
		return Delivery{}, fmt.Errorf("shipping: cancel outbound delivery %s: %w", d.Number, err)
	}
	after, err := load(ctx, tx, d.ID, false)
	if err != nil {
		return Delivery{}, err
	}
	return after, e.record(ctx, "shipping.outbound_delivery.cancel", after, map[string]any{"reason": reason, "returned_to_order": returned(back)})
}

// unissued refuses cancelling a delivery a partial goods issue not
// reversed issued something of (409 shipping.partly_issued, naming the
// first): that stands issued, and its quantity is delivered on the order.
func unissued(d Delivery) error {
	for _, pi := range d.PartialIssues {
		if pi.Reversal == nil {
			return problem.Conflict("shipping.partly_issued", fmt.Sprintf("Partial goods issue %d of outbound delivery %s (%s) is not reversed; a "+
				"delivery is cancelled while nothing of it stands issued: its partial goods issues are reversed first "+
				"(reverseOutboundDeliveryPartialGoodsIssue), or it is closed short at what was issued (closeOutboundDeliveryShort).", pi.No, d.Number,
				pi.MaterialDocumentNumber))
		}
	}
	return nil
}

// returned is what went back to the order, as the audit record names it.
func returned(back []sales.ItemQuantity) []map[string]any {
	out := make([]map[string]any, len(back))
	for i, it := range back {
		out[i] = map[string]any{"order_item_no": it.ItemNo, "quantity": map[string]string{"value": it.Quantity, "unit": it.Unit}}
	}
	return out
}

// cancelled refuses a change of a cancelled delivery (409
// shipping.cancelled): it changes no more but for its shipment.
func cancelled(d Delivery) error {
	return problem.Conflict("shipping.cancelled", "Outbound delivery "+d.Number+" was cancelled on "+d.CancelledDate.Format(time.DateOnly)+
		"; it changes no more.")
}
