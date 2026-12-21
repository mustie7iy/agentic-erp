package inventory

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// RecountByDocument hands counted items of a count document to a new
// count document that recounts them, linked to the first, at the first's
// version (ADR-0082 As built S2d5; SAP MI11's recount document and its
// reference to the original, from memory). The new document counts the
// same materials at the same storage location from the same book
// quantities, which the posting block has kept frozen since the first was
// created; it is dated the company's date today and numbered from its
// physical_inventory range. On the first, each item handed over keeps its
// count, names the recount document and is closed: it is never posted or
// recounted there, and its outcome is the recount document's (posted by
// it, or nothing posted when its differences are rejected or withdrawn,
// the material then counted again by a new document as any). Closing the
// first's item and opening the recount's in one transaction passes the
// posting block on with no gap. Only a counting or counted document hands
// items over, as only such a document is recounted (Recount). The first's
// row lock serializes it with the first's other writers; the new document
// is the caller's alone until it commits. It answers the recount document.
func (e *Endpoints) RecountByDocument(ctx context.Context, id uuid.UUID, ifMatch func(CountDocument) error, itemNos []int) (CountDocument, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return CountDocument{}, err
	}
	d, r, set, err := e.recountable(ctx, tx, id, ifMatch, itemNos)
	if err != nil {
		return CountDocument{}, err
	}
	if err := wholeMaterials(d, set, r); err != nil {
		return CountDocument{}, err
	}
	c, err := e.companyOf(ctx, d.LegalEntityID)
	if err != nil {
		return CountDocument{}, err
	}
	n, err := e.countNumber(ctx, c)
	if err != nil {
		return CountDocument{}, err
	}
	first, recount, err := writeRecountDocument(ctx, tx, p, d, c, n, set)
	if err != nil {
		return CountDocument{}, err
	}
	return recount, recordRecountDocument(ctx, first, recount, set, r)
}

