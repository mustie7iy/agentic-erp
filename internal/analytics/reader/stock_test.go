package reader

import (
	"context"
	"math/big"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// stockQuantityRow is a stock_quantities row as the extractor writes it.
type stockQuantityRow struct {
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

// TestStockQuantities: a dataset of quantities is summed per unit, as one
// of money is per currency, and filtered and grouped by its unit; a scope
// of one company sees its stock alone; it lists no documents (ADR-0044 As
// built, inventory metrics).
func TestStockQuantities(t *testing.T) {
	e := setup(t)
	row := func(company, plant, material, group, unit string, qty money.Minor) stockQuantityRow {
		return stockQuantityRow{TenantID: e.a, ValuationID: uuid.New(), Company: company, Plant: plant, Material: material, MaterialDescription: material,
			MaterialGroup: group, ChangedOn: day("2026-03-04"), QuantityMinor: qty, Unit: unit, Exponent: 6}
	}
	rows := encode(t, []stockQuantityRow{row("1000", "P1", "MA1", "BRACKETS", "EA", 12_500_000), row("1000", "P1", "MA2", "STEEL", "KG", 1),
		row("2000", "P1", "MA1", "BRACKETS", "EA", 4_000_000)})
	m := e.manifs[e.a]
	m.Datasets["stock_quantities"] = dataset(e.put(part(e.a, "stock_quantities", "2026-03", rows), rows))
	key := e.publish(e.a, m)
	scope := Scope{AllCompanies: true, Datasets: []string{"stock_quantities"}}
	units := func(rows []Row) map[string]money.Minor {
		out := map[string]money.Minor{}
		for _, r := range rows {
			if r.Currency != "" || r.Exponent != 6 {
				t.Errorf("group %v: got currency %q exponent %d, want a unit at 6", r.By, r.Currency, r.Exponent)
			}
			out[strings.Join(append(r.By, r.Unit), "|")] = r.Amount
		}
		return out
	}
	for name, c := range map[string]struct {
		plan  Plan
		scope Scope
		want  map[string]money.Minor
	}{
		"in total, per unit": {Plan{Dataset: "stock_quantities", Aggregate: "sum"}, scope, map[string]money.Minor{"EA": 16_500_000, "KG": 1}},
		"by group and unit": {Plan{Dataset: "stock_quantities", Aggregate: "sum", By: []string{"material_group", "unit"}}, scope,
			map[string]money.Minor{"BRACKETS|EA|EA": 16_500_000, "STEEL|KG|KG": 1}},
		"in kilograms": {Plan{Dataset: "stock_quantities", Aggregate: "sum", By: []string{"material"}, Where: []Filter{{Column: "unit", Op: "in", Values: []string{"KG"}}}},
			scope, map[string]money.Minor{"MA2|KG": 1}},
		"of 2000": {Plan{Dataset: "stock_quantities", Aggregate: "sum", By: []string{"plant"}}, Scope{Companies: []string{"2000"}, Datasets: []string{"stock_quantities"}},
			map[string]money.Minor{"P1|EA": 4_000_000}},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := e.r.Query(context.Background(), Request{TenantID: e.a, ManifestKey: key, Scope: c.scope, Plan: c.plan})
			if err != nil {
				t.Fatal(err)
			}
			if got := units(res.Rows); len(got) != len(c.want) {
				t.Errorf("groups: got %v, want %v", got, c.want)
			} else {
				for k, v := range c.want {
					if got[k] != v {
						t.Errorf("group %s: got %d, want %d", k, got[k], v)
					}
				}
			}
			if res.DataThrough != "2026-03-04" {
				t.Errorf("data through: got %q, want 2026-03-04", res.DataThrough)
			}
		})
	}
	t.Run("no documents", func(t *testing.T) {
		_, err := e.r.Query(context.Background(), Request{TenantID: e.a, ManifestKey: key, Scope: scope,
			Plan: Plan{Dataset: "stock_quantities", Aggregate: "documents", Limit: 10}})
		refusedErr(t, err)
	})
}

