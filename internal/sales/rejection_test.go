package sales_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// setupRejecting is setup with two rejection reasons (T78f).
func setupRejecting(t *testing.T) env {
	t.Helper()
	return setupWith(t, func(doc *config.Config) {
		outputCodes(doc)
		doc.Sales.RejectionReasons = []config.RejectionReason{{Code: "PRICE", Description: "Price too high"}, {Code: "LATE", Description: "Delivery too late"}}
	})
}

// rejecting is the JSON of a change rejecting the rest of each item, "item
// number, reason code", led by more fields when extra gives them (each
// followed by a comma).
func rejecting(extra string, items ...string) string {
	parts := make([]string, len(items))
	for i, it := range items {
		f := strings.Split(it, " ")
		parts[i] = fmt.Sprintf(`{"item_no": %s, "reason_code": %q}`, f[0], f[1])
	}
	return fmt.Sprintf(`{%s"rejected_items": [%s]}`, extra, strings.Join(parts, ", "))
}

// TestOrderItemRestRejected: an item delivered in part and billed for
// that part has its rest rejected with a configured reason: it keeps
// what is delivered at the value its billing gave it, the rest, the
// reason and the change are recorded, the order's net value drops by the
// rest's and the order is complete; the customer's credit exposure and
// the liquidity forecast no longer count the rest, nothing more of the
// item is delivered or billed, and it changes no more, nor is it removed
// (T78f acceptance; the removal's refusal, batch 110S).
func TestOrderItemRestRejected(t *testing.T) {
	e := setupRejecting(t)
	id, today := e.confirmed(t, e.item(line{quantity: "10"}), e.item(line{quantity: "3", unit: "KG", price: "5.00"}))
	e.Must(201, "POST", deliveries(id), delivered(today, "1 4 EA", "2 3 KG"), "")
	doc, _ := e.Must(201, "POST", billings, bill(id, ""), "")
	if n := amount(t, doc, "net_amount"); n != "55.00 EUR" {
		t.Fatalf("billed before the rejection: got %s, want 55.00 EUR, 4 × 10.00 and 3 × 5.00", n)
	}
	if x := e.exposed(t, e.customer); !strings.Contains(x, "1 order(s) 115.00 EUR") {
		t.Errorf("exposure before: got %s, want the order's 115.00 EUR open", x)
	}
	got, tag := e.Must(200, "POST", changing(id), rejecting(`"reason": "The customer will not wait", `, "1 PRICE"), e.version(t, id))
	fields(t, got, map[string]any{"changes": float64(1), "complete": true, "status": "confirmed"})
	if n := amount(t, got, "net_amount"); n != "55.00 EUR" {
		t.Errorf("net value: got %s, want 55.00 EUR, the rejected 6 EA out", n)
	}
	it := items(t, got)[0]
	fields(t, it, map[string]any{"rejected_in_change": float64(1), "rejection_reason_code": "PRICE", "rejection_reason": "Price too high"})
	if q := fmt.Sprintf("%s %s %s", quantity(t, it, "quantity"), quantity(t, it, "rejected_quantity"), amount(t, it, "net_amount")); q != "4 EA 6 EA 40.00 EUR" {
		t.Errorf("the rejected item: got %s, want 4 EA kept, 6 EA rejected, 40.00 EUR", q)
	}
	if _, ok := items(t, got)[1]["rejected_quantity"]; ok {
		t.Errorf("item 2's rejected quantity: got %v, want none", items(t, got)[1]["rejected_quantity"])
	}
	if x := e.exposed(t, e.customer); !strings.Contains(x, "1 order(s) 55.00 EUR") {
		t.Errorf("exposure after: got %s, want what stays ordered, 55.00 EUR", x)
	}
	if gross := e.cashGross(t, id); gross != 5500 {
		t.Errorf("the liquidity forecast's order: got %d, want 5500, what stays ordered", gross)
	}
	page, _ := e.Must(200, "GET", "/v1/sales-orders/"+id+"/changes", "", "")
	change := items(t, items(t, page)[0])
	if len(change) != 1 || fmt.Sprintf("%v %v %s>%s %s>%s %v", change[0]["item_no"], change[0]["change"], quantity(t, change[0], "quantity_before"),
		quantity(t, change[0], "quantity_after"), amount(t, change[0], "net_amount_before"), amount(t, change[0], "net_amount_after"),
		change[0]["rejection_reason_code"]) != "1 rejected 10 EA>4 EA 100.00 EUR>40.00 EUR PRICE" || change[0]["rejection_reason"] != "Price too high" {
		t.Errorf("the change's items: got %v, want item 1 rejected 10 EA>4 EA 100.00>40.00 for PRICE, Price too high", change)
	}
	for _, c := range []struct{ name, method, path, body, code, field string }{
		{"the item delivered again", "POST", deliveries(id), delivered(today, "1 1 EA"), "sales.exceeds_open_quantity", "items[0].quantity.value"},
		{"the item changed", "POST", changing(id), changeBody("", itemChange("1 5 EA", "")), "sales.order_item_rejected", "items[0].item_no"},
		{"the rest rejected again", "POST", changing(id), rejecting("", "1 LATE"), "sales.order_item_rejected", "rejected_items[0].item_no"},
		{"the item removed", "POST", changing(id), `{"removed_items": [1]}`, "sales.order_item_rejected", "removed_items[0]"},
		{"billed again", "POST", billings, bill(id, ""), "sales.nothing_to_bill", "sales_order_id"},
	} {
		t.Run(c.name, func(t *testing.T) {
			refused := e.In(t).Problem(422, c.code, c.method, c.path, c.body, tag)
			if f := field(refused); f != c.field {
				t.Errorf("field: got %v, want %s", f, c.field)
			}
		})
	}
	var detail string
	pgtest.Scan(t, `SELECT detail->>'rejected_items' FROM audit.audit_event WHERE tenant_id = $1 AND action = 'sales.sales_order.change' AND object_id = $2
		AND outcome <> 'refused'`, []any{e.Tenant.ID, id}, &detail)
	if want := `[{"unit": "EA", "item_no": 1, "reason_code": "PRICE", "rejected_quantity": "6"}]`; detail != want {
		t.Errorf("the change's audit: got %s, want %s", detail, want)
	}
	if n := len(e.events(t, "sales_order_changed", "sales_order_id", id)); n != 3 {
		t.Errorf("SalesOrderChanged events: got %d, want 3, created, confirmed and changed", n)
	}
}

