package procurement

import (
	"math/big"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// A purchase order item's delivery tolerances (S1e3; ADR-0082 As built
// S1e3; SAP's UEBTO and UNTTO, from memory), each a percentage of its
// ordered quantity: the over-delivery tolerance bounds what its receipts
// take in (receivedWithin), and received to within the under-delivery
// tolerance the item is delivered completely, so nothing of it is open.
// Neither values anything: a receipt is valued as any receipt is.

// tolerance is an order item's delivery tolerance in percent as given,
// a decimal from 0 to 100 with at most the six decimals its column keeps
// (422 procurement.invalid_tolerance on field otherwise, rather than
// rounding it unseen), or the company's def when it gives none.
func tolerance(pct *string, def, field string) (string, error) {
	if pct == nil {
		return def, nil
	}
	r := money.ParseRat(*pct)
	if r == nil || r.Sign() < 0 || r.Cmp(big.NewRat(100, 1)) > 0 || !new(big.Rat).Mul(r, big.NewRat(1_000_000, 1)).IsInt() {
		return "", problem.Invalid("procurement.invalid_tolerance", field, "a percentage from 0 to 100 with at most 6 decimals")
	}
	return *pct, nil
}

// deliveryCompleted reports whether an order item is delivered
// completely: something of it is received, and at least its ordered
// quantity less its under-delivery tolerance. It is read from what was
// received, never stored, so a reversal or a return that takes the item
// below opens it again. An item with a value that does not parse is not
// complete; an item without an under-delivery tolerance (none recorded)
// is complete once its ordered quantity is received. An item a buyer
// set delivery completed by hand is complete whatever was received
// (V381).
func (it Item) deliveryCompleted() bool {
	if it.CompletedByHand {
		return true
	}
	ordered, received := money.ParseRat(it.Quantity), money.ParseRat(it.Received)
	under := money.ParseRat(it.UnderDelivery)
	if it.UnderDelivery == "" {
		under = new(big.Rat)
	}
	if ordered == nil || received == nil || under == nil || received.Sign() <= 0 {
		return false
	}
	share := new(big.Rat).Sub(big.NewRat(1, 1), new(big.Rat).Quo(under, big.NewRat(100, 1)))
	return received.Cmp(new(big.Rat).Mul(ordered, share)) >= 0
}

// openQuantity is what of an order item is still expected: none once it
// is delivered completely, else its ordered quantity less what was
// received, a plain decimal in its unit. An item whose values do not
// parse reads its ordered quantity as open.
func (it Item) openQuantity() string {
	if it.deliveryCompleted() {
		return "0"
	}
	ordered, received := money.ParseRat(it.Quantity), money.ParseRat(it.Received)
	if ordered == nil || received == nil {
		return it.Quantity
	}
	return money.PlainQuantity(new(big.Rat).Sub(ordered, received))
}

// deliveryCompleted reports whether every item of the order is delivered
// completely, so nothing more is expected of it; an order without items
// is not.
func (o PurchaseOrder) deliveryCompleted() bool {
	for _, it := range o.Items {
		if !it.deliveryCompleted() {
			return false
		}
	}
	return len(o.Items) > 0
}
