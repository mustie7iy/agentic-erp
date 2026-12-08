package store_test

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/nfr"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// stockVolume is a tenant whose company 2000 keeps 20 materials in plant
// P1, moved by 100,000 material documents over 700 days from 1 January
// 2025 (fixture.StockVolume), extracted into its store.
func stockVolume(t *testing.T) parity {
	t.Helper()
	p := parity{Env: fixture.NewWith(t, nil, fixture.Inventory, parityPerms...)}
	plant, location := p.Plant(t, p.DE, "P1")
	var materials []string
	for i := range 20 {
		id, _ := p.Stock(t, p.DE, plant, location, fixture.StockItem{Description: fmt.Sprint("Part ", i), Unit: "EA", Group: fmt.Sprint("G", i%4),
			Control: "moving_average", Price: "2.50", Currency: "EUR", Quantity: "1"})
		materials = append(materials, id)
	}
	p.StockVolume(t, p.DE, plant, location, materials, 100000)
	p.extract(t)
	return p
}

// measure runs the queries in turn, 20 runs in all, each answered from the
// store with its rows, and fails a p95 beyond the budget of a report read,
// 3 s (scaled by ERP_BUDGET_SCALE).
func (p parity) measure(t *testing.T, what string, queries map[string]int) {
	t.Helper()
	api := apitest.NewWith(t, func(c *app.Config) { c.Analytics = direct{p.r} })
	c := apitest.Client{T: t, API: api, Tenant: p.Tenant, As: p.Tenant.Human}
	order := slices.Sorted(maps.Keys(queries))
	var times []time.Duration
	for i := range 20 {
		q := order[i%len(order)]
		start := time.Now()
		got, _ := c.Must(200, "POST", "/v1/analytics-queries", q, "")
		times = append(times, time.Since(start))
		if got["source"] != "store" {
			t.Fatalf("query %d's source: got %v, want store", i, got["source"])
		}
		if n := len(got["rows"].([]any)); n != queries[q] {
			t.Fatalf("query %d's rows: got %d, want %d", i, n, queries[q])
		}
	}
	slices.Sort(times)
	p95 := times[len(times)*95/100]
	t.Logf("%s: median %v, p95 %v", what, times[len(times)/2], p95)
	if budget := nfr.Budget(3 * time.Second); p95 > budget {
		t.Fatalf("%s p95 %v exceeds the %v budget (3 s scaled by ERP_BUDGET_SCALE)", what, p95, budget)
	}
}

// TestStockAsAtBudget measures POST /v1/analytics-queries for the stock as
// at a key date (V549, ADR-0044 As built V549) against the week 3 budget
// of a report read, p95 3 s, over 100,000 material documents of 20
// materials: by material as at a day and now, and by material group and
// plant as at another day. The answer is the analytical store's, which
// answers a tenant of that size (ADR-0044, Context).
func TestStockAsAtBudget(t *testing.T) {
	nfr.Measure(t)
	p := stockVolume(t)
	measures := `"measures": ["stock_quantity_as_at", "stock_value_as_at"], "companies": ["2000"]`
	p.measure(t, "stock as at a day over 100,000 material documents", map[string]int{
		`{` + measures + `, "by": ["material"], "key_date": "2025-06-30"}`:                20,
		`{` + measures + `, "by": ["material"]}`:                                          20,
		`{` + measures + `, "by": ["material_group", "plant"], "key_date": "2026-01-31"}`: 4,
	})
	// What the documents moved: 50,000 receipts of 2 at 5.00 and 50,000
	// issues of 1 at 2.50, besides each material's opening 1 at 2.50.
	c := apitest.Client{T: t, API: apitest.NewWith(t, func(c *app.Config) { c.Analytics = direct{p.r} }), Tenant: p.Tenant, As: p.Tenant.Human}
	total, _ := c.Must(200, "POST", "/v1/analytics-queries", `{`+measures+`}`, "")
	if got := fmt.Sprint(total["rows"]); got != "[[map[unit:EA value:50020.000000] map[currency:EUR value:125050.00]]]" {
		t.Fatalf("totals: got %s, want 50,020 EA worth 125,050.00 EUR", got)
	}
}

