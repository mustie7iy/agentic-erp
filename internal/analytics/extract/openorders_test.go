package extract_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/analytics/extract"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// openOrderRow is what a reader sees of an open_orders file.
type openOrderRow struct {
	OrderID      uuid.UUID `parquet:"order_id,uuid"`
	ItemNo       int32     `parquet:"item_no"`
	Company      string    `parquet:"company"`
	DueDate      int32     `parquet:"due_date,date"`
	PastDue      bool      `parquet:"past_due"`
	Customer     string    `parquet:"customer"`
	CustomerName string    `parquet:"customer_name"`
	ItemKey      *string   `parquet:"item_key,optional"`
	AmountMinor  int64     `parquet:"amount_minor"`
	Currency     string    `parquet:"currency"`
	Exponent     int32     `parquet:"exponent"`
}

// openRows are the manifest's open orders in file order, each with its
// order by name, and the months of its files.
func openRows(t *testing.T, e env, m extract.Manifest, names map[uuid.UUID]string) (rows, months []string) {
	t.Helper()
	for _, r := range read[openOrderRow](t, e, m, "open_orders") {
		key := "-"
		if r.ItemKey != nil {
			key = *r.ItemKey
		}
		rows = append(rows, fmt.Sprintf("%s/%d %s %s past due %v %s %s %s %d %s e%d", names[r.OrderID], r.ItemNo, r.Company,
			time.Unix(int64(r.DueDate)*86400, 0).UTC().Format(time.DateOnly), r.PastDue, r.Customer, r.CustomerName, key, r.AmountMinor, r.Currency, r.Exponent))
	}
	for _, f := range m.Datasets["open_orders"].Files {
		_, month, _ := strings.Cut(f.Key, "/open_orders/month=")
		months = append(months, month[:7])
	}
	return rows, months
}

// TestOpenOrders: what is not yet delivered of the items of confirmed
// sales orders is the open orders, one file per month of the day each is
// due (the item's own requested delivery date, V253: the later order's
// hinges, else the order's, else the order date), valued as
// billing values the part delivered: 30.00 less a third is 20.00, 100 yen
// less a third 67. An item delivered in full and a draft order have no
// row; a day before the company's date is past due, one in 2099 is not
// (ADR-0044 As built, open orders). A delivery of the rest takes the item
// out at the next run; a customer whose personal data is blocked is named
// as /v1/business-partners names it, in the open orders and the sales
// lines alike.
func TestOpenOrders(t *testing.T) {
	e := setupWith(t, func(doc *config.Config) { doc.Company("2000").TimeZone = "Asia/Dubai" })
	customer := e.Customer(t, "BP90000008", "Northwind")
	bracket := e.SalesOrder(t, e.DE, customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Key: "BRACKET", Net: 3000, Quantity: "3", Delivered: "1"},
		fixture.SalesItem{Net: 1250, Quantity: "2.5"})
	later := e.SalesOrderDue(t, e.DE, customer, "EUR", "2026-03-11", "2099-06-15", "confirmed", fixture.SalesItem{Key: "BOLT", Net: 800, Quantity: "4", Delivered: "0"},
		fixture.SalesItem{Key: "HINGE", Net: 400, Quantity: "2", Delivered: "0", Requested: "2026-03-11"})
	yen := e.SalesOrder(t, e.DE, customer, "JPY", "2026-03-12", "confirmed", fixture.SalesItem{Key: "BOLT", Net: 100, Quantity: "3", Delivered: "1"})
	draft := e.SalesOrder(t, e.DE, customer, "EUR", "2026-03-13", "draft", fixture.SalesItem{Key: "DRAFT", Net: 999, Quantity: "1", Delivered: "0"})
	names := map[uuid.UUID]string{bracket: "bracket", later: "later", yen: "yen", draft: "draft"}
	rows, months := openRows(t, e, e.manifest(t, e.run(t).ManifestKey), names)
	want := []string{
		"bracket/1 2000 2026-03-10 past due true BP90000008 Northwind BRACKET 2000 EUR e2",
		"later/2 2000 2026-03-11 past due true BP90000008 Northwind HINGE 400 EUR e2",
		"yen/1 2000 2026-03-12 past due true BP90000008 Northwind BOLT 67 JPY e0",
		"later/1 2000 2099-06-15 past due false BP90000008 Northwind BOLT 800 EUR e2",
	}
	if !slices.Equal(rows, want) {
		t.Errorf("open orders:\n got %q\nwant %q", rows, want)
	}
	if !slices.Equal(months, []string{"2026-03", "2099-06"}) {
		t.Errorf("files: got months %v, want one for March 2026 and one for June 2099", months)
	}

	t.Run("delivered in full", func(t *testing.T) {
		pgtest.Exec(t, `UPDATE sales.sales_order_item SET delivered_quantity = quantity WHERE tenant_id = $1 AND sales_order_id = $2`, e.Tenant.ID, yen)
		rows, _ := openRows(t, e, e.manifest(t, e.run(t).ManifestKey), names)
		if want := []string{want[0], want[1], want[3]}; !slices.Equal(rows, want) {
			t.Errorf("open orders:\n got %q\nwant %q", rows, want)
		}
	})
	t.Run("a customer's personal data blocked", func(t *testing.T) {
		e.SalesOrder(t, e.DE, customer, "EUR", "2026-03-14", "confirmed", fixture.SalesItem{Key: "LINE", Net: 500})
		pgtest.Exec(t, `UPDATE partner.business_partner SET status = 'blocked', personal_data_blocked_at = now(), version = version + 1 WHERE id = $1`, customer)
		m := e.manifest(t, e.run(t).ManifestKey)
		rows, _ := openRows(t, e, m, names)
		sales, _ := salesRows(t, e, m, names)
		// The bracket and the later bolts and hinges are open; the four
		// confirmed orders' six items are sales lines: every row is still
		// there, masked.
		if len(rows) != 3 || len(sales) != 6 {
			t.Fatalf("rows: got %d open and %d sales lines, want 3 and 6: %q %q", len(rows), len(sales), rows, sales)
		}
		for _, r := range append(rows, sales...) {
			if !strings.Contains(r, " BP90000008 [blocked] ") {
				t.Errorf("row %q: want the customer's name masked", r)
			}
		}
	})
}

