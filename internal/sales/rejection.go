package sales

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Rejecting an order item's undelivered rest (T78f; ADR-0067, As built
// T78f), as SAP's VA02 sets an item's reason for rejection (VBAP-ABGRU,
// from memory). A change of an order names the items whose rest it
// rejects, each with a reason of the configuration
// (sales.rejection_reasons). The item keeps what is delivered as its
// quantity and the value of that as its net value (valueOf, the value a
// billing document gives a delivered quantity), and records the rest it
// took off, the reason with its description as it was then, and the
// change. Every reader of an item's quantity
// and value then reads what stays ordered, as it reads an item whose
// quantity a change lowered: what is open for delivery and billing, the
// customer's credit exposure and the liquidity forecast (openOrdersOf),
// the availability check, which a quantity change cuts to the new
// quantity (quantityChanged), MRP's demand and the revenue contract,
// which follows the item's net value. No rule of its own is added there.

// ItemRejected is what a change did to an item whose rest it rejected
// (ItemChange.Kind).
const ItemRejected = "rejected"

// ItemRejectionInput is the rejection of an item's undelivered rest as a
// client sends it: the item and the code of its reason.
type ItemRejectionInput struct {
	ItemNo     int32
	ReasonCode string
}

// salesSettings are the active configuration's sales settings: the
// rejection reasons a rejection names (T78f) and the delivery blocks an
// order is blocked with (V259).
func (e *Endpoints) salesSettings(ctx context.Context) (config.Sales, error) {
	cfg, _, err := e.Settings.Document(ctx)
	if err != nil {
		return config.Sales{}, fmt.Errorf("sales: sales settings: %w", err)
	}
	return cfg.Sales, nil
}

// rejectItems rejects the undelivered rest of the items the request names
// (T78f) in items, the order's items as the change leaves them, returning
// them and the changes with each rejection added, by item number. An item
// is named once, not also changed or removed (422 sales.item_repeated
// naming rejected_items[i].item_no), and is an item of the order
// (sales.unknown_order_item) that is not removed (sales.order_item_removed)
// nor rejected already (sales.order_item_rejected), with a rest to reject
// (rejectable; sales.order_item_not_rejectable) and a configured reason
// (sales.unknown_rejection_reason naming rejected_items[i].reason_code).
func (e *Endpoints) rejectItems(ctx context.Context, o Order, items []OrderItem, changes []ItemChange, in OrderChangeInput) ([]OrderItem, []ItemChange, error) {
	if len(in.Rejected) == 0 {
		return items, changes, nil
	}
	reasons, err := e.salesSettings(ctx)
	if err != nil {
		return nil, nil, err
	}
	named := namedItems(in, true)
	items = slices.Clone(items) // a change of nothing else hands over the order's own items
	no := o.Changes + 1
	for i, r := range in.Rejected {
		field := fmt.Sprintf("rejected_items[%d]", i)
		it, err := toReject(o, r.ItemNo, field+".item_no", named)
		if err != nil {
			return nil, nil, err
		}
		reason, ok := reasons.RejectionReason(r.ReasonCode)
		if !ok {
			return nil, nil, problem.Invalid("sales.unknown_rejection_reason", field+".reason_code", r.ReasonCode+
				" is not a rejection reason (sales.rejection_reasons of the configuration).")
		}
		named[r.ItemNo] = true
		rejected, change := it.rejected(reason, no)
		items[it.ItemNo-1] = rejected // items are numbered from 1 in order (insertItems), and added after the highest (T78e)
		changes = append(changes, change)
	}
	slices.SortFunc(changes, func(a, b ItemChange) int { return cmp.Compare(a.ItemNo, b.ItemNo) }) // kept by item number, as the contract says
	return items, changes, nil
}

