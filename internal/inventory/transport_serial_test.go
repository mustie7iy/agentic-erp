package inventory_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Serial numbers in stock transport orders (S2g3; ADR-0082 As built
// S2g3), through the API: the gauge, serial-managed, G1 to G3 at S1 of P1,
// goes to S3 of P2 by a stock transport order whose goods issue names the
// units, which are then in transit, and whose goods receipt takes them in.

// stoSerialEnv is serialEnv with the stock transport order permissions,
// G1, G2 and G3 received at S1 and an order of 2 EA of the gauge.
type stoSerialEnv struct {
	serialEnv
	order map[string]any
}

func stoSerialSetup(t *testing.T) stoSerialEnv {
	t.Helper()
	e := serialEnv{env: setupConfigured(t, valued, append(slices.Clone(transportPerms), "inventory.batch.write")...)}
	e.gauge = e.serialMaterial(t, "Pressure gauge")
	e.post(t, "501", e.of(nil, "G1", "G2", "G3"))
	return stoSerialEnv{serialEnv: e, order: e.transport(t, e.transportItem(e.gauge, "2", "EA", nil))}
}

// move posts the order's goods issue or receipt at its version, the body
// naming the entries, with the status it answers.
func (e stoSerialEnv) move(t *testing.T, action string, status int, entries ...any) map[string]any {
	t.Helper()
	sto := stoBatchEnv{batchEnv: batchEnv{env: e.env}, order: e.order}
	return sto.move(t, action, status, entries...)
}

// units is a body's entry naming the serial numbers of the order's item.
func units(item int, numbers ...string) map[string]any {
	return map[string]any{"item_no": item, "serial_numbers": numbers}
}

// refused posts the order's goods issue or receipt naming the entries,
// refused with the status and code naming the field.
func (e stoSerialEnv) refused(t *testing.T, action string, status int, code, at string, entries ...any) {
	t.Helper()
	p := e.move(t, action, status, entries...)
	if got := fmt.Sprint(field(p)); p["code"] != code || got != at {
		t.Errorf("%s naming %v: got %v %v, want %s naming %s", action, entries, p["code"], got, code, at)
	}
}

// docSerials are a material document's lines as "location quantity
// serial numbers in_transit".
func (e env) docSerials(t *testing.T, id string) string {
	t.Helper()
	d, _ := e.Must(200, "GET", docs+"/"+id, "", "")
	var out []string
	for _, l := range rows(t, d, "lines") {
		out = append(out, fmt.Sprintf("%v %v %v %v", l["storage_location_code"], l["quantity"].(map[string]any)["value"], l["serial_numbers"], l["in_transit"]))
	}
	return strings.Join(out, "; ")
}

// whereabouts are the gauge's serial numbers as "number:where", sorted:
// the location in stock, "transit" in transit, "none" otherwise.
func (e serialEnv) whereabouts(t *testing.T) string {
	t.Helper()
	page, _ := e.Must(200, "GET", serials+"?material_id="+e.gauge, "", "")
	var out []string
	for _, r := range rows(t, page, "items") {
		where := "none"
		switch {
		case r["in_transit"] == true:
			where = "transit"
		case r["in_stock"] == true:
			where = fmt.Sprint(r["storage_location_code"])
		}
		out = append(out, fmt.Sprintf("%v:%v", r["number"], where))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// history is a serial number's history as "type direction location
// in_transit", and whether every movement names who posted it.
func (e serialEnv) history(t *testing.T, number string) (string, bool) {
	t.Helper()
	page, _ := e.Must(200, "GET", serials+"?material_id="+e.gauge+"&number="+number, "", "")
	s, _ := e.Must(200, "GET", serials+"/"+rows(t, page, "items")[0]["id"].(string), "", "")
	var out []string
	named := true
	for _, m := range rows(t, s, "history") {
		out = append(out, fmt.Sprintf("%v %v %v %v", m["movement_type"], m["direction"], m["storage_location_code"], m["in_transit"]))
		named = named && m["posted_by"] == e.Tenant.Human.ID.String() && m["posted_by_name"] != ""
	}
	return strings.Join(out, ", "), named
}

// TestStockTransportSerials (S2g3): the order is created without serial
// numbers; its goods issue names a unit per item's unit, each in stock at
// S1, and is refused otherwise; the units are then in transit, in no
// stock, and neither a receipt nor an issue elsewhere moves them; the
// goods receipt is refused without them, naming another unit or one twice,
// and takes the units issued into S3; each one's history shows the issue,
// the transit and the receipt, with who posted them.
func TestStockTransportSerials(t *testing.T) {
	e := stoSerialSetup(t)
	e.refused(t, "postGoodsIssue", 422, "inventory.serial_required", "items")
	e.refused(t, "postGoodsIssue", 422, "inventory.serial_required", "items[0].serial_numbers", units(1, "G1"))
	e.refused(t, "postGoodsIssue", 409, "inventory.serial_not_in_stock", "<nil>", units(1, "G1", "G9"))
	issued := e.move(t, "postGoodsIssue", 200, units(1, "G2", "G1"))
	if got, want := e.docSerials(t, issued["issue_document_id"].(string)), "S1 -2 [G1 G2] false; S3 2 [G1 G2] true"; got != want {
		t.Errorf("the goods issue: got %s, want %s", got, want)
	}
	if got, want := e.whereabouts(t), "G1:transit G2:transit G3:S1"; got != want {
		t.Errorf("after the issue: got %s, want %s", got, want)
	}
	page, _ := e.Must(200, "GET", serials+"?in_transit=true&material_id="+e.gauge, "", "")
	if got := len(rows(t, page, "items")); got != 2 {
		t.Errorf("the serial numbers in transit: got %d, want 2", got)
	}
	e.Problem(409, "inventory.serial_in_transit", "POST", docs, body(t, "501", e.of(nil, "G1")), "")
	e.Problem(409, "inventory.serial_in_transit", "POST", docs, body(t, "201", e.of(map[string]any{"cost_center_id": e.c1}, "G2")), "")
	e.refused(t, "postGoodsReceipt", 422, "inventory.serial_required", "items")
	e.refused(t, "postGoodsReceipt", 422, "procurement.serial_not_issued", "items[0].serial_numbers[1]", units(1, "G1", "G3"))
	e.refused(t, "postGoodsReceipt", 422, "inventory.serial_repeated", "items[0].serial_numbers[1]", units(1, "G1", "G1"))
	// Inventory's own refusal, which procurement's check precedes: a
	// receipt naming another goods issue than the one the units are in
	// transit by.
	err := e.inRequest(t, func(ctx context.Context) error {
		_, err := endpoints(t).ReceiveForTransport(ctx, "TO1", uuid.New(), []inventory.TransportItem{{MaterialID: uuid.MustParse(e.gauge),
			ReceivingPlantID: e.p2, ReceivingStorageLocation: e.s3, Quantity: "2", Unit: "EA", BaseQuantity: "2", SerialNumbers: []string{"G1", "G2"}}})
		return err
	})
	if p := problem.From(err); p.Code != "inventory.serial_not_in_transit" {
		t.Errorf("a receipt from another goods issue's transit: got %v, want inventory.serial_not_in_transit", err)
	}
	received := e.move(t, "postGoodsReceipt", 200, units(1, "G2", "G1"))
	if got, want := e.docSerials(t, received["receipt_document_id"].(string)), "S3 -2 [G1 G2] true; S3 2 [G1 G2] false"; got != want {
		t.Errorf("the goods receipt: got %s, want %s", got, want)
	}
	if got, want := e.whereabouts(t), "G1:S3 G2:S3 G3:S1"; got != want {
		t.Errorf("after the receipt: got %s, want %s", got, want)
	}
	got, named := e.history(t, "G1")
	if want := "501 received S1 false, 351 issued S1 false, 351 received S3 true, 101 issued S3 true, 101 received S3 false"; got != want {
		t.Errorf("G1's history: got %s, want %s", got, want)
	}
	if !named {
		t.Error("G1's history: got a movement without who posted it, want each named")
	}
}

// TestStockTransportBatchAndSerial (S2g3): a material both batch- and
// serial-managed is moved naming both, each rule on its own: a goods
// issue naming its batch alone is refused for its serial numbers, and
// one naming both puts the units in transit under the batch.
func TestStockTransportBatchAndSerial(t *testing.T) {
	e := stoSerialSetup(t)
	m, _ := e.Must(201, "POST", "/v1/materials", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "description": "Valve", "base_unit": "EA",
		"material_type": "trading_good", "material_group": "GAUGES", "confirm_duplicate": true, "serial_managed": true, "batch_managed": true, "plants": []any{
			map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}}, map[string]any{"plant_id": e.p2, "storage_location_ids": []any{e.s3}}}}), "")
	e.Approve(t, m["pending_change_id"].(string))
	e.gauge = m["id"].(string)
	e.value(t, e.gauge, e.p1, "moving_average", "1.00")
	e.value(t, e.gauge, e.p2, "moving_average", "1.00")
	lot := e.batch(t, e.gauge, "V1", "2026-11-01", "")["id"]
	e.post(t, "501", e.of(map[string]any{"batch_id": lot}, "V-1"))
	e.order = e.transport(t, e.transportItem(e.gauge, "1", "EA", nil))
	e.refused(t, "postGoodsIssue", 422, "inventory.serial_required", "items[0].serial_numbers", map[string]any{"item_no": 1, "batch_number": "V1"})
	issued := e.move(t, "postGoodsIssue", 200, map[string]any{"item_no": 1, "batch_number": "V1", "serial_numbers": []string{"V-1"}})
	sto := stoBatchEnv{batchEnv: batchEnv{env: e.env}}
	if got, want := sto.docBatches(t, issued["issue_document_id"].(string))+" | "+e.whereabouts(t), "S1 V1 -1 false; S3 V1 1 true | V-1:transit"; got != want {
		t.Errorf("the goods issue: got %s, want %s", got, want)
	}
	e.move(t, "postGoodsReceipt", 200, map[string]any{"item_no": 1, "batch_number": "V1", "serial_numbers": []string{"V-1"}})
	if got, want := e.whereabouts(t), "V-1:S3"; got != want {
		t.Errorf("after the receipt: got %s, want %s", got, want)
	}
}

