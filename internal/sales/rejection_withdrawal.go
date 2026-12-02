package sales

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Withdrawing the rejection of an order item's rest (T78g; ADR-0067, As
// built T78g), as SAP's VA02 clears an item's reason for rejection (from
// memory). The withdrawal is a change of the order, kept, audited and
// published as every change is (keep): the item takes back the quantity
// and the net value the rejection's change kept as its values before,
// read from that change, which is written once, so nothing drifts; the
// returned quantity is then what a raise of the item's quantity is to
// the credit check of an increase, the plant rule and the availability
// check (keep), and no rule of its own is added. The rejection stays on
// the item, marked withdrawn with the change, who, when and why.

// ItemRejectionWithdrawn is what a change did to an item whose rejection
// it withdrew (ItemChange.Kind).
const ItemRejectionWithdrawn = "rejection_withdrawn"

// RejectionWithdrawal is the withdrawal of the rejection of an item's
// rest (T78g): the change that withdrew it, who withdrew it, by id and by
// name as it was then, when and why.
type RejectionWithdrawal struct {
	InChange int32     `json:"in_change"`
	At       time.Time `json:"at"`
	By       uuid.UUID `json:"by"`
	ByName   string    `json:"by_name"`
	Reason   string    `json:"reason"`
}

func init() {
	// The handler reads the figures from the rejection's change under the
	// order's row lock; the rule is the database's and answers alike.
	problem.RegisterConstraint("sales_order_item_rejection_withdrawn_figures", func() *problem.Problem {
		return problem.Conflict("sales.order_item_changed_since_rejection",
			"The sales order's item no longer holds what the rejection of its rest left it, so the rejection is not withdrawn.")
	})
}

// WithdrawRejection withdraws the rejection of the rest of the order's
// item n (T78g) with a reason (not white space), at the version the
// caller read: the order is read under its row lock (ADR-0008) and a
// cancelled one refused (409 sales.invalid_status, changeableOrder); the
// item must be one whose rejection stands (withdrawable). It takes back
// the quantity and the net value the rejection's change kept as before
// (rejectionOf, withdrawnItem), and the change is kept as every change
// (keep) under sales.sales_order.withdraw_item_rejection.
func (e *Endpoints) WithdrawRejection(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, n int32, reason string) (Order, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Order{}, err
	}
	if err := problem.RequireText("reason", reason); err != nil {
		return Order{}, fmt.Errorf("sales: reason of a rejection's withdrawal: %w", err)
	}
	o, err := changeableOrder(ctx, tx, id, ifMatch, "a cancelled order is not changed.")
	if err != nil {
		return Order{}, err
	}
	it, err := withdrawable(o, n)
	if err != nil {
		return Order{}, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, o.LegalEntityID) // a stored order's legal entity exists
	if err != nil {
		return Order{}, fmt.Errorf("sales: company of sales order %s: %w", id, err)
	}
	rejection, err := rejectionOf(ctx, tx, o, it)
	if err != nil {
		return Order{}, err
	}
	people, err := e.People.PersonNames(ctx, []uuid.UUID{p.ID})
	if err != nil {
		return Order{}, fmt.Errorf("sales: name of the person withdrawing a rejection of sales order %s: %w", id, err)
	}
	w := RejectionWithdrawal{InChange: o.Changes + 1, At: clock.Now(e.Now), By: p.ID, ByName: people[p.ID], Reason: reason}
	c := changed{items: slices.Clone(o.Items), delivery: o.DeliveryDate, term: o.PaymentTermCode}
	var change ItemChange
	c.items[it.ItemNo-1], change = withdrawnItem(it, rejection, w) // items are numbered from 1 in order (insertItems), and added after the highest (T78e)
	c.changes = []ItemChange{change}
	if err := e.valued(ctx, tx, o, le, &c); err != nil {
		return Order{}, err
	}
	return e.keep(ctx, tx, p, o, le, c, &reason, "sales.sales_order.withdraw_item_rejection")
}

// withdrawable is the order's item n whose rejection a request withdraws,
// refusing, naming item_no, one that is unknown (422
// sales.unknown_order_item), removed (sales.order_item_removed), whose
// rejection is withdrawn already (sales.order_item_rejection_withdrawn) or
// whose rest is not rejected (sales.order_item_not_rejected).
func withdrawable(o Order, n int32) (OrderItem, error) {
	at := slices.IndexFunc(o.Items, func(it OrderItem) bool { return it.ItemNo == n })
	if at < 0 {
		return OrderItem{}, problem.Invalid("sales.unknown_order_item", "item_no", fmt.Sprintf("Sales order %s has no item %d.", o.DocumentNumber, n))
	}
	it := o.Items[at]
	switch {
	case it.RemovedInChange != nil:
		return OrderItem{}, itemRemoved("item_no", o, it)
	case it.RejectionWithdrawal != nil:
		return OrderItem{}, rejectionWithdrawn("item_no", o, it)
	case it.RejectedInChange == nil:
		return OrderItem{}, problem.Invalid("sales.order_item_not_rejected", "item_no", fmt.Sprintf(
			"The rest of item %d of sales order %s is not rejected, so there is no rejection to withdraw.", n, o.DocumentNumber))
	}
	return it, nil
}

