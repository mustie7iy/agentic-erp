package config

import "slices"

// Sales is how the tenant's sales orders are kept beyond their pricing
// (ADR-0067 As built T78f): the reasons a person names for rejecting the
// undelivered rest of an order's item (SAP's reasons for rejection, TVAG
// and VBAP-ABGRU, from memory), and the delivery blocks a person sets on
// an order to keep it from being delivered (As built V259; SAP's delivery
// blocks, TVLS and VBAK-LIFSK, from memory). None is shipped: without
// them no item's rest is rejected and no order is blocked for delivery.
type Sales struct {
	RejectionReasons []RejectionReason `yaml:"rejection_reasons,omitempty" json:"rejection_reasons,omitempty"`
	DeliveryBlocks   []DeliveryBlock   `yaml:"delivery_blocks,omitempty" json:"delivery_blocks,omitempty"`
}

// DeliveryBlock is a reason an order is kept from being delivered (V259):
// its code, which the order keeps, and a description, which the order's
// reads give.
type DeliveryBlock struct {
	Code        string `yaml:"code" json:"code"`
	Description string `yaml:"description" json:"description"`
}

// DeliveryBlock is the delivery block of the code, if configured.
func (s Sales) DeliveryBlock(code string) (DeliveryBlock, bool) {
	i := slices.IndexFunc(s.DeliveryBlocks, func(b DeliveryBlock) bool { return b.Code == code })
	if i < 0 {
		return DeliveryBlock{}, false
	}
	return s.DeliveryBlocks[i], true
}

// RejectionReason is a reason for rejecting an order item's rest: its
// code, which the item keeps, and a description, which the order's reads
// give.
type RejectionReason struct {
	Code        string `yaml:"code" json:"code"`
	Description string `yaml:"description" json:"description"`
}

// MaxRejectionReasons bounds the tenant's rejection reasons, as
// MaxMovementReasons bounds a movement type's.
const MaxRejectionReasons = 100

// RejectionReason is the rejection reason of the code, if configured.
func (s Sales) RejectionReason(code string) (RejectionReason, bool) {
	for _, r := range s.RejectionReasons {
		if r.Code == code {
			return r, true
		}
	}
	return RejectionReason{}, false
}

// sales checks the rejection reasons and the delivery blocks: at most
// MaxRejectionReasons of each, each a code once with a description
// (reason).
func (v *validator) sales(c *Config) {
	const p, b = "sales.rejection_reasons", "sales.delivery_blocks"
	if len(c.Sales.RejectionReasons) > MaxRejectionReasons {
		v.err(p, "at most %d reasons", MaxRejectionReasons)
	}
	codes := map[string]bool{}
	for j, r := range c.Sales.RejectionReasons {
		v.reason(p, j, r.Code, r.Description, codes)
	}
	if len(c.Sales.DeliveryBlocks) > MaxRejectionReasons {
		v.err(b, "at most %d delivery blocks", MaxRejectionReasons)
	}
	blocks := map[string]bool{}
	for j, r := range c.Sales.DeliveryBlocks {
		v.reason(b, j, r.Code, r.Description, blocks)
	}
}

// SalesTransitions checks the rejection reasons and the delivery blocks
// against the base document (nil for the first version): neither is
// removed once activated, since order items keep a reason's code and
// orders a block's, and their changes keep both, as a movement reason is
// never removed (MovementReasonTransitions). A description may change and
// codes may be added.
func SalesTransitions(base, proposed *Config) []Finding {
	if base == nil {
		return nil
	}
	var out []Finding
	for _, r := range base.Sales.RejectionReasons {
		if _, ok := proposed.Sales.RejectionReason(r.Code); !ok {
			out = append(out, Finding{Severity: SevError, Path: "sales.rejection_reasons[" + r.Code + "]",
				Message: "a rejection reason cannot be removed once activated"})
		}
	}
	for _, b := range base.Sales.DeliveryBlocks {
		if _, ok := proposed.Sales.DeliveryBlock(b.Code); !ok {
			out = append(out, Finding{Severity: SevError, Path: "sales.delivery_blocks[" + b.Code + "]",
				Message: "a delivery block cannot be removed once activated"})
		}
	}
	return out
}
