package inventory

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A purchase order's goods receipt into stock (S1e; ADR-0082 §2 and As
// built S1e): procurement's goods movement of stock items posts a 101,
// and its reversal a 102, through ReceiveForOrder and ReverseForOrder in
// its own transaction; a return to the supplier a 122 through
// ReturnForOrder, and its reversal a 123 through ReverseForOrder (S1e2).
// The material document is valued as any is, but its value posts on the
// entry procurement posts for the goods movement, against GR/IR (source
// context procurement, which moves the order items' GR/IR positions), not
// on an entry of its own: each item's GR/IR counter line goes to its
// valuation class's stock account, the part the stock does not take to
// the class's price difference account (ledger.GRIRStock).

// OrderItem is a stock item of a purchase order a goods receipt moves: a
// positive quantity of its material in the order item's unit, into a
// storage location of a plant; the batch of a batch-managed material, and
// the serial number of each unit of a serial-managed one (S2f1, S2g1);
// the stock type it goes into, "" for the one its material's plant says
// (S1c4, receiptTypes). FromTransit: the item is of an intercompany stock
// transport order, whose goods issue (643, this document) put its serial
// numbers in transit, and receives them from there (S2g3); nil for
// another order's.
type OrderItem struct {
	MaterialID, PlantID, StorageLocationID uuid.UUID
	Quantity, Unit                         string
	Batch                                  *ReceiptBatch
	SerialNumbers                          []string
	StockType                              string
	FromTransit                            *uuid.UUID
}

// OrderReceipt is a purchase order goods receipt's stock items, in the
// goods movement's order, posted on its posting date with its number as
// the reference.
type OrderReceipt struct {
	Company   uuid.UUID
	Day       time.Time
	Reference string
	Items     []OrderItem
}

// PostEntry posts a goods movement's entry, with the stock part of each
// stock item's GR/IR item (bookings, one per item of the material
// document in item order), and answers the entry and what each of them
// put on its stock and price difference accounts, in the same order
// (ledger.Entry.Stock). A refusal posts nothing.
type PostEntry func(bookings []ledger.GRIRStock) (ledger.Entry, []ledger.StockPosted, error)

// ReceiveForOrder posts a purchase order's goods receipt of stock items
// (101) as a material document: each item checked as a receipt's is (an
// active material kept at the storage location of a plant of the
// company), its quantity converted to the base unit exactly, its batch
// found or created (receiptBatches) and its serial numbers checked as a
// 501's are, the valuations and stock locked, then the entry posted by
// post with the stock's part of each item, a moving-priced receipt taking
// what its GR/IR line moves, a standard-priced one its quantity at the
// price and the rest a price difference. An item without a valuation is refused
// (422 inventory.no_valuation) before anything is posted.
func (e *Endpoints) ReceiveForOrder(ctx context.Context, in OrderReceipt, post PostEntry) (Document, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Document{}, err
	}
	items := make([]ItemInput, len(in.Items))
	for i, it := range in.Items {
		items[i] = ItemInput{MaterialID: it.MaterialID, PlantID: it.PlantID, StorageLocationID: it.StorageLocationID, Quantity: it.Quantity, Unit: it.Unit,
			SerialNumbers: it.SerialNumbers, FromTransit: it.FromTransit}
	}
	r, err := e.inputRefs(ctx, items)
	if err != nil {
		return Document{}, err
	}
	if err := e.receiptBatches(ctx, tx, p, in.Items, items, &r); err != nil {
		return Document{}, err
	}
	types, err := receiptTypes(in.Items, r)
	if err != nil {
		return Document{}, err
	}
	return e.postOrder(ctx, tx, p, orderPosting{movementType: "101", company: in.Company, day: in.Day, reference: in.Reference, stockTypes: types}, items,
		r, post)
}