// toReject is the order's item n whose rest a request rejects, refusing,
// naming field, one that is unknown, named before in the request,
// removed, rejected already, whose rejection is withdrawn (T78g: a
// rejection and its withdrawal stay as they were made, so the rest is
// not rejected again) or without a rest to reject.
func toReject(o Order, n int32, field string, named map[int32]bool) (OrderItem, error) {
	at := slices.IndexFunc(o.Items, func(it OrderItem) bool { return it.ItemNo == n })
	switch {
	case at < 0:
		return OrderItem{}, problem.Invalid("sales.unknown_order_item", field, fmt.Sprintf("Sales order %s has no item %d.", o.DocumentNumber, n))
	case named[n]:
		return OrderItem{}, problem.Invalid("sales.item_repeated", field, fmt.Sprintf("A change names an item once; item %d is named more than once.", n))
	}
	it := o.Items[at]
	switch {
	case it.RemovedInChange != nil:
		return OrderItem{}, itemRemoved(field, o, it)
	case it.RejectionWithdrawal != nil:
		return OrderItem{}, rejectionWithdrawn(field, o, it)
	case it.RejectedInChange != nil:
		return OrderItem{}, itemRejected(field, o, it)
	}
	if why := it.rejectable(); why != "" {
		return OrderItem{}, problem.Invalid("sales.order_item_not_rejectable", field, fmt.Sprintf("Item %d of sales order %s %s.", n, o.DocumentNumber, why))
	}
	return it, nil
}

// rejectionStands reports whether the item's rest is rejected and the
// rejection not withdrawn (T78g): such an item changes no more.
func (it OrderItem) rejectionStands() bool {
	return it.RejectedInChange != nil && it.RejectionWithdrawal == nil
}

// itemRejected refuses something asked of an item whose rest is
// rejected, naming the field that names it (422 sales.order_item_rejected).
func itemRejected(field string, o Order, it OrderItem) *problem.Problem {
	return problem.Invalid("sales.order_item_rejected", field, fmt.Sprintf(
		"The rest of item %d of sales order %s was rejected in change %d; it changes no more and is not delivered beyond its %s %s.",
		it.ItemNo, o.DocumentNumber, *it.RejectedInChange, it.Quantity, it.Unit))
}

// rejectable words why the item's rest cannot be rejected, "" when it
// can: no more of it is billed than is delivered, which only an item
// billed as ordered can have (V287), since the item would keep less than
// is billed; something of it is delivered (an item with nothing delivered is
// removed instead, T78e), nothing is in an outbound delivery, whose goods
// issue would deliver more than the item then keeps, something is still
// open, and what is delivered is worth at least a minor unit, as an item's
// net value is.
func (it OrderItem) rejectable() string {
	delivered := money.ParseRat(it.Delivered)
	switch {
	case money.ParseRat(it.Billed).Cmp(delivered) > 0:
		return fmt.Sprintf("is billed as ordered and has %s %s billed, more than is delivered; cancel its billing documents first", it.Billed, it.Unit)
	case delivered.Sign() == 0:
		return "has nothing delivered; remove it instead (removed_items)"
	case money.ParseRat(it.InDelivery).Sign() != 0:
		return fmt.Sprintf("has %s %s in outbound deliveries; post their goods issue, close them short or cancel them first", it.InDelivery, it.Unit)
	case delivered.Cmp(money.ParseRat(it.Quantity)) >= 0:
		return "is delivered in full; nothing of it is open"
	case it.valueOf(delivered) == 0:
		return fmt.Sprintf("has %s %s delivered, worth less than a minor unit of its net value; it cannot keep that alone", it.Delivered, it.Unit)
	}
	return ""
}

// rejected is the item with its rest rejected for the reason in change
// no, and that change: it keeps what is delivered as its quantity, the
// value of that (valueOf) as its net value and each condition's share of
// it (keptConditions), at its price, and the reason's code and description
// as they are now. The change keeps the conditions as they were priced,
// which a withdrawal gives back (withdrawnItem).
func (it OrderItem) rejected(reason config.RejectionReason, no int32) (OrderItem, ItemChange) {
	delivered := money.ParseRat(it.Delivered)
	rest := money.PlainQuantity(new(big.Rat).Sub(money.ParseRat(it.Quantity), delivered))
	after := it
	after.Quantity, after.Net, after.Conditions = it.Delivered, it.valueOf(delivered), it.keptConditions(delivered)
	after.RejectedInChange, after.RejectedQuantity, after.RejectionReasonCode, after.RejectionReason = &no, &rest, &reason.Code, &reason.Description
	ch := changedRecord(it.Item, after.Item)
	ch.Kind, ch.ReasonCode, ch.ReasonText, ch.ConditionsBefore = ItemRejected, reason.Code, reason.Description, it.Conditions
	return after, ch
}

