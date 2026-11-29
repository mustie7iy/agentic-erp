package inventory

import (
	"context"
	"fmt"
	"math/big"
	"slices"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Reasons on a count's differences (S2d3; ADR-0082 As built S2d3; SAP's
// reason for an inventory difference on MI04 and MI07, ISEG-GRUND and
// T157D, from memory): an item's count names why it differs from the
// book, one of the reasons the configuration gives the movement type its
// difference posts (inventory.movement_types: 701 a gain, 702 a loss),
// the same list and checks a person's goods movement has (S1c2,
// movementReason). It is named with the count, when the difference is
// known (the book is frozen), kept with it, set aside with it as an
// earlier count by a recount, and carried onto the line of the material
// document the difference posts. A count equal to the book moves nothing
// and names no reason. Where the configuration requires a reason of 701 or
// 702, a count of that difference is refused without one, and so is the
// posting of a count entered before the rule (the rule binds documents
// posted after it, as MovementReasonTransitions says): the item is
// recounted with one. An approval completing later checks nothing again:
// its request was opened for the counts as they were.

// differenceType is the movement type the difference of a count from its
// book posts: 701 for a gain, 702 for a loss, "" when they are equal.
func differenceType(book string, counted *big.Rat) string {
	switch counted.Cmp(money.ParseRat(book)) {
	case 1:
		return countGain
	case -1:
		return countLoss
	}
	return ""
}

// countReason checks the reason an item's count names (field in the
// request): none on a count equal to the book (422
// inventory.reason_without_difference), and otherwise as a goods movement
// of the difference's type checks it (movementReason).
func countReason(field string, d CountDocument, it CountItem, counted *big.Rat, code *string, inv config.Inventory) error {
	mt := differenceType(it.Book, counted)
	if mt != "" {
		return movementReason(mt, field, code, inv)
	}
	if code != nil {
		return problem.Invalid("inventory.reason_without_difference", field, fmt.Sprintf("Item %d of count document %s is counted as its book "+
			"quantity, so no difference is posted and it names no reason.", it.ItemNo, d.Number))
	}
	return nil
}

// requiredReasons refuses the posting of a count whose difference has no
// reason while the configuration now requires one of its movement type
// (422 inventory.movement_reason_required): the rule binds what is posted
// after it, and the item is recounted to name one.
func requiredReasons(in countPost, inv config.Inventory) error {
	for _, m := range []struct {
		code  string
		lines []Line
	}{{countGain, in.gains}, {countLoss, in.losses}} {
		if !inv.ReasonRequired(m.code) {
			continue
		}
		if i := slices.IndexFunc(m.lines, func(l Line) bool { return l.ReasonCode == nil }); i >= 0 {
			return problem.Unprocessable("inventory.movement_reason_required", fmt.Sprintf("Item %d of count document %s differs from its book "+
				"(movement type %s), which requires a reason (inventory.movement_types[].reason_required of the configuration); send it for a "+
				"recount (:recount) and enter its count with one.", m.lines[i].ItemNo, in.doc.Number, m.code))
		}
	}
	return nil
}

// countReasons is the configuration's movement reasons when an item or an
// earlier count of the documents names one, which their read describes;
// none otherwise, so a read of counts without reasons reads no
// configuration.
func (e *Endpoints) countReasons(ctx context.Context, ds []CountDocument) (config.Inventory, error) {
	if !slices.ContainsFunc(ds, func(d CountDocument) bool {
		return slices.ContainsFunc(d.Items, func(it CountItem) bool {
			return it.ReasonCode != nil || slices.ContainsFunc(it.Earlier, func(c EarlierCount) bool { return c.ReasonCode != nil })
		})
	}) {
		return config.Inventory{}, nil
	}
	inv, err := e.Settings.Inventory(ctx)
	if err != nil {
		return config.Inventory{}, fmt.Errorf("inventory: reasons of count differences: %w", err)
	}
	return inv, nil
}

// countReasonDescription is the description of the reason a count of an
// item with the book quantity names. A reason is never removed from the
// configuration once activated (config.MovementReasonTransitions), and the
// count's difference has the type it was checked against, so it is found.
func countReasonDescription(book, counted, code string, inv config.Inventory) string {
	r, _ := inv.MovementReason(differenceType(book, money.ParseRat(counted)), code) // found: see above
	return r.Description
}
