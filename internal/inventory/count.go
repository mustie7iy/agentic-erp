package inventory

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// CountRange is the document type count documents draw their numbers
// from (configuration number_ranges, ADR-0004).
const CountRange = "physical_inventory"

// Count document statuses (ADR-0082 As built S2c, S2d): counting until
// every item is counted, then counted; pending_approval while differences
// above the company's tolerance wait for approval; posted, rejected or
// withdrawn once closed, which lifts the posting block.
const (
	CountCounting        = "counting"
	CountCounted         = "counted"
	CountPendingApproval = "pending_approval"
	CountPosted          = "posted"
	CountRejected        = "rejected"
	CountWithdrawn       = "withdrawn"
)

func init() {
	// openCount and blocked refuse these first, naming the document; the
	// database's answers should one pass them.
	problem.RegisterConstraint("count_item_one_open", func() *problem.Problem {
		return problem.Conflict("inventory.count_open", "A material is counted at a storage location by one open count document at a time.")
	})
	problem.RegisterConstraint("count_posting_block", func() *problem.Problem {
		return problem.Conflict("inventory.posting_blocked", "A goods movement moves a material at a storage location while a count of it there is open.")
	})
}

// CountItem is an item of a count document (SAP ISEG): a material, its
// book quantity in its base unit as the document was created and, once
// counted, the quantity counted in the base unit and as it was entered;
// Recounts are how often it was sent for a recount, its earlier counts
// kept in Earlier in count order (S2d2).
type CountItem struct {
	ItemNo     int16     `json:"item_no"`
	MaterialID uuid.UUID `json:"material_id"`
	// BatchID is the batch the item of a batch-managed material counts,
	// with its number (S2c5); nil for another material's item. Added says
	// the count added the item: a batch the book did not hold at the
	// location, its book quantity zero.
	BatchID     *uuid.UUID `json:"batch_id"`
	BatchNumber *string    `json:"batch_number"`
	Added       bool       `json:"added"`
	// StockType is the stock type the item counts (V356): its book is
	// that type's stock and its difference posts into or out of it.
	StockType string     `json:"stock_type"`
	Book      string     `json:"book_quantity"`
	Counted   *string    `json:"counted_quantity"`
	Entry     *string    `json:"entry_quantity"`
	EntryUnit *string    `json:"entry_unit"`
	CountedAt *time.Time `json:"counted_at"`
	CountedBy *uuid.UUID `json:"counted_by"`
	// CountedByName is who entered the count, as named then; nil for a
	// count entered before S2d2.
	CountedByName *string `json:"counted_by_name"`
	// ReasonCode is the reason the count names for its difference from
	// the book (S2d3), a reason of the movement type it posts; nil when
	// it names none.
	ReasonCode *string `json:"reason_code"`
	Open       bool    `json:"open"`
	// Difference (counted less book), Amount, the value it moved in the
	// document's currency, and the material document that moved it, once
	// the document is posted (S2d).
	Difference             *string        `json:"difference"`
	Amount                 *money.Minor   `json:"amount"`
	MaterialDocumentID     *uuid.UUID     `json:"material_document_id"`
	MaterialDocumentNumber *string        `json:"material_document_number"`
	Recounts               int16          `json:"recounts"`
	Earlier                []EarlierCount `json:"earlier_counts"`
	// RecountDocumentID is the count document the item was handed to for a
	// recount (S2d5), with its number and its status as it is now; nil when
	// it was not. Such an item keeps its count, is closed and posts nothing
	// on its own document: its outcome is that document's.
	RecountDocumentID     *uuid.UUID `json:"recount_document_id"`
	RecountDocumentNumber *string    `json:"recount_document_number"`
	RecountDocumentStatus *string    `json:"recount_document_status"`
	// Serials are the units an item of a serial-managed material counts
	// (S2c6), by serial number: those its book held and those a count
	// found besides them; nil for another material's item.
	Serials []CountSerial `json:"serial_numbers"`
}

// difference is a counted item's count less its book, in the base unit.
func (it CountItem) difference() *big.Rat {
	return new(big.Rat).Sub(money.ParseRat(*it.Counted), money.ParseRat(it.Book))
}

