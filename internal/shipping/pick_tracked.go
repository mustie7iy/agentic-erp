package shipping

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"strings"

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
// (dropPicked): it issued part of what they named. Serial numbers named
// at picking (V415; ADR-0083 As built V415): a line of a serial-managed
// material names its units' serial numbers too, each in stock at the
// storage location and named once in the delivery's picks (pick_serial.go).

// PickLine is what a picked item leaves from: a quantity in the item's
// unit from the material's batch numbered Batch ("" for a material without
// batches), with the serial numbers of its units (none for a material
// without them).
type PickLine struct {
	Quantity, Unit string
	Batch          string
	SerialNumbers  []string
}

// PickedLine is a line of an item's latest pick: its number from 1, the
// quantity in the item's unit, the batch by id and number (nil for a
// material without batches) and its units' serial numbers, sorted (nil
// for a material without them).
type PickedLine struct {
	LineNo        int16      `json:"line_no"`
	Quantity      string     `json:"quantity"`
	BatchID       *uuid.UUID `json:"batch_id"`
	BatchNumber   *string    `json:"batch_number"`
	SerialNumbers []string   `json:"serial_numbers"`
}

// namedLine is a pick's line as written: the delivery's item, the line's
// number in the pick, its quantity, its batch (nil for none) and its
// serial numbers, sorted.
type namedLine struct {
	itemNo   int32
	lineNo   int16
	quantity string
	batch    *inventory.BatchOnHand
	serials  []string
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
	if err := e.serialsHeld(ctx, d, ms, in); err != nil {
		return nil, err
	}
	var out []namedLine
	for _, it := range in {
		for k, l := range it.Lines {
			n := namedLine{itemNo: it.ItemNo, lineNo: int16(k + 1), quantity: l.Quantity, serials: slices.Sorted(slices.Values(l.SerialNumbers))} // k < 100: the contract's maxItems
			if b, ok := held[batchKey{d.Items[it.ItemNo-1].MaterialID, l.Batch}]; ok {
				n.batch = &b
			}
			out = append(out, n)
		}
	}
	return out, nil
}