// OrderReturn is a return to the supplier of a purchase order's stock
// items (S1e2): each a positive quantity of its material in the order
// item's unit out of the storage location it was received into, naming
// the batch it gives back by number and the serial number of each unit,
// as a delivery's goods issue names them, in the goods movement's order,
// posted on its posting date with its number as the reference.
type OrderReturn struct {
	Company   uuid.UUID
	Day       time.Time
	Reference string
	Items     []DeliveryItem
	// StockTypes are the stock type each item is returned out of, in item
	// order (V377): quality inspection or blocked stock as well as
	// unrestricted; nil or "": unrestricted, as before.
	StockTypes []string
	// Receipts are the goods receipt each item gives goods back of, in
	// item order (V376): the item leaves the stock at that receipt's
	// value; nil, or a nil one: at the stock's own value, as before.
	Receipts []*ReturnedReceipt
}

// ReturnedReceipt is the goods receipt (101) a return's item gives goods
// back of (V376): its material document and the item of it, and, in the
// order item's unit, the quantity that item received and what returns
// naming it took back before this one, net of their reversals.
type ReturnedReceipt struct {
	DocumentID         uuid.UUID
	ItemNo             int16
	Received, Returned string
}

// ReturnForOrder posts a return of a purchase order's stock items to the
// supplier (122; S1e2, ADR-0082 As built S1e2) as a material document:
// each item checked as an issue's is (an active material kept at the
// storage location of a plant of the company), its quantity converted to
// the base unit exactly, its batch one of the material's by number
// (deliveryBatches) and its serial numbers in stock there (takeSerials),
// the valuations and stock locked and refused below zero (409
// inventory.insufficient_stock: what is returned is still in stock), each
// line valued out of the stock as a receipt's reversal (102) is (at a
// standard price the stock left at the price, at a moving price the value
// in proportion), and the entry posted by post with that value on the
// stock, the rest of what its GR/IR line moves on the class's price
// difference account.
func (e *Endpoints) ReturnForOrder(ctx context.Context, in OrderReturn, post PostEntry) (Document, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Document{}, err
	}
	items := make([]ItemInput, len(in.Items))
	for i, it := range in.Items {
		items[i] = ItemInput{MaterialID: it.MaterialID, PlantID: it.PlantID, StorageLocationID: it.StorageLocationID, Quantity: it.Quantity, Unit: it.Unit,
			SerialNumbers: it.SerialNumbers}
	}
	r, err := e.inputRefs(ctx, items)
	if err != nil {
		return Document{}, err
	}
	if err := deliveryBatches(ctx, tx, movementTypes["122"], in.Items, items, &r); err != nil {
		return Document{}, err
	}
	types, err := returnTypes(items, in.StockTypes, r)
	if err != nil {
		return Document{}, err
	}
	worth, err := receiptWorth(ctx, tx, in)
	if err != nil {
		return Document{}, err
	}
	return e.postOrder(ctx, tx, p, orderPosting{movementType: "122", company: in.Company, day: in.Day, reference: in.Reference, stockTypes: types,
		worth: worth}, items, r, post)
}

// receiptWorth is what each item of a return leaves the stock at when it
// names its goods receipt (V376; ADR-0082 As built V376), in item order,
// nil for one that names none: its share by quantity of what the
// receipt's line was valued at, the stock and the price difference
// together (what GR/IR took), the returns naming the receipt before it,
// net of their reversals, taking theirs first, each share rounded half
// away from zero once (as issuedCosts shares a goods issue's cost), so
// that returns of the whole receipt take back exactly the line's value. A
// return reversed after a later one was posted gives back what it took,
// which may differ by a minor unit from the share its quantity takes
// next, so the next returns may take a minor unit more or less in all;
// the stock's price difference account takes it (decided by default,
// ADR-0082 As built V376). The receipt's document is insert-only, so it is
// read without a lock, once however many items name it; procurement
// checked that it is a goods receipt of the item's order item, which
// moved its material at its plant.
func receiptWorth(ctx context.Context, tx pgx.Tx, in OrderReturn) ([]*money.Minor, error) {
	if in.Receipts == nil {
		return nil, nil
	}
	out := make([]*money.Minor, len(in.Items))
	read := map[uuid.UUID]Document{}
	for i, rr := range in.Receipts {
		if rr == nil {
			continue
		}
		d, ok := read[rr.DocumentID]
		if !ok {
			var err error
			if d, err = load(ctx, tx, rr.DocumentID); err != nil {
				return nil, err
			}
			read[rr.DocumentID] = d
		}
		l := d.Lines[rr.ItemNo-1] // a receipt's document has one line per item (postOrder)
		w := share(l.Amount+l.Difference, rr.Returned, in.Items[i].Quantity, rr.Received)
		out[i] = &w
	}
	return out, nil
}

