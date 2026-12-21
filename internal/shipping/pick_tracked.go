package shipping

import (
	"context"
	"fmt"
	"math/big"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Batches named at picking (V400; ADR-0083 As built V400): a pick of an
// item of a batch-managed material may name the batches what is picked
// and not issued leaves from, one line per batch, as SAP's batch split
// items of a delivery do (from memory). The lines are checked against the
// batches' stock at the storage location as a pick's quantities are
// against the location's, a read that reserves nothing; the goods issue
// issues them unless its body names the item (pickedEntries), inventory
// checking each batch again under its locks. Each pick of an item numbers
// its lines anew (outbound_delivery_item.pick_no), so a pick naming none
// drops them, and a partial goods issue of the item drops them too
// (dropPicked): it issued part of what they named.

// PickLine is a batch a picked item leaves from: a quantity in the item's
// unit from the material's batch numbered Batch.
type PickLine struct {
	Quantity, Unit string
	Batch          string
}

// PickedLine is a line of an item's latest pick: its number from 1, the
// quantity in the item's unit and the batch by id and number.
type PickedLine struct {
	LineNo      int16      `json:"line_no"`
	Quantity    string     `json:"quantity"`
	BatchID     *uuid.UUID `json:"batch_id"`
	BatchNumber *string    `json:"batch_number"`
}

// namedLine is a pick's line as written: the delivery's item, the line's
// number in the pick, its quantity and its batch.
type namedLine struct {
	itemNo   int32
	lineNo   int16
	quantity string
	batch    inventory.BatchOnHand
}

// batchKey is a batch of a material by number.
type batchKey struct {
	material uuid.UUID
	number   string
}

// pickedLines checks the lines the request's items name (linesRefused)
// and the batches they name (batchesHeld), and gives them as written.
func (e *Endpoints) pickedLines(ctx context.Context, d Delivery, ms map[uuid.UUID]materials.Material, in []PickInput) ([]namedLine, error) {
	for i, it := range in {
		if err := linesRefused(d, ms, i, it); err != nil {
			return nil, err
		}
	}
	held, err := e.batchesHeld(ctx, d, ms, in)
	if err != nil {
		return nil, err
	}
	var out []namedLine
	for _, it := range in {
		for k, l := range it.Lines {
			out = append(out, namedLine{itemNo: it.ItemNo, lineNo: int16(k + 1), quantity: l.Quantity, // k < 100: the contract's maxItems
				batch: held[batchKey{d.Items[it.ItemNo-1].MaterialID, l.Batch}]})
		}
	}
	return out, nil
}

// linesRefused checks the lines of the request's item i, it, which picks
// checked names an item of the delivery: lines on an item of a material
// managed in no batches, or with a serial number profile, whose goods
// issue names its units too (422 shipping.item_not_tracked); each line a
// plain decimal more than zero (shipping.invalid_quantity) in the item's
// unit (shipping.unit_mismatch) of a batch named once
// (shipping.batch_repeated); together what the pick leaves to issue, its
// quantity less what the item's partial goods issues took
// (shipping.pick_quantity_mismatch).
func linesRefused(d Delivery, ms map[uuid.UUID]materials.Material, i int, it PickInput) error {
	if len(it.Lines) == 0 {
		return nil
	}
	item := d.Items[it.ItemNo-1] // picks checked the item
	field := fmt.Sprintf("items[%d].lines", i)
	switch m := ms[item.MaterialID]; {
	case !m.BatchManaged:
		return problem.Invalid("shipping.item_not_tracked", field, fmt.Sprintf("Item %d of outbound delivery %s is material %s, managed in no "+
			"batches; its pick names no batches.", it.ItemNo, d.Number, m.Number))
	case m.SerialManaged:
		return problem.Invalid("shipping.item_not_tracked", field, fmt.Sprintf("Item %d of outbound delivery %s is material %s, with a serial "+
			"number profile; its batches and its units' serial numbers are named at the goods issue.", it.ItemNo, d.Number, m.Number))
	}
	sum, named := new(big.Rat), map[string]bool{}
	for k, l := range it.Lines {
		at := fmt.Sprintf("%s[%d]", field, k)
		switch {
		case money.PositiveQuantity(l.Quantity) != nil:
			return problem.Invalid("shipping.invalid_quantity", at+".quantity.value", fmt.Sprintf("A quantity picked from a batch is a plain decimal "+
				"more than zero of at most %d integer digits and %d decimals.", money.QuantityIntDigits, money.QuantityDecimals))
		case l.Unit != item.Unit:
			return problem.Invalid("shipping.unit_mismatch", at+".quantity.unit", fmt.Sprintf("Item %d of outbound delivery %s is in %s; it is picked "+
				"in that unit.", it.ItemNo, d.Number, item.Unit))
		case named[l.Batch]:
			return problem.Invalid("shipping.batch_repeated", at+".batch_number", fmt.Sprintf("Batch %s is named more than once for item %d; "+
				"its quantity is given once.", l.Batch, it.ItemNo))
		}
		named[l.Batch] = true
		sum.Add(sum, money.ParseRat(l.Quantity))
	}
	left := new(big.Rat).Sub(money.ParseRat(it.Quantity), money.ParseRat(item.Partly))
	if sum.Cmp(left) != 0 {
		return problem.Invalid("shipping.pick_quantity_mismatch", field, fmt.Sprintf("Item %d of outbound delivery %s is picked %s %s, of which "+
			"%s %s is not issued; its lines name %s %s, which is not that.", it.ItemNo, d.Number, money.PlainQuantity(money.ParseRat(it.Quantity)),
			item.Unit, money.PlainQuantity(left), item.Unit, money.PlainQuantity(sum), item.Unit))
	}
	return nil
}

// batchesHeld reads the batches the request's lines name, refusing a
// number the material has no batch of (422 shipping.unknown_batch), and
// checks that what the delivery's items pick of each such batch after the
// request, converted to the base unit, is at most what the storage
// location holds of it now, unrestricted (shipping.insufficient_batch_stock,
// naming the first line of the request naming the batch): the request's
// lines and the current lines of the items it does not name.
func (e *Endpoints) batchesHeld(ctx context.Context, d Delivery, ms map[uuid.UUID]materials.Material, in []PickInput) (map[batchKey]inventory.BatchOnHand,
	error) {
	numbers := map[uuid.UUID][]string{}
	for _, it := range in {
		m := d.Items[it.ItemNo-1].MaterialID
		for _, l := range it.Lines {
			if !slices.Contains(numbers[m], l.Batch) {
				numbers[m] = append(numbers[m], l.Batch)
			}
		}
	}
	held := map[batchKey]inventory.BatchOnHand{}
	for m, ns := range numbers {
		found, err := e.Stock.HeldBatches(ctx, m, d.PlantID, d.StorageLocationID, ns)
		if err != nil {
			return nil, fmt.Errorf("shipping: batches of material %s: %w", ms[m].Number, err)
		}
		for n, b := range found {
			held[batchKey{m, n}] = b
		}
	}
	need, at, err := batchNeeds(d, ms, in, held)
	if err != nil {
		return nil, err
	}
	for k, q := range need {
		if have := money.ParseRat(held[k].Quantity); q.Cmp(have) > 0 {
			m := ms[k.material]
			return nil, problem.Invalid("shipping.insufficient_batch_stock", at[k], fmt.Sprintf("Outbound delivery %s would pick %s %s of material "+
				"%s from batch %s; its storage location holds %s %s of it.", d.Number, money.PlainQuantity(q), m.BaseUnit, m.Number, k.number,
				held[k].Quantity, m.BaseUnit))
		}
	}
	return held, nil
}

// batchNeeds is what the delivery picks of each batch the request names
// after it, in the material's base unit, and the field of the request's
// first line naming it; it refuses a line naming a batch the material has
// not (422 shipping.unknown_batch) and one whose quantity is no exact
// quantity of the base unit (shipping.inexact_quantity). Lines of the
// items the request does not name converted when they were picked.
func batchNeeds(d Delivery, ms map[uuid.UUID]materials.Material, in []PickInput, held map[batchKey]inventory.BatchOnHand) (map[batchKey]*big.Rat,
	map[batchKey]string, error) {
	need, at, named := map[batchKey]*big.Rat{}, map[batchKey]string{}, map[int32]bool{}
	for i, it := range in {
		named[it.ItemNo] = true
		item := d.Items[it.ItemNo-1]
		m := ms[item.MaterialID]
		for k, l := range it.Lines {
			key, field := batchKey{item.MaterialID, l.Batch}, fmt.Sprintf("items[%d].lines[%d]", i, k)
			if _, ok := held[key]; !ok {
				return nil, nil, problem.Invalid("shipping.unknown_batch", field+".batch_number", fmt.Sprintf("Material %s has no batch %s "+
					"(GET /v1/batch-stock?material_id=%s).", m.Number, l.Batch, item.MaterialID))
			}
			base, err := m.Convert(money.ParseRat(l.Quantity), item.Unit)
			if err != nil {
				return nil, nil, problem.Invalid("shipping.inexact_quantity", field+".quantity.value", fmt.Sprintf("Item %d of outbound delivery %s: "+
					"%s %s of material %s is no exact quantity of its base unit %s in six decimals; it is not rounded.", it.ItemNo, d.Number, l.Quantity,
					item.Unit, m.Number, m.BaseUnit))
			}
			if _, ok := at[key]; !ok {
				at[key], need[key] = field+".quantity.value", new(big.Rat)
			}
			need[key].Add(need[key], base)
		}
	}
	for _, it := range d.Items {
		for _, l := range it.PickedLines {
			key := batchKey{it.MaterialID, *l.BatchNumber} // a picked line names its batch (outbound_delivery_pick_line)
			if named[it.ItemNo] || need[key] == nil {
				continue
			}
			base, _ := ms[it.MaterialID].Convert(money.ParseRat(l.Quantity), it.Unit) // converted exactly when it was picked
			need[key].Add(need[key], base)
		}
	}
	return need, at, nil
}

// writePicked numbers the request's items' picks anew (each item's
// pick_no moves on, so lines an earlier pick named are no longer its) and
// writes the lines they name under their item's new number.
func writePicked(ctx context.Context, tx pgx.Tx, d Delivery, in []PickInput, lines []namedLine) error {
	pickNo := map[int32]int32{}
	for _, it := range in {
		var no int32
		if err := tx.QueryRow(ctx, `UPDATE shipping.outbound_delivery_item SET picked_quantity = $3::numeric, pick_no = pick_no + 1
			WHERE outbound_delivery_id = $1 AND item_no = $2 RETURNING pick_no`, d.ID, it.ItemNo, it.Quantity).Scan(&no); err != nil {
			return fmt.Errorf("shipping: pick item %d of outbound delivery %s: %w", it.ItemNo, d.Number, err)
		}
		pickNo[it.ItemNo] = no
	}
	if len(lines) == 0 {
		return nil
	}
	items, picks, nos, quantities, batches, numbers := make([]int32, len(lines)), make([]int32, len(lines)), make([]int16, len(lines)),
		make([]string, len(lines)), make([]uuid.UUID, len(lines)), make([]string, len(lines))
	for i, l := range lines {
		items[i], picks[i], nos[i], quantities[i], batches[i], numbers[i] = l.itemNo, pickNo[l.itemNo], l.lineNo, l.quantity, l.batch.ID, l.batch.Number
	}
	if _, err := tx.Exec(ctx, `INSERT INTO shipping.outbound_delivery_pick_line (tenant_id, outbound_delivery_id, item_no, pick_no, line_no, quantity,
			batch_id, batch_number)
		SELECT d.tenant_id, d.id, x.i, x.p, x.l, x.q, x.b, x.n FROM shipping.outbound_delivery d,
			unnest($2::integer[], $3::integer[], $4::smallint[], $5::numeric[], $6::uuid[], $7::text[]) AS x (i, p, l, q, b, n)
		WHERE d.id = $1 ORDER BY x.i, x.l`, d.ID, items, picks, nos, quantities, batches, numbers); err != nil {
		return fmt.Errorf("shipping: batches picked of outbound delivery %s: %w", d.Number, err)
	}
	return nil
}

// pickedEntries are the goods issue's entries of the items whose latest
// pick named their batches and that in does not name: each line an entry
// of its batch, in item and line order.
func pickedEntries(d Delivery, in []IssueInput) []IssueInput {
	named := map[int32]bool{}
	for _, it := range in {
		named[it.ItemNo] = true
	}
	var out []IssueInput
	for _, it := range d.Items {
		if named[it.ItemNo] {
			continue
		}
		for _, l := range it.PickedLines {
			out = append(out, IssueInput{ItemNo: it.ItemNo, Quantity: l.Quantity, Unit: it.Unit, Batch: *l.BatchNumber})
		}
	}
	return out
}

// dropPicked moves on the pick number of each item a partial goods issue
// issued something of whose latest pick named its batches: those named
// what was not issued before it, which it issued part of.
func dropPicked(ctx context.Context, tx pgx.Tx, d Delivery, in []IssueInput) error {
	var items []int32
	for _, it := range in {
		if len(d.Items[it.ItemNo-1].PickedLines) > 0 && !slices.Contains(items, it.ItemNo) { // entries checked the item
			items = append(items, it.ItemNo)
		}
	}
	if len(items) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE shipping.outbound_delivery_item SET pick_no = pick_no + 1 WHERE outbound_delivery_id = $1 AND item_no = ANY($2)`,
		d.ID, items); err != nil {
		return fmt.Errorf("shipping: batches picked of outbound delivery %s: %w", d.Number, err)
	}
	return nil
}
