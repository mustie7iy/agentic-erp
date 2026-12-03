package shipping

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// Closing a delivery short (S2b6; ADR-0083 As built S2b6; SAP's delivery
// quantity reduced to what was picked and issued, VL02N, from memory, for
// the specialist): a delivery its partial goods issues (S2b5) issued in
// part, whose rest will not be picked, is closed at what they issued
// without a goods issue of its own. Nothing is posted and no stock moves;
// what it still holds goes back to the order, as its goods issue gives
// back what is not picked (S2b1), so the order's items are open for
// another delivery. A delivery nothing was issued of is not closed short.
//
// From S2b8 (ADR-0083 As built S2b8) closing short names why: a reason of
// the tenant's configuration (shipping.shortfall_reasons, kept as sales'
// rejection reasons are) and an optional note, kept as a cancellation's
// reason is (S2b7). A tenant that configures none closes short as before.

// ShortfallInput is why a delivery is closed short, as a client sends it
// (S2b8): the code of a configured reason, "" for none, and a note, nil
// for none.
type ShortfallInput struct {
	ReasonCode string
	Note       *string
}

// Shortfall is why a delivery was closed short (S2b8): the reason's code
// and its description as the configuration gave them then, and the note;
// each nil when not given.
type Shortfall struct {
	ReasonCode *string
	Reason     *string
	Note       *string
}

