package extract

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/analytics/datasets"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The stock (datasets stock_values and stock_quantities v1; ADR-0082 S1d,
// ADR-0044 As built, inventory metrics): every material valuation in a
// plant as GET /v1/material-valuations lists it, its stock's value in
// stock_values and its quantity in stock_quantities, read once so the two
// hold the same valuations. A valuation changes with every movement, price
// change and invoice difference, so both are rewritten by every run, one
// file per month of the day each valuation last changed.

// stockValue is a row of dataset stock_values v1
// (analytics/datasets/v1/stock_values.yaml).
type stockValue struct {
	TenantID            uuid.UUID   `parquet:"tenant_id,uuid"`
	ValuationID         uuid.UUID   `parquet:"valuation_id,uuid"`
	Company             string      `parquet:"company"`
	Plant               string      `parquet:"plant"`
	Material            string      `parquet:"material"`
	MaterialDescription string      `parquet:"material_description"`
	MaterialGroup       string      `parquet:"material_group"`
	ChangedOn           int32       `parquet:"changed_on,date"`
	AmountMinor         money.Minor `parquet:"amount_minor"`
	Currency            string      `parquet:"currency"`
	Exponent            int32       `parquet:"exponent"`
}

// stockQuantity is a row of dataset stock_quantities v1
// (analytics/datasets/v1/stock_quantities.yaml).
type stockQuantity struct {
	TenantID            uuid.UUID   `parquet:"tenant_id,uuid"`
	ValuationID         uuid.UUID   `parquet:"valuation_id,uuid"`
	Company             string      `parquet:"company"`
	Plant               string      `parquet:"plant"`
	Material            string      `parquet:"material"`
	MaterialDescription string      `parquet:"material_description"`
	MaterialGroup       string      `parquet:"material_group"`
	ChangedOn           int32       `parquet:"changed_on,date"`
	QuantityMinor       money.Minor `parquet:"quantity_minor"`
	Unit                string      `parquet:"unit"`
	Exponent            int32       `parquet:"exponent"`
}

// stockSQL reads every valuation, in the order of the day it last changed
// (UTC, as the API's updated_at), then by id, so the same rows always give
// the same files; row-level security limits it to the tenant. The value is
// in the company's local currency, the quantity in the material's base
// unit, stock in transit to the plant included (inventory.movement_stock),
// as the API answers them; its description is its default one and its
// group as they are now. A quantity of 9,223,372,036,854.775807 units or
// more does not fit its millionths in a bigint and fails the run rather
// than be written wrong.
const stockSQL = `SELECT v.tenant_id, v.id, le.code, pl.code, m.number, m.description, m.material_group,
		(v.updated_at AT TIME ZONE 'UTC')::date AS changed_on, v.value, v.currency, c.exponent, (v.quantity * 1000000)::bigint, m.base_uom_code
	FROM inventory.valuation v
	JOIN tenancy.legal_entity le ON le.tenant_id = v.tenant_id AND le.id = v.legal_entity_id
	JOIN tenancy.org_unit pl ON pl.tenant_id = v.tenant_id AND pl.id = v.plant_id
	JOIN materials.material m ON m.tenant_id = v.tenant_id AND m.id = v.material_id
	JOIN ref.currency c ON c.code = v.currency
	ORDER BY changed_on, v.id`

// stock reads the valuations once into both datasets.
func (r *run) stock(ctx context.Context, tx pgx.Tx) error {
	values, valuesDone := snapshotOf[stockValue](ctx, r, "stock_values")
	quantities, quantitiesDone := snapshotOf[stockQuantity](ctx, r, "stock_quantities")
	var v stockValue
	var q stockQuantity
	var changed time.Time
	var exponent int16
	rows, _ := tx.Query(ctx, stockSQL)
	_, err := pgx.ForEachRow(rows, []any{&v.TenantID, &v.ValuationID, &v.Company, &v.Plant, &v.Material, &v.MaterialDescription, &v.MaterialGroup,
		&changed, &v.AmountMinor, &v.Currency, &exponent, &q.QuantityMinor, &q.Unit}, func() error {
		v.ChangedOn, v.Exponent = days(changed), int32(exponent)
		q.TenantID, q.ValuationID, q.Company, q.Plant, q.Material, q.MaterialDescription, q.MaterialGroup, q.ChangedOn, q.Exponent =
			v.TenantID, v.ValuationID, v.Company, v.Plant, v.Material, v.MaterialDescription, v.MaterialGroup, v.ChangedOn, datasets.QuantityExponent
		month := changed.Format(monthLayout)
		return errors.Join(values.add(month, v), quantities.add(month, q))
	})
	if err = valuesDone(err); err != nil {
		return err
	}
	return quantitiesDone(nil)
}
