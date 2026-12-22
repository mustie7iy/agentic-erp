package sales_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// setupBlocking is setup with two delivery blocks (V259).
func setupBlocking(t *testing.T) env {
	t.Helper()
	return setupWith(t, func(doc *config.Config) {
		outputCodes(doc)
		doc.Sales.DeliveryBlocks = []config.DeliveryBlock{{Code: "PREPAY", Description: "Awaiting prepayment"}, {Code: "WAIT", Description: "Customer asked to wait"}}
	})
}

// blocking is the JSON of a change of the order's delivery block alone:
// a code, or null for none.
func blocking(code string) string {
	if code == "" {
		return `{"reason": "Prepayment received", "delivery_block_code": null}`
	}
	return fmt.Sprintf(`{"reason": "Hold the goods", "delivery_block_code": %q}`, code)
}

// TestOrderDeliveryBlocked: an order created with a configured delivery
// block reads it back with its description, is confirmed as without one
// and takes no delivery while it stands; a change removes it, kept with
// the block before and after, and the order is delivered; a change sets
// another, and the order takes no delivery again. Each change is
// audited and published with the block after it; the list finds the
// blocked orders and the others (V259 acceptance).
func TestOrderDeliveryBlocked(t *testing.T) {
	e := setupBlocking(t)
	got, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, `, "delivery_block_code": "PREPAY"`, e.item(line{quantity: "5"})), "")
	id := got["id"].(string)
	fields(t, got, map[string]any{"delivery_block_code": "PREPAY", "delivery_block": "Awaiting prepayment"})
	open := e.ordered(t)
	confirmed, _ := e.Must(200, "POST", "/v1/sales-orders/"+id+":confirm", "", `"1"`)
	fields(t, confirmed, map[string]any{"status": "confirmed", "credit_block": "none", "delivery_block_code": "PREPAY"})
	today := got["order_date"].(string)
	m := e.Problem(409, "sales.order_delivery_blocked", "POST", deliveries(id), delivered(today, "1 2 EA"), "")
	if detail, _ := m["detail"].(string); detail == "" {
		t.Errorf("the refusal's detail: got %v, want the block named", m["detail"])
	}
	for filter, want := range map[string]string{"true": id, "false": open} {
		page, _ := e.Must(200, "GET", "/v1/sales-orders?delivery_blocked="+filter, "", "")
		if found := items(t, page); len(found) != 1 || found[0]["id"] != want {
			t.Errorf("delivery_blocked=%s: got %v, want the order %s alone", filter, found, want)
		}
	}
	released, _ := e.Must(200, "POST", changing(id), blocking(""), e.version(t, id))
	if _, ok := released["delivery_block_code"]; ok || released["changes"] != float64(1) {
		t.Errorf("released: got block %v after %v changes, want none after 1", released["delivery_block_code"], released["changes"])
	}
	e.Must(201, "POST", deliveries(id), delivered(today, "1 2 EA"), "")
	again, _ := e.Must(200, "POST", changing(id), blocking("WAIT"), e.version(t, id))
	fields(t, again, map[string]any{"delivery_block_code": "WAIT", "delivery_block": "Customer asked to wait", "changes": float64(2)})
	e.Problem(409, "sales.order_delivery_blocked", "POST", deliveries(id), delivered(today, "1 1 EA"), "")
	if q := e.quantities(t, id, "delivered_quantity"); q != "2 EA" {
		t.Errorf("delivered: got %s, want 2 EA, the delivery made while unblocked", q)
	}
	page, _ := e.Must(200, "GET", "/v1/sales-orders/"+id+"/changes", "", "")
	changes := items(t, page)
	fields(t, changes[0], map[string]any{"delivery_block_changed": true, "delivery_block_code_before": "PREPAY", "delivery_block_before": "Awaiting prepayment",
		"reason": "Prepayment received"})
	fields(t, changes[1], map[string]any{"delivery_block_changed": true, "delivery_block_code_after": "WAIT", "delivery_block_after": "Customer asked to wait"})
	for _, absent := range []string{"delivery_block_code_after", "delivery_block_after"} {
		if v, ok := changes[0][absent]; ok {
			t.Errorf("the release's %s: got %v, want none", absent, v)
		}
	}
	for _, absent := range []string{"delivery_block_code_before", "delivery_block_before"} {
		if v, ok := changes[1][absent]; ok {
			t.Errorf("the second block's %s: got %v, want none", absent, v)
		}
	}
	events := e.events(t, "sales_order_changed", "sales_order_id", id)
	var after []any
	for _, ev := range events {
		after = append(after, ev["delivery_block_code"])
	}
	if want := []any{"PREPAY", "PREPAY", nil, "WAIT"}; fmt.Sprint(after) != fmt.Sprint(want) {
		t.Errorf("the events' delivery blocks: got %v, want %v (created, confirmed, released, blocked again)", after, want)
	}
	var before any
	pgtest.Scan(t, `SELECT detail->'delivery_block_code_before' FROM audit.audit_event WHERE tenant_id = $1 AND action = 'sales.sales_order.change'
		AND object_id = $2 ORDER BY seq LIMIT 1`, []any{e.Tenant.ID, id}, &before)
	if before != "PREPAY" {
		t.Errorf("the release's audit record: got delivery_block_code_before %v, want PREPAY", before)
	}
}