// CloseShort closes a delivery short, once: the delivery read under its
// row lock (ADR-0008) at the version the caller read, while it is created
// (409 shipping.goods_issued, shipping.goods_issue_reversed,
// shipping.closed_short: open), with something issued by a partial goods
// issue not reversed and nothing picked that its partial goods issues did
// not take (shortClosable). Sales then gives back what it holds of each
// order item under the order's lock (CloseShort), so that is open on the
// order again. The delivery is closed_short on the company's date today;
// its version moves, and its audit record and OutboundDeliveryChanged are
// written in the request's transaction. Locks are taken delivery, then
// order, as the goods issue takes them. The shortfall's reason and note
// (shortfall, S2b8) are checked first; the delivery keeps them, its audit
// record names them and the order's names the reason, and its event
// carries the reason's code alone.
func (e *Endpoints) CloseShort(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, in ShortfallInput) (Delivery, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Delivery{}, err
	}
	why, err := e.shortfall(ctx, in)
	if err != nil {
		return Delivery{}, err
	}
	d, err := open(ctx, tx, id, ifMatch)
	if err != nil {
		return Delivery{}, err
	}
	if err := shortClosable(d); err != nil {
		return Delivery{}, err
	}
	_, today, err := e.today(ctx, d)
	if err != nil {
		return Delivery{}, err
	}
	back := heldBack(d)
	if err := e.Shipments.CloseShort(ctx, sales.ShortClosure{OrderID: d.OrderID, DeliveryID: d.ID, DeliveryNumber: d.Number, PlantID: d.PlantID,
		Items: back, ShortfallReasonCode: why.ReasonCode, ShortfallReason: why.Reason}); err != nil {
		return Delivery{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE shipping.outbound_delivery SET status = $2, closed_short_date = $3, shortfall_reason_code = $4,
			shortfall_reason = $5, shortfall_note = $6, version = version + 1, updated_by = $7
		WHERE id = $1`, d.ID, ClosedShort, today.Format(time.DateOnly), why.ReasonCode, why.Reason, why.Note, p.ID); err != nil {
		return Delivery{}, fmt.Errorf("shipping: close outbound delivery %s short: %w", d.Number, err)
	}
	after, err := load(ctx, tx, d.ID, false)
	if err != nil {
		return Delivery{}, err
	}
	return after, e.record(ctx, "shipping.outbound_delivery.close_short", after, map[string]any{"returned_to_order": returned(back),
		"shortfall_reason_code": why.ReasonCode, "shortfall_reason": why.Reason, "shortfall_note": why.Note})
}

// shortfall is why a delivery is closed short, from what the client
// named (S2b8): the reason of the active configuration's
// shipping.shortfall_reasons with its description as it is now, and the
// note. A tenant that configures none closes short without a reason, as
// before S2b8, so any code names none of them; once it configures any, a
// reason is required. Refused: no reason where one is required (422
// shipping.shortfall_reason_required), a code that is none of them
// (shipping.unknown_shortfall_reason) or a retired one
// (shipping.shortfall_reason_retired), each naming reason_code, and a note
// of white space alone (request.validation_failed naming note).
func (e *Endpoints) shortfall(ctx context.Context, in ShortfallInput) (Shortfall, error) {
	if in.Note != nil {
		if err := problem.RequireText("note", *in.Note); err != nil {
			return Shortfall{}, fmt.Errorf("shipping: note of a shortfall: %w", err)
		}
	}
	cfg, _, err := e.Settings.Document(ctx)
	if err != nil {
		return Shortfall{}, fmt.Errorf("shipping: shortfall reasons: %w", err)
	}
	reasons := cfg.Shipping
	if in.ReasonCode == "" {
		if len(reasons.ShortfallReasons) > 0 {
			return Shortfall{}, problem.Invalid("shipping.shortfall_reason_required", "reason_code",
				"A delivery is closed short with a reason of the configuration's shipping.shortfall_reasons.")
		}
		return Shortfall{Note: in.Note}, nil
	}
	r, ok := reasons.ShortfallReason(in.ReasonCode)
	switch {
	case !ok:
		return Shortfall{}, problem.Invalid("shipping.unknown_shortfall_reason", "reason_code", in.ReasonCode+
			" is not a shortfall reason (shipping.shortfall_reasons of the configuration).")
	case r.Retired():
		return Shortfall{}, problem.Invalid("shipping.shortfall_reason_retired", "reason_code", in.ReasonCode+
			" is a retired shortfall reason (active: false in shipping.shortfall_reasons); a delivery is closed short with an active one.")
	}
	return Shortfall{ReasonCode: &r.Code, Reason: &r.Description, Note: in.Note}, nil
}

// shortClosable refuses closing short a delivery nothing is issued of by
// a partial goods issue not reversed (409 shipping.nothing_issued: it
// holds its quantities until its goods issue), and one with something
// picked that its partial goods issues did not take (409
// shipping.picked_not_issued, naming the first such item: its goods issue
// issues that, or it is picked down to what was issued first).
func shortClosable(d Delivery) error {
	issued := false
	for _, pi := range d.PartialIssues {
		issued = issued || pi.Reversal == nil
	}
	if !issued {
		return problem.Conflict("shipping.nothing_issued", "Outbound delivery "+d.Number+" has nothing issued by a partial goods issue not "+
			"reversed; only a delivery issued in part is closed short, at what was issued.")
	}
	for _, it := range d.Items {
		if left := it.unissued(); left.Sign() > 0 {
			return problem.Conflict("shipping.picked_not_issued", fmt.Sprintf("Item %d of outbound delivery %s has %s %s picked and not issued; its "+
				"goods issue (postOutboundDeliveryGoodsIssue) issues it, or it is picked down to what was issued (pickOutboundDelivery) before the "+
				"delivery is closed short.", it.ItemNo, d.Number, money.PlainQuantity(left), it.Unit))
		}
	}
	return nil
}

// heldBack is what the delivery still holds of each order item, in the
// item's unit, which goes back to the order: each item's quantity less
// what its partial goods issues took, items holding nothing left out (an
// assignment is never of zero).
func heldBack(d Delivery) []sales.ItemQuantity {
	var out []sales.ItemQuantity
	for _, it := range d.Items {
		if q := it.holds(); q.Sign() > 0 {
			out = append(out, sales.ItemQuantity{ItemNo: it.OrderItemNo, Quantity: money.PlainQuantity(q), Unit: it.Unit})
		}
	}
	return out
}

// closedShort refuses a change of a delivery closed short (409
// shipping.closed_short): it changes no more but for its shipment, its
// partial goods issues' reversals and its proof of delivery.
func closedShort(d Delivery) error {
	return problem.Conflict("shipping.closed_short", "Outbound delivery "+d.Number+" was closed short on "+d.ClosedShortDate.Format(time.DateOnly)+
		" at what its partial goods issues issued; it changes no more.")
}