// share is what quantity of received, after returned before it, takes of
// value: money.Share of returned and quantity together less that of
// returned, so the shares of the whole receipt add up to its value.
func share(value money.Minor, returned, quantity, received string) money.Minor {
	before, whole := money.ParseRat(returned), money.ParseRat(received)
	// Procurement holds returned and quantity together within received
	// (returnedReceipts), received a goods receipt's quantity, more than
	// none, so each share is within value, an amount: Share fails only on
	// a whole of none or a share beyond one.
	at, _ := money.Share(value, new(big.Rat).Add(before, money.ParseRat(quantity)), whole)
	took, _ := money.Share(value, before, whole)
	return at - took
}

// orderPosting is a material document procurement's goods movement posts
// for its stock items: its movement type, company, day and reference, and
// the stock type each item's line goes into, a receipt's (S1c4), or comes
// out of, a return's (V377), in item order.
type orderPosting struct {
	movementType string
	company      uuid.UUID
	day          time.Time
	reference    string
	stockTypes   []string
	// worth is what each item's line leaves the stock at, a return's
	// naming its goods receipt (V376, receiptWorth), in item order; nil, or
	// a nil one, for none.
	worth []*money.Minor
}

// postOrder checks a goods movement's stock items (items, with their
// refs r), the stock of in's company alone, and writes their document
// (writeOrder), posting its entry through post.
func (e *Endpoints) postOrder(ctx context.Context, tx pgx.Tx, p reqctx.Principal, in orderPosting, items []ItemInput, r refs, post PostEntry) (Document,
	error) {
	company, lines, err := e.items(items, movementTypes[in.movementType], r)
	if err != nil {
		return Document{}, err
	}
	if in.stockTypes != nil {
		for i := range lines { // a receipt's or return's document has one line per item
			lines[i].StockType = in.stockTypes[lines[i].ItemNo-1]
		}
	}
	if in.worth != nil {
		for i := range lines {
			lines[i].worth = in.worth[lines[i].ItemNo-1]
		}
	}
	if company != in.company {
		return Document{}, problem.Invalid("inventory.mixed_companies", "items", "A goods movement of a purchase order moves the stock of its own company's plants.")
	}
	c, err := e.companyOf(ctx, company)
	if err != nil {
		return Document{}, err
	}
	d, err := e.writeOrder(ctx, tx, p, posting{company: c.le, movementType: in.movementType, day: in.day, reference: &in.reference, lines: lines}, r, post)
	if err != nil {
		return Document{}, err
	}
	return d, e.record(ctx, "inventory.material_document.post", d, r, map[string]any{"has_header_text": false})
}

