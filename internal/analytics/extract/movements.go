package extract

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/analytics/datasets"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The stock's movements (datasets stock_movement_values and
// stock_movement_quantities v1; ADR-0044 As built V549): every line of a
// material document that moved stock on a valuation, as GET
// /v1/material-documents lists it, its value in stock_movement_values and
// its quantity in stock_movement_quantities, and every revaluation as GET
// /v1/material-revaluations lists it, in stock_movement_values alone,
// read once so the two hold the same lines. A valuation starts empty, so
// what was posted up to a day adds up to its stock as at that day. A
// material's group and description change, so both are rewritten by
// every run, one file per month of the posting date.

// movementValue is a row of dataset stock_movement_values v1
// (analytics/datasets/v1/stock_movement_values.yaml).
type movementValue struct {
	TenantID            uuid.UUID   `parquet:"tenant_id,uuid"`
	DocumentID          uuid.UUID   `parquet:"document_id,uuid"`
	LineNo              int32       `parquet:"line_no"`
	Company             string      `parquet:"company"`
	Plant               string      `parquet:"plant"`
	Material            string      `parquet:"material"`
	MaterialDescription string      `parquet:"material_description"`
	MaterialGroup       string      `parquet:"material_group"`
	MovementType        string      `parquet:"movement_type"`
	MovementKind        string      `parquet:"movement_kind"`
	PostingDate         int32       `parquet:"posting_date,date"`
	AmountMinor         money.Minor `parquet:"amount_minor"`
	Currency            string      `parquet:"currency"`
	Exponent            int32       `parquet:"exponent"`
}

// movementQuantity is a row of dataset stock_movement_quantities v1
// (analytics/datasets/v1/stock_movement_quantities.yaml).
type movementQuantity struct {
	TenantID            uuid.UUID   `parquet:"tenant_id,uuid"`
	DocumentID          uuid.UUID   `parquet:"document_id,uuid"`
	LineNo              int32       `parquet:"line_no"`
	Company             string      `parquet:"company"`
	Plant               string      `parquet:"plant"`
	Material            string      `parquet:"material"`
	MaterialDescription string      `parquet:"material_description"`
	MaterialGroup       string      `parquet:"material_group"`
	MovementType        string      `parquet:"movement_type"`
	MovementKind        string      `parquet:"movement_kind"`
	StorageLocation     string      `parquet:"storage_location"`
	Batch               string      `parquet:"batch"`
	StockType           string      `parquet:"stock_type"`
	PostingDate         int32       `parquet:"posting_date,date"`
	QuantityMinor       money.Minor `parquet:"quantity_minor"`
	Unit                string      `parquet:"unit"`
	Exponent            int32       `parquet:"exponent"`
}