// cashGross is the order's gross open value as the liquidity forecast
// reads it (sales.Endpoints.CashOrders), in minor units; -1 when the
// forecast does not read the order.
func (e env) cashGross(t *testing.T, order string) int64 {
	t.Helper()
	gross := int64(-1)
	if err := e.inRequest(t, func(ctx context.Context) error {
		orders, err := endpoints(t, time.Now()).CashOrders(ctx, e.DE)
		if i := slices.IndexFunc(orders, func(o sales.CashOrder) bool { return o.ID.String() == order }); i >= 0 {
			gross = int64(orders[i].Gross)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return gross
}

// TestOrderItemRejectionRefused: what a rejection cannot do is refused
// naming the field, and leaves the order as it was: an unknown item, one
// named twice or also changed or removed, a removed item, an item with
// nothing delivered, one delivered in full, one whose delivered part is
// worth less than a cent, and a reason the configuration does not give;
// without rejection reasons configured none is given (T78f).
func TestOrderItemRejectionRefused(t *testing.T) {
	e := setupRejecting(t)
	id, today := e.confirmed(t, e.item(line{quantity: "3"}), e.item(line{quantity: "2", unit: "KG"}), e.item(line{quantity: "1"}),
		e.item(line{quantity: "3", unit: "KG", price: "0.01"}), e.item(line{}))
	e.Must(201, "POST", deliveries(id), delivered(today, "1 1 EA", "3 1 EA", "4 0.1 KG"), "")
	e.Must(200, "POST", changing(id), `{"removed_items": [5]}`, e.version(t, id))
	tag := e.version(t, id)
	cases := []struct {
		name, body, code, field string
	}{
		{"an unknown item", rejecting("", "9 PRICE"), "sales.unknown_order_item", "rejected_items[0].item_no"},
		{"an item named twice", rejecting("", "1 PRICE", "1 LATE"), "sales.item_repeated", "rejected_items[1].item_no"},
		{"an item changed and rejected", rejecting(`"items": [{"item_no": 1, "unit_price": {"amount": "9.00", "currency": "EUR"}}], `, "1 PRICE"),
			"sales.item_repeated", "rejected_items[0].item_no"},
		{"an item removed and rejected", rejecting(`"removed_items": [2], `, "2 PRICE"), "sales.item_repeated", "rejected_items[0].item_no"},
		{"a removed item", rejecting("", "5 PRICE"), "sales.order_item_removed", "rejected_items[0].item_no"},
		{"an item with nothing delivered", rejecting("", "2 PRICE"), "sales.order_item_not_rejectable", "rejected_items[0].item_no"},
		{"an item delivered in full", rejecting("", "3 PRICE"), "sales.order_item_not_rejectable", "rejected_items[0].item_no"},
		{"an item whose delivered part is worth nothing", rejecting("", "4 PRICE"), "sales.order_item_not_rejectable", "rejected_items[0].item_no"},
		{"an unknown reason", rejecting("", "1 GONE"), "sales.unknown_rejection_reason", "rejected_items[0].reason_code"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			refused := e.In(t).Problem(422, c.code, "POST", changing(id), c.body, tag)
			if f := field(refused); f != c.field {
				t.Errorf("field: got %v, want %s", f, c.field)
			}
		})
	}
	if v := e.version(t, id); v != tag {
		t.Errorf("version: got %s, want %s, nothing changed", v, tag)
	}
	t.Run("without rejection reasons", func(t *testing.T) {
		plain := setup(t)
		id, today := plain.confirmed(t, plain.item(line{quantity: "3"}))
		plain.Must(201, "POST", deliveries(id), delivered(today, "1 1 EA"), "")
		refused := plain.In(t).Problem(422, "sales.unknown_rejection_reason", "POST", changing(id), rejecting("", "1 PRICE"), plain.version(t, id))
		if f := field(refused); f != "rejected_items[0].reason_code" {
			t.Errorf("field: got %v, want rejected_items[0].reason_code", f)
		}
	})
	t.Run("a cancelled order", func(t *testing.T) {
		draft, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.item(line{})), "")
		cancelled, tag := e.Must(200, "POST", cancelling(draft["id"].(string)), `{"reason": "Withdrawn"}`, `"1"`)
		if cancelled["complete"] != false {
			t.Errorf("a cancelled order's complete: got %v, want false", cancelled["complete"])
		}
		e.In(t).Problem(409, "sales.invalid_status", "POST", changing(draft["id"].(string)), rejecting("", "1 PRICE"), tag)
	})
}

