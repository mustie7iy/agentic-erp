package inventory

import (
	"bytes"
	"cmp"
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
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Batches (S2f; ADR-0082 As built S2f): a material managed in batches
// (materials.Material.BatchManaged, fixed once created) is moved only by
// items that name a batch of it, created first (AddBatch, SAP MSC1N);
// each such movement at a storage location adds to the batch's stock
// there (inventory.batch_stock, SAP MCHB) as it adds to the location's,
// so the batches at a location add up to its stock. A posting locks the
// batch stock rows its lines move after the location's stock rows, in
// one order, and refuses a line that takes a batch below zero. A purchase
// order's goods receipt names its batch by number, created by the receipt
// when it is new (S2f1, receiptBatches), and a delivery's goods issue by
// number too (S2f2, deliveryBatches), whose reversal gives the batches
// back. A company checking batch expiry refuses an issue to a customer or
// to consumption from a batch expired before the posting's day (S2f3,
// expiry.go). A stock transport order's goods issue names its batches by
// number too, and the stock it puts in transit keeps them
// (inventory.transit_batch_stock) until its goods receipt takes the same
// batches out into the receiving location; an intercompany one's 643
// names them likewise (S2f4, transport.go). The movement types that carry
// no batch yet (a count's) refuse a batch-managed material.

func init() {
	problem.RegisterConstraint("batch_number_once", func() *problem.Problem {
		return problem.Conflict("inventory.batch_exists", "The material has a batch with this number.")
	})
	problem.RegisterConstraint("batch_dates", func() *problem.Problem {
		return problem.Invalid("inventory.batch_dates", "expiry_date", "A batch expires on or after the day it was made.")
	})
	// takeBatches refuses a batch's shortage first, naming it; this is the
	// database's answer should one pass it.
	problem.RegisterConstraint("batch_stock_not_negative", func() *problem.Problem {
		return problem.Conflict("inventory.insufficient_stock", "A goods movement would take a batch's stock below zero.")
	})
}

// Batch is a batch of a batch-managed material (inventory.batch): its
// number, unique for the material, the day it was made and the day it is
// to be used by, nil when it does not expire.
type Batch struct {
	ID              uuid.UUID
	MaterialID      uuid.UUID
	Number          string
	ManufactureDate time.Time
	ExpiryDate      *time.Time
	CreatedAt       time.Time
	CreatedBy       uuid.UUID
}

// BatchInput is a batch as a request creates it.
type BatchInput struct {
	MaterialID      uuid.UUID
	Number          string
	ManufactureDate time.Time
	ExpiryDate      *time.Time
}

// batchColumns are what scanBatch reads of a batch.
const batchColumns = `id, material_id, number, manufacture_date, expiry_date, created_at, created_by`

const batchSelect = `SELECT ` + batchColumns + ` FROM inventory.batch`

func scanBatch(row pgx.Row) (Batch, error) {
	var b Batch
	err := row.Scan(&b.ID, &b.MaterialID, &b.Number, &b.ManufactureDate, &b.ExpiryDate, &b.CreatedAt, &b.CreatedBy)
	return b, errs.Wrapf(err, "scan batch")
}

// loadBatch reads a batch of the tenant.
func loadBatch(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Batch, error) {
	b, err := scanBatch(tx.QueryRow(ctx, batchSelect+` WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Batch{}, problem.NotFoundOf("batch")
	}
	if err != nil {
		return Batch{}, fmt.Errorf("inventory: read batch %s: %w", id, err)
	}
	return b, nil
}

// AddBatch creates a batch of a batch-managed material (As built S2f):
// the material one of the tenant's, not pending and managed in batches
// (which only a material kept in stock is, materials' create); its number unique for the material (409
// inventory.batch_exists, batch_number_once); its expiry date, when it
// has one, not before its manufacture date. Audited; no event, as a batch
// moves no stock: the material documents that name it publish theirs.
func (e *Endpoints) AddBatch(ctx context.Context, in BatchInput) (Batch, materials.Material, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Batch{}, materials.Material{}, err
	}
	ms, err := e.Materials.Materials(ctx, []uuid.UUID{in.MaterialID})
	if err != nil {
		return Batch{}, materials.Material{}, fmt.Errorf("inventory: material %s of a batch: %w", in.MaterialID, err)
	}
	m, ok := ms[in.MaterialID]
	switch {
	case !ok:
		return Batch{}, materials.Material{}, problem.Invalid("inventory.material_invalid", "material_id", "No material with this id.")
	case m.Status == materials.Pending:
		return Batch{}, materials.Material{}, problem.Invalid("inventory.material_not_usable", "material_id", "Material "+m.Number+" is pending its approval.")
	case !m.BatchManaged:
		return Batch{}, materials.Material{}, problem.Invalid("inventory.material_not_batch_managed", "material_id", "Material "+m.Number+" is not managed in batches.")
	case in.ExpiryDate != nil && in.ExpiryDate.Before(in.ManufactureDate):
		return Batch{}, materials.Material{}, problem.Invalid("inventory.batch_dates", "expiry_date", "A batch expires on or after the day it was made, "+
			in.ManufactureDate.Format(time.DateOnly)+".")
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.batch (tenant_id, id, material_id, number, manufacture_date, expiry_date, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, p.TenantID, id, in.MaterialID, in.Number, in.ManufactureDate, in.ExpiryDate, p.ID); err != nil {
		return Batch{}, materials.Material{}, fmt.Errorf("inventory: insert batch %s of material %s: %w", in.Number, m.Number, err)
	}
	b, err := loadBatch(ctx, tx, id)
	if err != nil {
		return Batch{}, materials.Material{}, err
	}
	return b, m, audit.Record(ctx, "inventory.batch.create", "inventory.batch", b.ID, batchDetail(b, m)) // its error names the action
}

// readBatches reads the batches the items name, by id; a request's
// items alone name batches (Post), every other posting's none.
func readBatches(ctx context.Context, tx pgx.Tx, items []ItemInput) (map[uuid.UUID]Batch, error) {
	var ids []uuid.UUID
	for _, it := range items {
		if it.BatchID != nil {
			ids = append(ids, *it.BatchID)
		}
	}
	out := map[uuid.UUID]Batch{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, _ := tx.Query(ctx, batchSelect+` WHERE id = ANY($1) ORDER BY id`, ids)
	bs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Batch, error) { return scanBatch(row) })
	if err != nil {
		return nil, fmt.Errorf("inventory: read %d batches: %w", len(ids), err)
	}
	for _, b := range bs {
		out[b.ID] = b
	}
	return out, nil
}

// batchOf checks an item's batch: a batch of its material when the
// material is batch-managed and the movement type carries batches, none
// when it is not.
func batchOf(at string, it ItemInput, mt movementType, m materials.Material, r refs) error {
	switch {
	case m.BatchManaged && !mt.tracked:
		return problem.Invalid("inventory.batch_not_supported", at+"material_id", "Material "+m.Number+" is managed in batches; a "+
			lowerFirst(mt.name)+" does not carry batches yet.")
	case m.BatchManaged && it.BatchID == nil && !mt.trackedLater:
		return problem.Invalid("inventory.batch_required", at+"batch_id", "Material "+m.Number+" is managed in batches; the item names its batch.")
	case !m.BatchManaged && it.BatchID != nil:
		return problem.Invalid("inventory.batch_not_allowed", at+"batch_id", "Material "+m.Number+" is not managed in batches; the item names no batch.")
	case it.BatchID != nil && r.batches[*it.BatchID].MaterialID != m.ID:
		return problem.Invalid("inventory.batch_invalid", at+"batch_id", "No batch of material "+m.Number+" with this id.")
	}
	return nil
}

// batchKey is what a batch stock row is of: a batch at a storage
// location of a plant, or in transit to it (inventory.transit_batch_stock,
// S2f4).
type batchKey struct {
	material, plant, location, batch uuid.UUID
	transit                          bool
}

// compare orders batch keys as every posting locks their rows: the
// batches at locations before those in transit, each as PostgreSQL
// orders their uuids (bytewise), as stockKey.compare orders the stock.
func (k batchKey) compare(o batchKey) int {
	return cmp.Or(compareBool(k.transit, o.transit), bytes.Compare(k.material[:], o.material[:]), bytes.Compare(k.plant[:], o.plant[:]),
		bytes.Compare(k.location[:], o.location[:]), bytes.Compare(k.batch[:], o.batch[:]))
}

// takeBatches locks the batch stock rows the lines move, writing a row
// with no quantity for a batch moved to a location the first time, in
// batchKey order, after the caller locked the locations' stock rows; then
// it walks the lines in their order, as movement_stock applies them, and
// refuses a line that takes a batch's stock below zero (409
// inventory.insufficient_stock, naming the batch). A batch never holds
// more than its location, whose range takeStock checks.
func takeBatches(ctx context.Context, tx pgx.Tx, p reqctx.Principal, company uuid.UUID, lines []Line, r refs) error {
	var keys []batchKey
	for _, l := range lines {
		if k, ok := batchKeyOf(l); ok && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	slices.SortFunc(keys, batchKey.compare)
	held, numbers, err := lockBatches(ctx, tx, p, company, keys)
	if err != nil {
		return err
	}
	current := map[typedBatch]*big.Rat{}
	for _, l := range lines {
		bk, ok := batchKeyOf(l)
		if !ok {
			continue
		}
		k := typedBatch{bk, l.stockType()}
		have, seen := current[k]
		if !seen {
			have = held[bk].of(k.stockType)
		}
		move := money.ParseRat(l.Quantity)
		after := new(big.Rat).Add(have, move)
		if after.Sign() < 0 {
			m, where := r.materials[k.material], stockKey{material: k.material, plant: k.plant, location: k.location, transit: k.transit}
			return problem.Conflict("inventory.insufficient_stock", fmt.Sprintf("Batch %s of material %s %s has %s %s %s when the document's "+
				"line takes %s, more than that.", numbers[k.batch], m.Number, m.Description, money.PlainQuantity(have), m.BaseUnit,
				heldAt(k.stockType, where, r), money.PlainQuantity(new(big.Rat).Neg(move))))
		}
		current[k] = after
	}
	return nil
}

// heldAt names where a stock of a stock type is: the type at its
// location, or in transit there, which has no stock type.
func heldAt(stockType string, k stockKey, r refs) string {
	if k.transit {
		return r.where(k)
	}
	return stockTypeName(stockType) + " at " + r.where(k)
}

// batchKeyOf is the batch stock a line moves, ok = false when it moves
// none: a line of a material not batch-managed.
func batchKeyOf(l Line) (batchKey, bool) {
	if l.BatchID == nil {
		return batchKey{}, false
	}
	return batchKey{l.MaterialID, l.PlantID, l.StorageLocationID, *l.BatchID, l.InTransit}, true
}

// lockBatches writes the batch stock rows of the keys a posting moves the
// first time, with no quantity, and locks every one in the keys' order:
// the batches at locations (inventory.batch_stock), then those in transit
// (inventory.transit_batch_stock). It answers what each row holds by
// stock type (S1c3; a row in transit holds unrestricted stock alone) and
// each batch's number.
func lockBatches(ctx context.Context, tx pgx.Tx, p reqctx.Principal, company uuid.UUID, keys []batchKey) (map[batchKey]stockHeld, map[uuid.UUID]string,
	error) {
	out, numbers := map[batchKey]stockHeld{}, map[uuid.UUID]string{}
	at := slices.DeleteFunc(slices.Clone(keys), func(k batchKey) bool { return k.transit })
	if err := lockBatchRows(ctx, tx, p, company, "batch_stock", at, out, numbers); err != nil {
		return nil, nil, err
	}
	if transit := slices.DeleteFunc(slices.Clone(keys), func(k batchKey) bool { return !k.transit }); len(transit) > 0 {
		if err := lockBatchRows(ctx, tx, p, company, "transit_batch_stock", transit, out, numbers); err != nil {
			return nil, nil, err
		}
	}
	return out, numbers, nil
}

// lockBatchRows writes and locks the rows of keys, all of one kind, in
// table (inventory.batch_stock or inventory.transit_batch_stock), adding
// what they hold to out and their batches' numbers to numbers.
func lockBatchRows(ctx context.Context, tx pgx.Tx, p reqctx.Principal, company uuid.UUID, table string, keys []batchKey, out map[batchKey]stockHeld,
	numbers map[uuid.UUID]string) error {
	n := len(keys)
	ids, ms, plants, locations, batches := make([]uuid.UUID, n), make([]uuid.UUID, n), make([]uuid.UUID, n), make([]uuid.UUID, n), make([]uuid.UUID, n)
	for i, k := range keys {
		ids[i], ms[i], plants[i], locations[i], batches[i] = uuid.Must(uuid.NewV7()), k.material, k.plant, k.location, k.batch
	}
	name := pgx.Identifier{"inventory", table}.Sanitize()
	if _, err := tx.Exec(ctx, `INSERT INTO `+name+` (tenant_id, id, legal_entity_id, material_id, plant_id, storage_location_id, batch_id)
		SELECT $1, x.id, $2, x.m, x.p, x.s, x.b FROM unnest($3::uuid[], $4::uuid[], $5::uuid[], $6::uuid[], $7::uuid[]) WITH ORDINALITY AS x (id, m, p, s, b, n)
		ORDER BY x.n ON CONFLICT (tenant_id, material_id, plant_id, storage_location_id, batch_id) DO NOTHING`,
		p.TenantID, company, ids, ms, plants, locations, batches); err != nil {
		return fmt.Errorf("inventory: %s rows of %d batches: %w", table, n, err)
	}
	types := `s.quality_inspection::text, s.blocked::text`
	if table == "transit_batch_stock" {
		types = `'0', '0'`
	}
	rows, _ := tx.Query(ctx, `SELECT s.material_id, s.plant_id, s.storage_location_id, s.batch_id, b.number, s.quantity::text, `+types+` FROM `+name+` s
		JOIN inventory.batch b ON b.tenant_id = s.tenant_id AND b.id = s.batch_id
		JOIN unnest($1::uuid[], $2::uuid[], $3::uuid[], $4::uuid[]) AS x (m, p, l, b)
			ON s.material_id = x.m AND s.plant_id = x.p AND s.storage_location_id = x.l AND s.batch_id = x.b
		ORDER BY s.material_id, s.plant_id, s.storage_location_id, s.batch_id FOR UPDATE OF s`, ms, plants, locations, batches)
	k := batchKey{transit: table == "transit_batch_stock"}
	var number, q, inspection, held string
	if _, err := pgx.ForEachRow(rows, []any{&k.material, &k.plant, &k.location, &k.batch, &number, &q, &inspection, &held}, func() error {
		out[k], numbers[k.batch] = stockHeld{money.ParseRat(q), money.ParseRat(inspection), money.ParseRat(held)}, number
		return nil
	}); err != nil {
		return fmt.Errorf("inventory: lock the %s of %d batches: %w", table, n, err)
	}
	return nil
}