// icSerialEnv is setupIntercompany's, with the stock transport order
// permissions, and the gauge, serial-managed, kept at S1 of P1 and S3 of
// P2 (the receiving company, DE) and S4 of P3 (the supplying one, US), G1
// to G3 in stock at S4, and a released intercompany order of 2 EA of it.
type icSerialEnv struct {
	icEnv
	gauge string
	order map[string]any
}

func icSerialSetup(t *testing.T) icSerialEnv {
	t.Helper()
	e := icSerialEnv{icEnv: setupIntercompanyWith(t, intercompany, "procurement.stock_transport.read", "procurement.stock_transport.write")}
	m, _ := e.Must(201, "POST", "/v1/materials", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "description": "Gauge", "base_unit": "EA",
		"material_type": "trading_good", "material_group": "GAUGES", "confirm_duplicate": true, "serial_managed": true, "plants": []any{
			map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}}, map[string]any{"plant_id": e.p2, "storage_location_ids": []any{e.s3}},
			map[string]any{"plant_id": e.p3, "storage_location_ids": []any{e.s4}}}}), "")
	e.Approve(t, m["pending_change_id"].(string))
	e.gauge = m["id"].(string)
	e.value(t, e.gauge, e.p1, "moving_average", "2.00")
	e.value(t, e.gauge, e.p2, "moving_average", "2.00")
	e.Must(201, "POST", "/v1/material-valuations", mustJSON(t, map[string]any{"material_id": e.gauge, "plant_id": e.p3, "valuation_class": "3000",
		"price_control": "moving_average", "price": map[string]any{"amount": "1.50", "currency": "USD"}}), "")
	e.post(t, "561", e.item("3", "EA", map[string]any{"material_id": e.gauge, "plant_id": e.p3, "storage_location_id": e.s4,
		"serial_numbers": []string{"G1", "G2", "G3"}}))
	o, tag := e.Must(201, "POST", orders, e.icOrder(t, e.sister, e.p3, e.icItem(map[string]any{"material_id": e.gauge, "description": "Gauge",
		"quantity": map[string]any{"value": "2", "unit": "EA"}})), "")
	e.order, _ = e.Must(200, "POST", orders+"/"+o["id"].(string)+":release", "", tag)
	return e
}

