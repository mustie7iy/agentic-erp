package extract_test

import (
	"fmt"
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
	PostingDate         int32  `parquet:"posting_date,date"`
	AmountMinor         *int64 `parquet:"amount_minor,optional"`
	QuantityMinor       *int64 `parquet:"quantity_minor,optional"`
	Currency            string `parquet:"currency,optional"`
	Unit                string `parquet:"unit,optional"`
	Exponent            int32  `parquet:"exponent"`
}

// movements renders a run's dataset as "line company plant material
// description group posted measure kind exponent", in file order.
func (e env) movements(t *testing.T, key, dataset string) []string {
	t.Helper()
	var out []string
	for _, r := range read[movementRow](t, e, e.manifest(t, key), dataset) {
		measure := r.AmountMinor
		if measure == nil {
			measure = r.QuantityMinor
		}
		out = append(out, fmt.Sprintf("%d %s %s %s %s %s %s %d %s %d", r.LineNo, r.Company, r.Plant, r.Material, r.MaterialDescription, r.MaterialGroup,
			time.Unix(int64(r.PostingDate)*86400, 0).UTC().Format(time.DateOnly), *measure, r.Currency+r.Unit, r.Exponent))
	}
	return out
}

// TestMovements: every line of a material document that moved value on a
// valuation is extracted into stock_movement_values, its value in the
// company's currency, and stock_movement_quantities, its quantity in
// millionths of the material's base unit; a price change that revalued
// stock into the values alone, as line 0; each named by company, plant
// code, material number, description and group, dated its posting date. A
// document posted before materials were valued is in neither (ADR-0044 As
// built V549).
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
	var de1, us1 string
	pgtest.Scan(t, `SELECT max(posting_date::text) FILTER (WHERE legal_entity_id = $2), max(posting_date::text) FILTER (WHERE legal_entity_id = $3)
		FROM inventory.material_document WHERE tenant_id = $1`, []any{e.Tenant.ID, e.DE, e.US}, &de1, &us1)
	res := e.run(t)
	values := []string{"1 2000 P1 " + steelNo + " Steel STEEL " + de1 + " 12 EUR 2", "0 2000 P1 " + steelNo + " Steel STEEL " + de1 + " 13 EUR 2",
		"1 1000 P1 " + boltNo + " Bolt FASTENERS " + us1 + " 300 USD 2"}
	quantities := []string{"1 2000 P1 " + steelNo + " Steel STEEL " + de1 + " 1234567 KG 6", "1 1000 P1 " + boltNo + " Bolt FASTENERS " + us1 + " 3000000 EA 6"}
	if got := e.movements(t, res.ManifestKey, "stock_movement_values"); !sameSet(got, values) {
		t.Errorf("movement values:\n got %q\nwant %q", got, values)
	}
	if got := e.movements(t, res.ManifestKey, "stock_movement_quantities"); !sameSet(got, quantities) {
		t.Errorf("movement quantities:\n got %q\nwant %q", got, quantities)
	}
}
