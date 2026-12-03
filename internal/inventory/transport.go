package inventory

import (
	"context"
	"fmt"
	"math/big"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Stock transport orders within a company (S2h; ADR-0082 As built S2h):
// procurement posts an order's goods issue (351), which takes the stock
// out of the supplying storage location and puts it in transit to the
// receiving one, valued in the receiving plant as a transfer between
// plants is (SAP's 351 posts the stock accounts of both plants, from
// memory), and its goods receipt (101), which takes the stock out of
// transit into the receiving storage location, within the receiving
// plant's valuation and so posting nothing, as a 311 does. Stock in
// transit is a line in_transit (inventory.transit_stock), neither
// location's stock. Neither document is reversed yet (409
// inventory.reverse_stock_transport).
//
// Batches (S2f4; ADR-0082 As built S2f4): the goods issue names the batch
// each item of a batch-managed material leaves from, by number, as a
// delivery's goods issue does (deliveryBatches), and refuses an expired
// one where the company checks expiry (expiredBatches); the line in
// transit carries the same batch (inventory.transit_batch_stock). The
// goods receipt names the batch it takes in by number too, and takes it
// out of transit into the receiving location under that batch, with the
// batch's own dates: a batch is the material's (inventory.batch), not a
// plant's, so it is the same batch at both plants. That it names the
// batch the issue put in transit is procurement's check (IssuedBatches),
// which knows the order; the stock in transit of the batch refuses
// taking more than it holds whatever the order.
//
// Serial numbers (S2g3; ADR-0082 As built S2g3): the goods issue names the
// serial number of each unit of a serial-managed material's item, each in
// stock at the supplying location, and its line in transit carries them:
// the units are then in transit by that goods issue, at neither plant,
// and no other movement moves them. The goods receipt names them too and
// the goods issue, and takes them out of that goods issue's transit into
// the receiving location; procurement refuses naming another unit first
// (SerialsInTransit), as it knows the order.

func init() {
	// takeStock refuses taking more out of transit than is in it first,
	// naming it; this is the database's answer should one pass it.
	problem.RegisterConstraint("transit_stock_not_negative", func() *problem.Problem {
		return problem.Conflict("inventory.insufficient_stock", "A goods movement would take a stock in transit below zero.")
	})
	// takeBatches refuses a batch's shortage in transit first (S2f4).
	problem.RegisterConstraint("transit_batch_stock_not_negative", func() *problem.Problem {
		return problem.Conflict("inventory.insufficient_stock", "A goods movement would take a batch's stock in transit below zero.")
	})
}

// transportReceipt is the goods receipt of a stock transport order: a
// 101 that moves stock from transit into its storage location, as a
// transfer between storage locations of one plant does.
var transportReceipt = movementType{name: "Goods receipt for a stock transport order", sign: -1, transfer: betweenStorageLocations, transport: true,
	tracked: true}

// transportOrdering is the check of a stock transport order's items at
// its creation (TransportQuantities): its goods issue's, but the batches,
// which the goods issue names.
var transportOrdering = func() movementType {
	mt := movementTypes["351"]
	mt.trackedLater = true
	return mt
}()

// TransportItem is an item of a stock transport order's goods issue or
// receipt: a positive quantity of a material in one of its units, from a
// storage location of the supplying plant to one of the receiving plant.
// Batch is the number of the batch of a batch-managed material the item
// moves, "" for another material or when the order is created (S2f4), and
// SerialNumbers the serial number of each unit of a serial-managed one,
// none then (S2g3).
// BaseQuantity is the order's quantity in the material's base unit, as it
// was converted when the order was created: the goods issue and receipt
// move exactly that, whatever an alternative unit's factor is since (a
// material change may change or remove it), so the receipt takes out of
// transit what the issue put in; Quantity and Unit are what each
// document's lines show as entered. TransportQuantities, which converts
// it, takes none.
type TransportItem struct {
	MaterialID                                 uuid.UUID
	SupplyingPlantID, SupplyingStorageLocation uuid.UUID
	ReceivingPlantID, ReceivingStorageLocation uuid.UUID
	Quantity, Unit, BaseQuantity               string
	Batch                                      string
	SerialNumbers                              []string
}

// IssueForTransport posts a stock transport order's goods issue (351) as
// a material document in the request's transaction, its reference the
// order's number: each item checked as a transfer between plants is (an
// active material kept at both storage locations, both plants of one
// company the caller may act in and the material extended to both), its
// quantity converted to the base unit exactly, posted on the company's
// date today, the valuations and the stock locked and refused below zero
// or while a count blocks the supplying location, the issue valued as an
// issue is and the stock in transit at what it took, at the receiving
// plant's standard price with the rest a price difference, and posted in
// one WA entry between the classes' stock accounts. The audit record and
// MaterialDocumentPosted are written in the request's transaction. An
// item of a batch-managed material names its batch by number, which the
// line in transit carries, and a company checking batch expiry refuses an
// expired one (S2f4).
func (e *Endpoints) IssueForTransport(ctx context.Context, reference string, in []TransportItem) (Document, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Document{}, err
	}
	company, lines, items, r, err := e.issueLines(ctx, tx, in, movementTypes["351"])
	if err != nil {
		return Document{}, err
	}
	c, err := e.companyOf(ctx, company)
	if err != nil {
		return Document{}, err
	}
	if err := expiredBatches(movementTypes["351"], items, "batch_number", r, c); err != nil {
		return Document{}, err
	}
	return e.postTransport(ctx, tx, p, posting{movementType: "351", reference: &reference, lines: lines, items: items}, c, r)
}