// icReceipt is a goods receipt of the order's item naming the units.
func (e icSerialEnv) icReceipt(t *testing.T, numbers ...string) string {
	t.Helper()
	return mustJSON(t, map[string]any{"legal_entity_id": e.DE, "document_date": e.day, "posting_date": e.day, "items": []any{map[string]any{
		"purchase_order_id": e.order["id"], "po_item_no": 1, "quantity": map[string]any{"value": fmt.Sprint(len(numbers)), "unit": "EA"},
		"serial_numbers": numbers}}})
}

// whereabouts are the gauge's serial numbers as serialEnv's gives them.
func (e icSerialEnv) whereabouts(t *testing.T) string {
	t.Helper()
	return serialEnv{env: e.env, gauge: e.gauge}.whereabouts(t)
}

// inTransit is the order's item's serial_numbers_in_transit as the client
// reads it.
func (e icSerialEnv) inTransit(t *testing.T, c apitest.Client) string {
	t.Helper()
	o, _ := c.Must(200, "GET", orders+"/"+e.order["id"].(string), "", "")
	return fmt.Sprint(rows(t, o, "items")[0]["serial_numbers_in_transit"])
}

// TestIntercompanySerials (S2g3): an intercompany order takes a
// serial-managed material; its goods issue (643) names the units, refused
// without them, and puts them in transit; the receiving company's goods
// receipt names units the issue issued, refused naming another, received
// one at a time (a partial receipt names which), refused naming one
// received already; its reversal (102) puts the unit back in transit,
// and it is received anew. A clerk of the receiving company alone, who
// reads neither the goods issue nor the supplying company's serial
// numbers, reads the units in transit on the order's item and receives
// them.
func TestIntercompanySerials(t *testing.T) {
	e := icSerialSetup(t)
	clerk := e.As(e.Reader(t, "Receiving clerk", e.DE))
	p := e.issue(t, e.order, 422, map[string]any{"po_item_no": 1, "storage_location_id": e.s4})
	if p["code"] != "inventory.serial_required" || field(p) != "items[0].serial_numbers" {
		t.Errorf("a goods issue naming no serial number: got %v %v, want inventory.serial_required naming items[0].serial_numbers", p["code"], field(p))
	}
	issued := e.issue(t, e.order, 200, map[string]any{"po_item_no": 1, "storage_location_id": e.s4, "serial_numbers": []string{"G1", "G2"}})
	if got, want := e.docSerials(t, issued["issue_document_id"].(string)), "S4 -2 [G1 G2] false"; got != want {
		t.Errorf("the goods issue: got %s, want %s", got, want)
	}
	if got, want := e.whereabouts(t), "G1:transit G2:transit G3:S4"; got != want {
		t.Errorf("after the issue: got %s, want %s", got, want)
	}
	if got, want := e.inTransit(t, clerk), "[G1 G2]"; got != want {
		t.Errorf("the units in transit, to the receiving clerk: got %s, want %s", got, want)
	}
	page, _ := clerk.Must(200, "GET", serials+"?in_transit=true&material_id="+e.gauge, "", "")
	if n := len(rows(t, page, "items")); n != 0 {
		t.Errorf("the supplying company's serial numbers, to the receiving clerk: got %d, want 0", n)
	}
	p = e.Problem(422, "procurement.serial_not_issued", "POST", "/v1/goods-receipts", e.icReceipt(t, "G3"), "")
	if field(p) != "items[0].serial_numbers[0]" {
		t.Errorf("a receipt of G3: got field %v, want items[0].serial_numbers[0]", field(p))
	}
	r, _ := clerk.Must(201, "POST", "/v1/goods-receipts", e.icReceipt(t, "G1"), "")
	if got, want := e.whereabouts(t)+" | "+e.inTransit(t, clerk), "G1:S1 G2:transit G3:S4 | [G2]"; got != want {
		t.Errorf("after receiving G1: got %s, want %s", got, want)
	}
	p = e.Problem(422, "procurement.serial_not_issued", "POST", "/v1/goods-receipts", e.icReceipt(t, "G1"), "")
	if d := fmt.Sprint(p["detail"]); !strings.Contains(d, "serial numbers G2 in transit") {
		t.Errorf("a receipt of G1 again: got %q, want it to name the units in transit, G2", d)
	}
	_, tag := e.Must(200, "GET", "/v1/goods-receipts/"+r["id"].(string), "", "")
	e.Must(200, "POST", "/v1/goods-receipts/"+r["id"].(string)+":reverse", "", tag)
	if got, want := e.whereabouts(t)+" | "+e.inTransit(t, clerk), "G1:transit G2:transit G3:S4 | [G1 G2]"; got != want {
		t.Errorf("after the receipt's reversal: got %s, want %s", got, want)
	}
	e.Must(201, "POST", "/v1/goods-receipts", e.icReceipt(t, "G2", "G1"), "")
	if got, want := e.whereabouts(t)+" | "+e.inTransit(t, clerk), "G1:S1 G2:S1 G3:S4 | <nil>"; got != want {
		t.Errorf("after the receipt of both: got %s, want %s", got, want)
	}
}

