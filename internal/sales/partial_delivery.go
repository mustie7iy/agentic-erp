package sales

import (
	"fmt"
	"math/big"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Partial delivery rules (V260; ADR-0067 As built V260; SAP's partial
// delivery per item, from memory). A customer's sales data in a company
// holds one; each of its orders there takes the one it had when the order
// was created, and keeps it. Under PartialAllowed an item is delivered in
// as many deliveries as it takes, as before V260. Under PartialItem each
// item is delivered in full in one delivery, items apart: a delivery
// confirmation or an outbound delivery that takes an item takes all of
// it, none of it delivered or held before; a goods issue issues all its
// outbound delivery holds of each item at once; and a change does not
// alter the quantity of an item something of which is delivered or held.
// Each check is of the order read under its lock, so two deliveries, or
// a delivery and a change, racing are judged one after the other. An item
// that cannot be delivered in full yet (its availability check confirmed
// less, or a part of it is confirmed for a later day) waits until it can.
const (
	PartialAllowed = "allowed"
	PartialItem    = "complete_item"
)

// partialRule refuses a partial delivery rule that is not one of the two
// (422 sales.unknown_partial_delivery naming partial_delivery).
func partialRule(rule string) error {
	if rule == PartialAllowed || rule == PartialItem {
		return nil
	}
	return problem.Invalid("sales.unknown_partial_delivery", "partial_delivery",
		fmt.Sprintf("A partial delivery rule is %s or %s; %q is neither.", PartialAllowed, PartialItem, rule))
}

// whole refuses a delivery of the order that takes part of an item under
// PartialItem (422 sales.partial_delivery_not_allowed naming the item's
// items[i].quantity.value): one taking less than the item's quantity, or
// an item something of which is delivered or held by an outbound
// delivery already. A document is "A delivery" or "An outbound
// delivery", as in takeable's refusals, which found each item.
func whole(o Order, in []ItemQuantity, document string) error {
	if o.Partial == PartialAllowed {
		return nil
	}
	for i, d := range in {
		it := o.Items[d.ItemNo-1] // items are numbered from 1 in order (insertItems), and takeable found each
		if !it.wholly(money.ParseRat(d.Quantity)) {
			return problem.Invalid("sales.partial_delivery_not_allowed", fmt.Sprintf("items[%d].quantity.value", i), fmt.Sprintf(
				"Sales order %s is delivered complete_item, each item in one delivery: %s takes all %s %s of item %d at once, "+
					"none of it delivered or in an outbound delivery before (%s delivered, %s in outbound deliveries).",
				o.DocumentNumber, document, it.Quantity, it.Unit, it.ItemNo, it.Delivered, it.InDelivery))
		}
	}
	return nil
}

// wholeOpen is what an outbound delivery of what is open takes of the
// order (openItems): under PartialItem only the items it takes in full,
// so an item that cannot be delivered whole yet waits and the others go.
func wholeOpen(o Order, open []ItemQuantity) []ItemQuantity {
	if o.Partial == PartialAllowed {
		return open
	}
	var out []ItemQuantity
	for _, q := range open {
		if o.Items[q.ItemNo-1].wholly(money.ParseRat(q.Quantity)) { // items are numbered from 1 in order (insertItems)
			out = append(out, q)
		}
	}
	return out
}

// wholly reports whether taking q of the item delivers all of it at once:
// q is its quantity, and nothing of it is delivered or held by an
// outbound delivery.
func (it OrderItem) wholly(q *big.Rat) bool {
	return q.Cmp(money.ParseRat(it.Quantity)) == 0 && money.ParseRat(it.Delivered).Sign() == 0 && money.ParseRat(it.InDelivery).Sign() == 0
}

// wholeIssue refuses a goods issue that would deliver part of what its
// outbound delivery holds of an item of an order delivered PartialItem
// (409 sales.partial_delivery_not_allowed): one issuing less than it
// holds (picked short), or a partial goods issue, which leaves the rest
// held. Under the rule the delivery holds all of each item it took and no
// other delivery holds any of it (whole), so what the order item has in
// delivery is what this delivery holds.
func wholeIssue(o Order, in GoodsIssue) error {
	if o.Partial == PartialAllowed {
		return nil
	}
	for _, d := range in.Items {
		it := o.Items[d.ItemNo-1] // items are numbered from 1 in order (insertItems); a delivery's are the order's
		held := money.ParseRat(d.Held)
		if held.Cmp(money.ParseRat(d.Issued)) != 0 || held.Cmp(money.ParseRat(it.InDelivery)) != 0 {
			return problem.Conflict("sales.partial_delivery_not_allowed", fmt.Sprintf(
				"Sales order %s is delivered complete_item, each item in one delivery: outbound delivery %s issues all it holds of item %d (%s %s) at once; it issues %s of %s.",
				o.DocumentNumber, in.DeliveryNumber, it.ItemNo, it.InDelivery, it.Unit, d.Issued, d.Held))
		}
	}
	return nil
}

// wholeChange refuses a change of the quantity of an item of an order
// delivered PartialItem when something of it is delivered or held by an
// outbound delivery (422 sales.partial_delivery_not_allowed naming
// field): the rest would be a second delivery of the item.
func wholeChange(o Order, it OrderItem, quantity, field string) error {
	if o.Partial == PartialAllowed || money.ParseRat(quantity).Cmp(money.ParseRat(it.Quantity)) == 0 || it.taken() == "" {
		return nil
	}
	return problem.Invalid("sales.partial_delivery_not_allowed", field, fmt.Sprintf(
		"Sales order %s is delivered complete_item, each item in one delivery: item %d has %s, so its quantity stays %s %s.",
		o.DocumentNumber, it.ItemNo, it.taken(), it.Quantity, it.Unit))
}