// TestScanQuantities: a sum of quantities names its unit and has a
// quantity's six decimals, else it is refused.
func TestScanQuantities(t *testing.T) {
	r := &Reader{Exponents: map[string]int{"EUR": 2}}
	for name, c := range map[string]struct {
		row  Row
		want bool
	}{
		"in a unit":      {Row{Unit: "EA", Exponent: 6}, true},
		"of no unit":     {Row{Exponent: 6}, false},
		"at 2 decimals":  {Row{Unit: "EA", Exponent: 2}, false},
		"in a currency":  {Row{Currency: "EUR", Exponent: 2}, false},
		"money as usual": {Row{Currency: "EUR", Exponent: 2}, true},
	} {
		t.Run(name, func(t *testing.T) {
			row := c.row
			err := r.amount(&row, big.NewInt(5), name != "money as usual")
			if (err == nil) != c.want {
				t.Errorf("got %v, want accepted %v", err, c.want)
			}
		})
	}
	row := Row{Unit: "EA", Exponent: 6}
	if err := r.amount(&row, new(big.Int).Lsh(big.NewInt(1), 64), true); err == nil || !strings.Contains(err.Error(), "the sum in EA is outside int64") {
		t.Errorf("a sum too large: got %v, want it refused naming EA", err)
	}
}

// v549Movement is a stock_movement_quantities row of V549's columns,
// before V552 added the movement's type and kind and V550 where it holds
// its quantity.
type v549Movement struct {
	TenantID            uuid.UUID   `parquet:"tenant_id,uuid"`
	DocumentID          uuid.UUID   `parquet:"document_id,uuid"`
	LineNo              int32       `parquet:"line_no"`
	Company             string      `parquet:"company"`
	Plant               string      `parquet:"plant"`
	Material            string      `parquet:"material"`
	MaterialDescription string      `parquet:"material_description"`
	MaterialGroup       string      `parquet:"material_group"`
	PostingDate         int32       `parquet:"posting_date,date"`
	QuantityMinor       money.Minor `parquet:"quantity_minor"`
	Unit                string      `parquet:"unit"`
	Exponent            int32       `parquet:"exponent"`
}

// TestStockMovementsBeforeTheirColumns (batch 113 S, V549 x V550 x V552):
// the stock's movements are a snapshot every run writes again whole, so
// a manifest's files hold the contract's columns from the first run of a
// release on. Before it, a manifest without the dataset, or one whose
// files lack a column the contract has, refuses the plan, which the store
// then answers from the database, as for the journal's and the centers'
// columns (ADR-0044 As built T56i1, T56i2): the reader never reads a
// missing column as empty, which would put every line at no storage
// location.
func TestStockMovementsBeforeTheirColumns(t *testing.T) {
	e := setup(t)
	scope := Scope{AllCompanies: true, Datasets: []string{"stock_movement_quantities"}}
	byPlace := Plan{Dataset: "stock_movement_quantities", Aggregate: "sum", By: []string{"storage_location"}}
	t.Run("a manifest written before the dataset", func(t *testing.T) {
		_, err := e.r.Query(context.Background(), Request{TenantID: e.a, ManifestKey: e.keys[e.a], Scope: scope, Plan: byPlace})
		refusedErr(t, err)
	})
	t.Run("files of V549's columns", func(t *testing.T) {
		rows := encode(t, []v549Movement{{TenantID: e.a, DocumentID: uuid.New(), LineNo: 1, Company: "1000", Plant: "P1", Material: "MA1",
			MaterialDescription: "MA1", MaterialGroup: "BRACKETS", PostingDate: day("2026-03-04"), QuantityMinor: 5_000_000, Unit: "EA", Exponent: 6}})
		m := e.manifs[e.a]
		m.Datasets["stock_movement_quantities"] = dataset(e.put(part(e.a, "stock_movement_quantities", "2026-03", rows), rows))
		_, err := e.r.Query(context.Background(), Request{TenantID: e.a, ManifestKey: e.publish(e.a, m), Scope: scope, Plan: byPlace})
		if err == nil || !strings.Contains(err.Error(), `"movement_type"`) {
			t.Errorf("query: got %v, want the view not bound for the missing movement_type, so the store answers from the database", err)
		}
	})
}
