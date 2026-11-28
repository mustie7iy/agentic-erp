package extract_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/analytics/extract"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore/blobstoretest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// stockRow is what a reader sees of a valuation in either stock dataset.
type stockRow struct {
	Company             string `parquet:"company"`
	Plant               string `parquet:"plant"`
	Material            string `parquet:"material"`
	MaterialDescription string `parquet:"material_description"`
	MaterialGroup       string `parquet:"material_group"`
	ChangedOn           int32  `parquet:"changed_on,date"`
	AmountMinor         *int64 `parquet:"amount_minor,optional"`
	QuantityMinor       *int64 `parquet:"quantity_minor,optional"`
	Currency            string `parquet:"currency,optional"`
	Unit                string `parquet:"unit,optional"`
	Exponent            int32  `parquet:"exponent"`
}

// stock renders a run's dataset as "company plant material description
// group changed measure kind exponent", in file order.
func (e env) stock(t *testing.T, key, dataset string) []string {
	t.Helper()
	var out []string
	for _, r := range read[stockRow](t, e, e.manifest(t, key), dataset) {
		measure := r.AmountMinor
		if measure == nil {
			measure = r.QuantityMinor
		}
		out = append(out, fmt.Sprintf("%s %s %s %s %s %s %d %s %d", r.Company, r.Plant, r.Material, r.MaterialDescription, r.MaterialGroup,
			time.Unix(int64(r.ChangedOn)*86400, 0).UTC().Format(time.DateOnly), *measure, r.Currency+r.Unit, r.Exponent))
	}
	return out
}

// TestStock: every valuation is extracted into stock_values, its stock's
// value in the company's currency, and stock_quantities, its quantity in
// millionths of the material's base unit, both named by company, plant
// code, material number, description and group and dated the UTC day the
// valuation last changed; a material regrouped is under its group at the
// next run (ADR-0044 As built, inventory metrics).
func TestStock(t *testing.T) {
	pool := pgtest.Pool(t)
	srv := blobstoretest.New(t)
	e := env{Env: fixture.NewWith(t, nil, fixture.Inventory, fixture.InventoryPermissions...), server: srv,
		x: extract.Extractor{Replica: pool.Begin, Primary: pool.Begin, Role: "erp_app", WorkerRole: "erp_worker", Store: srv.Store(),
			Cash: app.NewAnalyticsCash(app.Config{Pool: pool, Consistent: pool, AppRole: "erp_app"})}}
	// Company 1000's postings are translated to the group's EUR.
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), 'average', 'USD', 'EUR', '2025-01-01', 0.9, 'ECB', $2)`, e.Tenant.ID, e.Tenant.Human.ID)
	de, deStore := e.Plant(t, e.DE, "P1")
	us, usStore := e.Plant(t, e.US, "P1")
	bracket, bracketNo := e.Stock(t, e.DE, de, deStore, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "4"})
	_, steelNo := e.Stock(t, e.DE, de, deStore, fixture.StockItem{Description: "Steel", Unit: "KG", Group: "STEEL", Control: "standard",
		Price: "0.10", Currency: "EUR", Quantity: "1.234567"})
	_, boltNo := e.Stock(t, e.US, us, usStore, fixture.StockItem{Description: "Bolt", Unit: "EA", Group: "FASTENERS", Control: "standard",
		Price: "1.00", Currency: "USD", Quantity: "3"})
	day := time.Now().UTC().Format(time.DateOnly)
	res := e.run(t)
	values := []string{"2000 P1 " + bracketNo + " Bracket BRACKETS " + day + " 1000 EUR 2", "2000 P1 " + steelNo + " Steel STEEL " + day + " 12 EUR 2",
		"1000 P1 " + boltNo + " Bolt FASTENERS " + day + " 300 USD 2"}
	quantities := []string{"2000 P1 " + bracketNo + " Bracket BRACKETS " + day + " 4000000 EA 6", "2000 P1 " + steelNo + " Steel STEEL " + day + " 1234567 KG 6",
		"1000 P1 " + boltNo + " Bolt FASTENERS " + day + " 3000000 EA 6"}
	if got := e.stock(t, res.ManifestKey, "stock_values"); !sameSet(got, values) {
		t.Errorf("stock values:\n got %q\nwant %q", got, values)
	}
	if got := e.stock(t, res.ManifestKey, "stock_quantities"); !sameSet(got, quantities) {
		t.Errorf("stock quantities:\n got %q\nwant %q", got, quantities)
	}
	t.Run("regrouped", func(t *testing.T) {
		pgtest.Exec(t, `UPDATE materials.material SET material_group = 'PARTS', version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, bracket)
		res := e.run(t)
		got := e.stock(t, res.ManifestKey, "stock_values")
		if !slices.Contains(got, "2000 P1 "+bracketNo+" Bracket PARTS "+day+" 1000 EUR 2") {
			t.Errorf("stock values: got %q, want the bracket under PARTS", got)
		}
	})
}

// sameSet reports whether a and b hold the same lines, in any order: the
// valuations of one day are in the order of their ids.
func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}