// ReverseForOrder posts the reversal of a purchase order's goods
// movement's material document, once, on the reversal's posting date with
// its number as the reference: a goods receipt's (101) by a 102, a
// return's to the supplier (122) by a 123 (S1e2). Its lines are negated,
// last first, each valued as its original was (Reverse): a 102's out of
// its stock as any issue is, a 123's back into it at what its 122 took
// from it, at a moving price, or at a standard price at the price
// (bookings), against what its original was valued at, the rest a price
// difference, and posted by post.
func (e *Endpoints) ReverseForOrder(ctx context.Context, id uuid.UUID, day time.Time, reference string, post PostEntry) (Document, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Document{}, err
	}
	// As Reverse (original); procurement's own lock on the goods
	// movement is taken first, so none waits here in practice.
	orig, err := original(ctx, tx, id)
	if err != nil {
		return Document{}, err
	}
	mt := movementTypes[orig.MovementType]
	if !mt.order || mt.reversal == "" || orig.ReversedByID != nil {
		// procurement reverses a goods movement once, and only its 101 or
		// 122.
		return Document{}, fmt.Errorf("inventory: material document %s is a %s, reversed by %v: no goods receipt or return to reverse", orig.Number,
			orig.MovementType, orig.ReversedByID)
	}
	r, err := e.documentRefs(ctx, []Document{orig})
	if err != nil {
		return Document{}, err
	}
	c, err := e.companyOf(ctx, orig.LegalEntityID)
	if err != nil {
		return Document{}, err
	}
	d, err := e.writeOrder(ctx, tx, p, posting{company: c.le, movementType: mt.reversal, day: day, reversalOf: &orig.ID, reference: &reference,
		lines: reversedLines(mt, orig.Lines)}, r, post)
	if err != nil {
		return Document{}, err
	}
	return d, e.record(ctx, "inventory.material_document.reverse", d, r, map[string]any{"reversal_of_id": orig.ID, "reversal_of_number": orig.Number})
}

// reversedLines are an order's goods movement's lines negated (negated):
// a 102's against what its 101 was valued at, the GR/IR line's value; a
// 123's each given back what its 122 took from the stock alone, its price
// difference being the GR/IR line's to take back (S1e2).
func reversedLines(mt movementType, orig []Line) []Line {
	out := negated(orig)
	if mt.reversal != "123" {
		return out
	}
	for i := range out {
		worth := -orig[len(orig)-1-i].Amount
		out[i].target = &worth
	}
	return out
}

// writeOrder writes a goods receipt's or its reversal's document: it
// locks the valuations and stock, numbers it, values the lines whose
// value does not wait for the entry (a standard price's, and every line
// out of stock), has post post the entry with each item's booking, values
// a moving-priced receipt at what its GR/IR line moved, and writes the
// document naming the entry.
func (e *Endpoints) writeOrder(ctx context.Context, tx pgx.Tx, p reqctx.Principal, in posting, r refs, post PostEntry) (Document, error) {
	vals, err := e.lock(ctx, tx, p, in, r)
	if err != nil {
		return Document{}, err
	}
	n, err := e.numbered(ctx, in)
	if err != nil {
		return Document{}, err
	}
	bookings, err := e.bookings(ctx, in, vals, r)
	if err != nil {
		return Document{}, err
	}
	entry, posted, err := post(bookings)
	if err != nil {
		return Document{}, err
	}
	for i := range in.lines {
		l := &in.lines[i]
		sp := posted[l.ItemNo-1]
		if bookings[l.ItemNo-1].Amount == nil {
			v := vals[valuationKey{l.MaterialID, l.PlantID}]
			if l.Amount, err = v.move(money.ParseRat(l.Quantity), &sp.Stock); err != nil {
				return Document{}, lineErr(err, l, r)
			}
		}
		l.Difference = sp.Difference
	}
	return insertDocument(ctx, tx, p, in, n, entryOf(entry))
}

// bookings are each item's GR/IR booking, in item order (a goods
// movement's document has one line per item): its valuation class's
// stock and price difference accounts, and what the stock takes when that
// does not wait for the entry, which values the line now: at a standard
// price, out of stock (102, 122), and back into it at what its original
// took (a 123's target).
func (e *Endpoints) bookings(ctx context.Context, in posting, vals map[valuationKey]*Valuation, r refs) ([]ledger.GRIRStock, error) {
	a := e.accounts(in.company.ID, in.company.Code)
	out := make([]ledger.GRIRStock, len(in.lines))
	for i := range in.lines {
		l := &in.lines[i]
		v := vals[valuationKey{l.MaterialID, l.PlantID}]
		b, err := a.stockBooking(ctx, v.ValuationClass)
		if err != nil {
			return nil, err
		}
		if q := money.ParseRat(l.Quantity); v.PriceControl == Standard || q.Sign() < 0 || l.target != nil {
			if l.Amount, err = valued(v, q, l); err != nil {
				return nil, lineErr(err, l, r)
			}
			b.Amount = &l.Amount
		}
		out[l.ItemNo-1] = b
	}
	return out, nil
}

