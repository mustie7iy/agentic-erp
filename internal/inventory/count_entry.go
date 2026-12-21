package inventory

import (
	"context"
	"fmt"
	"math/big"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// CountEntry is the quantity counted of an item, as a request enters it,
// and the reason it names for its difference from the book (S2d3). An
// entry of a batch found that the document has no item of names its
// material and batch number instead of an item (ItemNo 0; S2c5), and the
// item the count adds for it is then its item. An entry of a
// serial-managed material's item names the serial number of each unit
// found (S2c6).
type CountEntry struct {
	ItemNo         int
	MaterialID     *uuid.UUID
	BatchNumber    *string
	Quantity, Unit string
	ReasonCode     *string
	SerialNumbers  []string
	// StockType is the stock type a batch found is found in (V356; nil:
	// unrestricted); an item's entry names none, counting the item's.
	StockType *string
}

// stockType is the stock type an entry's batch found is found in.
func (en CountEntry) stockType() string {
	if en.StockType == nil {
		return Unrestricted
	}
	return *en.StockType
}

// counting is an item's count checked: in the base unit and as entered,
// with its reason and, of a serial-managed material, the units found
// (nil for another material's).
type counting struct {
	itemNo               int16
	counted, entry, unit string
	reason               *string
	serials              []uuid.UUID
}

// EnterCount enters the quantities counted of a counting document's items
// (ADR-0082 As built S2c; SAP MI04) at the caller's version: each item
// counted once, in a unit of its material converted exactly to the base
// unit, zero included, and naming a reason for its difference from the
// book as the configuration allows and requires it (S2d3, countReason).
// Once every item is counted the document is counted. The document's row
// lock serializes entries; a material blocked since is still counted.
func (e *Endpoints) EnterCount(ctx context.Context, id uuid.UUID, ifMatch func(CountDocument) error, entries []CountEntry) (CountDocument, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return CountDocument{}, err
	}
	d, err := loadCount(ctx, tx, id, true)
	if err != nil {
		return CountDocument{}, err
	}
	if err := ifMatch(d); err != nil {
		return CountDocument{}, err
	}
	if d.Status != CountCounting {
		return CountDocument{}, problem.Conflict("inventory.count_invalid_status", "Count document "+d.Number+" is "+d.Status+"; counts are entered "+
			"while it is counting.")
	}
	// The entries' reasons are checked against the configuration, so it is
	// read whether or not the document names one yet.
	r, err := e.countRefs(ctx, []CountDocument{d}, true)
	if err != nil {
		return CountDocument{}, err
	}
	if d, err = addFound(ctx, tx, p, d, entries, r); err != nil {
		return CountDocument{}, err
	}
	known, err := entrySerials(ctx, tx, d, entries)
	if err != nil {
		return CountDocument{}, err
	}
	counts, err := checkCounts(d, entries, known, r)
	if err != nil {
		return CountDocument{}, err
	}
	name, err := e.personName(ctx, p, "count document "+d.Number)
	if err != nil {
		return CountDocument{}, err
	}
	if d, err = writeCounts(ctx, tx, p, name, d, counts); err != nil {
		return CountDocument{}, err
	}
	return d, recordCount(ctx, "inventory.count_document.count", d, r)
}

// addFound adds the batches the entries found (foundBatches) as the
// document's items (addBatchItems), each such entry then naming its item,
// and answers the document as it is then.
func addFound(ctx context.Context, tx pgx.Tx, p reqctx.Principal, d CountDocument, entries []CountEntry, r refs) (CountDocument, error) {
	found, err := foundBatches(ctx, tx, d, entries, r)
	if err != nil || len(found) == 0 {
		return d, err
	}
	return addBatchItems(ctx, tx, p, d, found, entries)
}

