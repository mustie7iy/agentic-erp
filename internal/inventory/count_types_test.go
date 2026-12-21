package inventory_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// typedCount creates a count document at S1 of P1 of the items (material,
// stock type; "" names none) and returns it.
func (e env) typedCount(t *testing.T, items ...[2]string) map[string]any {
	t.Helper()
	got, _ := e.Must(201, "POST", counts, e.typedCountBody(t, items...), "")
	return got
}

func (e env) typedCountBody(t *testing.T, items ...[2]string) string {
	t.Helper()
	out := make([]any, len(items))
	for i, it := range items {
		item := map[string]any{"material_id": it[0]}
		if it[1] != "" {
			item["stock_type"] = it[1]
		}
		out[i] = item
	}
	return mustJSON(t, map[string]any{"plant_id": e.p1, "storage_location_id": e.s1, "items": out})
}

// typedItems are a document's items as "no stock type book".
func typedItems(t *testing.T, d map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range rows(t, d, "items") {
		out = append(out, fmt.Sprintf("%v %v %v", it["item_no"], it["stock_type"], it["book_quantity"].(map[string]any)["value"]))
	}
	return strings.Join(out, "; ")
}

// TestCountByStockType (V356): a count document counts a material in each
// stock type it names, one item each with that type's stock as its book;
// the posting block holds while it is open; each difference posts into or
// out of its item's type, valued at the material's price as any
// difference, so each type's stock is its count; the audit names each
// item's type; a recount document counts the same types.
func TestCountByStockType(t *testing.T) {
	e := countSetup(t)
	e.post(t, "561", e.item("100", "EA", nil))
	e.post(t, "322", e.item("30", "EA", nil))
	e.post(t, "344", e.item("10", "EA", nil))
	d := e.typedCount(t, [2]string{e.bracket, ""}, [2]string{e.bracket, "quality_inspection"}, [2]string{e.bracket, "blocked"})
	id := d["id"].(string)
	if got, want := typedItems(t, d), "1 unrestricted 60; 2 quality_inspection 30; 3 blocked 10"; got != want {
		t.Fatalf("the document's items: got %s, want %s", got, want)
	}
	if status, p, _ := e.Do("POST", docs, body(t, "321", e.item("1", "EA", nil)), ""); status != 409 || p["code"] != "inventory.posting_blocked" {
		t.Errorf("a release while counted: got %d %v, want 409 inventory.posting_blocked", status, p)
	}
	e.enter(t, id, 200, [3]string{"1", "60", "EA"}, [3]string{"2", "28", "EA"}, [3]string{"3", "11", "EA"})
	posted := e.postDiffs(t, id, 200)
	if got, want := diffs(t, posted), "1 0 0.00 false; 2 -2 -4.00 true; 3 1 2.00 true"; got != want {
		t.Errorf("the differences: got %s, want %s", got, want)
	}
	for no, want := range map[int]string{1: "702 quality_inspection -2", 2: "701 blocked 1"} {
		md, _ := e.Must(200, "GET", docs+"/"+rows(t, posted, "items")[no]["material_document_id"].(string), "", "")
		if got := fmt.Sprintf("%v %s", md["movement_type"], stockTypes(t, md)); got != want {
			t.Errorf("item %d's material document: got %s, want %s", no+1, got, want)
		}
	}
	if got := e.byType(t, e.s1, ""); got != "60 / 28 / 11" {
		t.Errorf("the stock: got %s, want 60 / 28 / 11, the counts", got)
	}
	if got := e.valuation(t, e.bracket, e.p1); got != "99 EA 198.00 2.00/1" {
		t.Errorf("the valuation: got %s, want 99 EA 198.00 2.00/1", got)
	}
	audit := e.audits(t, id, "inventory.count_document.post")
	if got := audit[0]["items"].([]any)[1].(map[string]any)["stock_type"]; got != "quality_inspection" {
		t.Errorf("the audit's item 2: got %v, want quality_inspection", got)
	}
	t.Run("recount document", func(t *testing.T) {
		d := e.typedCount(t, [2]string{e.bracket, "blocked"})
		id := d["id"].(string)
		e.enter(t, id, 200, [3]string{"1", "9", "EA"})
		got, _ := e.recountDoc(t, id, 201, 1)
		if items := typedItems(t, got); items != "1 blocked 11" {
			t.Errorf("the recount document's items: got %s, want 1 blocked 11", items)
		}
	})
}

// TestCountByStockTypeRefused (V356): a stock type that is none of the
// three, a material named twice in one type, a serial-managed material in
// another type than unrestricted and a batch-managed one with no batch's
// stock of the type are refused, each naming its field.
func TestCountByStockTypeRefused(t *testing.T) {
	e := serialSetup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	sealant := e.batchMaterial(t, "Thread sealant")
	for name, c := range map[string]struct {
		items       [][2]string
		code, field string
	}{
		"restricted":             {[][2]string{{e.bracket, "restricted"}}, "inventory.unknown_stock_type", "items[0].stock_type"},
		"twice in blocked":       {[][2]string{{e.bracket, "blocked"}, {e.bracket, ""}, {e.bracket, "blocked"}}, "inventory.duplicate_material", "items[2].material_id"},
		"gauges in inspection":   {[][2]string{{e.bracket, ""}, {e.gauge, "quality_inspection"}}, "inventory.serial_not_supported", "items[1].stock_type"},
		"no batch in inspection": {[][2]string{{sealant, "quality_inspection"}}, "inventory.no_batch_stock", "items[0].material_id"},
	} {
		t.Run(name, func(t *testing.T) {
			got := e.Problem(422, c.code, "POST", counts, e.typedCountBody(t, c.items...), "")
			if f := field(got); f != c.field {
				t.Errorf("field: got %v, want %s", f, c.field)
			}
		})
	}
	e.typedCount(t, [2]string{e.bracket, "blocked"}) // nothing blocked: an item of book zero
}