// handed reports whether the item was handed to a recount document (S2d5).
func (it CountItem) handed() bool { return it.RecountDocumentID != nil }

// EarlierCount is an item's count set aside by a recount (S2d2; SAP MI11,
// from memory): its number among the item's counts, from 1, what it
// counted in the base unit and as entered, when and by whom, and when and
// by whom it was sent for the recount.
type EarlierCount struct {
	CountNo   int16     `json:"count_no"`
	Counted   string    `json:"counted_quantity"`
	Entry     string    `json:"entry_quantity"`
	EntryUnit string    `json:"entry_unit"`
	CountedAt time.Time `json:"counted_at"`
	CountedBy uuid.UUID `json:"counted_by"`
	// CountedByName is nil for a count entered before S2d2.
	CountedByName *string `json:"counted_by_name"`
	// ReasonCode is the reason the count named (S2d3); nil when none.
	ReasonCode      *string   `json:"reason_code"`
	RecountedAt     time.Time `json:"recounted_at"`
	RecountedBy     uuid.UUID `json:"recounted_by"`
	RecountedByName string    `json:"recounted_by_name"`
}

// CountNo is the number of the item's latest count, the one Counted gives.
func (it CountItem) CountNo() int16 { return it.Recounts + 1 }

// CountDocument is a count document (SAP IKPF) of a plant's storage
// location with its items in item order.
type CountDocument struct {
	ID                uuid.UUID
	LegalEntityID     uuid.UUID
	FiscalYear        int16
	Number            string
	PlantID           uuid.UUID
	StorageLocationID uuid.UUID
	DocumentDate      time.Time
	Status            string
	Version           int32
	CreatedAt         time.Time
	CreatedBy         uuid.UUID
	UpdatedAt         time.Time
	UpdatedBy         uuid.UUID
	// WorkflowRequestID is the approval request of differences above the
	// company's tolerance and DifferenceValue the value it was asked for
	// (S2d), nil when none was asked; Currency and Exponent are what that
	// value and the items' are in, the company's, "" until either is.
	WorkflowRequestID *uuid.UUID
	DifferenceValue   *money.Minor
	Currency          string
	Exponent          int
	// RecountOf is the count document whose items this one recounts, with
	// its number (S2d5); nil for a document that recounts none.
	RecountOf       *uuid.UUID
	RecountOfNumber *string
	Items           []CountItem
}

// materialIDs are the materials the document counts, in item order.
func (d CountDocument) materialIDs() []uuid.UUID {
	out := make([]uuid.UUID, len(d.Items))
	for i, it := range d.Items {
		out[i] = it.MaterialID
	}
	return out
}

