package inventory

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// An outbound delivery's stock (ADR-0083 §5): shipping checks a pick
// against what a storage location holds (Held) and posts the delivery's
// goods issue through IssueForDelivery (S2b1; ADR-0083 §5), naming the
// batches and serial numbers it issues (S2f2, S2g2; ADR-0083 As built
// S2f2), and its reversal through ReverseForDelivery (S2b3), which gives
// them back.

// Held is what a storage location of a plant holds of a material now, in
// its base unit as a plain decimal, "0" when it has never held any. It
// reads the stock as it is, locking nothing: a pick reserves nothing, and
// the goods issue takes the stock under its locks.
func (e *Endpoints) Held(ctx context.Context, material, plant, storageLocation uuid.UUID) (string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return "", err
	}
	var q string
	err = tx.QueryRow(ctx, `SELECT trim_scale(quantity)::text FROM inventory.stock WHERE material_id = $1 AND plant_id = $2 AND storage_location_id = $3`,
		material, plant, storageLocation).Scan(&q)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "0", nil
	case err != nil:
		return "", fmt.Errorf("inventory: stock of material %s at storage location %s: %w", material, storageLocation, err)
	}
	return q, nil
}

// BatchOnHand is a batch of a material and what a storage location holds of
// it now, unrestricted, in the base unit as a plain decimal, "0" when it
// holds none.
type BatchOnHand struct {
	ID       uuid.UUID
	Number   string
	Quantity string
}

// HeldBatches reads the material's batches numbered numbers and what the
// storage location of the plant holds of each now, unrestricted (S1c3:
// quality inspection and blocked stock are not picked), by number; a
// number the material has no batch of is left out. It locks nothing, as
// Held: a pick naming batches (V400; ADR-0083 As built V400) reserves
// nothing, and the goods issue takes each batch under its locks.
func (e *Endpoints) HeldBatches(ctx context.Context, material, plant, storageLocation uuid.UUID, numbers []string) (map[string]BatchOnHand, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT b.id, b.number, coalesce(trim_scale(s.quantity)::text, '0') FROM inventory.batch b
		LEFT JOIN inventory.batch_stock s ON s.tenant_id = b.tenant_id AND s.batch_id = b.id AND s.material_id = b.material_id AND s.plant_id = $2
			AND s.storage_location_id = $3
		WHERE b.material_id = $1 AND b.number = ANY($4) ORDER BY b.number COLLATE "C"`, material, plant, storageLocation, numbers)
	held, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (BatchOnHand, error) {
		var h BatchOnHand
		return h, r.Scan(&h.ID, &h.Number, &h.Quantity)
	})
	if err != nil {
		return nil, fmt.Errorf("inventory: %d batches of material %s at storage location %s: %w", len(numbers), material, storageLocation, err)
	}
	out := make(map[string]BatchOnHand, len(held))
	for _, h := range held {
		out[h.Number] = h
	}
	return out, nil
}

// HeldSerials reads which of the material's serial numbers named are in
// stock at the storage location of the plant now, sorted; one issued, in
// transit (S2g3), elsewhere or never received is left out. It locks
// nothing, as HeldBatches: a pick naming serial numbers (V415; ADR-0083
// As built V415) reserves nothing, and the goods issue takes each serial
// number under its lock.
func (e *Endpoints) HeldSerials(ctx context.Context, material, plant, storageLocation uuid.UUID, numbers []string) ([]string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT number FROM inventory.serial WHERE material_id = $1 AND plant_id = $2 AND storage_location_id = $3
		AND number = ANY($4) ORDER BY number COLLATE "C"`, material, plant, storageLocation, numbers)
	held, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("inventory: %d serial numbers of material %s at storage location %s: %w", len(numbers), material, storageLocation, err)
	}
	return held, nil
}

// DeliveryItem is an item of an outbound delivery's goods issue: a
// positive quantity of a material in the order item's unit, out of a
// storage location of a plant; of a batch-managed material, the number of
// the batch it issues from, and of a serial-managed one, the serial
// number of each unit (S2f2, S2g2).
type DeliveryItem struct {
	MaterialID, PlantID, StorageLocationID uuid.UUID
	Quantity, Unit                         string
	Batch                                  string
	SerialNumbers                          []string
	// CustomerID and ItemKey are the customer and the order item's key the
	// item is delivered to or returned from (V158), which its cost of goods
	// sold line's profitability segment is derived from; nil when unknown.
	CustomerID *uuid.UUID
	ItemKey    *string
}

