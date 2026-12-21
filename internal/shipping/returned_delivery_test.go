package shipping_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// A customer's return receipt naming the delivery it returns (V433;
// ADR-0083 As built V433), through the API: the item goes back at that
// delivery's goods issue's cost, not at its order item's goods issues'
// together.

// stocked receives the quantity of the material into S1 worth the amount
// in EUR (561).
func (e env) stocked(t *testing.T, material, qty, amount string) {
	t.Helper()
	e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": "561", "items": []any{
		e.stockItem(material, qty, map[string]any{"amount": map[string]any{"amount": amount, "currency": "EUR"}})}}), "")
}

// salesDeliveries maps the order's outbound deliveries to the order's
// deliveries by their goods issues.
func (e env) salesDeliveries(t *testing.T, order string) map[any]string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/sales-orders/"+order+"/deliveries", "", "")
	out := map[any]string{}
	for _, d := range rows(t, page, "items") {
		out[d["outbound_delivery_id"]] = d["id"].(string)
	}
	return out
}

// naming names the delivery the item returns.
func naming(delivery string, more map[string]any) map[string]any {
	out := map[string]any{"delivery_id": delivery}
	for k, v := range more {
		out[k] = v
	}
	return out
}

// TestCustomerReturnOfADelivery: of cutting oil delivered by a goods
// issue at 1.00 EUR a can and by a second at 2.00, a receipt of 2 naming
// the first goes back at 2.00, not at the 1.50 the two average, the
// receipt, its list and ReturnReceived naming the delivery; the first's
// last can takes the rest of its 3.00, a receipt beyond it is refused,
// and the 3 not naming a delivery take the rest of the order item's 9.00.
// The stock and its value come back can by can; the first goods issue is
// not reversed once a receipt names it.
func TestCustomerReturnOfADelivery(t *testing.T) {
	e := setup(t)
	oil := e.material(t, "Cutting oil", "trading_good")
	e.value(t, oil, "3000", "moving_average", "0.01")
	e.stocked(t, oil, "3", "3.00")
	order := e.order(t, false, e.ofMaterial(oil, "7 EA"), e.freeText())
	first, firstTag := e.shipped(t, order, "1 3 EA")
	e.stocked(t, oil, "3", "6.00")
	second, _ := e.shipped(t, order, "1 3 EA")
	e.stocked(t, oil, "1", "2.00")
	third, thirdTag := e.shipped(t, order, "1 1 EA")
	e.reverse(t, third["id"].(string), thirdTag)
	e.Must(201, "POST", "/v1/sales-orders/"+order+"/deliveries", `{"delivery_date": "2026-01-02", "items": [{"item_no": 2, "quantity": {"value": "1", "unit": "EA"}}]}`, "")
	day := second["goods_issue_date"].(string)
	ret, _ := e.returning(t, e.posted(t, order), "1 6 EA", "2 1 EA")
	ids := e.salesDeliveries(t, order)
	d1, d2, d3 := ids[first["id"]], ids[second["id"]], ids[third["id"]]
	receipts := returnsOrders + "/" + ret + "/receipts"

	got, _ := e.Must(201, "POST", receipts, receipt(t, day, received("1 2 EA", naming(d1, at(e.s1)))), "")
	it := rows(t, got, "items")[0]
	if g := money(it["cost"]); g != "2.00 EUR" {
		t.Errorf("the cost of 2 of the first goods issue: got %s, want 2.00 EUR, 2 of the 3 it took 3.00 for", g)
	}
	if it["delivery_id"] != d1 || it["delivery_no"] != float64(1) {
		t.Errorf("the item's delivery: got %v %v, want %s, delivery 1", it["delivery_id"], it["delivery_no"], d1)
	}
	page, _ := e.Must(200, "GET", receipts, "", "")
	if listed := rows(t, rows(t, page, "items")[0], "items")[0]; listed["delivery_id"] != d1 {
		t.Errorf("the listed receipt's item: got %v, want it naming %s", listed, d1)
	}
	ev := e.returnedEvent(t, got["id"].(string))
	if evItem, _ := ev["items"].([]any)[0].(map[string]any); evItem["delivery_id"] != d1 {
		t.Errorf("ReturnReceived's item: got %v, want it naming %s", evItem, d1)
	}

	t.Run("refused", func(t *testing.T) {
		other := e.order(t, false, e.ofMaterial(oil, "1 EA"))
		e.stocked(t, oil, "1", "2.00")
		elsewhere, _ := e.shipped(t, other, "1 1 EA")
		before := e.valuationOf(t, oil)
		for _, c := range []struct {
			name, code, field string
			status            int
			item              map[string]any
		}{
			{"beyond what the first delivered", "sales.exceeds_delivered_quantity", "items[0].quantity.value", 422, received("1 2 EA", naming(d1, at(e.s1)))},
			{"beyond what the second delivered", "sales.exceeds_delivered_quantity", "items[0].quantity.value", 422, received("1 4 EA", naming(d2, at(e.s1)))},
			{"a delivery of another order", "sales.invalid_returned_delivery", "items[0].delivery_id", 422,
				received("1 1 EA", naming(e.salesDeliveries(t, other)[elsewhere["id"]], at(e.s1)))},
			{"no delivery", "sales.invalid_returned_delivery", "items[0].delivery_id", 422, received("1 1 EA", naming(uuid.NewString(), at(e.s1)))},
			{"a goods issue reversed", "sales.returned_delivery_reversed", "", 409, received("1 1 EA", naming(d3, at(e.s1)))},
			{"a delivery for a free-text item", "sales.return_not_stocked", "items[0].delivery_id", 422, received("2 1 EA", naming(d1, nil))},
		} {
			t.Run(c.name, func(t *testing.T) {
				m := e.Problem(c.status, c.code, "POST", receipts, receipt(t, day, c.item), "")
				if f := field(m); c.field != "" && f != c.field {
					t.Errorf("the field: got %v, want %s", f, c.field)
				}
			})
		}
		if v := e.valuationOf(t, oil); v != before {
			t.Errorf("the oil's valuation: got %s, want %s: nothing posted", v, before)
		}
	})

	var costs []string
	for _, item := range []map[string]any{received("1 1 EA", naming(d1, at(e.s1))), received("1 3 EA", at(e.s1))} {
		got, _ := e.Must(201, "POST", receipts, receipt(t, day, item), "")
		costs = append(costs, money(rows(t, got, "items")[0]["cost"]))
	}
	if want := []string{"1.00 EUR", "6.00 EUR"}; costs[0] != want[0] || costs[1] != want[1] {
		t.Errorf("the next receipts' costs: got %v, want %v (the first's rest, then the order item's 9.00 less the 3.00 taken back)", costs, want)
	}
	if v := e.valuationOf(t, oil); v != "7 11.50 EUR" {
		t.Errorf("the oil's valuation: got %s, want 7 11.50 EUR (the reversed can's 2.00, the 6 back at 9.00, and the other order's can in at 2.00 "+
			"and out at the moving price, 1.50)", v)
	}
	e.Problem(409, "sales.delivery_returned", "POST", deliveries+"/"+first["id"].(string)+":reverseGoodsIssue", "", firstTag)
}

