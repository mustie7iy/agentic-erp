package inventory

import (
	"context"
	"fmt"
	"math/big"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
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
// recounted with one, or the posting names it (S2d4). An approval
// completing later checks nothing again: its request was opened for the
// counts as they were.
//
// Named or changed when the differences are posted (S2d4; ADR-0082 As
// built S2d4; SAP MI07's reason, from memory): the posting names an item's
// reason where its count named none and replaces the one it named, checked
// as the count's is, against the same list. The reason is kept with the
// item's latest count, so an approval posting later posts it, and the
// change is audited (inventory.count_document.reason) with the reason it
// replaced; who named it is the audit record's actor. A posted item's
// reason is not changed again (count_item_once).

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

// countTypes are the movement types an item's count posts: its
// difference's, none when it equals the book; of a serial-managed
// material's item, those of the units it moves (S2c6): 701 when it found
// units besides the book, 702 when it did not find some of the book's,
// both when it exchanged units though its quantity matches.
func countTypes(it CountItem, counted *big.Rat, serial bool, gone, found int) []string {
	if !serial {
		if mt := differenceType(it.Book, counted); mt != "" {
			return []string{mt}
		}
		return nil
	}
	var out []string
	if found > 0 {
		out = append(out, countGain)
	}
	if gone > 0 {
		out = append(out, countLoss)
	}
	return out
}

// countReason checks the reason an item's count names (field in the
// request) against the movement types its count posts (countTypes): none
// when it posts none (422 inventory.reason_without_difference); one when
// a type requires it, refused naming the item, which a count's user
// knows, rather than only the movement type; and a reason of a type it
// posts, of each that requires one (as a goods movement of that type
// checks it, movementReason). Each line posted carries it where it is a
// reason of the line's type (serialLines).
func countReason(field string, d CountDocument, it CountItem, types []string, code *string, inv config.Inventory) error {
	switch {
	case len(types) == 0 && code != nil:
		return problem.Invalid("inventory.reason_without_difference", field, fmt.Sprintf("Item %d of count document %s is counted as its book "+
			"quantity, so no difference is posted and it names no reason.", it.ItemNo, d.Number))
	case code == nil:
		if i := slices.IndexFunc(types, inv.ReasonRequired); i >= 0 {
			return problem.Invalid("inventory.movement_reason_required", field, fmt.Sprintf("Item %d of count document %s differs from its book "+
				"(movement type %s), which requires a reason, given as %s (inventory.movement_types[].reason_required of the configuration).",
				it.ItemNo, d.Number, types[i], field))
		}
		return nil
	case !slices.ContainsFunc(types, func(mt string) bool { return reasonOf(mt, *code, inv) }):
		return movementReason(types[0], field, code, inv)
	}
	for _, mt := range types {
		if inv.ReasonRequired(mt) && !reasonOf(mt, *code, inv) {
			return movementReason(mt, field, code, inv)
		}
	}
	return nil
}

// reasonOf says whether code is one of the movement type's reasons.
func reasonOf(movementType, code string, inv config.Inventory) bool {
	_, ok := inv.MovementReason(movementType, code)
	return ok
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
				"(movement type %s), which requires a reason (inventory.movement_types[].reason_required of the configuration); name it as "+
				"the differences are posted (items[].reason_code), or send it for a recount (:recount) and enter its count with one.",
				m.lines[i].ItemNo, in.doc.Number, m.code))
		}
	}
	return nil
}

// namesReason says whether an item or an earlier count of the documents
// names a reason, which their read describes (reasonsWhen).
func namesReason(ds []CountDocument) bool {
	return slices.ContainsFunc(ds, func(d CountDocument) bool {
		return slices.ContainsFunc(d.Items, func(it CountItem) bool {
			return it.ReasonCode != nil || slices.ContainsFunc(it.Earlier, func(c EarlierCount) bool { return c.ReasonCode != nil })
		})
	})
}

// countReasonDescription is the description of the reason a count of an
// item with the book quantity names. A reason is never removed from the
// configuration once activated (config.MovementReasonTransitions), and the
// count's difference has the type it was checked against, so it is found.
// A serial-managed material's item names a reason of any type its units
// move by (S2c6), which may be neither its difference's nor, when its
// quantity matches, any: it is described as the loss's, or else the
// gain's.
func countReasonDescription(book, counted, code string, inv config.Inventory) string {
	mt := differenceType(book, money.ParseRat(counted))
	switch {
	case reasonOf(mt, code, inv):
	case reasonOf(countLoss, code, inv):
		mt = countLoss
	default:
		mt = countGain
	}
	r, _ := inv.MovementReason(mt, code) // found: see above
	return r.Description
}