// countSelect reads count documents with their items in item order.
const countSelect = `SELECT d.id, d.legal_entity_id, d.fiscal_year, d.number, d.plant_id, d.storage_location_id, d.document_date, d.status, d.version,
		d.created_at, d.created_by, d.updated_at, d.updated_by, d.workflow_request_id, d.difference_value, coalesce(d.currency, ''),
		coalesce(c.exponent, 0), d.recount_of, o.number AS recount_of_number,
		(SELECT json_agg(json_build_object('item_no', i.item_no, 'material_id', i.material_id, 'batch_id', i.batch_id, 'batch_number', b.number,
				'added', i.added, 'stock_type', i.stock_type, 'book_quantity', trim_scale(i.book_quantity)::text,
				'counted_quantity', trim_scale(i.counted_quantity)::text, 'entry_quantity', trim_scale(i.entry_quantity)::text,
				'entry_unit', i.entry_uom_code, 'counted_at', i.counted_at, 'counted_by', i.counted_by, 'counted_by_name', i.counted_by_name,
				'reason_code', i.reason_code, 'open', i.open,
				'difference', trim_scale(i.difference)::text, 'amount', i.amount, 'material_document_id', i.material_document_id,
				'material_document_number', m.number, 'recount_document_id', i.recount_document_id, 'recount_document_number', rd.number,
				'recount_document_status', rd.status, 'recounts', i.recounts, 'serial_numbers', (SELECT json_agg(json_build_object('serial_id', cs.serial_id,
					'number', sn.number, 'book', cs.book, 'found', cs.found, 'material_document_id', cs.material_document_id, 'material_document_number', sm.number)
					ORDER BY sn.number COLLATE "C")
					FROM inventory.count_serial cs JOIN inventory.serial sn ON sn.tenant_id = cs.tenant_id AND sn.id = cs.serial_id
					LEFT JOIN inventory.material_document sm ON sm.tenant_id = cs.tenant_id AND sm.id = cs.material_document_id
					WHERE cs.tenant_id = i.tenant_id AND cs.count_document_id = i.count_document_id AND cs.item_no = i.item_no), 'earlier_counts', coalesce((SELECT json_agg(json_build_object('count_no', r.count_no,
					'counted_quantity', trim_scale(r.counted_quantity)::text, 'entry_quantity', trim_scale(r.entry_quantity)::text, 'entry_unit', r.entry_uom_code,
					'counted_at', r.counted_at, 'counted_by', r.counted_by, 'counted_by_name', r.counted_by_name, 'reason_code', r.reason_code, 'recounted_at', r.recounted_at,
					'recounted_by', r.recounted_by, 'recounted_by_name', r.recounted_by_name) ORDER BY r.count_no)
					FROM inventory.count_item_recount r WHERE r.tenant_id = i.tenant_id AND r.count_document_id = i.count_document_id AND r.item_no = i.item_no),
					'[]')) ORDER BY i.item_no)
			FROM inventory.count_item i LEFT JOIN inventory.material_document m ON m.tenant_id = i.tenant_id AND m.id = i.material_document_id
			LEFT JOIN inventory.count_document rd ON rd.tenant_id = i.tenant_id AND rd.id = i.recount_document_id
			LEFT JOIN inventory.batch b ON b.tenant_id = i.tenant_id AND b.id = i.batch_id
			WHERE i.tenant_id = d.tenant_id AND i.count_document_id = d.id) AS items
	FROM inventory.count_document d
	LEFT JOIN ref.currency c ON c.code = d.currency
	LEFT JOIN inventory.count_document o ON o.tenant_id = d.tenant_id AND o.id = d.recount_of`

func scanCount(row pgx.Row) (CountDocument, error) {
	var d CountDocument
	err := row.Scan(&d.ID, &d.LegalEntityID, &d.FiscalYear, &d.Number, &d.PlantID, &d.StorageLocationID, &d.DocumentDate, &d.Status, &d.Version,
		&d.CreatedAt, &d.CreatedBy, &d.UpdatedAt, &d.UpdatedBy, &d.WorkflowRequestID, &d.DifferenceValue, &d.Currency, &d.Exponent, &d.RecountOf,
		&d.RecountOfNumber, &d.Items)
	return d, errs.Wrapf(err, "scan count document")
}

// loadCount reads a count document of a company the caller may act in,
// another company's not found; lock takes its row lock.
func loadCount(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (CountDocument, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return CountDocument{}, fmt.Errorf("inventory: company access for count document %s: %w", id, err)
	}
	q := countSelect + ` WHERE d.id = $1`
	if lock {
		q += ` FOR UPDATE OF d`
	}
	d, err := scanCount(tx.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !access.Allows(d.LegalEntityID)) {
		return CountDocument{}, problem.NotFoundOf("count document")
	}
	if err != nil {
		return CountDocument{}, fmt.Errorf("inventory: read count document %s: %w", id, err)
	}
	return d, nil
}

// CountInput is a count document as a request creates it: a plant's
// storage location and the materials counted there, each with the stock
// type it counts in StockTypes, in the same order (V356; nil or "":
// unrestricted).
type CountInput struct {
	PlantID, StorageLocationID uuid.UUID
	Materials                  []uuid.UUID
	StockTypes                 []string
}

// stockType is the stock type the request's material i counts.
func (in CountInput) stockType(i int) string {
	if i < len(in.StockTypes) && in.StockTypes[i] != "" {
		return in.StockTypes[i]
	}
	return Unrestricted
}

