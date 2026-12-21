package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The stock an SAP migration takes over (S2p; ADR-0082 As built S2p): the
// integration context's migration run values a material in a plant as
// SAP's MBEW does and posts SAP's unrestricted stock at the plant's
// storage locations (MARD) as one initial entry (561) through TakeOver,
// each checked, audited and published as the API's valuations and goods
// movements are, and reads back what it took over for the reconciliation
// (TakenOver). A batch-managed material's stock is taken over by batch,
// each item naming its batch by number, created with SAP's dates when
// the material has none of that number, as a purchase order's goods
// receipt creates it (receiptBatches; ADR-0082 As built S2f5), and a
// serial-managed material's units by serial number, as a 501 takes them
// (takeSerials; As built S2g4). Each item names the stock type it is
// taken into: SAP's stock in quality inspection and blocked stock come
// over in their own types (V358), valued as the unrestricted stock is.

// TakeOverItem is the stock at a storage location of the plant: a
// positive quantity in the material's base unit and, for a moving price,
// what it is worth (nil: valued at the standard price). Batch names the
// batch of a batch-managed material the stock is of, with the dates a
// new one is created with (S2f5); a storage location holding two
// batches is two items. SerialNumbers are a serial-managed material's
// units, one for each (S2g4), written by the take-over and put in stock
// there, their history starting with it. StockType is the stock type the
// stock is taken into (V358), unrestricted when empty; a serial-managed
// material's units are taken into unrestricted stock alone (typeFor).
type TakeOverItem struct {
	StorageLocationID uuid.UUID
	Quantity          string
	Amount            *Amount
	Batch             *ReceiptBatch
	SerialNumbers     []string
	StockType         string
}

// StockTakeOver is a material's valuation in a plant and its stock there,
// the initial entry's header text naming where it comes from. No items:
// the material is valued with no stock. Day is the initial entry's date:
// the day LockNumbers locked the company's range for, so a run that
// crosses midnight into a new fiscal year posts in the year whose range
// it holds (zero: the company's date today).
type StockTakeOver struct {
	Valuation  ValuationInput
	HeaderText string
	Items      []TakeOverItem
	Day        time.Time
}

// TakenOverStock is what a take-over created: the valuation, and the
// initial entry's material document when it posted stock.
type TakenOverStock struct {
	Valuation Valuation
	Document  *Document
}

// TakeOver values the material in the plant (CreateValuation) and posts
// its stock as a 561 material document in the request's transaction,
// dated in.Day (the company's date today when zero) and numbered from
// its material_document range, each item checked as an initial entry's
// is (an active material kept at an active storage location of the
// plant), its batch found or created as a goods receipt's is
// (receiptBatches: refused when the material is batch-managed and it
// names none, when it names one of a material that is not, or when an
// existing batch's dates differ) and its serial numbers checked and
// written as a 501's are (serialsOf, takeSerials: one for each unit,
// none in stock already), valued at what it is worth or at the standard price, its value
// posted on the class's stock account against its initial entry account
// (the migration clearing account at a cutover, ADR-0082 §8), audited and
// published (MaterialDocumentPosted). The valuation is created first and has no
// stock, so it is locked by no one else; the document takes its stock
// rows and then the company's range, as every posting does (ADR-0008).
func (e *Endpoints) TakeOver(ctx context.Context, in StockTakeOver) (TakenOverStock, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return TakenOverStock{}, err
	}
	v, err := e.CreateValuation(ctx, in.Valuation)
	if err != nil || len(in.Items) == 0 {
		return TakenOverStock{Valuation: v}, err
	}
	items, r, err := e.takeOverItems(ctx, tx, p, []StockTakeOver{in})
	if err != nil {
		return TakenOverStock{}, err
	}
	company, lines, err := e.items(items, movementTypes["561"], r)
	if err != nil {
		return TakenOverStock{}, err
	}
	for i := range lines { // an initial entry has one line per item
		lines[i].StockType = takeOverType(in.Items[lines[i].ItemNo-1])
	}
	c, err := e.companyOf(ctx, company)
	if err != nil {
		return TakenOverStock{}, err
	}
	day := c.day.Date
	if !in.Day.IsZero() {
		day = in.Day
	}
	d, err := e.write(ctx, tx, p, posting{company: c.le, movementType: "561", day: day, headerText: &in.HeaderText, lines: lines, items: items}, r)
	if err != nil {
		return TakenOverStock{}, err
	}
	if err := e.record(ctx, "inventory.material_document.post", d, r, map[string]any{"has_header_text": true}); err != nil {
		return TakenOverStock{}, err
	}
	if v, err = loadValuation(ctx, tx, v.ID, false); err != nil {
		return TakenOverStock{}, err
	}
	return TakenOverStock{Valuation: v, Document: &d}, nil
}

