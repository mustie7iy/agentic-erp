package sales

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Delivery blocks (V259; ADR-0067, As built V259), as SAP's VA01 and VA02
// set an order's delivery block (VBAK-LIFSK, the blocks configured in
// TVLS; from memory, for the specialist): a person sets one of the
// configuration's blocks (sales.delivery_blocks) on an order when it is
// created or by a change, and removes it by a change, each change kept
// with the block before and after. While it stands the order takes no
// delivery: no confirmation (ConfirmDelivery), no outbound delivery
// (Ship) and no goods issue (Issue), as a credit block holds an order;
// the database refuses the delivery's record too (000637). The order is
// otherwise changed, confirmed, checked for credit and availability,
// cancelled and billed for what was delivered before, as without one.

// heldBlock is a delivery block as an order holds it: its code and the
// description the configuration gave it when it was set, both nil for
// none.
type heldBlock struct {
	code, description *string
}

// blockOf is the order's delivery block.
func blockOf(o Order) heldBlock {
	return heldBlock{code: o.DeliveryBlockCode, description: o.DeliveryBlock}
}

// same says whether two blocks are the same block, or both none.
func (b heldBlock) same(other heldBlock) bool {
	return (b.code == nil) == (other.code == nil) && (b.code == nil || *b.code == *other.code)
}

// deliveryBlock is the configured delivery block of code, with its
// description, as an order takes it; none for a nil code. A code the
// active configuration does not have is refused (422
// sales.unknown_delivery_block naming delivery_block_code).
func (e *Endpoints) deliveryBlock(ctx context.Context, code *string) (heldBlock, error) {
	if code == nil {
		return heldBlock{}, nil
	}
	settings, err := e.salesSettings(ctx)
	if err != nil {
		return heldBlock{}, err
	}
	b, ok := settings.DeliveryBlock(*code)
	if !ok {
		return heldBlock{}, problem.Invalid("sales.unknown_delivery_block", "delivery_block_code", *code+
			" is not a delivery block (sales.delivery_blocks of the configuration).")
	}
	return heldBlock{code: &b.Code, description: &b.Description}, nil
}

// notDeliveryBlocked refuses an order blocked for delivery (409
// sales.order_delivery_blocked), saying what it takes once the block is
// removed (then).
func notDeliveryBlocked(o Order, then string) error {
	if o.DeliveryBlockCode == nil {
		return nil
	}
	return problem.Conflict("sales.order_delivery_blocked", "Sales order "+o.DocumentNumber+" is blocked for delivery ("+*o.DeliveryBlockCode+": "+
		*o.DeliveryBlock+"); "+then+" once a change removes the block (delivery_block_code null).")
}