// TestGoodsMovementsBudget measures POST /v1/analytics-queries for the
// receipts, issues and consumption by period (V552, ADR-0044 As built
// V552) against the same budget over the same 100,000 material documents:
// by month of a year, by material over a year, and by plant and movement
// type over all of them.
func TestGoodsMovementsBudget(t *testing.T) {
	nfr.Measure(t)
	p := stockVolume(t)
	values := `"measures": ["goods_receipt_value", "goods_issue_value", "consumption_value"], "companies": ["2000"]`
	quantities := `"measures": ["goods_receipt_quantity", "goods_issue_quantity", "consumption_quantity"], "companies": ["2000"]`
	in2025 := `"where": [{"dim": "fiscal_year", "op": "in", "values": ["2025"]}]`
	p.measure(t, "receipts, issues and consumption over 100,000 material documents", map[string]int{
		`{` + values + `, "by": ["fiscal_month"], ` + in2025 + `}`:         12,
		`{` + quantities + `, "by": ["material", "unit"], ` + in2025 + `}`: 20,
		`{` + values + `, "by": ["plant", "movement_type"]}`:               3,
	})
	// 50,000 receipts of 2 and 50,000 issues to a cost center of 1, and
	// each material's initial entry of 1.
	c := apitest.Client{T: t, API: apitest.NewWith(t, func(c *app.Config) { c.Analytics = direct{p.r} }), Tenant: p.Tenant, As: p.Tenant.Human}
	total, _ := c.Must(200, "POST", "/v1/analytics-queries", `{`+quantities+`, "by": ["unit"]}`, "")
	if got := fmt.Sprint(total["rows"]); got != "[[map[value:EA] map[unit:EA value:100020.000000] map[unit:EA value:50000.000000] map[unit:EA value:50000.000000]]]" {
		t.Fatalf("totals: got %s, want 100,020 EA received, 50,000 issued and consumed", got)
	}
}

// TestStockPlacesBudget measures POST /v1/analytics-queries for the stock
// by storage location, batch and stock type and the stock in transit
// (V550, ADR-0044 As built V550) against the same budget over the same
// 100,000 material documents: by material, storage location and stock
// type now, by storage location, batch and stock type as at a day, and
// what is in transit to the plant (none: the documents move none).
func TestStockPlacesBudget(t *testing.T) {
	nfr.Measure(t)
	p := stockVolume(t)
	quantity := `"measures": ["stock_quantity_as_at"], "companies": ["2000"]`
	p.measure(t, "stock by storage location, batch and stock type over 100,000 material documents", map[string]int{
		`{` + quantity + `, "by": ["material", "storage_location", "stock_type"]}`:                        20,
		`{` + quantity + `, "by": ["storage_location", "batch", "stock_type"], "key_date": "2025-06-30"}`: 1,
		`{"measures": ["stock_in_transit_quantity"], "companies": ["2000"], "by": ["plant", "material"]}`: 0,
	})
	// Every document's line at the plant's one location, unrestricted:
	// 50,000 receipts of 2, 50,000 issues of 1 and each material's
	// opening 1.
	c := apitest.Client{T: t, API: apitest.NewWith(t, func(c *app.Config) { c.Analytics = direct{p.r} }), Tenant: p.Tenant, As: p.Tenant.Human}
	total, _ := c.Must(200, "POST", "/v1/analytics-queries", `{`+quantity+`, "by": ["storage_location", "stock_type"]}`, "")
	if got := fmt.Sprint(total["rows"]); got != "[[map[value:P1S] map[value:unrestricted] map[unit:EA value:50020.000000]]]" {
		t.Fatalf("totals: got %s, want 50,020 EA unrestricted at P1S", got)
	}
}

// TestStockTurnoverBudget measures POST /v1/analytics-queries for the
// stock turnover and range of coverage (V553, ADR-0044 As built V553)
// against the same budget over the same 100,000 material documents: by
// material over 2025, by material group and plant over a quarter, and the
// plant's coverage over 30 days.
func TestStockTurnoverBudget(t *testing.T) {
	nfr.Measure(t)
	p := stockVolume(t)
	in := `"companies": ["2000"]`
	p.measure(t, "stock turnover and range of coverage over 100,000 material documents", map[string]int{
		`{"measures": ["stock_turnover", "range_of_coverage"], ` + in + `, "by": ["material"], "key_date": "2025-12-31"}`:                20,
		`{"measures": ["stock_turnover"], ` + in + `, "by": ["material_group", "plant"], "key_date": "2026-06-30", "lookback_days": 90}`: 4,
		`{"measures": ["range_of_coverage"], ` + in + `, "by": ["plant"], "key_date": "2025-03-31", "lookback_days": 30}`:                1,
	})
	// Over 2025: 26,026 receipts of 2 at 5.00 and 26,168 issues of 1 at
	// 2.50, nothing before it (the materials' openings are entered on the
	// run's day): 65,420.00 issued over an average of half of 64,710.00,
	// 2.0219... times; 25,884 pieces left at 26,168 issued in 365 days,
	// 361.0387... days.
	c := apitest.Client{T: t, API: apitest.NewWith(t, func(c *app.Config) { c.Analytics = direct{p.r} }), Tenant: p.Tenant, As: p.Tenant.Human}
	total, _ := c.Must(200, "POST", "/v1/analytics-queries", `{"measures": ["stock_turnover", "range_of_coverage"], `+in+`, "by": ["plant"], "key_date": "2025-12-31"}`, "")
	if got := fmt.Sprint(total["rows"]); got != "[[map[value:P1] map[value:2.02] map[value:361.04]]]" {
		t.Fatalf("totals: got %s, want a turnover of 2.02 and 361.04 days", got)
	}
}