// CreateCount creates a count document (ADR-0082 As built S2c; SAP MI01):
// the location and materials checked, the valuations and the stock rows
// of the materials there locked in the order every posting takes them,
// no material under another open count there, the book quantities read
// under those locks, the document dated the company's date today and
// numbered from its physical_inventory range, and the audit record. From
// then on the posting block holds (blocked; count_posting_block).
func (e *Endpoints) CreateCount(ctx context.Context, in CountInput) (CountDocument, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return CountDocument{}, err
	}
	r, err := e.read(ctx, in.Materials, []uuid.UUID{in.PlantID, in.StorageLocationID}, nil, nil)
	if err != nil {
		return CountDocument{}, err
	}
	plant, err := countLocation(in, r)
	if err != nil {
		return CountDocument{}, err
	}
	lines, err := countLines(in, r)
	if err != nil {
		return CountDocument{}, err
	}
	c, err := e.companyOf(ctx, plant.LegalEntityID)
	if err != nil {
		return CountDocument{}, err
	}
	book, err := freeze(ctx, tx, p, c.le.ID, lines, r)
	if err != nil {
		return CountDocument{}, err
	}
	n, err := e.countNumber(ctx, c)
	if err != nil {
		return CountDocument{}, err
	}
	d, err := insertCount(ctx, tx, p, in, c, n, book)
	if err != nil {
		return CountDocument{}, err
	}
	return d, recordCount(ctx, "inventory.count_document.create", d, r)
}

// plant is an active plant of a company the caller may act in, read
// among the refs (422 inventory.plant_invalid naming plant_id otherwise).
func (r refs) plant(id uuid.UUID) (tenancy.Unit, error) {
	u, ok := r.units[id]
	if !ok || u.Kind != kindPlant || u.Status != tenancy.Active || !r.access.Allows(u.LegalEntityID) {
		return tenancy.Unit{}, problem.Invalid("inventory.plant_invalid", "plant_id", "No active plant with this id in a company you can access.")
	}
	return u, nil
}

// countLocation checks the document's plant, an active plant of a company
// the caller may act in, and its storage location, an active one under it.
func countLocation(in CountInput, r refs) (tenancy.Unit, error) {
	u, err := r.plant(in.PlantID)
	if err != nil {
		return tenancy.Unit{}, err
	}
	l, ok := r.units[in.StorageLocationID]
	if !ok || l.Kind != kindStorageLocation || l.Status != tenancy.Active || l.ParentID == nil || *l.ParentID != in.PlantID {
		return tenancy.Unit{}, problem.Invalid("inventory.storage_location_invalid", "storage_location_id", "No active storage location with this id under plant "+
			u.Code+".")
	}
	return u, nil
}

// countable checks a material a count takes at a plant (named field in
// the request): a stocked material of the tenant, not pending (a blocked
// one's stock is still counted), extended to the plant, and not managed
// both in batches and by serial number, which no count takes yet. A
// batch-managed one is counted by batch (S2c5), a serial-managed one by
// serial number (S2c6).
func (r refs) countable(id, plant uuid.UUID, field string) error {
	m, ok := r.materials[id]
	switch {
	case !ok:
		return problem.Invalid("inventory.material_invalid", field, "No material with this id.")
	case m.Status == materials.Pending:
		return problem.Invalid("inventory.material_not_usable", field, "Material "+m.Number+" is pending its approval; it has no stock to count.")
	case !m.Stocked():
		return problem.Invalid("inventory.material_not_stocked", field, "Material "+m.Number+" is of type "+m.Type+", which is kept in no stock.")
	case !hasPlant(m, plant):
		return problem.Invalid("inventory.plant_not_extended", field, "Material "+m.Number+" is not extended to plant "+r.units[plant].Code+".")
	case m.SerialManaged && m.BatchManaged:
		return problem.Invalid("inventory.serial_not_supported", field, "Material "+m.Number+" is managed in batches and has a serial number "+
			"profile; a count of a material managed both ways is not built yet, as no serial number names its batch.")
	}
	return nil
}

