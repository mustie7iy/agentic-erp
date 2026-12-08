package extract_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/analytics/extract"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore/blobstoretest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// movementRow is what a reader sees of a line or revaluation in either
// movement dataset.
type movementRow struct {
	LineNo              int32  `parquet:"line_no"`
	Company             string `parquet:"company"`
	Plant               string `parquet:"plant"`
	Material            string `parquet:"material"`
	MaterialDescription string `parquet:"material_description"`
	MaterialGroup       string `parquet:"material_group"`
	MovementType        string `parquet:"movement_type"`
	MovementKind        string `parquet:"movement_kind"`
	StorageLocation     string `parquet:"storage_location,optional"`
	Batch               string `parquet:"batch,optional"`
	StockType           string `parquet:"stock_type,optional"`
	PostingDate         int32  `parquet:"posting_date,date"`
	AmountMinor         *int64 `parquet:"amount_minor,optional"`
	QuantityMinor       *int64 `parquet:"quantity_minor,optional"`
	Currency            string `parquet:"currency,optional"`
	Unit                string `parquet:"unit,optional"`
	Exponent            int32  `parquet:"exponent"`
}

// movements renders a run's dataset as "line company plant material
// description group type kind posted measure unit exponent", in file
// order.
func (e env) movements(t *testing.T, key, dataset string) []string {
	t.Helper()
	var out []string
	for _, r := range read[movementRow](t, e, e.manifest(t, key), dataset) {
		measure := r.AmountMinor
		if measure == nil {
			measure = r.QuantityMinor
		}
		out = append(out, fmt.Sprintf("%d %s %s %s %s %s %s %s %s %d %s %d", r.LineNo, r.Company, r.Plant, r.Material, r.MaterialDescription, r.MaterialGroup,
			r.MovementType, r.MovementKind, time.Unix(int64(r.PostingDate)*86400, 0).UTC().Format(time.DateOnly), *measure, r.Currency+r.Unit, r.Exponent))
	}
	return out
}

// places renders a run's stock_movement_quantities as "line type
// storage location/batch/stock type quantity", in file order (V550).
func (e env) places(t *testing.T, key string) []string {
	t.Helper()
	var out []string
	for _, r := range read[movementRow](t, e, e.manifest(t, key), "stock_movement_quantities") {
		out = append(out, fmt.Sprintf("%d %s %s/%s/%s %d", r.LineNo, r.MovementType, r.StorageLocation, r.Batch, r.StockType, *r.QuantityMinor))
	}
	return out
}

