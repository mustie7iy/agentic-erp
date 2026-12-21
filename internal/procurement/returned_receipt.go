package procurement

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// A return to the supplier naming the goods receipt it gives goods back
// of (V376; ADR-0082 As built V376): a stock item's return (122) may name
// an item of a goods receipt (101) of its own order item, and its goods
// then leave the stock at what that receipt valued them at, rather than
// at what the stock holds them at now (SAP's return with reference to the
// material document, from memory). The return's reversal (123) names the
// receipt too, so the items naming a receipt item add up to what is still
// returned of it (goods_movement_item_returned_receipt, 000594), never
// more than it received. The database's guard backs what is checked
// here, which runs first under the order item's lock, as the received
// quantity's does (check_receipt).

// receiptOf is a goods receipt item as a return naming it sees it.
type receiptOf struct {
	movementType string
	order        uuid.UUID
	poItem       int32
	number       string
	document     *uuid.UUID // its material document, nil for a receipt a migration run recorded
	reversed     bool
	received     string // in the order item's unit
	returned     string // net, by the returns naming it
	line         int16  // its line in the material document: its position among the receipt's stock items
}

// readReceiptOf reads the goods receipt item id, no. The order item is
// locked (lockItems), and every return and reversal naming the receipt
// locks it too, so what is returned of it holds until this commits.
func readReceiptOf(ctx context.Context, tx pgx.Tx, id uuid.UUID, no int32) (receiptOf, bool, error) {
	var r receiptOf
	err := tx.QueryRow(ctx, `SELECT m.movement_type, i.purchase_order_id, i.po_item_no, m.document_number, m.material_document_id,
			EXISTS (SELECT FROM procurement.goods_movement v WHERE v.tenant_id = m.tenant_id AND v.reversal_of_id = m.id), trim_scale(i.quantity)::text,
			trim_scale(-coalesce((SELECT sum(j.quantity) FROM procurement.goods_movement_item j WHERE j.tenant_id = i.tenant_id
				AND j.receipt_movement_id = i.goods_movement_id AND j.receipt_item_no = i.item_no), 0))::text,
			(SELECT count(*) FROM procurement.goods_movement_item j JOIN procurement.purchase_order_item p ON p.tenant_id = j.tenant_id
				AND p.purchase_order_id = j.purchase_order_id AND p.item_no = j.po_item_no
			 WHERE j.tenant_id = i.tenant_id AND j.goods_movement_id = i.goods_movement_id AND j.item_no <= i.item_no AND p.storage_location_id IS NOT NULL)::smallint
		FROM procurement.goods_movement_item i JOIN procurement.goods_movement m ON m.tenant_id = i.tenant_id AND m.id = i.goods_movement_id
		WHERE i.goods_movement_id = $1 AND i.item_no = $2`, id, no).Scan(&r.movementType, &r.order, &r.poItem, &r.number, &r.document, &r.reversed,
		&r.received, &r.returned, &r.line)
	if errors.Is(err, pgx.ErrNoRows) {
		return receiptOf{}, false, nil
	}
	if err != nil {
		return receiptOf{}, false, fmt.Errorf("procurement: goods receipt %s item %d a return names: %w", id, no, err)
	}
	return r, true, nil
}

// returnedReceipts checks the goods receipt each item of a return names
// (items, as stored, quantities negative; itemRefused let only a stock
// item name one) and answers what inventory values each at, by the goods
// items' index, or nil when none names one. The receipt item is a goods
// receipt's (101) of the item's own order item, not reversed, that moved
// its stock (422 procurement.invalid_returned_receipt, 409
// procurement.returned_receipt_reversed), and gives back no more than it
// received, net of what earlier returns and items before it in this one
// took back (409 procurement.return_exceeds_goods_receipt).
func returnedReceipts(ctx context.Context, tx pgx.Tx, items []ReceiptItem, current []orderItem) ([]*inventory.ReturnedReceipt, error) {
	var out []*inventory.ReturnedReceipt
	taken := map[[2]any]*big.Rat{} // what items before take back of a receipt item
	for i, it := range items {
		if it.ReceiptID == nil {
			continue
		}
		field := fmt.Sprintf("items[%d].returned_receipt", i)
		r, found, err := readReceiptOf(ctx, tx, *it.ReceiptID, *it.ReceiptItemNo)
		if err != nil {
			return nil, err
		}
		if err := receiptRefused(field, it, current[i], r, found); err != nil {
			return nil, err
		}
		key := [2]any{*it.ReceiptID, *it.ReceiptItemNo}
		if taken[key] == nil {
			taken[key] = money.ParseRat(r.returned)
		}
		before := money.PlainQuantity(taken[key])
		taken[key].Sub(taken[key], money.ParseRat(it.Quantity))
		if taken[key].Cmp(money.ParseRat(r.received)) > 0 {
			return nil, problem.Conflict("procurement.return_exceeds_goods_receipt", fmt.Sprintf("Goods receipt %s item %d received %s %s, of which %s "+
				"went back before; %s more do not go back against it.", r.number, *it.ReceiptItemNo, r.received, it.Unit, before, negated(it.Quantity)))
		}
		if out == nil {
			out = make([]*inventory.ReturnedReceipt, len(items))
		}
		out[i] = &inventory.ReturnedReceipt{DocumentID: *r.document, ItemNo: r.line, Received: r.received, Returned: before}
	}
	return out, nil
}

// receiptRefused refuses a goods receipt item a return's item (field)
// names that is none (found false), not a goods receipt (101) of the
// item's own order item, one a migration run recorded without moving
// stock, or one reversed since.
func receiptRefused(field string, it ReceiptItem, oi orderItem, r receiptOf, found bool) error {
	switch {
	case !found || r.movementType != Receipt || r.order != it.PurchaseOrderID || r.poItem != it.POItemNo || r.document == nil:
		return problem.Invalid("procurement.invalid_returned_receipt", field, fmt.Sprintf("Item %d of order %s names an item of a goods receipt (101) "+
			"of the same order item that moved its stock.", it.POItemNo, oi.documentNumber))
	case r.reversed:
		return problem.Conflict("procurement.returned_receipt_reversed", "Goods receipt "+r.number+" was reversed; nothing goes back against it.")
	}
	return nil
}

// notReturned refuses the reversal (102) of a goods receipt that returns
// naming it still take goods back of (409 procurement.goods_receipt_returned,
// V376): its stock left at the receipt's value, which the reversal would
// take again; the returns' reversals (123) come first.
func notReturned(ctx context.Context, tx pgx.Tx, orig GoodsReceipt) error {
	var returned bool
	if err := tx.QueryRow(ctx, `SELECT coalesce(bool_or(n < 0), false) FROM (SELECT sum(quantity) AS n FROM procurement.goods_movement_item
		WHERE receipt_movement_id = $1 GROUP BY receipt_item_no) AS r`, orig.ID).Scan(&returned); err != nil {
		return fmt.Errorf("procurement: returns naming goods receipt %s: %w", orig.DocumentNumber, err)
	}
	if returned {
		return problem.Conflict("procurement.goods_receipt_returned", "Returns to the supplier name goods receipt "+orig.DocumentNumber+
			" and still take goods back of it; reverse them first.")
	}
	return nil
}