// TransportQuantities checks a stock transport order's items as its goods
// issue checks them (IssueForTransport), moving nothing and reading no
// stock or valuation, and answers the plants' company and each item's
// quantity in its material's base unit, exactly. It names no batch: the
// goods issue does (S2f4).
func (e *Endpoints) TransportQuantities(ctx context.Context, in []TransportItem) (uuid.UUID, []string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return uuid.Nil, nil, err
	}
	company, lines, _, _, err := e.issueLines(ctx, tx, in, transportOrdering)
	if err != nil {
		return uuid.Nil, nil, err
	}
	base := make([]string, len(in))
	for _, l := range lines {
		if l.InTransit {
			base[l.ItemNo-1] = l.Quantity
		}
	}
	return company, base, nil
}

// issueLines are the lines of a stock transport order's goods issue, each
// item checked as a transfer between plants (301) is: its issue from the
// supplying storage location, then its receipt in transit to the
// receiving one. An item with its base quantity moves that, in the base
// unit, and its lines show the quantity and unit it was ordered in. Of a
// movement type that carries batches, each item names its batch by number
// as a delivery's goods issue does (deliveryBatches), and both its lines
// carry it, as they carry its serial numbers (S2g3).
func (e *Endpoints) issueLines(ctx context.Context, tx pgx.Tx, in []TransportItem, mt movementType) (uuid.UUID, []Line, []ItemInput, refs, error) {
	items := make([]ItemInput, len(in))
	for i, it := range in {
		items[i] = ItemInput{MaterialID: it.MaterialID, PlantID: it.SupplyingPlantID, StorageLocationID: it.SupplyingStorageLocation, Quantity: it.Quantity,
			Unit: it.Unit, ToPlantID: &in[i].ReceivingPlantID, ToStorageLocationID: &in[i].ReceivingStorageLocation, SerialNumbers: it.SerialNumbers}
	}
	r, err := e.inputRefs(ctx, items)
	if err != nil {
		return uuid.Nil, nil, nil, refs{}, err
	}
	for i, it := range in {
		if m, ok := r.materials[it.MaterialID]; ok && it.BaseQuantity != "" {
			items[i].Quantity, items[i].Unit = it.BaseQuantity, m.BaseUnit
		}
	}
	if !mt.trackedLater {
		if err := deliveryBatches(ctx, tx, mt, batchesOf(in), items, &r); err != nil {
			return uuid.Nil, nil, nil, refs{}, err
		}
	}
	company, lines, err := e.items(items, mt, r)
	if err != nil {
		return uuid.Nil, nil, nil, refs{}, err
	}
	for i := range lines {
		it := in[lines[i].ItemNo-1]
		lines[i].EntryQuantity, lines[i].EntryUnit = it.Quantity, it.Unit
		lines[i].InTransit = money.ParseRat(lines[i].Quantity).Sign() > 0 // each item's receiving line
	}
	return company, lines, items, r, nil
}