// TestOrderComplete: an order is complete once confirmed and each item
// that stands delivered as far as it is ordered, a removed item aside, or
// its rest rejected, two in one change, kept by item number; a draft is
// not (T78f).
func TestOrderComplete(t *testing.T) {
	e := setupRejecting(t)
	draft, _ := e.Must(201, "POST", "/v1/sales-orders", e.direct(e.customer, "", e.item(line{})), "")
	if draft["complete"] != false {
		t.Errorf("a draft: got %v, want false", draft["complete"])
	}
	id, today := e.confirmed(t, e.item(line{quantity: "2"}), e.item(line{}))
	e.Must(201, "POST", deliveries(id), delivered(today, "1 2 EA"), "")
	got, _ := e.Must(200, "GET", "/v1/sales-orders/"+id, "", "")
	if got["complete"] != false {
		t.Errorf("an item open: got %v, want false", got["complete"])
	}
	got, _ = e.Must(200, "POST", changing(id), `{"removed_items": [2]}`, e.version(t, id))
	if got["complete"] != true {
		t.Errorf("the open item removed: got %v, want true", got["complete"])
	}
	two, today := e.confirmed(t, e.item(line{quantity: "2"}), e.item(line{quantity: "3"}))
	e.Must(201, "POST", deliveries(two), delivered(today, "1 1 EA", "2 1 EA"), "")
	got, _ = e.Must(200, "POST", changing(two), rejecting("", "2 LATE", "1 PRICE"), e.version(t, two))
	if got["complete"] != true {
		t.Errorf("both rests rejected: got %v, want true", got["complete"])
	}
	page, _ := e.Must(200, "GET", "/v1/sales-orders/"+two+"/changes", "", "")
	var kept []string
	for _, it := range items(t, items(t, page)[0]) {
		kept = append(kept, fmt.Sprintf("%v %v", it["item_no"], it["rejection_reason_code"]))
	}
	if want := []string{"1 PRICE", "2 LATE"}; !slices.Equal(kept, want) {
		t.Errorf("the change's items: got %v, want %v, by item number", kept, want)
	}
}

