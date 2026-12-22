package shipping_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Batches named at picking (V400; ADR-0083 As built V400), through the
// API, on trackedEnv: the sealant's L1 holds 10 EA at S1 and L2 5 EA.

// pickLines is a pick of the delivery's item "item quantity unit" from
// the batches "batch quantity" each, in the item's unit.
func pickLines(t *testing.T, item string, batches ...string) map[string]any {
	t.Helper()
	f := strings.Fields(item)
	it := map[string]any{"item_no": json.Number(f[0]), "quantity": map[string]any{"value": f[1], "unit": f[2]}}
	var lines []any
	for _, b := range batches {
		g := strings.Fields(b)
		lines = append(lines, map[string]any{"batch_number": g[0], "quantity": map[string]any{"value": g[1], "unit": f[2]}})
	}
	if len(lines) > 0 {
		it["lines"] = lines
	}
	return it
}

// pickedLines are a delivery item's picked lines as "line batch
// quantity" each, "-" for none.
func pickedLines(t *testing.T, item map[string]any) string {
	t.Helper()
	lines := rows(t, item, "picked_lines")
	if len(lines) == 0 {
		return "-"
	}
	var out []string
	for _, l := range lines {
		out = append(out, fmt.Sprintf("%v %v %v", l["line_no"], l["batch_number"], l["quantity"].(map[string]any)["value"]))
	}
	return strings.Join(out, "; ")
}

// delivered is a delivery of the order taking all of it, not picked: its
// id and ETag.
func (e trackedEnv) delivered(t *testing.T, order string) (string, string) {
	t.Helper()
	d, tag := e.Must(201, "POST", deliveries, e.create(order), "")
	return d["id"].(string), tag
}

// TestPickBatches: Wade picks 12 EA of the sealant naming 9 from L1 and 3
// from L2, and the bracket without batches; the delivery's item shows the
// lines and the event and audit record carry them. The goods issue with
// no body issues the sealant from them, and the batches hold what is
// left.
func TestPickBatches(t *testing.T) {
	e := setupTracked(t)
	order := e.order(t, false, e.ofMaterial(e.sealant, "12 EA"), e.ofMaterial(e.bracket, "1 BOX"))
	id, tag := e.delivered(t, order)
	got, tag := e.Must(200, "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{pickLines(t, "1 12 EA", "L1 9", "L2 3"),
		pickLines(t, "2 1 BOX")}}), tag)
	its := rows(t, got, "items")
	for i, want := range []string{"1 L1 9; 2 L2 3", "-"} {
		if l := pickedLines(t, its[i]); l != want {
			t.Errorf("item %d's picked lines: got %s, want %s", i+1, l, want)
		}
	}
	if _, ok := rows(t, its[0], "picked_lines")[0]["batch_id"].(string); !ok {
		t.Errorf("the first picked line's batch id: got %v, want the batch's id", rows(t, its[0], "picked_lines")[0]["batch_id"])
	}
	ev := e.events(t, id)
	if l, _ := json.Marshal(ev[len(ev)-1]["items"].([]any)[0].(map[string]any)["picked_lines"]); !strings.Contains(string(l), `"batch_number":"L2"`) {
		t.Errorf("the event's first item's picked lines: got %s, want both batches", l)
	}
	if a := e.audits(t, id, "shipping.outbound_delivery.pick"); len(a) != 1 || !strings.Contains(fmt.Sprint(a[0]["items"]), "L1") {
		t.Errorf("the pick's audit records: got %v, want one naming L1", a)
	}

	issued, _ := e.Must(200, "POST", deliveries+"/"+id+":postGoodsIssue", "", tag)
	if l := issueLines(t, rows(t, issued, "items")[0]); l != "1 9 L1 null; 2 3 L2 null" {
		t.Errorf("the sealant's issue lines: got %s, want the batches its pick named", l)
	}
	if l := pickedLines(t, rows(t, issued, "items")[0]); l != "1 L1 9; 2 L2 3" {
		t.Errorf("the sealant's picked lines after the goods issue: got %s, want them kept", l)
	}
	if got := e.stockByBatch(t, e.sealant); got != "L1 1, L2 2" {
		t.Errorf("the sealant's batches after the goods issue: got %s, want L1 1, L2 2", got)
	}
}