// TestSerialsOfAnotherTransit (S2g3): a unit is taken out of transit only
// by the receipt of the goods issue that put it there. G1, received from
// the intercompany order, leaves again for P2 on a stock transport order
// while the intercompany order still has G2 on its way: the intercompany
// order's receipt naming G1 is refused, the stock transport order's takes
// it into S3, and the intercompany order's names G2.
func TestSerialsOfAnotherTransit(t *testing.T) {
	e := icSerialSetup(t)
	e.issue(t, e.order, 200, map[string]any{"po_item_no": 1, "storage_location_id": e.s4, "serial_numbers": []string{"G1", "G2"}})
	e.Must(201, "POST", "/v1/goods-receipts", e.icReceipt(t, "G1"), "")
	sto := stoSerialEnv{serialEnv: serialEnv{env: e.env, gauge: e.gauge}, order: e.transport(t, e.transportItem(e.gauge, "1", "EA", nil))}
	sto.move(t, "postGoodsIssue", 200, units(1, "G1"))
	if got, want := e.whereabouts(t)+" | "+e.inTransit(t, e.Client), "G1:transit G2:transit G3:S4 | [G2]"; got != want {
		t.Errorf("after the stock transport order's issue: got %s, want %s", got, want)
	}
	p := e.Problem(422, "procurement.serial_not_issued", "POST", "/v1/goods-receipts", e.icReceipt(t, "G1"), "")
	if field(p) != "items[0].serial_numbers[0]" {
		t.Errorf("the intercompany order's receipt of G1: got field %v, want items[0].serial_numbers[0]", field(p))
	}
	sto.move(t, "postGoodsReceipt", 200, units(1, "G1"))
	e.Must(201, "POST", "/v1/goods-receipts", e.icReceipt(t, "G2"), "")
	if got, want := e.whereabouts(t), "G1:S3 G2:S1 G3:S4"; got != want {
		t.Errorf("after both receipts: got %s, want %s", got, want)
	}
}