// rejectionWithdrawn refuses a withdrawal or a rejection of an item whose
// rejection is withdrawn, naming the field that names it (422
// sales.order_item_rejection_withdrawn): a rejection and its withdrawal
// stay as they were made.
func rejectionWithdrawn(field string, o Order, it OrderItem) *problem.Problem {
	return problem.Invalid("sales.order_item_rejection_withdrawn", field, fmt.Sprintf(
		"The rejection of the rest of item %d of sales order %s was withdrawn in change %d; a rejection is withdrawn once, and the rest is not rejected again.",
		it.ItemNo, o.DocumentNumber, it.RejectionWithdrawal.InChange))
}

// rejectionOf is the entry the change that rejected the item's rest kept
// of it (T78f): its quantity and net value before and after, which the
// change, written once, keeps as they were (sales_order_change_immutable).
// The order is read under its row lock.
func rejectionOf(ctx context.Context, tx pgx.Tx, o Order, it OrderItem) (ItemChange, error) {
	var entry ItemChange
	if err := tx.QueryRow(ctx, `SELECT e FROM sales.sales_order_change c CROSS JOIN LATERAL jsonb_array_elements(c.items) e
		WHERE c.sales_order_id = $1 AND c.change_no = $2 AND e->>'change' = $3 AND (e->>'item_no')::int = $4`,
		o.ID, *it.RejectedInChange, ItemRejected, it.ItemNo).Scan(&entry); err != nil {
		return ItemChange{}, fmt.Errorf("sales: the rejection of item %d of sales order %s in change %d: %w", it.ItemNo, o.ID, *it.RejectedInChange, err)
	}
	return entry, nil
}

// withdrawnItem is the item with its rejection withdrawn by w, and that
// change: its quantity and net value those the rejection's entry kept as
// before, its price, which a rejection keeps, as it is.
func withdrawnItem(it OrderItem, rejection ItemChange, w RejectionWithdrawal) (OrderItem, ItemChange) {
	after := it
	after.Quantity, after.Net, after.RejectionWithdrawal = rejection.QuantityBefore, rejection.NetBefore, &w
	return after, ItemChange{ItemNo: it.ItemNo, Kind: ItemRejectionWithdrawn, Unit: it.Unit, QuantityBefore: it.Quantity, QuantityAfter: after.Quantity,
		UnitPriceBefore: it.UnitPrice, UnitPriceAfter: it.UnitPrice, PriceUnitBefore: it.PriceUnit, PriceUnitAfter: it.PriceUnit, NetBefore: it.Net,
		NetAfter: after.Net}
}

// writeWithdrawn writes the items whose rejection the change withdraws:
// their quantity and net value back and the withdrawal. It runs after the
// change is kept: the items' rule finds it
// (sales_order_item_rejection_withdrawn_kept) and checks the figures
// against the rejection's change (sales_order_item_rejection_withdrawn_figures).
func writeWithdrawn(ctx context.Context, tx pgx.Tx, o Order, c changed) error {
	for _, ch := range c.changes {
		if ch.Kind != ItemRejectionWithdrawn {
			continue
		}
		it := c.items[ch.ItemNo-1]
		w := it.RejectionWithdrawal
		if _, err := tx.Exec(ctx, `UPDATE sales.sales_order_item SET quantity = $3::numeric, net_amount = $4, rejection_withdrawn_in_change = $5,
				rejection_withdrawn_at = $6, rejection_withdrawn_by = $7, rejection_withdrawn_by_name = $8, rejection_withdrawal_reason = $9
			WHERE sales_order_id = $1 AND item_no = $2`, o.ID, it.ItemNo, it.Quantity, it.Net, w.InChange, w.At, w.By, w.ByName, w.Reason); err != nil {
			return fmt.Errorf("sales: withdraw the rejection of item %d of sales order %s: %w", it.ItemNo, o.ID, err)
		}
	}
	return nil
}

// withdrawnDetail is the audit detail of the rejections a change
// withdrew, nil for none: each item with the change that rejected its
// rest, the reason and the rest it takes back.
func withdrawnDetail(c changed) []map[string]any {
	var out []map[string]any
	for _, ch := range c.changes {
		if ch.Kind == ItemRejectionWithdrawn {
			it := c.items[ch.ItemNo-1]
			out = append(out, map[string]any{"item_no": ch.ItemNo, "rejected_in_change": *it.RejectedInChange, "reason_code": *it.RejectionReasonCode,
				"unit": ch.Unit, "rejected_quantity": *it.RejectedQuantity})
		}
	}
	return out
}
