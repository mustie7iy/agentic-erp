package inventory

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Counts of batch-managed materials (S2c5; V397; ADR-0082 As built S2c5;
// SAP's physical inventory item per material and batch, ISEG-CHARG, from
// memory): a count document's item of a batch-managed material counts one
// batch, its book quantity the batch's stock of the item's stock type at
// the location as the document is created (unrestricted unless the
// request names another, V356), one item for each batch the book holds
// there of that type, in batch number order. A batch the count finds there that the
// book does not hold is entered as an item the count adds, of book zero,
// when it is a batch of the material (a count creates no batch). Each
// item's difference posts as any item's, its line naming the batch, so
// the batch's stock follows (takeBatches), valued at the material's
// valuation in the plant as every movement of a batch is: the product
// values no batch on its own.

// maxCountItems is how many items a count document has at most
// (count_item_item_no_check); a variable so a test lowers it.
var maxCountItems = 100

// bookItem is an item a count document is created with: a material, the
// batch it counts when it is batch-managed, the stock type it counts
// (V356), and its book quantity.
type bookItem struct {
	material  uuid.UUID
	batch     *uuid.UUID
	stockType string
	book      string
}

// bookKey is a material's stock type, by which a count's batches are read
// (batchBooks).
type bookKey struct {
	material  uuid.UUID
	stockType string
}

// bookItems are the items of the materials the lines count, in their
// order: a material's book quantity, the stock of the line's type its
// stock row holds (stock; V356), or a batch-managed material's batches
// with stock of the type there (batchBooks), one item each; one with none
// is refused (422
// inventory.no_batch_stock), as is a document of more than maxCountItems
// items (422 inventory.too_many_items). The caller holds the lines' stock
// rows' locks.
func bookItems(ctx context.Context, tx pgx.Tx, lines []Line, stock map[stockKey]stockHeld, r refs) ([]bookItem, error) {
	books, err := batchBooks(ctx, tx, lines, r)
	if err != nil {
		return nil, err
	}
	out := make([]bookItem, 0, len(lines))
	for i, l := range lines {
		m := r.materials[l.MaterialID]
		if !m.BatchManaged {
			out = append(out, bookItem{material: l.MaterialID, stockType: l.StockType, book: money.PlainQuantity(stock[keyOf(l)].of(l.StockType))})
			continue
		}
		bs := books[bookKey{l.MaterialID, l.StockType}]
		if len(bs) == 0 {
			return nil, problem.Invalid("inventory.no_batch_stock", fmt.Sprintf("items[%d].material_id", i), "Material "+m.Number+" is managed in "+
				"batches and holds no batch's stock ("+stockTypeName(l.StockType)+") at "+r.where(keyOf(l))+"; a count of it counts the batches the book "+
				"holds there, and a batch found besides them is added as the count is entered.")
		}
		out = append(out, bs...)
	}
	if len(out) > maxCountItems {
		return nil, problem.Invalid("inventory.too_many_items", "items", fmt.Sprintf("The materials make %d items, one for each batch of a material "+
			"managed in batches; a count document has at most %d.", len(out), maxCountItems))
	}
	return out, nil
}

// batchBooks reads, by material and stock type, the batches of the
// lines' batch-managed materials with stock of that type at the
// document's location (V356), in batch number order, each an item with
// its quantity as its book. Read without a lock: every posting that moves
// a batch's stock locks its location's stock row first, which the caller
// holds.
func batchBooks(ctx context.Context, tx pgx.Tx, lines []Line, r refs) (map[bookKey][]bookItem, error) {
	var ms []uuid.UUID
	for _, l := range lines {
		if r.materials[l.MaterialID].BatchManaged && !slices.Contains(ms, l.MaterialID) {
			ms = append(ms, l.MaterialID)
		}
	}
	out := map[bookKey][]bookItem{}
	if len(ms) == 0 {
		return out, nil
	}
	rows, _ := tx.Query(ctx, `SELECT s.material_id, s.batch_id, t.stock_type, trim_scale(t.quantity)::text FROM inventory.batch_stock s
		JOIN inventory.batch b ON b.tenant_id = s.tenant_id AND b.id = s.batch_id
		CROSS JOIN LATERAL (VALUES (1, 'unrestricted', s.quantity), (2, 'quality_inspection', s.quality_inspection), (3, 'blocked', s.blocked))
			AS t (n, stock_type, quantity)
		WHERE s.material_id = ANY($1) AND s.plant_id = $2 AND s.storage_location_id = $3 AND t.quantity > 0
		ORDER BY s.material_id, t.n, b.number COLLATE "C"`, ms, lines[0].PlantID, lines[0].StorageLocationID)
	var it bookItem
	var batch uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&it.material, &batch, &it.stockType, &it.book}, func() error {
		b := batch
		it.batch = &b
		k := bookKey{it.material, it.stockType}
		out[k] = append(out[k], it)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("inventory: batches of %d materials at a count's location: %w", len(ms), err)
	}
	return out, nil
}