// takeOverItems are the take-overs' items as a 561's, each in its
// material's base unit and of a stock type its material may hold
// (typeFor, V358), their batches found or created together
// (receiptBatches: one insert, by material and number).
func (e *Endpoints) takeOverItems(ctx context.Context, tx pgx.Tx, p reqctx.Principal, ins []StockTakeOver) ([]ItemInput, refs, error) {
	var items []ItemInput
	var batches []OrderItem
	var types []string
	for _, in := range ins {
		for _, it := range in.Items {
			items = append(items, ItemInput{MaterialID: in.Valuation.MaterialID, PlantID: in.Valuation.PlantID, StorageLocationID: it.StorageLocationID,
				Quantity: it.Quantity, Amount: it.Amount, SerialNumbers: it.SerialNumbers})
			batches = append(batches, OrderItem{MaterialID: in.Valuation.MaterialID, Batch: it.Batch})
			types = append(types, takeOverType(it))
		}
	}
	r, err := e.inputRefs(ctx, items)
	if err != nil {
		return nil, refs{}, err
	}
	for k, t := range types {
		if err := typeFor(k, t, r.materials[items[k].MaterialID]); err != nil { // read by inputRefs
			return nil, refs{}, err
		}
	}
	if err := e.receiptBatches(ctx, tx, p, batches, items, &r); err != nil {
		return nil, refs{}, err
	}
	for i := range items {
		items[i].Unit = r.materials[items[i].MaterialID].BaseUnit // read by inputRefs
	}
	return items, r, nil
}

// takeOverType is the stock type an item is taken into: its own, else
// unrestricted.
func takeOverType(it TakeOverItem) string {
	if it.StockType == "" {
		return Unrestricted
	}
	return it.StockType
}

// PrepareTakeOver creates the batches the take-overs name and writes
// their serial numbers, out of stock, as TakeOver would and checked as it
// checks them, without valuing or posting anything (ADR-0082 As built
// S2g4, Locks). A migration run calls it once, for all its take-overs
// naming any, before LockNumbers: it inserts every batch in one statement
// and then every serial number in one statement, each by material and
// number, before the run holds a material_document range, the order a
// goods receipt writes its batches, its serial numbers and its number
// in. A receipt naming new batches or serial numbers the run names too
// then waits for the run, or the run for it, never each for the other.
// TakeOver finds them afterwards; a refusal of either refuses the run's
// load, which rolls back.
func (e *Endpoints) PrepareTakeOver(ctx context.Context, ins []StockTakeOver) error {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	items, r, err := e.takeOverItems(ctx, tx, p, ins)
	if err != nil {
		return err
	}
	var lines []Line
	companies := map[serialKey]uuid.UUID{}
	// takeOverItems keeps the take-overs' order, and each take-over is one
	// material at one plant (one valuation, which a run plans once), so a
	// run of items of the same plant and material is one take-over's:
	// e.items checks and values them together as TakeOver does. Two
	// take-overs of one valuation side by side would be checked as one,
	// which a migration run never asks for.
	for from := 0; from < len(items); {
		to := from + 1
		for to < len(items) && items[to].PlantID == items[from].PlantID && items[to].MaterialID == items[from].MaterialID {
			to++
		}
		company, more, err := e.items(items[from:to], movementTypes["561"], r) // one take-over: one plant, one company
		if err != nil {
			return err
		}
		for _, l := range more {
			for _, n := range l.SerialNumbers {
				companies[serialKey{l.MaterialID, n}] = company
			}
		}
		lines, from = append(lines, more...), to
	}
	if _, received := serialKeys(lines); len(received) > 0 {
		return newSerials(ctx, tx, p, func(k serialKey) uuid.UUID { return companies[k] }, received)
	}
	return nil
}