// writeRecountDocument writes the recount document naming the first, hands
// the set's items over on the first (closed, naming it), then writes the
// recount's items, open, of the same materials, batches (S2c5; an item the
// count added stays one), stock types (V356), book quantities and units the book held (S2c6)
// in the first's item order, numbered from 1, and moves the first to a new
// version. The first's items close before the recount's open, as one open
// count of a material at a location asks (count_item_one_open); the pair
// is checked at commit (count_recount_paired). It reads both back. The
// caller holds the first's row lock.
func writeRecountDocument(ctx context.Context, tx pgx.Tx, p reqctx.Principal, d CountDocument, c companyOf, n numbering,
	set []CountItem) (first, recount CountDocument, err error) {
	nos := make([]int16, len(set))
	for i, it := range set {
		nos[i] = it.ItemNo
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.count_document (tenant_id, id, legal_entity_id, fiscal_year, number, plant_id, storage_location_id,
			document_date, recount_of, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)`,
		p.TenantID, n.id, c.le.ID, n.year, n.number, d.PlantID, d.StorageLocationID, c.day.Date, d.ID, p.ID); err != nil {
		return CountDocument{}, CountDocument{}, fmt.Errorf("inventory: insert recount document %s of count document %s: %w", n.number, d.Number, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE inventory.count_item SET open = false, recount_document_id = $2 WHERE count_document_id = $1 AND item_no = ANY($3)`,
		d.ID, n.id, nos); err != nil {
		return CountDocument{}, CountDocument{}, fmt.Errorf("inventory: hand items of count document %s to %s: %w", d.Number, n.number, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.count_item (tenant_id, count_document_id, item_no, material_id, plant_id, storage_location_id,
			book_quantity, batch_id, added, stock_type)
		SELECT tenant_id, $2, row_number() OVER (ORDER BY item_no), material_id, plant_id, storage_location_id, book_quantity, batch_id, added,
			stock_type
		FROM inventory.count_item WHERE count_document_id = $1 AND item_no = ANY($3) ORDER BY item_no`, d.ID, n.id, nos); err != nil {
		return CountDocument{}, CountDocument{}, fmt.Errorf("inventory: items of recount document %s: %w", n.number, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.count_serial (tenant_id, count_document_id, item_no, serial_id, material_id, book)
		SELECT s.tenant_id, $2, x.no, s.serial_id, s.material_id, true FROM inventory.count_serial s
		JOIN (SELECT item_no, row_number() OVER (ORDER BY item_no) AS no FROM inventory.count_item WHERE count_document_id = $1 AND item_no = ANY($3)) x
			ON x.item_no = s.item_no
		WHERE s.count_document_id = $1 AND s.book ORDER BY x.no, s.serial_id`, d.ID, n.id, nos); err != nil {
		return CountDocument{}, CountDocument{}, fmt.Errorf("inventory: units of recount document %s: %w", n.number, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE inventory.count_document SET version = version + 1, updated_by = $2 WHERE id = $1`, d.ID, p.ID); err != nil {
		return CountDocument{}, CountDocument{}, fmt.Errorf("inventory: count document %s recounted by %s: %w", d.Number, n.number, err)
	}
	if first, err = loadCount(ctx, tx, d.ID, false); err != nil {
		return CountDocument{}, CountDocument{}, err
	}
	recount, err = loadCount(ctx, tx, n.id, false)
	return first, recount, err
}

// recordRecountDocument adds the audit records of a recount by a new
// document (ADR-0011), each naming the other: the first's handing over
// (inventory.count_document.recount_document), naming the recount
// document and the items handed to it with their counts, and the recount
// document's creation, naming the first it recounts; and publishes
// PhysicalInventoryRecountRequested of the first in the same transaction
// (ADR-0007), as a recount on the same document does, naming the recount
// document, for whoever counts the items again.
func recordRecountDocument(ctx context.Context, first, recount CountDocument, set []CountItem, r refs) error {
	payload, items := recountPayload(first, set, r)
	payload["recount_document_id"], payload["recount_document_number"] = recount.ID, recount.Number
	detail := countDetail(first, r)
	detail["recounted"], detail["recount_document_id"], detail["recount_document_number"] = items, recount.ID, recount.Number
	if err := audit.Record(ctx, "inventory.count_document.recount_document", "inventory.count_document", first.ID, detail,
		recountEvent(first, payload)); err != nil {
		return fmt.Errorf("inventory: record the recount of count document %s by %s: %w", first.Number, recount.Number, err)
	}
	return recordCount(ctx, "inventory.count_document.create", recount, r)
}

// wholeMaterials refuses a recount document that would take some of a
// material's items, of its batches (S2c5) or stock types (V356), and leave
// others open on the first: the posting block is the material's at the
// location, so the open items of a material are one document's, and a
// recount document takes all of them (422 inventory.batches_together,
// naming the item left). Decided by default: SAP's recount document recounts single items
// (MI11, from memory), but its block is the document's; here one
// document's block at a time keeps the recount document's posting free.
func wholeMaterials(d CountDocument, set []CountItem, r refs) error {
	taken := map[int16]bool{}
	for _, it := range set {
		taken[it.ItemNo] = true
	}
	for _, it := range d.Items {
		if taken[it.ItemNo] || it.handed() || !slices.ContainsFunc(set, func(s CountItem) bool { return s.MaterialID == it.MaterialID }) {
			continue
		}
		what := stockTypeName(it.StockType)
		if it.BatchNumber != nil {
			what = "batch " + *it.BatchNumber + ", " + what
		}
		return problem.Invalid("inventory.batches_together", "items", fmt.Sprintf("Item %d (material %s, %s) of count document %s counts the "+
			"same material as the items handed over; a recount document takes all of a material's items counted here, of every batch and "+
			"stock type, so one document at a time blocks its postings.", it.ItemNo, r.materials[it.MaterialID].Number, what, d.Number))
	}
	return nil
}