// foundBatch is a batch an entry names that the document has no item of:
// the entry's index, the batch and the stock type it is found in (V356).
type foundBatch struct {
	entry     int
	batch     Batch
	stockType string
}

// foundKey is a batch found in a stock type, as an entry names it.
type foundKey struct {
	name      batchName
	stockType string
}

// foundBatches checks the entries that name a batch found rather than an
// item (each names one or the other, 422 inventory.item_required): its
// material one the document counts in the entry's stock type (V356;
// unrestricted unless it names another) by an item it has not handed to a
// recount document (422 inventory.material_not_counted) and managed in
// batches (422 inventory.batch_not_allowed), the batch one of the
// material's (422 inventory.batch_invalid; a count creates none), no item
// of the document in that type already (422 inventory.batch_counted) and
// named once in a type in the request (422 inventory.duplicate_item), and
// the document left with at most maxCountItems items. As a recount
// document takes all of a material's items (wholeMaterials), the document
// holds every open count of the material at the location, so no other
// counts the batch; should one, count_item_one_open refuses it (409
// inventory.count_open). It answers them in the entries' order.
func foundBatches(ctx context.Context, tx pgx.Tx, d CountDocument, entries []CountEntry, r refs) ([]foundBatch, error) {
	var found []foundKey
	for i, en := range entries {
		named, err := namesBatch(d, i, en, r)
		if err != nil {
			return nil, err
		}
		if !named {
			continue
		}
		k := foundKey{batchName{*en.MaterialID, *en.BatchNumber}, en.stockType()}
		if slices.Contains(found, k) {
			return nil, problem.Invalid("inventory.duplicate_item", fmt.Sprintf("items[%d].batch_number", i), "Batch "+*en.BatchNumber+
				" is entered once in a stock type in a request.")
		}
		found = append(found, k)
	}
	if len(found) == 0 {
		return nil, nil
	}
	if len(d.Items)+len(found) > maxCountItems {
		return nil, problem.Invalid("inventory.too_many_items", "items", fmt.Sprintf("Count document %s has %d items; with %d batches found it would "+
			"have more than %d.", d.Number, len(d.Items), len(found), maxCountItems))
	}
	var names []batchName
	for _, k := range found {
		if !slices.Contains(names, k.name) {
			names = append(names, k.name)
		}
	}
	known, err := batchesNamed(ctx, tx, slices.SortedFunc(slices.Values(names), batchName.compare))
	if err != nil {
		return nil, err
	}
	out := make([]foundBatch, 0, len(found))
	for i, en := range entries {
		if en.ItemNo != 0 {
			continue
		}
		b, ok := known[batchName{*en.MaterialID, *en.BatchNumber}]
		if !ok {
			return nil, problem.Invalid("inventory.batch_invalid", fmt.Sprintf("items[%d].batch_number", i), "Material "+
				r.materials[*en.MaterialID].Number+" has no batch "+*en.BatchNumber+"; a count adds a batch the material has (POST /v1/batches).")
		}
		if err := batchItem(d, i, b, en.stockType()); err != nil {
			return nil, err
		}
		out = append(out, foundBatch{entry: i, batch: b, stockType: en.stockType()})
	}
	return out, nil
}