// TestCustomerReturnOfADeliveryWithOthers: of oil delivered by a goods
// issue at 0.25 EUR a can (4 for 1.00) and by a second at 5.00 (2 for
// 10.00), receipts naming no delivery and one naming the second together
// take back the order item's 11.00 exactly: one naming the second first
// takes its 10.00; one naming it after cans went back at the average
// takes at most what is left of the order item's cost, and the order
// item's last can takes all that is left, whatever delivery it names.
func TestCustomerReturnOfADeliveryWithOthers(t *testing.T) {
	for _, c := range []struct {
		name  string
		items []string // "quantity" or "quantity second"
		want  []string
	}{
		{"the second's share capped by what is left", []string{"3", "2 second", "1"}, []string{"5.50 EUR", "5.50 EUR", "0.00 EUR"}},
		{"the second's share within what is left", []string{"2 second", "4"}, []string{"10.00 EUR", "1.00 EUR"}},
		{"the last naming the second takes what is left", []string{"4", "2 second"}, []string{"7.33 EUR", "3.67 EUR"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t)
			oil := e.material(t, "Cutting oil", "trading_good")
			e.value(t, oil, "3000", "moving_average", "0.01")
			e.stocked(t, oil, "4", "1.00")
			order := e.order(t, false, e.ofMaterial(oil, "6 EA"))
			first, _ := e.shipped(t, order, "1 4 EA")
			e.stocked(t, oil, "2", "10.00")
			second, _ := e.shipped(t, order, "1 2 EA")
			ret, _ := e.returning(t, e.posted(t, order), "1 6 EA")
			d2 := e.salesDeliveries(t, order)[second["id"]]
			var got []string
			for _, it := range c.items {
				f := strings.Fields(it)
				more := at(e.s1)
				if len(f) > 1 {
					more = naming(d2, more)
				}
				r, _ := e.Must(201, "POST", returnsOrders+"/"+ret+"/receipts", receipt(t, first["goods_issue_date"].(string), received("1 "+f[0]+" EA", more)), "")
				got = append(got, money(rows(t, r, "items")[0]["cost"]))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("the receipts' costs: got %v, want %v", got, c.want)
			}
		})
	}
}