// TestTransportSerialDatabaseFailures: the serial numbers a goods issue
// has in transit are read in a unit of work, a serial number's history,
// with who posted it, fails with its transaction, and so does the read of
// an issued intercompany order, whose items show the units in transit.
func TestTransportSerialDatabaseFailures(t *testing.T) {
	e := stoSerialSetup(t)
	e.move(t, "postGoodsIssue", 200, units(1, "G1", "G2"))
	inv := endpoints(t)
	if _, err := inv.SerialsInTransit(context.Background(), uuid.New()); err == nil {
		t.Error("the serial numbers in transit, outside a unit of work: got nil error, want an error")
	}
	page, _ := e.Must(200, "GET", serials+"?material_id="+e.gauge+"&number=G1", "", "")
	id := uuid.MustParse(rows(t, page, "items")[0]["id"].(string))
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "history", func(ctx context.Context) error {
		_, err := inv.GetSerialNumber(ctx, gen.GetSerialNumberParams{ID: id})
		return err
	})
	ic := icSerialSetup(t)
	ic.issue(t, ic.order, 200, map[string]any{"po_item_no": 1, "storage_location_id": ic.s4, "serial_numbers": []string{"G1", "G2"}})
	pages, err := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	if err != nil {
		t.Fatal(err)
	}
	h, order := app.Procurement(app.Config{Pages: pages, Now: time.Now}), uuid.MustParse(ic.order["id"].(string))
	apitest.EveryFailure(t, ic.Tenant, ic.Tenant.Human, "order", func(ctx context.Context) error {
		_, err := h.GetPurchaseOrder(ctx, gen.GetPurchaseOrderParams{ID: order})
		return err
	})
}