// cycleCountable is countable for cycle counting: a material's cycle
// counting indicator (S2c2) is checked by it. Cycle counting of a
// batch-managed or serial-managed material is not built (S2c5 and S2c6
// count their batches and units on a document; cycle counting plans of
// them are not in those slices).
func (r refs) cycleCountable(id, plant uuid.UUID, field string) error {
	if err := r.countable(id, plant, field); err != nil {
		return err
	}
	switch m := r.materials[id]; {
	case m.BatchManaged:
		return problem.Invalid("inventory.batch_not_supported", field, "Material "+m.Number+" is managed in batches; cycle counting by batch "+
			"is not built yet.")
	case m.SerialManaged:
		return problem.Invalid("inventory.serial_not_supported", field, "Material "+m.Number+" has a serial number profile; cycle counting by "+
			"serial number is not built yet.")
	}
	return nil
}

// canCount reports whether cycle counting takes the material at the
// plant, as cycleCountable checks it, without saying why not: the ABC
// analysis (S2c3) leaves out what cycle counting does not take rather than
// refusing it.
func (r refs) canCount(id, plant uuid.UUID) bool {
	m, ok := r.materials[id]
	return ok && m.Status != materials.Pending && m.Stocked() && hasPlant(m, plant) && !m.BatchManaged && !m.SerialManaged
}

// countLines checks each material counted (countable at the document's
// plant, kept at its storage location, of a stock type it may count, named
// once with that type) and makes a line of no quantity of it at the
// document's location, of the type, numbered as its item.
func countLines(in CountInput, r refs) ([]Line, error) {
	lines := make([]Line, 0, len(in.Materials))
	for i, id := range in.Materials {
		field := fmt.Sprintf("items[%d].material_id", i)
		if err := r.countable(id, in.PlantID, field); err != nil {
			return nil, err
		}
		m, t := r.materials[id], in.stockType(i)
		if err := typeFor(i, t, m); err != nil {
			return nil, err
		}
		switch {
		case !m.KeptAt(in.PlantID, in.StorageLocationID):
			return nil, problem.Invalid("inventory.storage_location_not_extended", field, "Material "+m.Number+" is not kept at storage location "+
				r.units[in.StorageLocationID].Code+".")
		case slices.ContainsFunc(lines, func(l Line) bool { return l.MaterialID == id && l.StockType == t }):
			return nil, problem.Invalid("inventory.duplicate_material", field, "Material "+m.Number+" is counted once in a document in each stock "+
				"type.")
		}
		lines = append(lines, Line{LineNo: int16(i + 1), ItemNo: int16(i + 1), MaterialID: id, PlantID: in.PlantID, StorageLocationID: in.StorageLocationID,
			Quantity: "0", StockType: t}) // at most 100 items (the contract's)
	}
	return lines, nil
}

// freeze locks the materials' valuations in the plant (refusing one not
// valued, whose difference could not be posted) and their stock rows at
// the storage location, in the order every posting locks them, refuses a
// material another open count holds, and answers the document's items
// with their book quantities (bookItems): one for each material, or for
// each batch of a batch-managed one (S2c5). A posting that came first is
// in the quantities; one that comes after waits for the locks and then
// meets the block.
func freeze(ctx context.Context, tx pgx.Tx, p reqctx.Principal, company uuid.UUID, lines []Line, r refs) ([]bookItem, error) {
	if _, err := lockValuations(ctx, tx, lines, r); err != nil {
		return nil, err
	}
	keys := make([]stockKey, len(lines))
	for i, l := range lines {
		keys[i] = keyOf(l)
	}
	slices.SortFunc(keys, stockKey.compare)
	keys = slices.Compact(keys) // a material counted in two stock types is one stock row
	stock, err := lockStock(ctx, tx, p, company, keys, r)
	if err != nil {
		return nil, err
	}
	if k, number, ok, err := openCount(ctx, tx, keys); err != nil || ok {
		if err != nil {
			return nil, err
		}
		return nil, problem.Conflict("inventory.count_open", r.counted(k, number)+"; it is counted again once that document's differences are "+
			"posted, rejected or withdrawn.")
	}
	return bookItems(ctx, tx, lines, stock, r)
}