// checkCounts checks the entries against the document's items: each an
// item of the document, once in the request and not counted before, its
// quantity zero or more in a unit of its material and exact in the base
// unit, its reason one the configuration's movement reasons (r.reasons)
// allow (countReason), and the units found named by serial number when
// its material is serial-managed (countedSerials, of known).
func checkCounts(d CountDocument, entries []CountEntry, known map[serialKey]serialAt, r refs) ([]counting, error) {
	byNo := make(map[int]CountItem, len(d.Items))
	for _, it := range d.Items {
		byNo[int(it.ItemNo)] = it
	}
	seen := map[int]bool{}
	out := make([]counting, 0, len(entries))
	for i, en := range entries {
		at := fmt.Sprintf("items[%d].", i)
		it, ok := byNo[en.ItemNo]
		switch {
		case !ok:
			return nil, problem.Invalid("inventory.unknown_item", at+"item_no", fmt.Sprintf("Count document %s has no item %d.", d.Number, en.ItemNo))
		case seen[en.ItemNo]:
			return nil, problem.Invalid("inventory.duplicate_item", at+"item_no", fmt.Sprintf("Item %d is entered once in a request.", en.ItemNo))
		case it.handed():
			return nil, problem.Conflict("inventory.item_under_recount", fmt.Sprintf("Item %d of count document %s is recounted by count document "+
				"%s; its count is entered there.", en.ItemNo, d.Number, *it.RecountDocumentNumber))
		case it.Counted != nil:
			return nil, problem.Conflict("inventory.item_counted", fmt.Sprintf("Item %d of count document %s is counted already (%s %s); send it for a "+
				"recount first (:recount).", en.ItemNo, d.Number, *it.Counted, r.materials[it.MaterialID].BaseUnit))
		}
		seen[en.ItemNo] = true
		base, err := countedQuantity(at+"quantity", r.materials[it.MaterialID], en.Quantity, en.Unit)
		if err != nil {
			return nil, err
		}
		serials, err := countedSerials(at, d, it, en, base, known, r)
		if err != nil {
			return nil, err
		}
		gone, found := enteredUnits(it.Serials, serials)
		types := countTypes(it, base, r.materials[it.MaterialID].SerialManaged, gone, found)
		if err := countReason(at+"reason_code", d, it, types, en.ReasonCode, r.reasons); err != nil {
			return nil, err
		}
		out = append(out, counting{itemNo: it.ItemNo, counted: money.PlainQuantity(base), entry: en.Quantity, unit: en.Unit, reason: en.ReasonCode,
			serials: serials})
	}
	return out, nil
}

// countedQuantity is a quantity counted in the material's base unit: a
// plain decimal of zero or more (zero is a count too: nothing was found)
// in one of its units, converted exactly.
func countedQuantity(field string, m materials.Material, quantity, unit string) (*big.Rat, error) {
	q, err := money.ParsePlain(quantity)
	if err != nil || (q.Sign() > 0 && money.PositiveQuantity(quantity) != nil) {
		return nil, problem.Invalid("inventory.invalid_quantity", field+".value", fmt.Sprintf("a plain decimal quantity of zero or more, of at most %d "+
			"integer digits and %d decimals", money.QuantityIntDigits, money.QuantityDecimals))
	}
	return converted(field, m, q, quantity, unit)
}

// writeCounts writes the counts with their reasons, naming who counted,
// and the units found (writeSerialCounts), moves the document to counted
// once every item is, and raises its version; it reads the document back.
func writeCounts(ctx context.Context, tx pgx.Tx, p reqctx.Principal, name string, d CountDocument, counts []counting) (CountDocument, error) {
	n := len(counts)
	nos, counted, entry, units, reasons := make([]int16, n), make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	for i, c := range counts {
		nos[i], counted[i], entry[i], units[i] = c.itemNo, c.counted, c.entry, c.unit
		if c.reason != nil {
			reasons[i] = *c.reason
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE inventory.count_item i SET counted_quantity = x.c::numeric, entry_quantity = x.e::numeric, entry_uom_code = x.u,
			counted_at = now(), counted_by = $2, counted_by_name = nullif($7, ''), reason_code = nullif(x.r, '')
		FROM unnest($3::smallint[], $4::text[], $5::text[], $6::text[], $8::text[]) AS x (n, c, e, u, r)
		WHERE i.count_document_id = $1 AND i.item_no = x.n AND i.counted_quantity IS NULL`, d.ID, p.ID, nos, counted, entry, units, name, reasons); err != nil {
		return CountDocument{}, fmt.Errorf("inventory: counts of count document %s: %w", d.Number, err)
	}
	if err := writeSerialCounts(ctx, tx, d, counts); err != nil {
		return CountDocument{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE inventory.count_document d SET version = version + 1, updated_by = $2,
			status = CASE WHEN NOT EXISTS (SELECT FROM inventory.count_item i WHERE i.tenant_id = d.tenant_id AND i.count_document_id = d.id
				AND i.counted_quantity IS NULL) THEN 'counted' ELSE status END
		WHERE d.id = $1`, d.ID, p.ID); err != nil {
		return CountDocument{}, fmt.Errorf("inventory: count document %s counted: %w", d.Number, err)
	}
	return loadCount(ctx, tx, d.ID, false)
}

// documentCountRefs reads what the count documents name: their materials,
// plants, storage locations and companies, and the reasons their counts
// name (S2d3).
func (e *Endpoints) documentCountRefs(ctx context.Context, ds []CountDocument) (refs, error) {
	return e.countRefs(ctx, ds, namesReason(ds))
}

// countRefs is documentCountRefs with the configuration's movement
// reasons read when withReasons says so.
func (e *Endpoints) countRefs(ctx context.Context, ds []CountDocument, withReasons bool) (refs, error) {
	var ms, units, companies []uuid.UUID
	for _, d := range ds {
		ms, units, companies = append(ms, d.materialIDs()...), append(units, d.PlantID, d.StorageLocationID), append(companies, d.LegalEntityID)
	}
	r, err := e.read(ctx, ms, units, nil, companies)
	if err != nil {
		return refs{}, err
	}
	if r.reasons, err = e.reasonsWhen(ctx, withReasons); err != nil {
		return refs{}, err
	}
	return r, nil
}