// movementsSQL reads the lines that moved stock on a valuation (a
// document posted before materials were valued has no currency and is in
// no valuation), then the price changes that revalued stock and the invoice
// differences, as line 0 of no quantity, in the order of their posting
// dates, then by id and line, so the same rows always give the same
// files; row-level security limits it to the tenant. The material is
// named by its number, its default description and its group as they are
// now, as the stock's (stockSQL). A line's kind is its document's
// (datasets.MovementKind: whether any of its lines is in transit tells a
// stock transport order's receipt), a revaluation's its own. A line's
// storage location, batch and stock type are its own (datasets.StockPlace
// takes a line in transit out of its location); a revaluation has none,
// and no quantity. A quantity whose millionths do not fit a bigint fails
// the run rather than be written wrong.
const movementsSQL = `SELECT r.tenant_id, r.id, r.line_no, le.code, pl.code, m.number, m.description, m.material_group, r.movement_type, r.in_transit, r.kind,
		r.posting_date, r.amount, r.currency, c.exponent, r.quantity, m.base_uom_code, COALESCE(sl.code, ''),
		COALESCE(b.number, ''), COALESCE(r.stock_type, ''), r.line_in_transit
	FROM (
		SELECT d.tenant_id, d.id, mv.line_no::int AS line_no, d.legal_entity_id, mv.plant_id, mv.material_id, d.movement_type,
			bool_or(mv.in_transit) OVER (PARTITION BY d.tenant_id, d.id) AS in_transit, NULL AS kind, d.posting_date, mv.amount, d.currency,
			(mv.quantity * 1000000)::bigint AS quantity, mv.storage_location_id, mv.batch_id, mv.stock_type, mv.in_transit AS line_in_transit
		FROM inventory.movement mv JOIN inventory.material_document d ON d.tenant_id = mv.tenant_id AND d.id = mv.material_document_id
		WHERE d.currency IS NOT NULL
		UNION ALL
		SELECT p.tenant_id, p.id, 0, v.legal_entity_id, v.plant_id, v.material_id, '', false, 'price_change', p.posting_date, p.amount, v.currency, NULL,
			NULL, NULL, NULL, false
		FROM inventory.price_change p JOIN inventory.valuation v ON v.tenant_id = p.tenant_id AND v.id = p.valuation_id
		WHERE p.journal_entry_id IS NOT NULL
		UNION ALL
		SELECT d.tenant_id, d.id, 0, v.legal_entity_id, v.plant_id, v.material_id, '', false, 'invoice_difference', d.posting_date, d.amount, v.currency, NULL,
			NULL, NULL, NULL, false
		FROM inventory.invoice_difference d JOIN inventory.valuation v ON v.tenant_id = d.tenant_id AND v.id = d.valuation_id) r
	JOIN tenancy.legal_entity le ON le.tenant_id = r.tenant_id AND le.id = r.legal_entity_id
	JOIN tenancy.org_unit pl ON pl.tenant_id = r.tenant_id AND pl.id = r.plant_id
	JOIN materials.material m ON m.tenant_id = r.tenant_id AND m.id = r.material_id
	JOIN ref.currency c ON c.code = r.currency
	LEFT JOIN tenancy.org_unit sl ON sl.tenant_id = r.tenant_id AND sl.id = r.storage_location_id
	LEFT JOIN inventory.batch b ON b.tenant_id = r.tenant_id AND b.id = r.batch_id
	ORDER BY r.posting_date, r.id, r.line_no`

// movements reads the lines and revaluations once into both datasets.
func (r *run) movements(ctx context.Context, tx pgx.Tx) error {
	values, valuesDone := snapshotOf[movementValue](ctx, r, "stock_movement_values")
	quantities, quantitiesDone := snapshotOf[movementQuantity](ctx, r, "stock_movement_quantities")
	var v movementValue
	var quantity *int64
	var unit string
	var kind *string
	var location, batch, stockType string
	var inTransit, lineInTransit bool
	var posted time.Time
	var exponent int16
	rows, _ := tx.Query(ctx, movementsSQL)
	_, err := pgx.ForEachRow(rows, []any{&v.TenantID, &v.DocumentID, &v.LineNo, &v.Company, &v.Plant, &v.Material, &v.MaterialDescription, &v.MaterialGroup,
		&v.MovementType, &inTransit, &kind, &posted, &v.AmountMinor, &v.Currency, &exponent, &quantity, &unit, &location, &batch, &stockType,
		&lineInTransit}, func() error {
		v.PostingDate, v.Exponent = days(posted), int32(exponent)
		v.MovementKind = datasets.MovementKind(v.MovementType, inTransit)
		if kind != nil {
			v.MovementKind = *kind
		}
		month := posted.Format(monthLayout)
		if err := values.add(month, v); err != nil || quantity == nil {
			return err
		}
		place, typ := datasets.StockPlace(location, stockType, lineInTransit)
		return quantities.add(month, movementQuantity{TenantID: v.TenantID, DocumentID: v.DocumentID, LineNo: v.LineNo, Company: v.Company, Plant: v.Plant,
			Material: v.Material, MaterialDescription: v.MaterialDescription, MaterialGroup: v.MaterialGroup, MovementType: v.MovementType,
			MovementKind: v.MovementKind, StorageLocation: place, Batch: batch, StockType: typ, PostingDate: v.PostingDate,
			QuantityMinor: money.Minor(*quantity), Unit: unit, Exponent: datasets.QuantityExponent})
	})
	if err = valuesDone(err); err != nil {
		return err
	}
	return quantitiesDone(nil)
}