// linesRefused checks the lines of the request's item i, it, which picks
// checked names an item of the delivery: lines on an item of a material
// managed in no batches and without serial numbers (422
// shipping.item_not_tracked); each line as lineRefused checks it;
// together what the pick leaves to issue, its quantity less what the
// item's partial goods issues took (shipping.pick_quantity_mismatch).
func linesRefused(d Delivery, ms map[uuid.UUID]materials.Material, i int, it PickInput) error {
	if len(it.Lines) == 0 {
		return nil
	}
	item := d.Items[it.ItemNo-1] // picks checked the item
	field := fmt.Sprintf("items[%d].lines", i)
	m := ms[item.MaterialID]
	if !tracked(m) {
		return problem.Invalid("shipping.item_not_tracked", field, fmt.Sprintf("Item %d of outbound delivery %s is material %s, managed in no "+
			"batches and without serial numbers; its pick names neither.", it.ItemNo, d.Number, m.Number))
	}
	sum, named := new(big.Rat), map[string]bool{}
	for k, l := range it.Lines {
		if err := lineRefused(d, it.ItemNo, item.Unit, m, fmt.Sprintf("%s[%d]", field, k), l, named); err != nil {
			return err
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

// lineRefused checks a line at of item itemNo, in unit, of material m:
// a plain decimal more than zero (422 shipping.invalid_quantity) in the
// item's unit (shipping.unit_mismatch); of a batch-managed material a
// batch (shipping.batch_required) named once of the item's lines
// (shipping.batch_repeated, named), of another material none
// (shipping.batch_not_allowed); serial numbers of a serial-managed
// material alone (shipping.serial_not_allowed; how many,
// serialCount).
func lineRefused(d Delivery, itemNo int32, unit string, m materials.Material, at string, l PickLine, named map[string]bool) error {
	switch {
	case money.PositiveQuantity(l.Quantity) != nil:
		return problem.Invalid("shipping.invalid_quantity", at+".quantity.value", fmt.Sprintf("A quantity of a pick's line is a plain decimal "+
			"more than zero of at most %d integer digits and %d decimals.", money.QuantityIntDigits, money.QuantityDecimals))
	case l.Unit != unit:
		return problem.Invalid("shipping.unit_mismatch", at+".quantity.unit", fmt.Sprintf("Item %d of outbound delivery %s is in %s; it is picked "+
			"in that unit.", itemNo, d.Number, unit))
	case m.BatchManaged && l.Batch == "":
		return problem.Invalid("shipping.batch_required", at+".batch_number", fmt.Sprintf("Material %s is managed in batches; each line of "+
			"item %d names the batch it leaves from.", m.Number, itemNo))
	case !m.BatchManaged && l.Batch != "":
		return problem.Invalid("shipping.batch_not_allowed", at+".batch_number", fmt.Sprintf("Material %s is not managed in batches; a line of "+
			"item %d names no batch.", m.Number, itemNo))
	case l.Batch != "" && named[l.Batch]:
		return problem.Invalid("shipping.batch_repeated", at+".batch_number", fmt.Sprintf("Batch %s is named more than once for item %d; "+
			"its quantity is given once.", l.Batch, itemNo))
	case !m.SerialManaged && len(l.SerialNumbers) > 0:
		return problem.Invalid("shipping.serial_not_allowed", at+".serial_numbers", fmt.Sprintf("Material %s has no serial number "+
			"profile; a line of item %d names no serial numbers.", m.Number, itemNo))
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
			if l.Batch != "" && !slices.Contains(numbers[m], l.Batch) {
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
// first line naming it; it refuses a line as lineNeed does. Lines of the
// items the request does not name converted when they were picked.
func batchNeeds(d Delivery, ms map[uuid.UUID]materials.Material, in []PickInput, held map[batchKey]inventory.BatchOnHand) (map[batchKey]*big.Rat,
	map[batchKey]string, error) {
	need, at := map[batchKey]*big.Rat{}, map[batchKey]string{}
	for i, it := range in {
		item := d.Items[it.ItemNo-1]
		for k, l := range it.Lines {
			field := fmt.Sprintf("items[%d].lines[%d]", i, k)
			base, err := lineNeed(d, ms[item.MaterialID], item, field, l, held)
			if err != nil {
				return nil, nil, err
			}
			if l.Batch == "" {
				continue
			}
			key := batchKey{item.MaterialID, l.Batch}
			if _, ok := at[key]; !ok {
				at[key], need[key] = field+".quantity.value", new(big.Rat)
			}
			need[key].Add(need[key], base)
		}
	}
	keptNeeds(d, ms, in, need)
	return need, at, nil
}

// lineNeed is the quantity of the request's line at field of item, of
// material m, in the base unit; it refuses a line naming a batch the
// material has not (422 shipping.unknown_batch) and one whose quantity is
// no exact quantity of the base unit (shipping.inexact_quantity) or does
// not count its serial numbers (serialCount).
func lineNeed(d Delivery, m materials.Material, item Item, field string, l PickLine, held map[batchKey]inventory.BatchOnHand) (*big.Rat, error) {
	if _, ok := held[batchKey{item.MaterialID, l.Batch}]; !ok && l.Batch != "" {
		return nil, problem.Invalid("shipping.unknown_batch", field+".batch_number", fmt.Sprintf("Material %s has no batch %s "+
			"(GET /v1/batch-stock?material_id=%s).", m.Number, l.Batch, item.MaterialID))
	}
	base, err := m.Convert(money.ParseRat(l.Quantity), item.Unit)
	if err != nil {
		return nil, problem.Invalid("shipping.inexact_quantity", field+".quantity.value", fmt.Sprintf("Item %d of outbound delivery %s: "+
			"%s %s of material %s is no exact quantity of its base unit %s in six decimals; it is not rounded.", item.ItemNo, d.Number, l.Quantity,
			item.Unit, m.Number, m.BaseUnit))
	}
	return base, serialCount(m, field, l, base)
}

// keptNeeds adds to need, the batches the request names, what the current
// lines of the items the request does not name pick of them, converted
// exactly when they were picked.
func keptNeeds(d Delivery, ms map[uuid.UUID]materials.Material, in []PickInput, need map[batchKey]*big.Rat) {
	for _, it := range d.Items {
		if slices.ContainsFunc(in, func(p PickInput) bool { return p.ItemNo == it.ItemNo }) {
			continue
		}
		for _, l := range it.PickedLines {
			if l.BatchNumber == nil {
				continue
			}
			key := batchKey{it.MaterialID, *l.BatchNumber}
			if need[key] == nil {
				continue
			}
			base, _ := ms[it.MaterialID].Convert(money.ParseRat(l.Quantity), it.Unit) // converted exactly when it was picked
			need[key].Add(need[key], base)
		}
	}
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
	items, picks, nos, quantities := make([]int32, len(lines)), make([]int32, len(lines)), make([]int16, len(lines)), make([]string, len(lines))
	batches, numbers, serials := make([]*uuid.UUID, len(lines)), make([]*string, len(lines)), make([]*string, len(lines))
	for i, l := range lines {
		items[i], picks[i], nos[i], quantities[i] = l.itemNo, pickNo[l.itemNo], l.lineNo, l.quantity
		if l.batch != nil {
			batches[i], numbers[i] = &l.batch.ID, &l.batch.Number
		}
		if len(l.serials) > 0 { // a serial number has no comma, so a line's are sent joined
			joined := strings.Join(l.serials, ",")
			serials[i] = &joined
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO shipping.outbound_delivery_pick_line (tenant_id, outbound_delivery_id, item_no, pick_no, line_no, quantity,
			batch_id, batch_number, serial_numbers)
		SELECT d.tenant_id, d.id, x.i, x.p, x.l, x.q, x.b, x.n, string_to_array(x.s, ',') FROM shipping.outbound_delivery d,
			unnest($2::integer[], $3::integer[], $4::smallint[], $5::numeric[], $6::uuid[], $7::text[], $8::text[]) AS x (i, p, l, q, b, n, s)
		WHERE d.id = $1 ORDER BY x.i, x.l`, d.ID, items, picks, nos, quantities, batches, numbers, serials); err != nil {
		return fmt.Errorf("shipping: lines picked of outbound delivery %s: %w", d.Number, err)
	}
	return nil
}

// pickedEntries are the goods issue's entries of the items whose latest
// pick named their batches or serial numbers and that in does not name:
// each line an entry of its batch and serial numbers, in item and line
// order.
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
			e := IssueInput{ItemNo: it.ItemNo, Quantity: l.Quantity, Unit: it.Unit, SerialNumbers: l.SerialNumbers}
			if l.BatchNumber != nil {
				e.Batch = *l.BatchNumber
			}
			out = append(out, e)
		}
	}
	return out
}

// dropPicked moves on the pick number of each item a partial goods issue
// issued something of whose latest pick named its batches or serial
// numbers: those named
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
		return fmt.Errorf("shipping: lines picked of outbound delivery %s: %w", d.Number, err)
	}
	return nil
}