// LockNumbers takes the company's material_document range of the fiscal
// year of its date today, the range TakeOver draws from, without drawing
// a number, and answers that day (ADR-0082 As built S2p, Locks): a
// migration run takes it before the GR/IR locks it posts under, as a
// goods receipt into stock takes its material document number before its
// order's GR/IR lock, so the two never wait on each other in a cycle; the
// run dates its take-overs that day (StockTakeOver.Day), so they draw from
// the range it locked even when the company's day turns meanwhile.
func (e *Endpoints) LockNumbers(ctx context.Context, company uuid.UUID) (time.Time, error) {
	c, err := e.companyOf(ctx, company)
	if err != nil {
		return time.Time{}, err
	}
	year, err := e.Calendar.FiscalYear(ctx, company, c.day.Date)
	if err != nil {
		return time.Time{}, fmt.Errorf("inventory: fiscal year of %s in company %s: %w", c.day.Date.Format(time.DateOnly), c.le.Code, err)
	}
	if err := e.Numbers.Lock(ctx, company, NumberRange, year); err != nil {
		return time.Time{}, fmt.Errorf("inventory: lock the material document range of company %s: %w", c.le.Code, err)
	}
	return c.day.Date, nil
}

// HeldStock is a valuation as it is now with the unrestricted stock of
// its material at each storage location of its plant (by id, in its base
// unit as a plain decimal), every location the material was ever moved
// at, its stock in quality inspection and its blocked stock at each
// location holding some (V358), of a batch-managed material the batches
// holding stock at each (S2f5), and of a serial-managed one the serial
// numbers in stock at each, in number order (S2g4).
type HeldStock struct {
	Valuation         Valuation
	Locations         map[uuid.UUID]string
	QualityInspection map[uuid.UUID]string
	Blocked           map[uuid.UUID]string
	Batches           map[uuid.UUID][]HeldBatch
	Serials           map[uuid.UUID][]string
}

// HeldBatch is a batch's stock of one stock type at a storage location,
// in the base unit as a plain decimal, with the batch's number and dates.
type HeldBatch struct {
	Number          string
	StockType       string
	Quantity        string
	ManufactureDate time.Time
	ExpiryDate      *time.Time
}

// TakenOver reads the valuations with the ids, of companies the caller
// may act in, with their stock by storage location, and the journal
// entries the material documents with the ids posted (by document; none
// for one that posted none), for the reconciliation of what migration
// runs took over. An id of none is left out.
func (e *Endpoints) TakenOver(ctx context.Context, valuations, documents []uuid.UUID) (map[uuid.UUID]HeldStock, map[uuid.UUID]uuid.UUID, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, nil, err
	}
	a, err := access(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows, _ := tx.Query(ctx, valuationSelect+` WHERE v.id = ANY($1) ORDER BY v.id`, valuations)
	vs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Valuation, error) { return scanValuation(row) })
	if err != nil {
		return nil, nil, fmt.Errorf("inventory: read %d valuations: %w", len(valuations), err)
	}
	held := map[uuid.UUID]HeldStock{}
	var ms, plants []uuid.UUID
	for _, v := range vs {
		if a.Allows(v.LegalEntityID) {
			held[v.ID] = HeldStock{Valuation: v, Locations: map[uuid.UUID]string{}, QualityInspection: map[uuid.UUID]string{},
				Blocked: map[uuid.UUID]string{}, Batches: map[uuid.UUID][]HeldBatch{}, Serials: map[uuid.UUID][]string{}}
			ms, plants = append(ms, v.MaterialID), append(plants, v.PlantID)
		}
	}
	byKey := map[valuationKey]uuid.UUID{}
	for id, h := range held {
		byKey[valuationKey{h.Valuation.MaterialID, h.Valuation.PlantID}] = id
	}
	rows, _ = tx.Query(ctx, `SELECT s.material_id, s.plant_id, s.storage_location_id, trim_scale(s.quantity)::text,
		trim_scale(s.quality_inspection)::text, trim_scale(s.blocked)::text FROM inventory.stock s
		JOIN unnest($1::uuid[], $2::uuid[]) AS k (material_id, plant_id) ON k.material_id = s.material_id AND k.plant_id = s.plant_id
		ORDER BY s.material_id, s.plant_id, s.storage_location_id`, ms, plants)
	var material, plant, location uuid.UUID
	var quantity, inspection, blocked string
	if _, err := pgx.ForEachRow(rows, []any{&material, &plant, &location, &quantity, &inspection, &blocked}, func() error {
		h := held[byKey[valuationKey{material, plant}]]
		h.Locations[location] = quantity
		if inspection != "0" {
			h.QualityInspection[location] = inspection
		}
		if blocked != "0" {
			h.Blocked[location] = blocked
		}
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("inventory: read the stock of %d valuations: %w", len(held), err)
	}
	if err := heldBatches(ctx, tx, held, byKey, ms, plants); err != nil {
		return nil, nil, err
	}
	if err := heldSerials(ctx, tx, held, byKey, ms, plants); err != nil {
		return nil, nil, err
	}
	entries, err := documentEntries(ctx, tx, a, documents)
	return held, entries, err
}

