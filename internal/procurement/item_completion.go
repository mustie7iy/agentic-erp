package procurement

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// SetDeliveryCompleted sets or takes off a released order item's
// delivery-completed indicator by hand (V381; ADR-0082 As built V381;
// SAP's EKPO-ELIKZ set in ME22N, from memory), at the order's version the
// caller read (ifMatch): set, nothing more of the item is expected, its
// open quantity is 0 and the planning run counts no receipt of it, as an
// item received within its under-delivery tolerance (S1e3); taken off, it
// is complete again only as its receipts make it. Receipts within the
// over-delivery tolerance and the supplier's invoices are matched as
// before, and nothing is posted. The order is read under its row lock
// (ADR-0008), released (409 procurement.invalid_status) and not an
// intercompany order (409 procurement.intercompany_delivery_completed);
// an item it does not have is not found; a setting that changes nothing is refused (409
// procurement.delivery_completed_unchanged). Each setting is a row of its
// own (migration 000599), the order's version moves, and the audit record
// and PurchaseOrderItemDeliveryCompleted are written in the request's
// transaction.
func (e *Endpoints) SetDeliveryCompleted(ctx context.Context, id uuid.UUID, itemNo int32, completed bool, ifMatch func(int32) error) (PurchaseOrder,
	error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return PurchaseOrder{}, err
	}
	o, err := loadOrder(ctx, tx, id, ifMatch, "set an item delivery completed", Released)
	if err != nil {
		return PurchaseOrder{}, err
	}
	if err := settable(o, itemNo, completed); err != nil {
		return PurchaseOrder{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO procurement.purchase_order_item_completion (tenant_id, purchase_order_id, item_no, setting_no, completed, created_by)
			SELECT $1, $2, $3, coalesce(max(setting_no), 0) + 1, $4, $5 FROM procurement.purchase_order_item_completion
			WHERE purchase_order_id = $2 AND item_no = $3`, p.TenantID, id, itemNo, completed, p.ID); err != nil {
		return PurchaseOrder{}, fmt.Errorf("procurement: set item %d of purchase order %s delivery completed: %w", itemNo, id, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE procurement.purchase_order SET version = version + 1, updated_by = $2 WHERE id = $1`, id, p.ID); err != nil {
		return PurchaseOrder{}, fmt.Errorf("procurement: set item %d of purchase order %s delivery completed: %w", itemNo, id, err)
	}
	after, err := getOrder(ctx, tx, id, false)
	if err != nil {
		return PurchaseOrder{}, err
	}
	now, _ := itemOf(after, itemNo) // the item read under the order's lock is still there
	detail := map[string]any{"item_no": itemNo, "delivery_completed_by_hand": completed, "delivery_completed": now.deliveryCompleted(),
		"open_quantity": now.openQuantity()}
	return after, e.record(ctx, "procurement.purchase_order.item_delivery_completed", "procurement.purchase_order", id, detail,
		event("purchase_order_item_delivery_completed", "purchase_order", id, orderEvent(after, map[string]any{"item_no": itemNo,
			"delivery_completed_by_hand": completed, "delivery_completed": now.deliveryCompleted(),
			"open_quantity": map[string]string{"value": now.openQuantity(), "unit": now.Unit}, "version": after.Version})))
}

// settable refuses a setting of order o's item no that it cannot take:
// an intercompany order's (its supplying plant plans the whole order as
// its demand and ships it whole, so the setting would leave its goods
// planned on both sides or in transit unplanned), an item it does not
// have, and a setting that changes nothing.
func settable(o PurchaseOrder, no int32, completed bool) error {
	if o.SupplyingPlantID != nil {
		return problem.Conflict("procurement.intercompany_delivery_completed", fmt.Sprintf(
			"Purchase order %s is an intercompany order, which its supplying plant ships whole; the indicator is not set on one (close the order before its goods issue).", o.DocumentNumber))
	}
	it, ok := itemOf(o, no)
	if !ok {
		return problem.NotFound(fmt.Sprintf("Purchase order %s has no item %d.", o.DocumentNumber, no))
	}
	if it.CompletedByHand != completed {
		return nil
	}
	state := "not delivery completed"
	if completed {
		state = "delivery completed"
	}
	return problem.Conflict("procurement.delivery_completed_unchanged", fmt.Sprintf("Item %d of purchase order %s is already %s by hand.", no,
		o.DocumentNumber, state))
}

// takeOffRemoved takes the delivery-completed setting off every removed
// item of order id that has one set (V381), so that an item an order
// change adds back under its number, a new item, is not complete by the
// removed one's setting. The order change applying it is audited.
func takeOffRemoved(ctx context.Context, tx pgx.Tx, p reqctx.Principal, id uuid.UUID) error {
	if _, err := tx.Exec(ctx, `INSERT INTO procurement.purchase_order_item_completion (tenant_id, purchase_order_id, item_no, setting_no, completed, created_by)
			SELECT i.tenant_id, i.purchase_order_id, i.item_no, (SELECT max(c.setting_no) + 1 FROM procurement.purchase_order_item_completion c
				WHERE c.tenant_id = i.tenant_id AND c.purchase_order_id = i.purchase_order_id AND c.item_no = i.item_no), false, $2
			FROM procurement.purchase_order_item i WHERE i.purchase_order_id = $1 AND i.is_removed AND `+completedByHand, id, p.ID); err != nil {
		return fmt.Errorf("procurement: take the delivery-completed settings off the removed items of purchase order %s: %w", id, err)
	}
	return nil
}

// itemOf is the order's live item numbered no.
func itemOf(o PurchaseOrder, no int32) (Item, bool) {
	for _, it := range o.Items {
		if it.No == no {
			return it, true
		}
	}
	return Item{}, false
}

// SetPurchaseOrderItemDeliveryCompleted implements POST
// /v1/purchase-orders/{id}/items/{item_no}:setDeliveryCompleted.
func (e *Endpoints) SetPurchaseOrderItemDeliveryCompleted(ctx context.Context, req *gen.DeliveryCompletedSetting,
	params gen.SetPurchaseOrderItemDeliveryCompletedParams) (gen.SetPurchaseOrderItemDeliveryCompletedRes, error) {
	o, err := e.SetDeliveryCompleted(ctx, params.ID, params.ItemNo, req.DeliveryCompleted, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	return e.orderOK(ctx, o)
}