// IssueForDelivery posts an outbound delivery's goods issue (601) as a
// material document in the request's transaction, its number the
// document's reference: each item checked as an issue's is (an active
// material kept at the storage location of a plant of a company the
// caller may act in, every plant of one company), its quantity converted
// to the base unit exactly, posted on the company's date today, the
// valuations and stock locked and refused below zero, each line valued as
// an issue is (at a standard price the stock left at the price, at a
// moving price the value in proportion), and the value posted in one WA
// entry from the valuation class's stock account to its cost of goods
// sold account (422 inventory.no_inventory_account when it has none). The
// audit record and MaterialDocumentPosted are written in the request's
// transaction. What each line took from the stock is its cost (the line's
// amount, negative). An item of a batch-managed material names its batch
// by number and one of a serial-managed material its units' serial
// numbers, each in stock at the location (deliveryBatches, takeBatches,
// takeSerials; S2f2, S2g2).
//
// Where the company checks batch expiry, an item naming a batch expired
// before the posting's day is refused (expiredBatches; S2f3), here and not
// in prepare, which a 643 and a customer's return share.
func (e *Endpoints) IssueForDelivery(ctx context.Context, reference string, in []DeliveryItem) (Document, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Document{}, err
	}
	post, r, c, err := e.prepareIn(ctx, tx, "601", reference, in)
	if err != nil {
		return Document{}, err
	}
	if err := expiredBatches(movementTypes["601"], post.items, "batch_number", r, c); err != nil {
		return Document{}, err
	}
	return e.posted(ctx, tx, p, post, r)
}

// IssueForIntercompany posts an intercompany stock transport order's goods
// issue (643, S2i1; SAP's goods issue for a cross-company stock transport
// order, from memory) as a material document in the request's
// transaction, its reference the order's number: each item out of a
// storage location of the supplying plant, checked, valued and posted as
// IssueForDelivery's are, against the valuation class's cost of goods
// sold account, in the supplying company. The stock leaves the supplying
// company; it enters the receiving company's only with its goods receipt
// (a purchase order's 101), so in between it is in no company's stock or
// valuation (transit valuation is Later, ADR-0082 As built S2i). An item
// of a batch-managed material names its batch by number, and a company
// checking batch expiry refuses an expired one, as a delivery's goods
// issue does (S2f4), and one of a serial-managed material the serial
// number of each unit, in stock at the location, which it issues into
// transit (Line.ViaTransit, S2g3): in no stock until the receiving
// company's goods receipt takes them out of transit.
func (e *Endpoints) IssueForIntercompany(ctx context.Context, reference string, in []DeliveryItem) (Document, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Document{}, err
	}
	post, r, c, err := e.prepareIn(ctx, tx, "643", reference, in)
	if err != nil {
		return Document{}, err
	}
	if err := expiredBatches(movementTypes["643"], post.items, "batch_number", r, c); err != nil {
		return Document{}, err
	}
	for i := range post.lines {
		post.lines[i].ViaTransit = true
	}
	return e.posted(ctx, tx, p, post, r)
}

// prepare checks the items another context posts as a material document
// of movement type mt with the reference, as IssueForDelivery's are, the
// batch each names by number (deliveryBatches) and its serial numbers,
// and gives the posting, dated the company's date today, and its refs.
func (e *Endpoints) prepare(ctx context.Context, tx pgx.Tx, mt, reference string, in []DeliveryItem) (posting, refs, error) {
	post, r, _, err := e.prepareIn(ctx, tx, mt, reference, in)
	return post, r, err
}

// prepareIn is prepare, with the company the posting is in, whose settings
// the expiry check of a delivery's goods issue and of a 643 reads
// (expiredBatches). The check is theirs, not prepare's: a customer's
// return shares prepare, and would otherwise reach a refusal it never
// answers (TestProblemCodes reads the call graph).
func (e *Endpoints) prepareIn(ctx context.Context, tx pgx.Tx, mt, reference string, in []DeliveryItem) (posting, refs, companyOf, error) {
	items := make([]ItemInput, len(in))
	for i, it := range in {
		items[i] = ItemInput{MaterialID: it.MaterialID, PlantID: it.PlantID, StorageLocationID: it.StorageLocationID, Quantity: it.Quantity, Unit: it.Unit,
			SerialNumbers: it.SerialNumbers}
	}
	r, err := e.inputRefs(ctx, items)
	if err != nil {
		return posting{}, refs{}, companyOf{}, err
	}
	if err := deliveryBatches(ctx, tx, movementTypes[mt], in, items, &r); err != nil {
		return posting{}, refs{}, companyOf{}, err
	}
	company, lines, err := e.items(items, movementTypes[mt], r)
	if err != nil {
		return posting{}, refs{}, companyOf{}, err
	}
	c, err := e.companyOf(ctx, company)
	if err != nil {
		return posting{}, refs{}, companyOf{}, err
	}
	for i := range lines {
		it := in[lines[i].ItemNo-1] // items number their lines' ItemNo from 1 (items)
		lines[i].CustomerID, lines[i].ItemKey = it.CustomerID, it.ItemKey
	}
	return posting{company: c.le, movementType: mt, day: c.day.Date, reference: &reference, lines: lines, items: items}, r, c, nil
}

// posted writes the prepared posting and its audit record and
// MaterialDocumentPosted.
func (e *Endpoints) posted(ctx context.Context, tx pgx.Tx, p reqctx.Principal, in posting, r refs) (Document, error) {
	d, err := e.write(ctx, tx, p, in, r)
	if err != nil {
		return Document{}, err
	}
	return d, e.record(ctx, "inventory.material_document.post", d, r, map[string]any{"has_header_text": false})
}
