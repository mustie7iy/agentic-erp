package inventory_test

import (
	"fmt"
	"strings"
	"testing"
)

// TestScrappingFromStockTypes (V354): a 553 scraps stock in quality
// inspection and a 555 blocked stock, each one line of its stock type at
// the item's storage location, valued and posted as a 551 (the stock
// account against scrapping, with the cost center), the valuation's
// quantity and value lowered; the reversal (554, 556) gives the stock back
// into the type it left; unrestricted stock is untouched throughout.
func TestScrappingFromStockTypes(t *testing.T) {
	e := setup(t)
	center := map[string]any{"cost_center_id": e.c1}
	e.post(t, "561", e.item("100", "EA", nil))
	e.post(t, "322", e.item("30", "EA", nil))
	e.post(t, "344", e.item("10", "EA", nil))
	var scrapped []map[string]any
	for _, s := range []struct {
		movementType, qty, lines, entry, stock, valuation string
	}{
		{"553", "5", "quality_inspection -5", "WA 150000:-1000 516000:1000", "60 / 25 / 10", "95 EA 190.00 2.00/1"},
		{"555", "4", "blocked -4", "WA 150000:-800 516000:800", "60 / 25 / 6", "91 EA 182.00 2.00/1"},
	} {
		t.Run(s.movementType, func(t *testing.T) {
			d := e.post(t, s.movementType, e.item(s.qty, "EA", center))
			scrapped = append(scrapped, d)
			if got := stockTypes(t, d); got != s.lines {
				t.Errorf("lines: got %s, want %s", got, s.lines)
			}
			if got := e.entry(t, d); got != s.entry {
				t.Errorf("journal entry: got %s, want %s", got, s.entry)
			}
			if got := e.byType(t, e.s1, ""); got != s.stock {
				t.Errorf("stock: got %s, want %s", got, s.stock)
			}
			if got := e.valuation(t, e.bracket, e.p1); got != s.valuation {
				t.Errorf("valuation: got %s, want %s", got, s.valuation)
			}
		})
	}
	if len(scrapped) != 2 {
		t.Fatalf("scrappings posted: got %d, want 2", len(scrapped))
	}
	for i, r := range []struct{ movementType, lines, stock string }{
		{"554", "quality_inspection 5", "60 / 30 / 6"},
		{"556", "blocked 4", "60 / 30 / 10"},
	} {
		t.Run(r.movementType, func(t *testing.T) {
			id := scrapped[i]["id"].(string)
			_, tag := e.Must(200, "GET", docs+"/"+id, "", "")
			got, _ := e.Must(200, "POST", docs+"/"+id+":reverse", "", tag)
			if s := fmt.Sprintf("%v %s", got["movement_type"], stockTypes(t, got)); s != r.movementType+" "+r.lines {
				t.Errorf("reversal: got %s, want %s %s", s, r.movementType, r.lines)
			}
			if s := e.byType(t, e.s1, ""); s != r.stock {
				t.Errorf("stock: got %s, want %s", s, r.stock)
			}
		})
	}
	if got := e.valuation(t, e.bracket, e.p1); got != "100 EA 200.00 2.00/1" {
		t.Errorf("valuation after both reversals: got %s, want 100 EA 200.00 2.00/1", got)
	}
}

// TestScrappingFromStockTypesRefused (V354): a scrapping out of a stock
// type takes no more than that type holds, naming it, whatever the
// unrestricted stock is; it names a cost center as a 551 does; and a
// serial-managed material, which holds no stock of those types, is
// refused. Nothing is posted.
func TestScrappingFromStockTypesRefused(t *testing.T) {
	e := serialSetup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	e.post(t, "322", e.item("2", "EA", nil))
	center := map[string]any{"cost_center_id": e.c1}
	for _, c := range []struct {
		name, movementType string
		item               map[string]any
		status             int
		code, field, says  string
	}{
		{"more than quality inspection holds", "553", e.item("3", "EA", center), 409, "inventory.insufficient_stock", "", "has 2 EA in quality inspection"},
		{"blocked stock there is none of", "555", e.item("1", "EA", center), 409, "inventory.insufficient_stock", "", "has 0 EA blocked"},
		{"no cost center", "553", e.item("1", "EA", nil), 422, "inventory.cost_center_required", "items[0].cost_center_id", ""},
		{"a serial-managed material", "555", e.of(center, "G1"), 422, "inventory.serial_not_supported", "items[0].material_id", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			status, got, _ := e.Do("POST", docs, body(t, c.movementType, c.item), "")
			if status != c.status || got["code"] != c.code {
				t.Fatalf("got %d %v, want %d %s", status, got, c.status, c.code)
			}
			if c.field != "" && field(got) != c.field {
				t.Errorf("field: got %s, want %s", field(got), c.field)
			}
			if d := fmt.Sprint(got["detail"]); !strings.Contains(d, c.says) {
				t.Errorf("detail: got %q, want it to say %q", d, c.says)
			}
		})
	}
	if got := e.byType(t, e.s1, ""); got != "8 / 2 / 0" {
		t.Errorf("stock: got %s, want 8 / 2 / 0, nothing posted", got)
	}
}

// TestScrappingBatchFromStockTypes (V354): a batch-managed material's
// scrapping out of quality inspection names its batch and takes that
// batch's stock of the type.
func TestScrappingBatchFromStockTypes(t *testing.T) {
	e := batchSetup(t)
	e.post(t, "561", e.of(e.l1, "10", nil), e.of(e.l2, "5", nil))
	e.post(t, "322", e.of(e.l1, "4", nil))
	e.post(t, "553", e.of(e.l1, "3", map[string]any{"cost_center_id": e.c1}))
	status, got, _ := e.Do("POST", docs, body(t, "553", e.of(e.l2, "1", map[string]any{"cost_center_id": e.c1})), "")
	if status != 409 || got["code"] != "inventory.insufficient_stock" {
		t.Errorf("a batch with nothing in quality inspection: got %d %v, want 409 inventory.insufficient_stock", status, got)
	}
	page, _ := e.Must(200, "GET", "/v1/batch-stock?material_id="+e.sealant+"&batch_id="+e.l1, "", "")
	if got := typed(rows(t, page, "items")[0]); got != "6 / 1 / 0" {
		t.Errorf("batch L1: got %s, want 6 / 1 / 0", got)
	}
}