// TestPickBatchesReplaced: a pick of the item naming no batches drops the
// lines an earlier one named, so the goods issue names them again; one
// naming others replaces them; the goods issue's body naming the item
// issues what it names instead of the pick's.
func TestPickBatchesReplaced(t *testing.T) {
	e := setupTracked(t)
	id, tag := e.delivered(t, e.order(t, false, e.ofMaterial(e.sealant, "4 EA")))
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{pickLines(t, "1 4 EA", "L2 4")}}), tag)
	got, tag := e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 4 EA"), tag)
	if l := pickedLines(t, rows(t, got, "items")[0]); l != "-" {
		t.Errorf("the picked lines after a pick naming none: got %s, want none", l)
	}
	e.Problem(422, "shipping.tracking_required", "POST", deliveries+"/"+id+":postGoodsIssue", "", tag)
	got, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{pickLines(t, "1 4 EA", "L1 1", "L2 3")}}), tag)
	if l := pickedLines(t, rows(t, got, "items")[0]); l != "1 L1 1; 2 L2 3" {
		t.Errorf("the picked lines after a new pick: got %s, want its own", l)
	}
	issued, _ := e.Must(200, "POST", deliveries+"/"+id+":postGoodsIssue", issueBody(t, part("1 4 EA", "L1")), tag)
	if l := issueLines(t, rows(t, issued, "items")[0]); l != "1 4 L1 null" {
		t.Errorf("the issue lines of a body naming the item: got %s, want the body's", l)
	}
}

// TestPickBatchesRefused: a pick's lines are of an item of a
// batch-managed or serial-managed material, each a quantity more than
// zero in the item's unit from a batch of the material named once (with
// one serial number per unit of a serial-managed one), together what the pick
// leaves to issue, and with the delivery's other lines at most what the
// batch holds at the storage location. Nothing changes.
func TestPickBatchesRefused(t *testing.T) {
	e := setupTracked(t)
	order := e.order(t, false, e.ofMaterial(e.sealant, "6 EA"), e.ofMaterial(e.bracket, "1 BOX"), e.ofMaterial(e.sealant, "3 EA"),
		e.ofMaterial(e.valve, "1 EA"))
	id, tag := e.delivered(t, order)
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{pickLines(t, "3 3 EA", "L2 3")}}), tag)
	body := func(items ...map[string]any) string { return mustJSON(t, map[string]any{"items": items}) }
	unit := pickLines(t, "1 6 EA", "L1 6")
	unit["lines"].([]any)[0].(map[string]any)["quantity"].(map[string]any)["unit"] = "BOX"
	for _, c := range []struct {
		name, body, code string
		field            any
	}{
		{"lines on the bracket", body(pickLines(t, "2 1 BOX", "L1 1")), "shipping.item_not_tracked", "items[0].lines"},
		{"the valve's line naming no serial numbers", body(pickLines(t, "4 1 EA", "V1 1")), "shipping.serial_count_mismatch",
			"items[0].lines[0].serial_numbers"},
		{"a line of none", body(pickLines(t, "1 6 EA", "L1 6", "L2 0")), "shipping.invalid_quantity", "items[0].lines[1].quantity.value"},
		{"another unit", body(unit), "shipping.unit_mismatch", "items[0].lines[0].quantity.unit"},
		{"a batch twice", body(pickLines(t, "1 6 EA", "L1 3", "L1 3")), "shipping.batch_repeated", "items[0].lines[1].batch_number"},
		{"less than picked", body(pickLines(t, "1 6 EA", "L1 5")), "shipping.pick_quantity_mismatch", "items[0].lines"},
		{"no such batch", body(pickLines(t, "1 6 EA", "L1 5", "L7 1")), "shipping.unknown_batch", "items[0].lines[1].batch_number"},
		{"more than the batch holds", body(pickLines(t, "1 6 EA", "L2 6")), "shipping.insufficient_batch_stock", "items[0].lines[0].quantity.value"},
		{"more than the batch holds beside item 3's", body(pickLines(t, "1 6 EA", "L1 3", "L2 3")), "shipping.insufficient_batch_stock",
			"items[0].lines[1].quantity.value"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if f := field(e.Problem(422, c.code, "POST", deliveries+"/"+id+":pick", c.body, tag)); f != c.field {
				t.Errorf("the field: got %v, want %v", f, c.field)
			}
		})
	}
	after, afterTag := e.Must(200, "GET", deliveries+"/"+id, "", "")
	if l := pickedLines(t, rows(t, after, "items")[2]); afterTag != tag || l != "1 L2 3" {
		t.Errorf("the delivery after the refusals: got %s with item 3's lines %s, want %s with 1 L2 3", afterTag, l, tag)
	}
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", body(pickLines(t, "1 6 EA", "L1 6")), tag) // item 3's L2 is not L1's
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", body(pickLines(t, "1 6 EA", "L1 4", "L2 2"), pickLines(t, "3 3 EA", "L1 3")), tag)
	if got, _ := e.Must(200, "GET", deliveries+"/"+id, "", ""); pickedLines(t, rows(t, got, "items")[0]) != "1 L1 4; 2 L2 2" {
		t.Errorf("both items picked anew together: got item 1's lines %s, want 1 L1 4; 2 L2 2", pickedLines(t, rows(t, got, "items")[0]))
	}
}