// openCount is an open count of one of the stock keys, its document's
// number with it, ok = false when there is none. The caller holds the
// keys' stock rows' locks, which a count takes before it writes its items,
// so it sees every count created before it and none can be created behind
// it. A recount document (S2d5) writes its items without them: it takes
// over a location its first already holds, closing the first's item and
// opening its own in one transaction, so this one statement's snapshot
// sees one of the two open, never neither.
func openCount(ctx context.Context, tx pgx.Tx, keys []stockKey) (k stockKey, number string, ok bool, err error) {
	ms, plants, locations := make([]uuid.UUID, len(keys)), make([]uuid.UUID, len(keys)), make([]uuid.UUID, len(keys))
	for i, key := range keys {
		ms[i], plants[i], locations[i] = key.material, key.plant, key.location
	}
	err = tx.QueryRow(ctx, `SELECT i.material_id, i.plant_id, i.storage_location_id, d.number FROM inventory.count_item i
		JOIN unnest($1::uuid[], $2::uuid[], $3::uuid[]) AS x (m, p, l) ON i.material_id = x.m AND i.plant_id = x.p AND i.storage_location_id = x.l
		JOIN inventory.count_document d ON d.tenant_id = i.tenant_id AND d.id = i.count_document_id
		WHERE i.open ORDER BY i.material_id, i.plant_id, i.storage_location_id LIMIT 1`, ms, plants, locations).Scan(&k.material, &k.plant, &k.location, &number)
	if errors.Is(err, pgx.ErrNoRows) {
		return stockKey{}, "", false, nil
	}
	if err != nil {
		return stockKey{}, "", false, fmt.Errorf("inventory: open counts of %d locations: %w", len(keys), err)
	}
	return k, number, true, nil
}

// counted names a material counted at a location by a count document.
func (r refs) counted(k stockKey, number string) string {
	return fmt.Sprintf("Material %s is being counted at %s by count document %s", r.materials[k.material].Number, r.where(k), number)
}

// blocked is the posting block (ADR-0082 As built S2c; SAP MI01's
// indicator): a posting moving a material at a storage location an open
// count document counts is refused (409 inventory.posting_blocked),
// naming the material, the location and the document. takeStock asks it
// under the stock rows' locks; the database's count_posting_block refuses
// what passes it.
func blocked(ctx context.Context, tx pgx.Tx, keys []stockKey, r refs) error {
	k, number, ok, err := openCount(ctx, tx, keys)
	if err != nil || !ok {
		return err
	}
	return problem.Conflict("inventory.posting_blocked", r.counted(k, number)+"; no goods movement moves it there until the document's "+
		"differences are posted, rejected or withdrawn.")
}

// countNumber numbers a count document from its company's
// physical_inventory range of the fiscal year of the company's date.
func (e *Endpoints) countNumber(ctx context.Context, c companyOf) (numbering, error) {
	year, err := e.Calendar.FiscalYear(ctx, c.le.ID, c.day.Date)
	if err != nil {
		return numbering{}, fmt.Errorf("inventory: fiscal year of %s in company %s: %w", c.day.Date.Format(time.DateOnly), c.le.Code, err)
	}
	number, err := e.Numbers.Next(ctx, c.le.ID, CountRange, year)
	if err != nil {
		return numbering{}, fmt.Errorf("inventory: number a count document in company %s: %w", c.le.Code, err)
	}
	return numbering{id: uuid.Must(uuid.NewV7()), year: year, number: number}, nil
}

