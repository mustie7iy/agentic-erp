package store_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/nfr"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestOpenOrdersBudget measures POST /v1/analytics-queries for the open
// order value and the order backlog (T91c, ADR-0044 As built, open
// orders) against the week 3 budget of a report read, p95 3 s, at the
// volume TestSalesMetricsBudget measures the sales metrics at: a year of
// 50,000 confirmed orders of 2,000 customers, each with its second item
// not delivered, so 50,000 open items past due, by month due and by
// customer and item key for one month. The answer is the analytical
// store's, which is what answers a tenant of that size (ADR-0044,
// Context).
func TestOpenOrdersBudget(t *testing.T) {
	nfr.Measure(t)
	p := parity{Env: fixture.NewWith(t, nil, nil, parityPerms...)}
	p.SalesVolume(t, p.DE, 2000, 50000)
	// Each order's second item, 2.00, is not delivered (nor billed), and
	// the orders are a year earlier, all of 2025, so every item is past due
	// whatever the host's date: the rows are changed in bulk without the
	// tables' triggers.
	admin := pgtest.Admin(t)
	for _, sql := range []string{`SET session_replication_role = replica`,
		`UPDATE sales.sales_order_item SET delivered_quantity = 0, billed_quantity = 0 WHERE tenant_id = '` + p.Tenant.ID.String() + `' AND item_no = 2`,
		`UPDATE sales.sales_order SET order_date = order_date - 365 WHERE tenant_id = '` + p.Tenant.ID.String() + `'`,
		`RESET session_replication_role`} {
		if _, err := admin.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	p.extract(t)
	api := apitest.NewWith(t, func(c *app.Config) { c.Analytics = direct{p.r} })
	c := apitest.Client{T: t, API: api, Tenant: p.Tenant, As: p.Tenant.Human}
	measures := `"measures": ["open_order_value", "order_backlog"], "companies": ["2000"]`
	byMonth := `{` + measures + `, "by": ["fiscal_year", "fiscal_month"], "order_by": "fiscal_month"}`
	byCustomer := `{` + measures + `, "by": ["customer", "customer_name", "item_key"], "where": [{"dim": "fiscal_year", "op": "in", "values": ["2025"]},
		{"dim": "fiscal_month", "op": "in", "values": ["6"]}], "order_by": "open_order_value", "desc": true, "limit": 100}`
	var times []time.Duration
	for i := range 20 {
		q, rows := byMonth, 12
		if i%2 == 1 {
			q, rows = byCustomer, 100
		}
		start := time.Now()
		got, _ := c.Must(200, "POST", "/v1/analytics-queries", q, "")
		times = append(times, time.Since(start))
		if got["source"] != "store" || len(got["rows"].([]any)) != rows {
			t.Fatalf("query %d: got %d rows from %v, want %d from the store", i, len(got["rows"].([]any)), got["source"], rows)
		}
	}
	// Every open item is in the answer, past due: 50,000 of 2.00 each, due
	// in 2025.
	total, _ := c.Must(200, "POST", "/v1/analytics-queries", `{`+measures+`}`, "")
	if got := fmt.Sprint(total["rows"]); got != "[[map[currency:EUR value:100000.00] map[currency:EUR value:100000.00]]]" {
		t.Fatalf("totals: got %s, want 100000.00 EUR open and past due", got)
	}
	slices.Sort(times)
	p95 := times[len(times)*95/100]
	t.Logf("open order value and backlog over 50,000 open items of 2,000 customers, by month due and by customer and item key: median %v, p95 %v",
		times[len(times)/2], p95)
	if budget := nfr.Budget(3 * time.Second); p95 > budget {
		t.Fatalf("open order metrics p95 %v exceeds the %v budget (3 s scaled by ERP_BUDGET_SCALE)", p95, budget)
	}
}