// TestCustomerReturnOfADeliveryRacesItsReversal: a receipt into P3
// naming a delivery from P1 and the reversal of that delivery's goods
// issue share no valuation lock; they wait for one another on the
// delivery's returns' lock, which both take before inventory's locks and
// numbers, so neither deadlocks: the receipt posts, and the reversal is
// refused, as a delivery returned or as one billed. The delivery is
// billed, as a return needs, so a reversal that wins is refused and rolls
// back; a receipt naming a goods issue reversed is refused in
// TestCustomerReturnOfADelivery. Outside a request, sales' HoldReturns
// fails.
func TestCustomerReturnOfADeliveryRacesItsReversal(t *testing.T) {
	e := setup(t)
	p3 := e.orgUnit(t, e.DE, "plant", "P3", nil)
	s3 := e.orgUnit(t, e.DE, "storage_location", "S3", &p3)
	m, _ := e.Must(201, "POST", "/v1/materials", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "description": "Spacer", "base_unit": "EA",
		"material_type": "trading_good", "material_group": "PARTS", "confirm_duplicate": true, "plants": []any{
			map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}}, map[string]any{"plant_id": p3, "storage_location_ids": []any{s3}}}}), "")
	e.Approve(t, m["pending_change_id"].(string))
	spacer := m["id"].(string)
	e.value(t, spacer, "3000", "moving_average", "2.00")
	e.Must(201, "POST", "/v1/material-valuations", mustJSON(t, map[string]any{"material_id": spacer, "plant_id": p3, "valuation_class": "3000",
		"price_control": "moving_average", "price": map[string]any{"amount": "2.00", "currency": "EUR"}}), "")
	e.receiveOf(t, spacer, "5")
	order := e.order(t, false, e.ofMaterial(spacer, "1 EA"))
	d, tag := e.shipped(t, order, "1 1 EA")
	day, err := time.Parse(time.DateOnly, d["goods_issue_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	ret, _ := e.returning(t, e.posted(t, order), "1 1 EA")
	delivery := uuid.MustParse(e.salesDeliveries(t, order)[d["id"]])
	h, s := salesEndpoints(t), endpoints(t)
	a, b := apitest.Race(t, e.Tenant, e.Tenant.Human, e.Tenant.Human, func(ctx context.Context) error {
		_, err := h.ConfirmReceipt(ctx, uuid.MustParse(ret), sales.ReceiptInput{Date: day, Items: []sales.ReceiptItemInput{{
			ItemQuantity: sales.ItemQuantity{ItemNo: 1, Quantity: "1", Unit: "EA"}, StorageLocationID: &s3, DeliveryID: &delivery}}})
		return err
	}, func(ctx context.Context) error {
		_, err := s.ReverseOutboundDeliveryGoodsIssue(ctx, gen.ReverseOutboundDeliveryGoodsIssueParams{ID: uuid.MustParse(d["id"].(string)), IfMatch: tag})
		return err
	})
	if a != nil {
		t.Fatalf("the receipt: got %v, want it posted", a)
	}
	if code := problem.From(b).Code; code != "sales.delivery_returned" && code != "sales.delivery_billed" {
		t.Errorf("the reversal: got %v, want sales.delivery_returned or sales.delivery_billed", b)
	}
	if err := h.HoldReturns(context.Background(), uuid.MustParse(d["id"].(string))); err == nil {
		t.Error("HoldReturns outside a unit of work: got nil error, want an error")
	}
}

// TestCustomerReturnOfADeliveryDatabaseFailures: every database error of
// a receipt naming its delivery is reported, as is every one of a
// reversal of its goods issue's check.
func TestCustomerReturnOfADeliveryDatabaseFailures(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "2 BOX"))
	d, _ := e.shipped(t, order, "1 2 BOX")
	day, err := time.Parse(time.DateOnly, d["goods_issue_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	ret, _ := e.returning(t, e.posted(t, order), "1 2 BOX")
	delivery := uuid.MustParse(e.salesDeliveries(t, order)[d["id"]])
	h := salesEndpoints(t)
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "receive a delivery's return", func(ctx context.Context) error {
		_, err := h.ConfirmReceipt(ctx, uuid.MustParse(ret), sales.ReceiptInput{Date: day, Items: []sales.ReceiptItemInput{{
			ItemQuantity: sales.ItemQuantity{ItemNo: 1, Quantity: "1", Unit: "BOX"}, StorageLocationID: &e.s1, DeliveryID: &delivery}}})
		return err
	})
}