// valued values a line whose value does not wait for the entry: a
// return's naming its goods receipt at what that receipt valued its goods
// at (takeAt, V376), any other as its valuation values it (move).
func valued(v *Valuation, q *big.Rat, l *Line) (money.Minor, error) {
	if l.worth != nil {
		return v.takeAt(q, *l.worth)
	}
	return v.move(q, l.target)
}

// stockBooking is a booking on the valuation class's stock and price
// difference accounts, before what the stock takes is set.
func (a *accounts) stockBooking(ctx context.Context, class string) (ledger.GRIRStock, error) {
	stock, err := a.of(ctx, config.InventoryStock, class)
	if err != nil {
		return ledger.GRIRStock{}, err
	}
	diff, err := a.of(ctx, config.InventoryPriceDifference, class)
	if err != nil {
		return ledger.GRIRStock{}, err
	}
	return ledger.GRIRStock{AccountID: stock, DifferenceAccountID: diff}, nil
}

// InvoiceItem is a stock item a supplier invoice invoices: its order
// item's material in a plant, and the quantity of the order item's unit
// its price difference is spread over (the invoiced quantity, or what was
// received of the item when the invoice moves no quantity).
type InvoiceItem struct {
	MaterialID, PlantID uuid.UUID
	Quantity, Unit      string
}

// InvoiceSource is what posted an invoice's differences: the invoice, its
// order and the order item of each item in InvoiceDifferences' order.
type InvoiceSource struct {
	InvoiceID, PurchaseOrderID uuid.UUID
	POItemNos                  []int32
}

// InvoiceDifferences posts a supplier invoice of stock items through post
// (bookings one per item, in order) under its items' valuations' locks
// (ADR-0008: taken before the entry's, as a goods receipt takes them), so
// that what each puts on its stock is the share of its price difference
// the stock still holds (SAP's stock coverage, from memory): at a moving
// price the part of its quantity the valuation's stock holds, at most
// all, none at a standard price, where the whole difference goes to the
// class's price difference account. What the stock took is added to the
// valuation's value, its moving price following (inventory.invoice_difference);
// a value below zero is refused (409 inventory.stock_value_below_zero)
// and posts nothing, the request's transaction rolled back.
func (e *Endpoints) InvoiceDifferences(ctx context.Context, company uuid.UUID, items []InvoiceItem, src InvoiceSource, post PostEntry) error {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	ms, units := make([]uuid.UUID, len(items)), make([]uuid.UUID, len(items))
	lines := make([]Line, len(items))
	for i, it := range items {
		ms[i], units[i] = it.MaterialID, it.PlantID
		lines[i] = Line{MaterialID: it.MaterialID, PlantID: it.PlantID}
	}
	r, err := e.read(ctx, ms, units, nil, nil)
	if err != nil {
		return err
	}
	vals, err := lockValuations(ctx, tx, lines, r)
	if err != nil {
		return err
	}
	c, err := e.companyOf(ctx, company)
	if err != nil {
		return err
	}
	bookings, err := e.invoiceBookings(ctx, c, items, vals, r)
	if err != nil {
		return err
	}
	entry, posted, err := post(bookings)
	if err != nil {
		return err
	}
	return insertDifferences(ctx, tx, p, items, src, vals, entry, posted)
}