// TestOrderDeliveryBlockKept: a change of something else keeps the block
// and names none; the block an order already has, or none on an order
// without one, changes nothing (422 sales.nothing_changed); a code not
// configured is refused on creation and on a change naming the field,
// and leaves the order as it was (V259).
func TestOrderDeliveryBlockKept(t *testing.T) {
	e := setupBlocking(t)
	got, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, `, "delivery_block_code": "PREPAY"`, e.item(line{quantity: "5"})), "")
	id := got["id"].(string)
	plain := e.ordered(t)
	changed, _ := e.Must(200, "POST", changing(id), changeBody("", itemChange("1 6 EA", "")), `"1"`)
	fields(t, changed, map[string]any{"delivery_block_code": "PREPAY", "delivery_block": "Awaiting prepayment"})
	page, _ := e.Must(200, "GET", "/v1/sales-orders/"+id+"/changes", "", "")
	kept := items(t, page)[0]
	fields(t, kept, map[string]any{"delivery_block_changed": false})
	for _, absent := range []string{"delivery_block_code_before", "delivery_block_code_after"} {
		if v, ok := kept[absent]; ok {
			t.Errorf("a change of an item: got %s %v, want none", absent, v)
		}
	}
	e.Problem(422, "sales.nothing_changed", "POST", changing(id), blocking("PREPAY"), `"2"`)
	e.Problem(422, "sales.nothing_changed", "POST", changing(plain), blocking(""), `"1"`)
	for name, call := range map[string]func() map[string]any{
		"created": func() map[string]any {
			return e.Problem(422, "sales.unknown_delivery_block", "POST", "/v1/sales-orders", e.direct(e.customer, `, "delivery_block_code": "LATE"`,
				e.item(line{})), "")
		},
		"changed": func() map[string]any {
			return e.Problem(422, "sales.unknown_delivery_block", "POST", changing(plain), blocking("LATE"), `"1"`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			if f := field(call()); f != "delivery_block_code" {
				t.Errorf("the field: got %v, want delivery_block_code", f)
			}
		})
	}
	if v := e.version(t, plain); v != `"1"` {
		t.Errorf("the order refused a block: got version %s, want \"1\", unchanged", v)
	}
}

// TestDeliveryBlockFailures: the block's reading of the configuration and
// its writes fail as the request does (V259).
func TestDeliveryBlockFailures(t *testing.T) {
	e := setupBlocking(t)
	h := endpoints(t, time.Now())
	blocked, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, `, "delivery_block_code": "PREPAY"`, e.item(line{})), "")
	order := uuid.MustParse(blocked["id"].(string))
	calls := map[string]func(ctx context.Context) error{
		"create an order with a block": func(ctx context.Context) error {
			_, err := h.CreateSalesOrder(ctx, &gen.SalesOrderCreate{LegalEntityID: gen.NewOptUUID(e.DE), CustomerID: gen.NewOptUUID(e.customer),
				Currency: gen.NewOptString("EUR"), DeliveryBlockCode: gen.NewOptString("WAIT"), Items: []gen.SalesItemCreate{{Description: gen.NewOptString("Freight"),
					Quantity: gen.Quantity{Value: "1", Unit: "EA"}, UnitPrice: gen.NewOptMoney(gen.Money{Amount: "5.00", Currency: "EUR"}), AccountID: e.revenue}}},
				gen.CreateSalesOrderParams{})
			return err
		},
		"replace the block": func(ctx context.Context) error {
			_, err := h.ChangeSalesOrder(ctx, &gen.SalesOrderChangeRequest{DeliveryBlockCode: gen.NewOptNilString("WAIT")},
				gen.ChangeSalesOrderParams{ID: order, IfMatch: `"1"`})
			return err
		},
		"list the blocked orders": func(ctx context.Context) error {
			_, err := h.ListSalesOrders(ctx, gen.ListSalesOrdersParams{DeliveryBlocked: gen.NewOptBool(true)})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}