// DifferenceReason is the reason a posting names for an item's difference
// (S2d4), by the item's number.
type DifferenceReason struct {
	ItemNo     int
	ReasonCode string
}

// reasonChange is an item's reason a posting names or changes, with the
// one its count named, nil for none.
type reasonChange struct {
	itemNo         int16
	reason         string
	former         *string
	materialID     uuid.UUID
	materialNumber string
}

// postingReasons checks the reasons a posting names (S2d4): each of an
// item of the document (422 inventory.unknown_item), once (422
// inventory.duplicate_item), not handed to a recount document (409
// inventory.item_under_recount, S2d5), as a count's reason is checked against the
// difference of the item's latest count (countReason). It sets each on
// its item of the document and returns those that differ from the
// count's, in the request's order. Every item of a counted document is
// counted. The items are copied first, so the caller's document, which
// shares them, keeps the count's reasons.
func postingReasons(d *CountDocument, reasons []DifferenceReason, r refs) ([]reasonChange, error) {
	d.Items = slices.Clone(d.Items)
	var out []reasonChange
	seen := map[int]bool{}
	for i, rs := range reasons {
		at := fmt.Sprintf("items[%d].", i)
		k := slices.IndexFunc(d.Items, func(it CountItem) bool { return int(it.ItemNo) == rs.ItemNo })
		switch {
		case k < 0:
			return nil, problem.Invalid("inventory.unknown_item", at+"item_no", fmt.Sprintf("Count document %s has no item %d.", d.Number, rs.ItemNo))
		case seen[rs.ItemNo]:
			return nil, problem.Invalid("inventory.duplicate_item", at+"item_no", fmt.Sprintf("Item %d is named once in a request.", rs.ItemNo))
		case d.Items[k].handed():
			return nil, problem.Conflict("inventory.item_under_recount", fmt.Sprintf("Item %d of count document %s is recounted by count document "+
				"%s, which posts its difference; its reason is named there.", rs.ItemNo, d.Number, *d.Items[k].RecountDocumentNumber))
		}
		seen[rs.ItemNo] = true
		it, code := &d.Items[k], rs.ReasonCode
		gone, found := movedUnits(it.Serials)
		types := countTypes(*it, money.ParseRat(*it.Counted), r.materials[it.MaterialID].SerialManaged, gone, found)
		if err := countReason(at+"reason_code", *d, *it, types, &code, r.reasons); err != nil {
			return nil, err
		}
		if it.ReasonCode != nil && *it.ReasonCode == code {
			continue
		}
		out = append(out, reasonChange{itemNo: it.ItemNo, reason: code, former: it.ReasonCode, materialID: it.MaterialID,
			materialNumber: r.materials[it.MaterialID].Number})
		it.ReasonCode = &code
	}
	return out, nil
}

// writeReasons keeps the reasons a posting names or changes with their
// items' counts and adds the audit record of the change (ADR-0011): each
// item's number, material, reason and the reason it replaced; its actor is
// who named them. The caller holds the document's row lock.
func writeReasons(ctx context.Context, tx pgx.Tx, d CountDocument, changes []reasonChange) error {
	if len(changes) == 0 {
		return nil
	}
	nos, codes := make([]int16, len(changes)), make([]string, len(changes))
	items := make([]map[string]any, len(changes))
	for i, c := range changes {
		nos[i], codes[i] = c.itemNo, c.reason
		items[i] = map[string]any{"item_no": c.itemNo, "material_id": c.materialID, "material_number": c.materialNumber, "reason_code": c.reason, "former_reason_code": c.former}
	}
	if _, err := tx.Exec(ctx, `UPDATE inventory.count_item i SET reason_code = x.r FROM unnest($2::smallint[], $3::text[]) AS x (n, r)
		WHERE i.count_document_id = $1 AND i.item_no = x.n`, d.ID, nos, codes); err != nil {
		return fmt.Errorf("inventory: reasons of count document %s: %w", d.Number, err)
	}
	return audit.Record(ctx, "inventory.count_document.reason", "inventory.count_document", d.ID, map[string]any{"number": d.Number,
		"legal_entity_id": d.LegalEntityID, "items": items}) // its error names the action
}