// TestOrderItemRejectionFailures calls a rejection and the read of an
// order with a rejected item outside a unit of work and with each of
// their database statements failing in turn (T78f).
func TestOrderItemRejectionFailures(t *testing.T) {
	e := setupRejecting(t)
	h := endpoints(t, time.Now())
	open, today := e.confirmed(t, e.item(line{quantity: "3"}))
	e.Must(201, "POST", deliveries(open), delivered(today, "1 1 EA"), "")
	done, _ := e.confirmed(t, e.item(line{quantity: "3"}))
	e.Must(201, "POST", deliveries(done), delivered(today, "1 1 EA"), "")
	e.Must(200, "POST", changing(done), rejecting("", "1 LATE"), e.version(t, done))
	calls := map[string]func(ctx context.Context) error{
		"reject an item's rest": func(ctx context.Context) error {
			_, err := h.ChangeSalesOrder(ctx, &gen.SalesOrderChangeRequest{RejectedItems: []gen.SalesOrderItemRejection{{ItemNo: 1, ReasonCode: "PRICE"}}},
				gen.ChangeSalesOrderParams{ID: uuid.MustParse(open), IfMatch: `"3"`})
			return err
		},
		"read an order with a rejected item": func(ctx context.Context) error {
			_, err := h.GetSalesOrder(ctx, gen.GetSalesOrderParams{ID: uuid.MustParse(done)})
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

// TestRejectedRestKeepsConditionShares: an item priced from the price
// records with item and header conditions, 2 of its 7 delivered, has its
// rest rejected: each condition keeps its share of the 2, the shares
// rounded together by largest remainder, so they add up to the net value
// the item keeps to the cent; the header condition's total drops by what
// the rest took; withdrawing the rejection gives the conditions back as
// priced (ADR-0067, As built, the rejected rest's conditions).
func TestRejectedRestKeepsConditionShares(t *testing.T) {
	e := setupHeadersWith(t, func(doc *config.Config) {
		doc.Sales.RejectionReasons = []config.RejectionReason{{Code: "PRICE", Description: "Price too high"}}
	})
	order, _ := e.Must(201, "POST", "/v1/sales-orders", withHeaders(e.direct(e.customer, "", e.unpriced(line{quantity: "7"}), e.unpriced(line{key: "CLIP"})),
		headerPercent("HA00", "2"), headerAmount("HB00", "10.00", "EUR")), "")
	id := order["id"].(string)
	e.Must(200, "POST", "/v1/sales-orders/"+id+":confirm", "", `"1"`)
	// 70.00 less 5%, 66.50; 2% of it 1.33, 65.17; CLIP 20.00 less 0.40,
	// 19.60; 10.00 by 65.17 : 19.60 is 7.687… and 2.312…: 7.69 and 2.31.
	priced := "PR00 Price 10.00 EUR per 1 = 70.00 EUR; K007 Customer discount 5% = -3.50 EUR; HA00 Order discount 2% = -1.33 EUR; " +
		"HB00 Order allowance share = -7.69 EUR"
	if got := applied(t, items(t, order)[0]); got != priced {
		t.Fatalf("item 1 as priced: got %s, want %s", got, priced)
	}
	e.Must(201, "POST", deliveries(id), delivered(order["order_date"].(string), "1 2 EA"), "")
	got, _ := e.Must(200, "POST", changing(id), rejecting("", "1 PRICE"), e.version(t, id))
	// 2/7 of 57.48 is 16.422…: 16.42. Of each: 20.00, -1.00, -0.38 and
	// -2.197…, which the largest remainder takes to -2.20.
	kept := "PR00 Price 10.00 EUR per 1 = 20.00 EUR; K007 Customer discount 5% = -1.00 EUR; HA00 Order discount 2% = -0.38 EUR; " +
		"HB00 Order allowance share = -2.20 EUR"
	it := items(t, got)[0]
	if c, n := applied(t, it), amount(t, it, "net_amount"); c != kept || n != "16.42 EUR" {
		t.Errorf("item 1 with its rest rejected: got %s, net %s, want %s, net 16.42 EUR", c, n, kept)
	}
	if h := headersShown(t, got); h != "HA00 discount_percent 2% = -0.78 EUR; HB00 discount_amount 10.00 EUR = -4.51 EUR" {
		t.Errorf("the header conditions: got %s, want HA00 -0.38 - 0.40, HB00 -2.20 - 2.31", h)
	}
	back, _ := e.Must(200, "POST", withdrawing(id), withdrawal(1, "The customer takes the rest after all"), e.version(t, id))
	it = items(t, back)[0]
	if c, n := applied(t, it), amount(t, it, "net_amount"); c != priced || n != "57.48 EUR" {
		t.Errorf("item 1 with the rejection withdrawn: got %s, net %s, want %s, net 57.48 EUR", c, n, priced)
	}
}
