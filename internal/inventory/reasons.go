package inventory

import (
	"context"
	"fmt"
	"slices"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Movement reasons (S1c2; ADR-0082 As built S1c2): an item of a goods
// movement a person posts names why it moves, a reason the tenant's
// configuration gives its movement type (inventory.movement_types,
// SAP T157D and MSEG-GRUND, from memory), and a movement type the
// configuration marks reason_required refuses an item without one. Each
// line of the item keeps the code (a transfer's two alike), the read
// gives it with its description and the event with its code. A reversal
// carries its original's reasons, line by line, and may name one of its
// own, a reason of its own movement type that the document keeps (S1c5,
// reverse.go). A count's differences (701, 702) carry the reason its
// item's count names (S2d3, count_reason.go) or its posting names (S2d4).
// The movements other documents post (an order's goods receipt or return,
// a delivery's goods issue, a customer's return) name none yet.

// movementReasons checks the reason each item of a goods movement of the
// movement type names (movementReason).
func movementReasons(movementType string, items []ItemInput, inv config.Inventory) error {
	for i, it := range items {
		if err := movementReason(movementType, fmt.Sprintf("items[%d].reason_code", i), it.ReasonCode, inv); err != nil {
			return err
		}
	}
	return nil
}

// movementReason checks the reason an item moving stock by the movement
// type names (field in the request): one the active configuration gives
// the type (422 inventory.unknown_movement_reason), and one when the type
// requires it (422 inventory.movement_reason_required). A goods movement's
// items (S1c2), a count's differences (S2d3) and a reversal's own reason
// (S1c5) are checked by it.
func movementReason(movementType, field string, code *string, inv config.Inventory) error {
	if code == nil {
		if inv.ReasonRequired(movementType) {
			return problem.Invalid("inventory.movement_reason_required", field, "Movement type "+movementType+
				" requires a reason, given as "+field+" (inventory.movement_types[].reason_required of the configuration).")
		}
		return nil
	}
	if _, ok := inv.MovementReason(movementType, *code); !ok {
		return problem.Invalid("inventory.unknown_movement_reason", field, *code+" is not a reason of movement type "+movementType+
			" (inventory.movement_types[].reasons of the configuration).")
	}
	return nil
}

// reasonsOf is the configuration's movement reasons when a document, a
// reversal naming its own (S1c5), or a line of one names one, which their
// read describes; none otherwise, so a read of documents without reasons
// reads no configuration.
func (e *Endpoints) reasonsOf(ctx context.Context, ds []Document) (config.Inventory, error) {
	return e.reasonsWhen(ctx, slices.ContainsFunc(ds, func(d Document) bool {
		return d.ReasonCode != nil || slices.ContainsFunc(d.Lines, func(l Line) bool { return l.ReasonCode != nil })
	}))
}

// reasonsWhen is the active configuration's movement reasons when needed,
// none otherwise, so a read that describes no reason reads no
// configuration.
func (e *Endpoints) reasonsWhen(ctx context.Context, needed bool) (config.Inventory, error) {
	if !needed {
		return config.Inventory{}, nil
	}
	inv, err := e.Settings.Inventory(ctx)
	if err != nil {
		return config.Inventory{}, fmt.Errorf("inventory: movement reasons: %w", err)
	}
	return inv, nil
}

// reasonDescription is the description of the reason code of the
// movement type: a line's, of its document's original type (a reversal's
// line names its original's reason), or a reversal's own, of its own
// type (S1c5). A reason is never removed from the configuration once
// activated (config.MovementReasonTransitions), so a code a document
// keeps is found.
func reasonDescription(movementType, code string, inv config.Inventory) string {
	r, _ := inv.MovementReason(movementType, code) // found: see above
	return r.Description
}