// keptConditions is what of the item's conditions q of its quantity keeps:
// each condition's amount × q ÷ its quantity, the shares rounded together
// by largest remainder (money.Allocate), so they add up to valueOf(q), the
// share of the net value they add up to, to the minor unit (ADR-0067, As
// built, the rejected rest's conditions). Rates (a unit price, a percent,
// a fixed amount, a scale's level) stay as priced: they say how the item
// was priced, not what it keeps. An item without conditions keeps none.
func (it OrderItem) keptConditions(q *big.Rat) []Condition {
	if len(it.Conditions) == 0 {
		return it.Conditions
	}
	whole := money.ParseRat(it.Quantity)
	exact := make([]*big.Rat, len(it.Conditions))
	for i, c := range it.Conditions {
		exact[i] = new(big.Rat).Quo(new(big.Rat).Mul(new(big.Rat).SetInt64(int64(c.Amount)), q), whole)
	}
	// q is less than the quantity (rejectable), so each share lies between
	// nothing and its condition's amount, and their sum is a share of the
	// net value: in range.
	amounts, _ := money.Allocate(exact)
	out := slices.Clone(it.Conditions)
	for i := range out {
		out[i].Amount = amounts[i]
	}
	return out
}

// writeRejected writes the items whose rest the change rejects (number
// no): what each keeps, the rest, its reason and the change. It runs
// after the change is kept: the items' rule finds it
// (sales_order_item_rejected_kept).
func writeRejected(ctx context.Context, tx pgx.Tx, o Order, c changed, no int32) error {
	var nos []int32
	var quantities, rests, codes, texts []string
	var nets []money.Minor
	var conditions [][]Condition
	for _, ch := range c.changes {
		if ch.Kind == ItemRejected {
			it := c.items[ch.ItemNo-1]
			nos, quantities, nets, conditions = append(nos, ch.ItemNo), append(quantities, it.Quantity), append(nets, it.Net), append(conditions, conditionsOf(it.Item))
			rests, codes, texts = append(rests, *it.RejectedQuantity), append(codes, ch.ReasonCode), append(texts, ch.ReasonText)
		}
	}
	if len(nos) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE sales.sales_order_item t SET quantity = x.q::numeric, net_amount = x.na, rejected_quantity = x.r::numeric,
			rejection_reason_code = x.code, rejection_reason = x.text, rejected_in_change = $2, conditions = $9::jsonb -> (x.ord::int - 1)
		FROM unnest($3::int[], $4::text[], $5::bigint[], $6::text[], $7::text[], $8::text[]) WITH ORDINALITY AS x(n, q, na, r, code, text, ord)
		WHERE t.sales_order_id = $1 AND t.item_no = x.n`, o.ID, no, nos, quantities, nets, rests, codes, texts, conditions); err != nil {
		return fmt.Errorf("sales: reject the rest of items of sales order %s: %w", o.ID, err)
	}
	return nil
}

// rejectedDetail is the audit detail of the rejections a change made,
// nil for none.
func rejectedDetail(c changed) []map[string]any {
	var out []map[string]any
	for _, ch := range c.changes {
		if ch.Kind == ItemRejected {
			out = append(out, map[string]any{"item_no": ch.ItemNo, "reason_code": ch.ReasonCode, "unit": ch.Unit,
				"rejected_quantity": *c.items[ch.ItemNo-1].RejectedQuantity})
		}
	}
	return out
}

// Complete reports whether the order is complete (T78f): confirmed, and
// each item that stands delivered as far as it is ordered, its rest
// rejected or none, so nothing more of it is delivered.
func (o Order) Complete() bool {
	if o.Status != Confirmed {
		return false
	}
	for _, it := range o.Standing() {
		if money.ParseRat(it.Delivered).Cmp(money.ParseRat(it.Quantity)) != 0 {
			return false
		}
	}
	return true
}