// TestCountBatchByStockType (V356): a batch-managed material counted in
// quality inspection has an item for each batch holding stock there; a
// batch found in it is entered naming the type and added in it; an item's
// entry names no type, and a batch found in a type the document does not
// count the material in is refused; the differences post into the batch's
// stock of the type.
func TestCountBatchByStockType(t *testing.T) {
	e := batchCountSetup(t)
	e.post(t, "322", e.of(e.l1, "4", nil))
	d := e.typedCount(t, [2]string{e.sealant, ""}, [2]string{e.sealant, "quality_inspection"})
	id := d["id"].(string)
	if got, want := typedItems(t, d)+" | "+batchItems(t, d), "1 unrestricted 6; 2 unrestricted 5; 3 quality_inspection 4 | 1 L1 6 - false; 2 L2 5 - false; 3 L1 4 - false"; got != want {
		t.Fatalf("the document's items: got %s, want %s", got, want)
	}
	inspected := func(en map[string]any, stockType string) map[string]any { en["stock_type"] = stockType; return en }
	for name, c := range map[string]struct {
		entry       map[string]any
		code, field string
	}{
		"an item naming a type": {inspected(countOf(1, "", "", "6"), "unrestricted"), "inventory.stock_type_not_allowed", "items[0].stock_type"},
		"a batch found blocked": {inspected(countOf(0, e.sealant, "L2", "1"), "blocked"), "inventory.material_not_counted", "items[0].material_id"},
		"a type of none":        {inspected(countOf(0, e.sealant, "L2", "1"), "restricted"), "inventory.unknown_stock_type", "items[0].stock_type"},
		"L1 again":              {inspected(countOf(0, e.sealant, "L1", "1"), "quality_inspection"), "inventory.batch_counted", "items[0].batch_number"},
	} {
		t.Run(name, func(t *testing.T) {
			got := e.enterBatch(t, id, 422, c.entry)
			if got["code"] != c.code || field(got) != c.field {
				t.Errorf("got %v %v, want %s %s", got["code"], field(got), c.code, c.field)
			}
		})
	}
	got := e.enterBatch(t, id, 200, countOf(1, "", "", "6"), countOf(2, "", "", "5"), countOf(3, "", "", "3"),
		inspected(countOf(0, e.sealant, "L2", "2"), "quality_inspection"))
	if items := typedItems(t, got); items != "1 unrestricted 6; 2 unrestricted 5; 3 quality_inspection 4; 4 quality_inspection 0" {
		t.Fatalf("after the entry: got %s", items)
	}
	e.postDiffs(t, id, 200)
	for batch, want := range map[string]string{e.l1: "6 / 3 / 0", e.l2: "5 / 2 / 0"} {
		page, _ := e.Must(200, "GET", "/v1/batch-stock?material_id="+e.sealant+"&batch_id="+batch, "", "")
		if got := typed(rows(t, page, "items")[0]); got != want {
			t.Errorf("batch %s: got %s, want %s", batch, got, want)
		}
	}
}

// TestCountStockTypesTogether (V356): a recount document takes all of a
// material's items, of every stock type, as of every batch: one counted
// in two types is not recounted by one item, the refusal naming the other.
func TestCountStockTypesTogether(t *testing.T) {
	e := countSetup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	e.post(t, "344", e.item("2", "EA", nil))
	id := e.typedCount(t, [2]string{e.bracket, ""}, [2]string{e.bracket, "blocked"})["id"].(string)
	e.enter(t, id, 200, [3]string{"1", "8", "EA"}, [3]string{"2", "2", "EA"})
	got, _ := e.recountDoc(t, id, 422, 1)
	if got["code"] != "inventory.batches_together" || !strings.Contains(fmt.Sprint(got["detail"]), "Item 2 (material ") ||
		!strings.Contains(fmt.Sprint(got["detail"]), "blocked") {
		t.Errorf("item 1 handed over without item 2: got %v %v, want inventory.batches_together naming item 2, blocked", got["code"], got["detail"])
	}
	if got, _ := e.recountDoc(t, id, 201, 1, 2); typedItems(t, got) != "1 unrestricted 8; 2 blocked 2" {
		t.Errorf("both handed over: got %s, want 1 unrestricted 8; 2 blocked 2", typedItems(t, got))
	}
}

// TestCycleCountByStockType (V356): an open count of a material in two
// stock types is shown once on the cycle count calendar, and a posted
// count of its blocked stock alone is not its cycle count: it stays due.
func TestCycleCountByStockType(t *testing.T) {
	e := calendarSetup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	e.post(t, "344", e.item("2", "EA", nil))
	e.assign(t, e.bracket, e.indicator(t, e.p1, "A", 30))
	id := e.typedCount(t, [2]string{e.bracket, "blocked"})["id"].(string)
	e.enter(t, id, 200, [3]string{"1", "2", "EA"})
	e.postDiffs(t, id, 200)
	n := e.number(t, e.bracket)
	if got, want := e.dueOn(t, 0, gen.ListCycleCountsDueParams{}), "S1 "+n+" A never now"; got != want {
		t.Errorf("after a count of blocked stock alone: got %q, want %q", got, want)
	}
	d := e.typedCount(t, [2]string{e.bracket, ""}, [2]string{e.bracket, "blocked"})
	if got, want := e.calendarOf(t, 0, 0, 1, gen.ListCycleCountCalendarParams{}), fmt.Sprintf("+0 S1 count_open %v", d["number"]); got != want {
		t.Errorf("the calendar while both types are counted: got %q, want %q", got, want)
	}
}
