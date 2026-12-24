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
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Serial numbers named at picking (V415; ADR-0083 As built V415), through
// the API, on trackedEnv: the gauge (serial numbers alone) holds G1, G2
// and G3 at S1, the valve (batch V1 and serial numbers) V-1 and V-2.

// pickSerials is a pick of the delivery's item "item quantity unit" with
// the lines "batch quantity serial,serial" each, the batch "-" for none
// and the serial numbers left out when the line has no third field.
func pickSerials(t *testing.T, item string, lines ...string) map[string]any {
	t.Helper()
	f := strings.Fields(item)
	it := map[string]any{"item_no": json.Number(f[0]), "quantity": map[string]any{"value": f[1], "unit": f[2]}}
	var out []any
	for _, l := range lines {
		g := strings.Fields(l)
		line := map[string]any{"quantity": map[string]any{"value": g[1], "unit": f[2]}}
		if g[0] != "-" {
			line["batch_number"] = g[0]
		}
		if len(g) > 2 {
			line["serial_numbers"] = strings.Split(g[2], ",")
		}
		out = append(out, line)
	}
	it["lines"] = out
	return it
}

// pickedSerials are a delivery item's picked lines as "line batch
// quantity serial numbers" each, "-" for none.
func pickedSerials(t *testing.T, item map[string]any) string {
	t.Helper()
	lines := rows(t, item, "picked_lines")
	if len(lines) == 0 {
		return "-"
	}
	var out []string
	for _, l := range lines {
		out = append(out, fmt.Sprintf("%v %v %v %v", l["line_no"], l["batch_number"], l["quantity"].(map[string]any)["value"], l["serial_numbers"]))
	}
	return strings.Join(out, "; ")
}

// TestPickSerials: Wade picks the gauge's G2 and G1, on one line without
// a batch, and the valve's V-2 from V1; the items show the serial numbers
// sorted, the event carries them, and the goods issue with no body issues
// them, leaving G3 and V-1 in stock.
func TestPickSerials(t *testing.T) {
	e := setupTracked(t)
	id, tag := e.delivered(t, e.order(t, false, e.ofMaterial(e.gauge, "2 EA"), e.ofMaterial(e.valve, "1 EA")))
	got, tag := e.Must(200, "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{pickSerials(t, "1 2 EA", "- 2 G2,G1"),
		pickSerials(t, "2 1 EA", "V1 1 V-2")}}), tag)
	for i, want := range []string{"1 <nil> 2 [G1 G2]", "1 V1 1 [V-2]"} {
		if l := pickedSerials(t, rows(t, got, "items")[i]); l != want {
			t.Errorf("item %d's picked lines: got %s, want %s", i+1, l, want)
		}
	}
	ev := e.events(t, id)
	if l, _ := json.Marshal(ev[len(ev)-1]["items"].([]any)[0].(map[string]any)["picked_lines"]); !strings.Contains(string(l), `"serial_numbers":["G1","G2"]`) {
		t.Errorf("the event's first item's picked lines: got %s, want G1 and G2", l)
	}
	issued, _ := e.Must(200, "POST", deliveries+"/"+id+":postGoodsIssue", "", tag)
	for i, want := range []string{`1 2 <nil> ["G1","G2"]`, `2 1 V1 ["V-2"]`} {
		if l := issueLines(t, rows(t, issued, "items")[i]); l != want {
			t.Errorf("item %d's issue lines: got %s, want %s", i+1, l, want)
		}
	}
	if got := e.inStock(t, e.gauge) + " " + e.inStock(t, e.valve); got != "G3 V-1" {
		t.Errorf("the serial numbers in stock: got %s, want G3 V-1", got)
	}
}