// TestPickBatchesInexact: a line of a unit converting to the base unit is
// an exact quantity of it (a KG is a third of an EA).
func TestPickBatchesInexact(t *testing.T) {
	e := setupTracked(t)
	m, _ := e.Must(201, "POST", "/v1/materials", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "description": "Hydraulic oil", "base_unit": "EA",
		"material_type": "trading_good", "material_group": "PARTS", "confirm_duplicate": true, "batch_managed": true,
		"plants":            []any{map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}}},
		"alternative_units": []any{map[string]any{"unit": "KG", "numerator": 1, "denominator": 3}}}), "")
	e.Approve(t, m["pending_change_id"].(string))
	oil := m["id"].(string)
	e.value(t, oil, "3000", "moving_average", "2.00")
	h1, h2 := e.newBatch(t, oil, "H1"), e.newBatch(t, oil, "H2")
	e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": "561", "items": []any{
		e.stockItem(oil, "9", map[string]any{"batch_id": h1}), e.stockItem(oil, "9", map[string]any{"batch_id": h2})}}), "")
	id, tag := e.delivered(t, e.order(t, false, e.ofMaterial(oil, "3 KG")))
	if f := field(e.Problem(422, "shipping.inexact_quantity", "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{
		pickLines(t, "1 3 KG", "H1 1", "H2 2")}}), tag)); f != "items[0].lines[0].quantity.value" {
		t.Errorf("the field: got %v, want items[0].lines[0].quantity.value", f)
	}
	got, _ := e.Must(200, "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{pickLines(t, "1 3 KG", "H1 1.5", "H2 1.5")}}), tag)
	if l := pickedLines(t, rows(t, got, "items")[0]); l != "1 H1 1.5; 2 H2 1.5" {
		t.Errorf("the picked lines: got %s, want half an EA from each", l)
	}
}

// TestPickBatchesPartlyIssued: lines name what the pick leaves to issue,
// the quantity less what partial goods issues took; a partial goods issue
// of the item drops them, so its goods issue names its batches again or a
// pick names them anew.
func TestPickBatchesPartlyIssued(t *testing.T) {
	e := setupTracked(t)
	id, tag := e.delivered(t, e.order(t, false, e.ofMaterial(e.sealant, "6 EA"), e.ofMaterial(e.bracket, "1 BOX")))
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{pickLines(t, "1 6 EA", "L1 6"),
		pickLines(t, "2 1 BOX")}}), tag)
	got, tag := e.partly(t, id, tag, part("1 2 EA", "L1"), part("1 1 EA", "L2"))
	if l := pickedLines(t, rows(t, got, "items")[0]); l != "-" {
		t.Errorf("the picked lines after a partial goods issue of the item: got %s, want none", l)
	}
	e.Problem(422, "shipping.tracking_required", "POST", deliveries+"/"+id+":postGoodsIssue", "", tag)
	if f := field(e.Problem(422, "shipping.pick_quantity_mismatch", "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{
		pickLines(t, "1 6 EA", "L1 6")}}), tag)); f != "items[0].lines" {
		t.Errorf("lines naming all that is picked: got field %v, want items[0].lines", f)
	}
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{pickLines(t, "1 6 EA", "L1 2", "L2 1")}}), tag)
	got, tag = e.partly(t, id, tag, part("2 0.5 BOX", ""))
	if l := pickedLines(t, rows(t, got, "items")[0]); l != "1 L1 2; 2 L2 1" {
		t.Errorf("the picked lines after a partial goods issue of another item: got %s, want them kept", l)
	}
	issued, _ := e.Must(200, "POST", deliveries+"/"+id+":postGoodsIssue", "", tag)
	if l := issueLines(t, rows(t, issued, "items")[0]); l != "1 2 L1 null; 2 1 L2 null" {
		t.Errorf("the goods issue's lines: got %s, want the rest from the pick's batches", l)
	}
	if got := e.stockByBatch(t, e.sealant); got != "L1 6, L2 3" {
		t.Errorf("the sealant's batches: got %s, want L1 6, L2 3", got)
	}
}