// heldSerials reads the serial numbers in stock of the valuations'
// materials at their plants' storage locations into held, in number
// order.
func heldSerials(ctx context.Context, tx pgx.Tx, held map[uuid.UUID]HeldStock, byKey map[valuationKey]uuid.UUID, ms, plants []uuid.UUID) error {
	rows, _ := tx.Query(ctx, `SELECT s.material_id, s.plant_id, s.storage_location_id, s.number FROM inventory.serial s
		JOIN unnest($1::uuid[], $2::uuid[]) AS k (material_id, plant_id) ON k.material_id = s.material_id AND k.plant_id = s.plant_id
		ORDER BY s.material_id, s.plant_id, s.storage_location_id, s.number COLLATE "C"`, ms, plants)
	var material, plant, location uuid.UUID
	var number string
	if _, err := pgx.ForEachRow(rows, []any{&material, &plant, &location, &number}, func() error {
		h := held[byKey[valuationKey{material, plant}]]
		h.Serials[location] = append(h.Serials[location], number)
		return nil
	}); err != nil {
		return fmt.Errorf("inventory: read the serial numbers of %d valuations: %w", len(held), err)
	}
	return nil
}

// heldBatches reads the batches holding stock of the valuations' materials
// at their plants' storage locations into held, one entry per stock type
// a batch holds there (V358), in number and stock type order.
func heldBatches(ctx context.Context, tx pgx.Tx, held map[uuid.UUID]HeldStock, byKey map[valuationKey]uuid.UUID, ms, plants []uuid.UUID) error {
	rows, _ := tx.Query(ctx, `SELECT s.material_id, s.plant_id, s.storage_location_id, b.number, t.stock_type, trim_scale(t.quantity)::text,
		b.manufacture_date, b.expiry_date FROM inventory.batch_stock s JOIN inventory.batch b ON b.tenant_id = s.tenant_id AND b.id = s.batch_id
		JOIN unnest($1::uuid[], $2::uuid[]) AS k (material_id, plant_id) ON k.material_id = s.material_id AND k.plant_id = s.plant_id
		CROSS JOIN LATERAL (VALUES (1, 'unrestricted', s.quantity), (2, 'quality_inspection', s.quality_inspection), (3, 'blocked', s.blocked))
			AS t (rank, stock_type, quantity)
		WHERE t.quantity <> 0 ORDER BY s.material_id, s.plant_id, s.storage_location_id, b.number COLLATE "C", t.rank`, ms, plants)
	var material, plant, location uuid.UUID
	var b HeldBatch
	if _, err := pgx.ForEachRow(rows, []any{&material, &plant, &location, &b.Number, &b.StockType, &b.Quantity, &b.ManufactureDate, &b.ExpiryDate}, func() error {
		h, kept := held[byKey[valuationKey{material, plant}]], b
		if b.ExpiryDate != nil { // its own copy: the next row scans into b
			day := *b.ExpiryDate
			kept.ExpiryDate = &day
		}
		h.Batches[location] = append(h.Batches[location], kept)
		return nil
	}); err != nil {
		return fmt.Errorf("inventory: read the batch stock of %d valuations: %w", len(held), err)
	}
	return nil
}

// documentEntries are the journal entries the material documents with
// the ids posted, of companies a allows, by document.
func documentEntries(ctx context.Context, tx pgx.Tx, a authz.Access, ids []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	rows, _ := tx.Query(ctx, `SELECT id, legal_entity_id, journal_entry_id FROM inventory.material_document WHERE id = ANY($1) AND journal_entry_id IS NOT NULL
		ORDER BY id`, ids)
	out := map[uuid.UUID]uuid.UUID{}
	var id, company, entry uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&id, &company, &entry}, func() error {
		if a.Allows(company) {
			out[id] = entry
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("inventory: read the journal entries of %d material documents: %w", len(ids), err)
	}
	return out, nil
}