// TestPickSerialsRefused: a line of a material without batches names
// none and one of a batch-managed material one; serial numbers are of a
// serial-managed material, one per whole unit, each named once in the
// delivery's picks and in stock at its storage location. Nothing changes;
// item 3 picked anew may take what it named itself.
func TestPickSerialsRefused(t *testing.T) {
	e := setupTracked(t)
	order := e.order(t, false, e.ofMaterial(e.gauge, "2 EA"), e.ofMaterial(e.sealant, "1 EA"), e.ofMaterial(e.gauge, "1 EA"),
		e.ofMaterial(e.valve, "1 EA"))
	id, tag := e.delivered(t, order)
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", mustJSON(t, map[string]any{"items": []any{pickSerials(t, "3 1 EA", "- 1 G3")}}), tag)
	body := func(items ...map[string]any) string { return mustJSON(t, map[string]any{"items": items}) }
	for _, c := range []struct {
		name, body, code, field string
	}{
		{"a batch of the gauge", body(pickSerials(t, "1 2 EA", "L1 2 G1,G2")), "shipping.batch_not_allowed", "items[0].lines[0].batch_number"},
		{"no batch of the valve", body(pickSerials(t, "4 1 EA", "- 1 V-1")), "shipping.batch_required", "items[0].lines[0].batch_number"},
		{"serial numbers of the sealant", body(pickSerials(t, "2 1 EA", "L1 1 L-1")), "shipping.serial_not_allowed", "items[0].lines[0].serial_numbers"},
		{"one serial number for two", body(pickSerials(t, "1 2 EA", "- 2 G1")), "shipping.serial_count_mismatch", "items[0].lines[0].serial_numbers"},
		{"half a gauge", body(pickSerials(t, "1 2 EA", "- 1.5 G1,G2", "- 0.5 G3")), "shipping.serial_count_mismatch",
			"items[0].lines[0].quantity.value"},
		{"one twice", body(pickSerials(t, "1 2 EA", "- 1 G1", "- 1 G1")), "shipping.serial_repeated", "items[0].lines[1].serial_numbers[0]"},
		{"item 3's", body(pickSerials(t, "1 2 EA", "- 2 G1,G3")), "shipping.serial_repeated", "items[0].lines[0].serial_numbers[1]"},
		{"not in stock", body(pickSerials(t, "1 2 EA", "- 2 G1,G9")), "shipping.serial_not_in_stock", "items[0].lines[0].serial_numbers[1]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if f := field(e.Problem(422, c.code, "POST", deliveries+"/"+id+":pick", c.body, tag)); f != c.field {
				t.Errorf("the field: got %v, want %v", f, c.field)
			}
		})
	}
	if _, afterTag := e.Must(200, "GET", deliveries+"/"+id, "", ""); afterTag != tag {
		t.Errorf("the delivery after the refusals: got %s, want %s", afterTag, tag)
	}
	got, _ := e.Must(200, "POST", deliveries+"/"+id+":pick", body(pickSerials(t, "1 2 EA", "- 2 G3,G1"), pickSerials(t, "3 1 EA", "- 1 G2")), tag)
	if l := pickedSerials(t, rows(t, got, "items")[0]); l != "1 <nil> 2 [G1 G3]" {
		t.Errorf("item 1 taking item 3's G3 as item 3 is picked anew: got %s, want 1 <nil> 2 [G1 G3]", l)
	}
}

// TestPickSerialsDatabaseFailures: every database error of a pick naming
// serial numbers is answered as an error, as is inventory's read of them
// outside a unit of work.
func TestPickSerialsDatabaseFailures(t *testing.T) {
	e := setupTracked(t)
	h := endpoints(t)
	id, tag := e.delivered(t, e.order(t, false, e.ofMaterial(e.gauge, "1 EA")))
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "pick naming serial numbers", func(ctx context.Context) error {
		_, err := h.PickOutboundDelivery(ctx, &gen.OutboundDeliveryPick{Items: []gen.OutboundDeliveryPickItem{{ItemNo: 1,
			Quantity: gen.Quantity{Value: "1", Unit: "EA"}, Lines: []gen.OutboundDeliveryPickLine{{Quantity: gen.Quantity{Value: "1", Unit: "EA"},
				SerialNumbers: []string{"G1"}}}}}}, gen.PickOutboundDeliveryParams{ID: uuid.MustParse(id), IfMatch: tag})
		return err
	})
	if _, err := h.Stock.HeldSerials(context.Background(), uuid.MustParse(e.gauge), e.p1, e.s1, []string{"G1"}); !errors.Is(err, reqctx.ErrOutsideRequest) {
		t.Errorf("serial numbers held outside a unit of work: got %v, want %v", err, reqctx.ErrOutsideRequest)
	}
}