// namesBatch checks whether an entry names a batch found, not an item,
// and that the batch's material is one the document counts in the
// entry's stock type and managed in batches.
func namesBatch(d CountDocument, i int, en CountEntry, r refs) (bool, error) {
	at := fmt.Sprintf("items[%d].", i)
	switch {
	case (en.ItemNo != 0) == (en.MaterialID != nil || en.BatchNumber != nil), en.ItemNo == 0 && (en.MaterialID == nil || en.BatchNumber == nil):
		return false, problem.Invalid("inventory.item_required", at+"item_no", "An entry names the item it counts (item_no), or, for a batch "+
			"found that the document has no item of, its material and batch (material_id and batch_number), not both.")
	case en.StockType != nil && !knownStockType(*en.StockType):
		return false, unknownStockType(at + "stock_type")
	case en.ItemNo != 0 && en.StockType != nil:
		return false, problem.Invalid("inventory.stock_type_not_allowed", at+"stock_type", "An entry of an item counts the item's stock type; "+
			"only a batch found names the stock type it is found in.")
	case en.ItemNo != 0:
		return false, nil
	case !slices.ContainsFunc(d.Items, func(it CountItem) bool {
		return it.MaterialID == *en.MaterialID && it.StockType == en.stockType() && !it.handed()
	}):
		return false, problem.Invalid("inventory.material_not_counted", at+"material_id", "Count document "+d.Number+" counts no item of this "+
			"material in this stock type ("+stockTypeName(en.stockType())+"), or handed its items to a recount document; a batch found is added "+
			"to the document counting its material in the stock type it is found in.")
	case !r.materials[*en.MaterialID].BatchManaged:
		return false, problem.Invalid("inventory.batch_not_allowed", at+"batch_number", "Material "+r.materials[*en.MaterialID].Number+
			" is not managed in batches; its item is counted by its number.")
	}
	return true, nil
}

// batchItem refuses a batch found in a stock type that the document has
// an item of in that type: its count is entered on that item.
func batchItem(d CountDocument, i int, b Batch, stockType string) error {
	for _, it := range d.Items {
		if it.BatchID != nil && *it.BatchID == b.ID && it.StockType == stockType {
			return problem.Invalid("inventory.batch_counted", fmt.Sprintf("items[%d].batch_number", i), fmt.Sprintf("Batch %s (%s) is item %d of "+
				"count document %s; its count is entered on that item.", b.Number, stockTypeName(stockType), it.ItemNo, d.Number))
		}
	}
	return nil
}

// addBatchItems writes the batches found as the document's items, open,
// of book zero and added by the count, numbered after its last item in
// the entries' order, and points each entry at its item; it reads the
// document back. The caller holds the document's row lock.
func addBatchItems(ctx context.Context, tx pgx.Tx, p reqctx.Principal, d CountDocument, found []foundBatch, entries []CountEntry) (CountDocument, error) {
	last := d.Items[len(d.Items)-1].ItemNo // a document has an item from its creation on
	ms, batches, types := make([]uuid.UUID, len(found)), make([]uuid.UUID, len(found)), make([]string, len(found))
	for i, f := range found {
		ms[i], batches[i], types[i] = f.batch.MaterialID, f.batch.ID, f.stockType
		entries[f.entry].ItemNo = int(last) + i + 1
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.count_item (tenant_id, count_document_id, item_no, material_id, plant_id, storage_location_id,
			book_quantity, batch_id, added, stock_type)
		SELECT $1, $2, $3 + x.n, x.m, $4, $5, 0, x.b, true, x.t FROM unnest($6::uuid[], $7::uuid[], $8::text[]) WITH ORDINALITY AS x (m, b, t, n)
		ORDER BY x.n`, p.TenantID, d.ID, last, d.PlantID, d.StorageLocationID, ms, batches, types); err != nil {
		return CountDocument{}, fmt.Errorf("inventory: batches found by count document %s: %w", d.Number, err)
	}
	return loadCount(ctx, tx, d.ID, false)
}
