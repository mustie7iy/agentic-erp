package extract_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestOpenOrdersOfACancelledDelivery (batch 109S: S2b7 × batch 106F's
// open orders): Northwind's confirmed order of 4 BOLT, due on 10 March
// 2026, before the company's date, is open at 8.00 EUR and in the order
// backlog (past due). A delivery taking the 4 BOLT (in_delivery_quantity
// 4) leaves it so, as nothing is issued; once the delivery is cancelled,
// which gives the 4 back to the order (in_delivery_quantity 0, S2b7), it
// is open and in the backlog at the same value: the open orders read what
// is delivered, never what is in delivery, so a cancellation changes
// neither the open value nor the backlog.
func TestOpenOrdersOfACancelledDelivery(t *testing.T) {
	e := setupWith(t, func(doc *config.Config) { doc.Company("2000").TimeZone = "Asia/Dubai" })
	customer := e.Customer(t, "BP90000009", "Northwind")
	bolt := e.SalesOrder(t, e.DE, customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Key: "BOLT", Net: 800, Quantity: "4", Delivered: "0"})
	names := map[uuid.UUID]string{bolt: "bolt"}
	want := []string{"bolt/1 2000 2026-03-10 past due true BP90000009 Northwind BOLT 800 EUR e2"}
	for _, c := range []struct{ name, inDelivery string }{
		{"no delivery", "0"},
		{"a delivery holds it", "4"},
		{"the delivery cancelled", "0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// What a delivery's assignments add up to, as sales keeps it.
			pgtest.Unguarded(t, `UPDATE sales.sales_order_item SET in_delivery_quantity = $3 WHERE tenant_id = $1 AND sales_order_id = $2`,
				e.Tenant.ID, bolt, c.inDelivery)
			if rows, _ := openRows(t, e, e.manifest(t, e.run(t).ManifestKey), names); !slices.Equal(rows, want) {
				t.Errorf("open orders:\n got %q\nwant %q", rows, want)
			}
		})
	}
}