// ReceiveForTransport posts a stock transport order's goods receipt (101)
// as a material document in the request's transaction, its reference the
// order's number: each item's base quantity, what its goods issue put in
// transit, leaves the stock in transit to its receiving storage location
// (409 inventory.insufficient_stock when less is in transit) and enters
// that location's stock, the location active and the material kept
// there; a material blocked since the issue is still received, as its
// stock is the company's already. Within the receiving plant's valuation
// it moves no value and posts nothing. An item of a batch-managed
// material names its batch by number, which leaves the stock in transit
// and enters the location's under the same batch (S2f4), and one of a
// serial-managed material the serial number of each unit, which leaves
// the transit of the order's goods issue (issue) and enters the
// location's stock (S2g3).
func (e *Endpoints) ReceiveForTransport(ctx context.Context, reference string, issue uuid.UUID, in []TransportItem) (Document, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Document{}, err
	}
	items := make([]ItemInput, len(in))
	for i, it := range in {
		items[i] = ItemInput{MaterialID: it.MaterialID, PlantID: it.ReceivingPlantID, StorageLocationID: it.ReceivingStorageLocation, Quantity: it.Quantity,
			Unit: it.Unit, SerialNumbers: it.SerialNumbers}
	}
	r, err := e.inputRefs(ctx, items)
	if err != nil {
		return Document{}, err
	}
	if err := deliveryBatches(ctx, tx, transportReceipt, batchesOf(in), items, &r); err != nil {
		return Document{}, err
	}
	company, lines, err := receiptLines(in, items, issue, r)
	if err != nil {
		return Document{}, err
	}
	c, err := e.companyOf(ctx, company)
	if err != nil {
		return Document{}, err
	}
	return e.postTransport(ctx, tx, p, posting{movementType: "101", reference: &reference, lines: lines, items: items, kind: &transportReceipt}, c, r)
}

// batchesOf are the batches a stock transport order's items name, as a
// delivery's items name theirs (deliveryBatches).
func batchesOf(in []TransportItem) []DeliveryItem {
	out := make([]DeliveryItem, len(in))
	for i, it := range in {
		out[i] = DeliveryItem{MaterialID: it.MaterialID, Batch: it.Batch}
	}
	return out
}

// postTransport posts a stock transport order's document on its
// company's date today and records it.
func (e *Endpoints) postTransport(ctx context.Context, tx pgx.Tx, p reqctx.Principal, in posting, c companyOf, r refs) (Document, error) {
	in.company, in.day = c.le, c.day.Date
	d, err := e.write(ctx, tx, p, in, r)
	if err != nil {
		return Document{}, err
	}
	return d, e.record(ctx, "inventory.material_document.post", d, r, map[string]any{"has_header_text": false})
}

// receiptLines are the lines of a stock transport order's goods receipt:
// for each item, its base quantity in transit to its storage location
// taken out and then put into the location, both at the receiving plant,
// both naming the item's serial numbers (one per unit, each once; S2g3),
// the line in transit the goods issue (issue) whose transit they leave.
func receiptLines(in []TransportItem, items []ItemInput, issue uuid.UUID, r refs) (uuid.UUID, []Line, error) {
	var company uuid.UUID
	var lines []Line
	for i, it := range items {
		at := fmt.Sprintf("items[%d].", i)
		m, ok := r.materials[it.MaterialID]
		if !ok {
			return uuid.Nil, nil, problem.Invalid("inventory.material_invalid", at+"material_id", "No material with this id.")
		}
		c, err := location(at+"plant_id", at+"storage_location_id", m, it.PlantID, it.StorageLocationID, r)
		if err != nil {
			return uuid.Nil, nil, err
		}
		if company != uuid.Nil && c != company {
			return uuid.Nil, nil, problem.Invalid("inventory.mixed_companies", at+"plant_id",
				"A material document moves the stock of one company; this plant is of another than the items before it.")
		}
		company = c
		base, err := baseQuantity(at+"quantity", m, in[i].BaseQuantity, m.BaseUnit)
		if err != nil {
			return uuid.Nil, nil, err
		}
		if err := serialsOf(at, it, transportReceipt, m, base); err != nil {
			return uuid.Nil, nil, err
		}
		in := Line{ItemNo: int16(i + 1), MaterialID: m.ID, PlantID: it.PlantID, StorageLocationID: it.StorageLocationID, EntryQuantity: it.Quantity,
			EntryUnit: it.Unit, Quantity: money.PlainQuantity(base), BatchID: it.BatchID, SerialNumbers: it.SerialNumbers} // at most 100 items (the contract's)
		out := in
		out.InTransit, out.Quantity, out.TransitDocumentID = true, money.PlainQuantity(new(big.Rat).Neg(base)), &issue
		out.LineNo, in.LineNo = int16(len(lines)+1), int16(len(lines)+2)
		lines = append(lines, out, in)
	}
	return company, lines, repeatedSerials(items)
}