// invoiceBookings are the invoice items' bookings: the stock's share of
// each price difference, of the quantity its valuation holds before the
// invoice, which the items of one valuation cover in turn.
func (e *Endpoints) invoiceBookings(ctx context.Context, c companyOf, items []InvoiceItem, vals map[valuationKey]*Valuation, r refs) ([]ledger.GRIRStock,
	error) {
	a := e.accounts(c.le.ID, c.le.Code)
	held := map[valuationKey]*big.Rat{}
	out := make([]ledger.GRIRStock, len(items))
	for i, it := range items {
		k := valuationKey{it.MaterialID, it.PlantID}
		v := vals[k]
		b, err := a.stockBooking(ctx, v.ValuationClass)
		if err != nil {
			return nil, err
		}
		if held[k] == nil {
			held[k] = v.qty()
		}
		share, err := coverage(r.materials[it.MaterialID], it, v, held[k])
		if err != nil {
			return nil, err
		}
		b.Share = share
		out[i] = b
	}
	return out, nil
}

// coverage is the part of an item's quantity the stock still held covers,
// from 0 to 1, taking it from held: none at a standard price or of no
// quantity.
func coverage(m materials.Material, it InvoiceItem, v *Valuation, held *big.Rat) (*big.Rat, error) {
	q := money.ParseRat(it.Quantity)
	if v.PriceControl != MovingAverage || q.Sign() <= 0 {
		return new(big.Rat), nil
	}
	f, err := m.Factor(it.Unit)
	if err != nil { // the order item's unit, which its material's conversions convert (procurement)
		return nil, fmt.Errorf("inventory: invoiced quantity of material %s: %w", m.Number, err)
	}
	base := new(big.Rat).Mul(q, f)
	covered := new(big.Rat).Set(held)
	if covered.Cmp(base) > 0 {
		covered.Set(base)
	}
	held.Sub(held, covered)
	return covered.Quo(covered, base), nil
}

// insertDifferences records what each item put on its stock, each adding
// it to its valuation (inventory.invoice_difference_valuation), refusing
// one that would take the stock's value below zero (a credit far below
// the order price of a stock valued lower since; valuation_value_check
// refuses it too). Each is dated by its entry's posting date, which the
// stock as at a day counts it from (GET /v1/material-revaluations).
func insertDifferences(ctx context.Context, tx pgx.Tx, p reqctx.Principal, items []InvoiceItem, src InvoiceSource, vals map[valuationKey]*Valuation,
	entry ledger.Entry, posted []ledger.StockPosted) error {
	for i, it := range items {
		if posted[i].Stock == 0 {
			continue
		}
		v := vals[valuationKey{it.MaterialID, it.PlantID}]
		value, err := money.Sum(v.Value, posted[i].Stock)
		if err != nil || value < 0 {
			return problem.Conflict("inventory.stock_value_below_zero", fmt.Sprintf("Invoice item %d's price difference of %s would take the stock value of "+
				"its material in the plant, %s, out of range or below zero; post it as a credit within what the stock is worth.", i+1,
				posted[i].Stock.Plain(v.Exponent), v.Value.Plain(v.Exponent)))
		}
		v.Value = value
		if _, err := tx.Exec(ctx, `INSERT INTO inventory.invoice_difference (tenant_id, id, valuation_id, supplier_invoice_id, purchase_order_id,
				po_item_no, amount, journal_entry_id, journal_entry_year, journal_entry_number, posting_date, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			p.TenantID, uuid.Must(uuid.NewV7()), v.ID, src.InvoiceID, src.PurchaseOrderID, src.POItemNos[i], posted[i].Stock, entry.ID, entry.FiscalYear,
			entry.DocumentNumber, entry.PostingDate, p.ID); err != nil {
			return fmt.Errorf("inventory: price difference of invoice %s on valuation %s: %w", src.InvoiceID, v.ID, err)
		}
	}
	return nil
}

// RevaluedStock says whether a supplier invoice put a price difference on
// a stock (InvoiceDifferences): its reversal would take it off a stock
// that may have moved since, so payables refuses it.
func (e *Endpoints) RevaluedStock(ctx context.Context, invoice uuid.UUID) (bool, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return false, err
	}
	var found bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM inventory.invoice_difference WHERE supplier_invoice_id = $1)`, invoice).Scan(&found); err != nil {
		return false, fmt.Errorf("inventory: price differences of invoice %s: %w", invoice, err)
	}
	return found, nil
}