// TestOpenOrdersRefused: an open order of a tenant whose company's date
// cannot be told fails the run rather than be judged past due on UTC's
// date: without an active configuration, as getLegalEntityToday refuses
// it, or with a time zone the binary cannot load. Without an open order
// the configuration is not needed.
func TestOpenOrdersRefused(t *testing.T) {
	e := setup(t)
	customer := e.Customer(t, "BP90000009", "Northwind")
	pgtest.Exec(t, `INSERT INTO config.config_version (tenant_id, id, number, document, hash, source, activated_by)
		SELECT tenant_id, gen_random_uuid(), number + 1, jsonb_set(document, '{companies}', (SELECT jsonb_agg(c || '{"time_zone": "Mars/Olympus"}') FROM jsonb_array_elements(document->'companies') c)), hash, 'bootstrap', activated_by
		FROM config.config_version WHERE tenant_id = $1 AND number = (SELECT number FROM config.active_version WHERE tenant_id = $1)`, e.Tenant.ID)
	pgtest.Exec(t, `UPDATE config.active_version SET number = number + 1, version = version + 1 WHERE tenant_id = $1`, e.Tenant.ID)
	e.run(t) // no open order
	order := e.SalesOrder(t, e.DE, customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Net: 3000, Quantity: "3", Delivered: "1"})
	_, err := e.x.Run(t.Context(), e.Tenant.ID)
	pgtest.CheckErr(t, err, "open order "+order.String()+" item 1: company 2000: time zone \"Mars/Olympus\"")
	pgtest.Exec(t, `DELETE FROM config.active_version WHERE tenant_id = $1`, e.Tenant.ID)
	_, err = e.x.Run(t.Context(), e.Tenant.ID)
	pgtest.CheckErr(t, err, "open order "+order.String()+" item 1: the tenant has no active configuration")
}