// insertCount writes a count document, counting, with its items, numbered
// in order, their batches and their book quantities, and the units of its
// serial-managed materials' items (bookSerials), and reads it back.
func insertCount(ctx context.Context, tx pgx.Tx, p reqctx.Principal, in CountInput, c companyOf, n numbering, items []bookItem) (CountDocument, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.count_document (tenant_id, id, legal_entity_id, fiscal_year, number, plant_id, storage_location_id,
			document_date, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)`,
		p.TenantID, n.id, c.le.ID, n.year, n.number, in.PlantID, in.StorageLocationID, c.day.Date, p.ID); err != nil {
		return CountDocument{}, fmt.Errorf("inventory: insert count document %s: %w", n.number, err)
	}
	ms, batches, quantities, types := make([]uuid.UUID, len(items)), make([]string, len(items)), make([]string, len(items)), make([]string, len(items))
	for i, it := range items {
		ms[i], quantities[i], types[i] = it.material, it.book, it.stockType
		if it.batch != nil {
			batches[i] = it.batch.String()
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.count_item (tenant_id, count_document_id, item_no, material_id, plant_id, storage_location_id,
			book_quantity, batch_id, stock_type)
		SELECT $1, $2, x.n, x.m, $3, $4, x.q::numeric, nullif(x.b, '')::uuid, x.t
		FROM unnest($5::uuid[], $6::text[], $7::text[], $8::text[]) WITH ORDINALITY AS x (m, q, b, t, n)
		ORDER BY x.n`, p.TenantID, n.id, in.PlantID, in.StorageLocationID, ms, quantities, batches, types); err != nil {
		return CountDocument{}, fmt.Errorf("inventory: items of count document %s: %w", n.number, err)
	}
	if err := bookSerials(ctx, tx, n); err != nil {
		return CountDocument{}, err
	}
	return loadCount(ctx, tx, n.id, false)
}

// recordCount adds the audit record of a count document's step (ADR-0011):
// its number, company, location, status and items, each naming its
// material by id and number with its book quantity and, once counted, the
// quantity counted and, once posted, its difference, value and material
// document; the approval request and the value it asked for (S2d); each
// item's count number (S2d2) and the reason its count names (S2d3); the
// recount document an item was handed to, and the document a recount
// document recounts (S2d5), each by id and number. A
// count document's steps publish no event but a recount (recordRecount):
// the stock moves only by the material documents its differences post,
// which publish MaterialDocumentPosted.
func recordCount(ctx context.Context, action string, d CountDocument, r refs) error {
	return audit.Record(ctx, action, "inventory.count_document", d.ID, countDetail(d, r)) // its error names the action
}

// countDetail is a count document as its audit records give it.
func countDetail(d CountDocument, r refs) map[string]any {
	items := make([]map[string]any, len(d.Items))
	for i, it := range d.Items {
		m := r.materials[it.MaterialID]
		item := map[string]any{"item_no": it.ItemNo, "material_id": it.MaterialID, "material_number": m.Number, "unit": m.BaseUnit,
			"batch_id": it.BatchID, "batch_number": it.BatchNumber, "added": it.Added, "stock_type": it.StockType,
			"book_quantity": it.Book, "counted_quantity": it.Counted, "count_no": it.CountNo(), "reason_code": it.ReasonCode, "difference": it.Difference,
			"material_document_id": it.MaterialDocumentID}
		if it.handed() {
			item["recount_document_id"], item["recount_document_number"] = *it.RecountDocumentID, *it.RecountDocumentNumber
		}
		if it.Serials != nil {
			item["serial_numbers"] = serialDetail(it.Serials)
		}
		if it.Amount != nil {
			item["difference_value"] = money.EventAmount(*it.Amount, d.Currency, d.Exponent)
		}
		items[i] = item
	}
	detail := map[string]any{"number": d.Number, "legal_entity_id": d.LegalEntityID, "plant_id": d.PlantID, "plant_code": r.units[d.PlantID].Code,
		"storage_location_id": d.StorageLocationID, "storage_location_code": r.units[d.StorageLocationID].Code, "status": d.Status, "items": items,
		"workflow_request_id": d.WorkflowRequestID}
	if d.DifferenceValue != nil {
		detail["difference_value"] = money.EventAmount(*d.DifferenceValue, d.Currency, d.Exponent)
	}
	if d.RecountOf != nil {
		detail["recount_of"], detail["recount_of_number"] = *d.RecountOf, *d.RecountOfNumber
	}
	return detail
}
