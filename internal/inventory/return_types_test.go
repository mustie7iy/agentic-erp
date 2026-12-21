package inventory_test

import (
	"fmt"
	"strings"
	"testing"
)

// TestSupplierReturnFromStockTypes (V377): a return to the supplier takes
// each stock item's goods out of the stock type it names, quality
// inspection or blocked as well as unrestricted, refused below zero of
// that type; it is valued and posted as a return out of unrestricted
// stock (S1e2), lowers the received quantities, and names each item's
// type on the return and its material document; its reversal (123) puts
// the goods back into the type they left.
func TestSupplierReturnFromStockTypes(t *testing.T) {
	e := setupOrders(t)
	po := e.stockOrder(t, "PO-1", "EUR")
	e.Must(201, "POST", "/v1/goods-receipts", e.typedReceipt(t, po, "", 1, "10", "quality_inspection", 2, "5", "blocked"), "")
	// Five more brackets into unrestricted stock: the order item has
	// received 15, more than quality inspection holds.
	e.Must(201, "POST", "/v1/goods-receipts", e.typedReceipt(t, po, "", 1, "5", "unrestricted"), "")
	for name, c := range map[string]struct {
		items []any
		says  string
	}{
		"more than quality inspection holds":  {[]any{1, "11", "quality_inspection"}, "in quality inspection"},
		"blocked stock there is none of":      {[]any{1, "1", "blocked"}, "blocked"},
		"the blocked bolts out of inspection": {[]any{2, "1", "quality_inspection"}, "in quality inspection"},
	} {
		t.Run(name, func(t *testing.T) {
			got := e.Problem(409, "inventory.insufficient_stock", "POST", "/v1/goods-receipts", e.typedReceipt(t, po, "122", c.items...), "")
			if d := fmt.Sprint(got["detail"]); !strings.Contains(d, c.says) {
				t.Errorf("detail: got %q, want it to name %q", d, c.says)
			}
		})
	}
	ret, _ := e.Must(201, "POST", "/v1/goods-receipts", e.typedReceipt(t, po, "122", 1, "4", "quality_inspection", 2, "2", "blocked"), "")
	if got, want := receiptTypes(t, ret), "1:quality_inspection 2:blocked"; got != want {
		t.Errorf("the return's stock types: got %s, want %s", got, want)
	}
	d := e.document(t, ret)
	if got, want := stockTypes(t, d), "quality_inspection -4, blocked -2"; got != want {
		t.Errorf("the return's lines: got %s, want %s", got, want)
	}
	bracket, bolt := e.materialNumber(t, e.bracket), e.materialNumber(t, e.bolt)
	// As out of unrestricted stock: the bracket at its moving price, 2.50,
	// the order's; the bolt at its standard price 1.00 against the order's
	// 1.20, the rest a price difference.
	if got, want := fmt.Sprint(values(t, d)), fmt.Sprintf("[%s -4 -10.00 0.00 %s -2 -2.00 -0.40]", bracket, bolt); got != want {
		t.Errorf("the return's values: got %s, want %s", got, want)
	}
	if got := e.received(t, po, 1) + " " + e.received(t, po, 2); got != "11 3" {
		t.Errorf("received after the return: got %s, want 11 3", got)
	}
	if got := e.byType(t, e.s1, ""); got != "5 / 6 / 0" {
		t.Errorf("the bracket at S1: got %s, want 5 / 6 / 0, the unrestricted five untouched", got)
	}
	rev, _ := e.Must(200, "POST", "/v1/goods-receipts/"+ret["id"].(string)+":reverse", "", e.receiptTag(t, ret))
	if got, want := receiptTypes(t, rev), "1:quality_inspection 2:blocked"; got != want {
		t.Errorf("the reversal's stock types: got %s, want %s", got, want)
	}
	if got, want := stockTypes(t, e.document(t, rev)), "blocked 2, quality_inspection 4"; got != want {
		t.Errorf("the reversal's lines: got %s, want %s", got, want)
	}
	if got := e.byType(t, e.s1, ""); got != "5 / 10 / 0" {
		t.Errorf("the bracket at S1 after the reversal: got %s, want 5 / 10 / 0", got)
	}
	if got := e.received(t, po, 1) + " " + e.received(t, po, 2); got != "15 5" {
		t.Errorf("received after the reversal: got %s, want 15 5", got)
	}
}

// TestSupplierReturnFromStockTypesRefused (V377): a serial-managed
// material's units are returned out of unrestricted stock alone, and a
// stock type that is none of the three is refused, each naming the item's
// stock_type; nothing is returned.
func TestSupplierReturnFromStockTypesRefused(t *testing.T) {
	e := setupTracked(t)
	e.Must(201, "POST", "/v1/goods-receipts", e.trackedReceipt(t, e.tracked(2, "2", map[string]any{"serial_numbers": []string{"G1", "G2"}}),
		e.tracked(4, "3", nil)), "")
	for name, c := range map[string]struct {
		items []map[string]any
		code  string
	}{
		"a serial-managed unit out of blocked stock": {[]map[string]any{e.tracked(4, "1", nil),
			e.tracked(2, "1", map[string]any{"serial_numbers": []string{"G1"}, "stock_type": "blocked"})}, "inventory.serial_not_supported"},
		"restricted stock": {[]map[string]any{e.tracked(4, "1", nil), e.tracked(4, "1", map[string]any{"stock_type": "restricted"})},
			"inventory.unknown_stock_type"},
	} {
		t.Run(name, func(t *testing.T) {
			got := e.Problem(422, c.code, "POST", "/v1/goods-receipts", e.trackedReturn(t, c.items...), "")
			if f := field(got); f != "items[1].stock_type" {
				t.Errorf("field: got %v, want items[1].stock_type", f)
			}
		})
	}
	order, _ := e.Must(200, "GET", "/v1/purchase-orders/"+e.po.String(), "", "")
	for _, it := range rows(t, order, "items") {
		if no := it["item_no"].(float64); no == 2 || no == 4 {
			if q := it["received_quantity"].(map[string]any)["value"]; q != map[float64]string{2: "2", 4: "3"}[no] {
				t.Errorf("item %v received: got %v, want nothing returned", no, q)
			}
		}
	}
}