// TestPickBatchesGoneAtIssue: a batch the pick named that holds less by
// the goods issue is refused there under inventory's locks, naming no
// field of the request, and nothing is posted.
func TestPickBatchesGoneAtIssue(t *testing.T) {
	e := setupTracked(t)
	id, tag := e.delivered(t, e.order(t, false, e.ofMaterial(e.sealant, "5 EA")))
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{pickLines(t, "1 5 EA", "L2 5")}}), tag)
	e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": "201", "items": []any{
		e.stockItem(e.sealant, "1", map[string]any{"batch_id": e.l2, "cost_center_id": e.CostCenterFrom(t, e.DE, "C1", "2026-01-01", nil)})}}), "")
	if f := field(e.Problem(409, "inventory.insufficient_stock", "POST", deliveries+"/"+id+":postGoodsIssue", "", tag)); f != nil {
		t.Errorf("the field: got %v, want none", f)
	}
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM inventory.material_document WHERE tenant_id = $1 AND movement_type = '601'`, []any{e.Tenant.ID}, &n)
	if n != 0 {
		t.Errorf("goods issues posted: got %d, want none", n)
	}
}

// TestPickBatchesDatabaseFailures: every database error of a pick naming
// batches, of the goods issue issuing them and of a partial goods issue
// dropping them is answered as an error, as is inventory's read of the
// batches outside a unit of work.
func TestPickBatchesDatabaseFailures(t *testing.T) {
	e := setupTracked(t)
	h := endpoints(t)
	id, tag := e.delivered(t, e.order(t, false, e.ofMaterial(e.sealant, "2 EA")))
	lines := []gen.OutboundDeliveryPickLine{{Quantity: gen.Quantity{Value: "1", Unit: "EA"}, BatchNumber: gen.NewOptString("L1")},
		{Quantity: gen.Quantity{Value: "1", Unit: "EA"}, BatchNumber: gen.NewOptString("L2")}}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "pick naming batches", func(ctx context.Context) error {
		_, err := h.PickOutboundDelivery(ctx, &gen.OutboundDeliveryPick{Items: []gen.OutboundDeliveryPickItem{{ItemNo: 1,
			Quantity: gen.Quantity{Value: "2", Unit: "EA"}, Lines: lines}}}, gen.PickOutboundDeliveryParams{ID: uuid.MustParse(id), IfMatch: tag})
		return err
	})
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{pickLines(t, "1 2 EA", "L1 1", "L2 1")}}), tag)
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "partial goods issue dropping the lines", func(ctx context.Context) error {
		_, err := h.PostOutboundDeliveryPartialGoodsIssue(ctx, &gen.OutboundDeliveryPartialGoodsIssue{Items: []gen.OutboundDeliveryGoodsIssueItem{{ItemNo: 1,
			Quantity: gen.Quantity{Value: "1", Unit: "EA"}, BatchNumber: gen.NewOptString("L1")}}},
			gen.PostOutboundDeliveryPartialGoodsIssueParams{ID: uuid.MustParse(id), IfMatch: tag})
		return err
	})
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "goods issue of the picked batches", func(ctx context.Context) error {
		_, err := h.PostOutboundDeliveryGoodsIssue(ctx, gen.OptOutboundDeliveryGoodsIssue{},
			gen.PostOutboundDeliveryGoodsIssueParams{ID: uuid.MustParse(id), IfMatch: tag})
		return err
	})
	if _, err := h.Stock.HeldBatches(context.Background(), uuid.MustParse(e.sealant), e.p1, e.s1, []string{"L1"}); !errors.Is(err, reqctx.ErrOutsideRequest) {
		t.Errorf("batches held outside a unit of work: got %v, want %v", err, reqctx.ErrOutsideRequest)
	}
}
