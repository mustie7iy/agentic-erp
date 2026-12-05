package inventory_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Batch 111S's cross-lane check of serial numbers in stock transport
// orders (S2g3) against batches in them (S2f4, batch 109S): a material
// both batch- and serial-managed through an intercompany order's goods
// issue (643), its receipt and the receipt's reversal (102). The 351/101
// of such a material is TestStockTransportBatchAndSerial's.

// TestIntercompanyBatchAndSerial (batch 111S: S2g3 × S2f4): the valve,
// batch- and serial-managed, has V-1 and V-2 of batch V1 in stock at S4
// of the supplying company. The 643 naming the batch alone is refused for
// the serial numbers; naming both, it issues batch V1 with V-1 and V-2
// into transit. The receipt of V-1 under V1 takes it into S1 under the
// batch, its reversal puts V-1 back in transit, and the receipt of both
// leaves V1's 2 EA and both units at S1, none at S4.
func TestIntercompanyBatchAndSerial(t *testing.T) {
	e := icSerialEnv{icEnv: setupIntercompanyWith(t, intercompany, "inventory.batch.write", "procurement.stock_transport.read",
		"procurement.stock_transport.write")}
	m, _ := e.Must(201, "POST", "/v1/materials", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "description": "Valve", "base_unit": "EA",
		"material_type": "trading_good", "material_group": "GAUGES", "confirm_duplicate": true, "serial_managed": true, "batch_managed": true,
		"plants": []any{map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}}, map[string]any{"plant_id": e.p3, "storage_location_ids": []any{e.s4}}}}), "")
	e.Approve(t, m["pending_change_id"].(string))
	e.gauge = m["id"].(string)
	e.value(t, e.gauge, e.p1, "moving_average", "2.00")
	e.Must(201, "POST", "/v1/material-valuations", mustJSON(t, map[string]any{"material_id": e.gauge, "plant_id": e.p3, "valuation_class": "3000",
		"price_control": "moving_average", "price": map[string]any{"amount": "1.50", "currency": "USD"}}), "")
	lot := e.batch(t, e.gauge, "V1", "2026-11-01", "")["id"]
	e.post(t, "561", e.item("2", "EA", map[string]any{"material_id": e.gauge, "plant_id": e.p3, "storage_location_id": e.s4, "batch_id": lot,
		"serial_numbers": []string{"V-1", "V-2"}}))
	o, tag := e.Must(201, "POST", orders, e.icOrder(t, e.sister, e.p3, e.icItem(map[string]any{"material_id": e.gauge, "description": "Valve",
		"quantity": map[string]any{"value": "2", "unit": "EA"}})), "")
	e.order, _ = e.Must(200, "POST", orders+"/"+o["id"].(string)+":release", "", tag)

	p := e.issue(t, e.order, 422, map[string]any{"po_item_no": 1, "storage_location_id": e.s4, "batch_number": "V1"})
	if p["code"] != "inventory.serial_required" || field(p) != "items[0].serial_numbers" {
		t.Errorf("a 643 naming the batch alone: got %v %v, want inventory.serial_required naming items[0].serial_numbers", p["code"], field(p))
	}
	issued := e.issue(t, e.order, 200, map[string]any{"po_item_no": 1, "storage_location_id": e.s4, "batch_number": "V1",
		"serial_numbers": []string{"V-1", "V-2"}})
	sto := stoBatchEnv{batchEnv: batchEnv{env: e.env}}
	if got, want := sto.docBatches(t, issued["issue_document_id"].(string))+" | "+e.whereabouts(t), "S4 V1 -2 false | V-1:transit V-2:transit"; got != want {
		t.Errorf("the 643: got %s, want %s", got, want)
	}

	r, _ := e.Must(201, "POST", "/v1/goods-receipts", e.batchReceipt(t, "V-1"), "")
	if got, want := sto.docBatches(t, r["material_document_id"].(string))+" | "+e.whereabouts(t), "S1 V1 1 false | V-1:S1 V-2:transit"; got != want {
		t.Errorf("the receipt of V-1: got %s, want %s", got, want)
	}
	_, tag = e.Must(200, "GET", "/v1/goods-receipts/"+r["id"].(string), "", "")
	e.Must(200, "POST", "/v1/goods-receipts/"+r["id"].(string)+":reverse", "", tag)
	if got, want := e.whereabouts(t), "V-1:transit V-2:transit"; got != want {
		t.Errorf("after the reversal (102): got %s, want %s", got, want)
	}
	e.Must(201, "POST", "/v1/goods-receipts", e.batchReceipt(t, "V-2", "V-1"), "")
	page, _ := e.Must(200, "GET", "/v1/batch-stock?material_id="+e.gauge, "", "")
	var stock []string
	for _, s := range rows(t, page, "items") {
		stock = append(stock, fmt.Sprintf("%v %v %v", s["storage_location_code"], s["batch_number"], s["quantity"].(map[string]any)["value"]))
	}
	slices.Sort(stock)
	if got, want := strings.Join(stock, ", ")+" | "+e.whereabouts(t), "S1 V1 2 | V-1:S1 V-2:S1"; got != want {
		t.Errorf("after the receipt of both: got %s, want %s", got, want)
	}
}

// batchReceipt is a goods receipt of the order's item under batch V1
// naming the units.
func (e icSerialEnv) batchReceipt(t *testing.T, numbers ...string) string {
	t.Helper()
	return mustJSON(t, map[string]any{"legal_entity_id": e.DE, "document_date": e.day, "posting_date": e.day, "items": []any{map[string]any{
		"purchase_order_id": e.order["id"], "po_item_no": 1, "quantity": map[string]any{"value": fmt.Sprint(len(numbers)), "unit": "EA"},
		"batch": map[string]any{"number": "V1"}, "serial_numbers": numbers}}})
}