// transport says the document moves stock in transit: a stock transport
// order's goods issue or receipt. The in_transit lines are the only mark
// of it a 101 carries (a purchase order's 101 has none), so a document is
// told by them alone; every line a transport document posts with a line in
// transit beside it (issueLines, receiptLines).
func (d Document) transport() bool {
	return slices.ContainsFunc(d.Lines, func(l Line) bool { return l.InTransit })
}

// typeName is the name of the document's movement type: a stock
// transport order's goods receipt is a 101 of its own.
func (d Document) typeName() string {
	return typeNameOf(d.MovementType, d.transport())
}

// typeNameOf is the name of a movement type of a document that moves
// stock in transit (transport) or not; a serial number's history names
// its documents' types by it too (S2g3).
func typeNameOf(movementType string, transport bool) string {
	if movementType == "101" && transport {
		return transportReceipt.name
	}
	return movementTypes[movementType].name
}

// IssuedBatches answers, by item number, the batch each item of a stock
// transport order's goods issue (351) or an intercompany one's (643) took
// out of the supplying storage location, by its number; an item of a
// material not batch-managed is not in it (S2f4). Procurement checks a
// goods receipt against it: the receipt names the batch the issue put on
// its way. The document is read by id within the tenant, whichever
// company the caller acts in: the receiving company's clerk checks a
// receipt against the supplying company's issue of the same order, and
// learns no more of it than the batch numbers the goods carry. A
// document's movements never change, so they are read without a lock.
func (e *Endpoints) IssuedBatches(ctx context.Context, document uuid.UUID) (map[int16]string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT m.item_no, b.number FROM inventory.movement m JOIN inventory.batch b ON b.tenant_id = m.tenant_id AND b.id = m.batch_id
		WHERE m.material_document_id = $1 AND m.quantity < 0 AND NOT m.in_transit ORDER BY m.item_no, m.line_no`, document)
	out := map[int16]string{}
	var item int16
	var number string
	if _, err := pgx.ForEachRow(rows, []any{&item, &number}, func() error {
		out[item] = number
		return nil
	}); err != nil {
		return nil, fmt.Errorf("inventory: batches issued by material document %s: %w", document, err)
	}
	return out, nil
}

// SerialsInTransit answers, by item number, the serial numbers each item
// of a stock transport order's goods issue (351) or an intercompany one's
// (643) put in transit and no receipt has taken out yet, sorted; an item
// with none is not in it (S2g3). Procurement checks a goods receipt
// against it, as against IssuedBatches, which says why the document is
// read by id within the tenant and without a lock, and shows it on the
// intercompany order's items to the receiving company, which may not read
// the supplying company's goods issue or serial numbers.
func (e *Endpoints) SerialsInTransit(ctx context.Context, document uuid.UUID) (map[int16][]string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT m.item_no, s.number FROM inventory.movement m
		JOIN inventory.movement_serial ms ON ms.tenant_id = m.tenant_id AND ms.material_document_id = m.material_document_id AND ms.line_no = m.line_no
		JOIN inventory.serial s ON s.tenant_id = ms.tenant_id AND s.id = ms.serial_id
		WHERE m.material_document_id = $1 AND m.quantity < 0 AND NOT m.in_transit AND s.transit_document_id = $1
		ORDER BY m.item_no, s.number COLLATE "C"`, document)
	out := map[int16][]string{}
	var item int16
	var number string
	if _, err := pgx.ForEachRow(rows, []any{&item, &number}, func() error {
		out[item] = append(out[item], number)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("inventory: serial numbers in transit by material document %s: %w", document, err)
	}
	return out, nil
}