// TestMovements: every line of a material document that moved value on a
// valuation is extracted into stock_movement_values, its value in the
// company's currency, and stock_movement_quantities, its quantity in
// millionths of the material's base unit; a price change that revalued
// stock and an invoice difference into the values alone, as line 0; a
// stock transport order's receipt, its line out of transit and its line
// into the location, a transfer; each named by company, plant
// code, material number, description and group, its movement type and
// kind (a revaluation's own), dated its posting date, a quantity also by
// its storage location, batch and stock type, a line in transit at no
// location and of stock type in_transit. A document posted before
// materials were valued is in neither (ADR-0044 As built V549, V552,
// V550).
func TestMovements(t *testing.T) {
	pool := pgtest.Pool(t)
	srv := blobstoretest.New(t)
	e := env{Env: fixture.NewWith(t, nil, fixture.Inventory, fixture.InventoryPermissions...), server: srv,
		x: extract.Extractor{Replica: pool.Begin, Primary: pool.Begin, Role: "erp_app", WorkerRole: "erp_worker", Store: srv.Store(),
			Cash: app.NewAnalyticsCash(app.Config{Pool: pool, Consistent: pool, AppRole: "erp_app"})}}
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), 'average', 'USD', 'EUR', '2025-01-01', 0.9, 'ECB', $2)`, e.Tenant.ID, e.Tenant.Human.ID)
	de, deStore := e.Plant(t, e.DE, "P1")
	us, usStore := e.Plant(t, e.US, "P1")
	steel, steelNo := e.Stock(t, e.DE, de, deStore, fixture.StockItem{Description: "Steel", Unit: "KG", Group: "STEEL", Control: "standard",
		Price: "0.10", Currency: "EUR", Quantity: "1.234567"})
	_, boltNo := e.Stock(t, e.US, us, usStore, fixture.StockItem{Description: "Bolt", Unit: "EA", Group: "FASTENERS", Control: "standard",
		Price: "1.00", Currency: "USD", Quantity: "3"})
	// The steel at 0.20 is worth 0.25, revalued by 0.13.
	page, _ := e.Must(200, "GET", "/v1/material-valuations?material_id="+steel, "", "")
	valuation := page["items"].([]any)[0].(map[string]any)
	e.Must(200, "POST", "/v1/material-valuations/"+valuation["id"].(string)+":changePrice", `{"price": {"amount": "0.20", "currency": "EUR"}}`,
		fmt.Sprintf(`"%v"`, valuation["version"]))
	// A document posted before materials were valued (S1c) moved no value
	// and is in no valuation: it has no currency.
	pgtest.Unguarded(t, `WITH d AS (INSERT INTO inventory.material_document (tenant_id, id, legal_entity_id, fiscal_year, number, movement_type, posting_date,
			created_by) VALUES ($1, gen_random_uuid(), $2, 2026, 'S1C-1', '561', '2026-01-02', $4) RETURNING tenant_id, id)
		INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id, storage_location_id, quantity,
			entry_quantity, entry_uom_code)
		SELECT d.tenant_id, d.id, 1, 1, $3, $5, $6, 7, 7, 'KG' FROM d`, e.Tenant.ID, e.DE, steel, e.Tenant.Human.ID, de, deStore)
	// An invoice difference on the steel (written as a row alone: the
	// invoice behind it is not this test's), and a stock transport order's
	// receipt of two bolts, out of transit and into the store, written as a
	// document alone (V552).
	pgtest.Unguarded(t, `INSERT INTO inventory.invoice_difference (tenant_id, id, valuation_id, supplier_invoice_id, purchase_order_id, po_item_no, amount,
			journal_entry_id, journal_entry_year, journal_entry_number, posting_date, created_by)
		SELECT tenant_id, gen_random_uuid(), id, $1, $1, 1, 7, $1, 2026, 'KR1', '2026-01-05', $2 FROM inventory.valuation WHERE tenant_id = $1 AND material_id = $3`,
		e.Tenant.ID, e.Tenant.Human.ID, steel)
	pgtest.Unguarded(t, `WITH d AS (INSERT INTO inventory.material_document (tenant_id, id, legal_entity_id, fiscal_year, number, movement_type, posting_date,
			currency, reference, created_by) VALUES ($1, gen_random_uuid(), $2, 2026, 'STO-1', '101', '2026-01-06', 'USD', 'STO-1', $3) RETURNING tenant_id, id)
		INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id, storage_location_id, quantity,
			entry_quantity, entry_uom_code, amount, in_transit)
		SELECT d.tenant_id, d.id, l.no, 1, s.material_id, s.plant_id, s.storage_location_id, l.qty, 2, 'EA', l.qty * 100, l.transit
		FROM d, inventory.stock s, (VALUES (1, -2, true), (2, 2, false)) l(no, qty, transit) WHERE s.tenant_id = $1 AND s.plant_id = $4`,
		e.Tenant.ID, e.US, e.Tenant.Human.ID, us)
	// A bolt of lot L1 moved into quality inspection (322), written as a
	// document alone, its batch with it (V550).
	pgtest.Unguarded(t, `WITH b AS (INSERT INTO inventory.batch (tenant_id, id, material_id, number, manufacture_date, created_by)
			SELECT s.tenant_id, gen_random_uuid(), s.material_id, 'L1', '2026-01-01', $3 FROM inventory.stock s WHERE s.tenant_id = $1 AND s.plant_id = $4
			RETURNING tenant_id, id, material_id),
		d AS (INSERT INTO inventory.material_document (tenant_id, id, legal_entity_id, fiscal_year, number, movement_type, posting_date,
			currency, created_by) VALUES ($1, gen_random_uuid(), $2, 2026, 'QI-1', '322', '2026-01-07', 'USD', $3) RETURNING tenant_id, id)
		INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id, storage_location_id, quantity,
			entry_quantity, entry_uom_code, amount, batch_id, stock_type)
		SELECT d.tenant_id, d.id, l.no, 1, b.material_id, $4, $5, l.qty, 1, 'EA', 0, b.id, l.type
		FROM d, b, (VALUES (1, -1, 'unrestricted'), (2, 1, 'quality_inspection')) l(no, qty, type)`, e.Tenant.ID, e.US, e.Tenant.Human.ID, us, usStore)
	var de1, us1 string
	pgtest.Scan(t, `SELECT max(posting_date::text) FILTER (WHERE legal_entity_id = $2), max(posting_date::text) FILTER (WHERE legal_entity_id = $3)
		FROM inventory.material_document WHERE tenant_id = $1 AND number NOT IN ('STO-1', 'QI-1')`, []any{e.Tenant.ID, e.DE, e.US}, &de1, &us1)
	res := e.run(t)
	// row is a fact as e.movements writes it: line, company, plant,
	// material, description, group, movement type, kind, posting date,
	// measure, its currency or unit and its exponent.
	row := func(line, company, material, desc, group, typ, kind, day, measure, unit, exp string) string {
		return strings.Join([]string{line, company, "P1", material, desc, group, typ, kind, day, measure, unit, exp}, " ")
	}
	steelRow := func(line, typ, kind, day, measure, unit, exp string) string {
		return row(line, "2000", steelNo, "Steel", "STEEL", typ, kind, day, measure, unit, exp)
	}
	boltRow := func(line, typ, kind, day, measure, unit, exp string) string {
		return row(line, "1000", boltNo, "Bolt", "FASTENERS", typ, kind, day, measure, unit, exp)
	}
	values := []string{
		steelRow("1", "561", "initial_entry", de1, "12", "EUR", "2"),
		steelRow("0", "", "price_change", de1, "13", "EUR", "2"),
		steelRow("0", "", "invoice_difference", "2026-01-05", "7", "EUR", "2"),
		boltRow("1", "101", "transfer", "2026-01-06", "-200", "USD", "2"),
		boltRow("2", "101", "transfer", "2026-01-06", "200", "USD", "2"),
		boltRow("1", "322", "transfer", "2026-01-07", "0", "USD", "2"),
		boltRow("2", "322", "transfer", "2026-01-07", "0", "USD", "2"),
		boltRow("1", "561", "initial_entry", us1, "300", "USD", "2"),
	}
	quantities := []string{
		steelRow("1", "561", "initial_entry", de1, "1234567", "KG", "6"),
		boltRow("1", "561", "initial_entry", us1, "3000000", "EA", "6"),
		boltRow("1", "101", "transfer", "2026-01-06", "-2000000", "EA", "6"),
		boltRow("2", "101", "transfer", "2026-01-06", "2000000", "EA", "6"),
		boltRow("1", "322", "transfer", "2026-01-07", "-1000000", "EA", "6"),
		boltRow("2", "322", "transfer", "2026-01-07", "1000000", "EA", "6"),
	}
	if got := e.movements(t, res.ManifestKey, "stock_movement_values"); !sameSet(got, values) {
		t.Errorf("movement values:\n got %q\nwant %q", got, values)
	}
	if got := e.movements(t, res.ManifestKey, "stock_movement_quantities"); !sameSet(got, quantities) {
		t.Errorf("movement quantities:\n got %q\nwant %q", got, quantities)
	}
	places := []string{"1 561 P1S//unrestricted 1234567", "1 561 P1S//unrestricted 3000000", "1 101 //in_transit -2000000", "2 101 P1S//unrestricted 2000000",
		"1 322 P1S/L1/unrestricted -1000000", "2 322 P1S/L1/quality_inspection 1000000"}
	if got := e.places(t, res.ManifestKey); !sameSet(got, places) {
		t.Errorf("where the quantities are held:\n got %q\nwant %q", got, places)
	}
}
