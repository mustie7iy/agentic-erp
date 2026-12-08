package endpoint_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// TestStockAsAt: the stock as at the end of a key date is what the
// material documents posted on or before it moved, read through the API
// as the caller; as at the day before the first one there is none; a day
// after the company's date today, or UTC's over several companies, is
// refused, and today is read with the caller's own reads (ADR-0044 As
// built V549).
func TestStockAsAt(t *testing.T) {
	asAt := append([]string{"tenancy.org.read", "analytics.query.run", "inventory.stock.read"}, fixture.InventoryPermissions...)
	e := fixture.NewWith(t, nil, fixture.Inventory, asAt...)
	plant, store := e.Plant(t, e.DE, "P1")
	_, number := e.Stock(t, e.DE, plant, store, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "4"})
	today, _ := e.Must(200, "GET", "/v1/legal-entities/"+e.DE.String()+"/today", "", "")
	day, err := time.Parse(time.DateOnly, today["date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	query := func(key string) string {
		return fmt.Sprintf(`{"measures": ["stock_quantity_as_at", "stock_value_as_at"], "by": ["material"], "companies": ["2000"], "key_date": %q}`, key)
	}
	for name, c := range map[string]struct{ key, want string }{
		"today":          {day.Format(time.DateOnly), "[[" + number + " <nil> 4.000000 <nil> 10.00 EUR]]"},
		"the day before": {day.AddDate(0, 0, -1).Format(time.DateOnly), "[]"},
	} {
		t.Run(name, func(t *testing.T) {
			res, _ := e.Must(200, "POST", "/v1/analytics-queries", query(c.key), "")
			if got := fmt.Sprint(rows(res)); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	tomorrow := day.AddDate(0, 0, 1).Format(time.DateOnly)
	e.Problem(422, "analytics.invalid_query", "POST", "/v1/analytics-queries", query(tomorrow), "")
	every := fmt.Sprintf(`{"measures": ["stock_value_as_at"], "key_date": %q}`, time.Now().UTC().AddDate(0, 0, 2).Format(time.DateOnly))
	e.Problem(422, "analytics.invalid_query", "POST", "/v1/analytics-queries", every, "")
	e.Problem(422, "analytics.invalid_query", "POST", "/v1/analytics-queries", `{"measures": ["revenue"], "key_date": "2026-03-01"}`, "")
	// Turnover and coverage without a key date look back from the
	// company's today (V553): the opening stock entered today is the
	// period's closing stock, nothing before it, an average of 5.00;
	// nothing issued, a turnover of 0 and no range of coverage.
	turnover := `{"measures": ["average_stock_value", "stock_turnover", "range_of_coverage"], "by": ["material"], "companies": ["2000"], "lookback_days": 30}`
	res, _ := e.Must(200, "POST", "/v1/analytics-queries", turnover, "")
	if got, want := fmt.Sprint(rows(res)), "[["+number+" <nil> 5.00 EUR 0.00 <nil> <nil> <nil>]]"; got != want {
		t.Errorf("turnover to today: got %s, want %s", got, want)
	}
	e.Problem(422, "analytics.invalid_query", "POST", "/v1/analytics-queries", `{"measures": ["stock_value_as_at"], "lookback_days": 30}`, "")
	t.Run("without tenancy.org.read", func(t *testing.T) {
		other := fixture.NewWith(t, nil, fixture.Inventory, "analytics.query.run", "inventory.stock.read", "materials.material.read", "inventory.valuation.read")
		other.Problem(403, "identity.permission_missing", "POST", "/v1/analytics-queries", query(tomorrow), "")
	})
}
