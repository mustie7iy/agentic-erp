package inventory_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
)

// batchCountSetup is batchSetup with the permission to post a count's
// differences, and 10 of the sealant's L1 and 5 of its L2 at S1 of P1.
func batchCountSetup(t *testing.T) batchEnv {
	t.Helper()
	e := batchEnv{env: setupConfigured(t, valued, append([]string{"inventory.count.post"}, batchPerms...)...)}
	e.sealant = e.batchMaterial(t, "Thread sealant")
	e.l1 = e.batch(t, e.sealant, "L1", "2026-11-01", "2027-05-01")["id"].(string)
	e.l2 = e.batch(t, e.sealant, "L2", "2026-11-10", "")["id"].(string)
	e.post(t, "561", e.of(e.l1, "10", nil), e.of(e.l2, "5", nil))
	return e
}

// batchItems are a document's items as "no batch book counted added".
func batchItems(t *testing.T, d map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range rows(t, d, "items") {
		counted := "-"
		if c, ok := it["counted_quantity"].(map[string]any); ok {
			counted = fmt.Sprint(c["value"])
		}
		out = append(out, fmt.Sprintf("%v %v %v %v %v", it["item_no"], it["batch_number"], it["book_quantity"].(map[string]any)["value"], counted,
			it["added"]))
	}
	return strings.Join(out, "; ")
}

// enterBatch enters counts of the document's items at its version, wanting
// status; an entry is either {"item_no": n, ...} or a batch found.
func (e env) enterBatch(t *testing.T, id string, status int, items ...map[string]any) map[string]any {
	t.Helper()
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	code, got, _ := e.Do("POST", counts+"/"+id+":enterCount", mustJSON(t, map[string]any{"items": items}), tag)
	if code != status {
		t.Fatalf("enter counts: got %d %v, want %d", code, got, status)
	}
	return got
}

// countOf is an entry of a quantity in EA, of an item (no) or of a batch
// found (material and batch number).
func countOf(no int, material, batch, qty string) map[string]any {
	en := map[string]any{"quantity": map[string]any{"value": qty, "unit": "EA"}}
	if no != 0 {
		en["item_no"] = no
	}
	if material != "" {
		en["material_id"] = material
	}
	if batch != "" {
		en["batch_number"] = batch
	}
	return en
}

// TestCountByBatch (S2c5; V397): a count of a batch-managed material has
// an item for each batch the book holds at the location, in batch number
// order, with its book; a batch found there that the book does not hold
// is entered as an item the count adds, of book zero; the differences post
// per batch, each 701 or 702 line naming its batch at the material's
// price, so each batch's stock is its count; the audit names the batches.
func TestCountByBatch(t *testing.T) {
	e := batchCountSetup(t)
	l3 := e.batch(t, e.sealant, "L3", "2026-11-12", "")["id"].(string)
	d := e.count(t, e.sealant)
	id := d["id"].(string)
	if got, want := batchItems(t, d), "1 L1 10 - false; 2 L2 5 - false"; got != want {
		t.Fatalf("the document's items: got %s, want %s", got, want)
	}
	if got := rows(t, d, "items")[0]["batch_id"]; got != e.l1 {
		t.Errorf("item 1's batch: got %v, want %s", got, e.l1)
	}
	got := e.enterBatch(t, id, 200, countOf(1, "", "", "8"), countOf(0, e.sealant, "L3", "2"))
	if got, want := batchItems(t, got), "1 L1 10 8 false; 2 L2 5 - false; 3 L3 0 2 true"; got != want {
		t.Fatalf("after the first entry: got %s, want %s", got, want)
	}
	if got["status"] != "counting" {
		t.Errorf("the status with item 2 uncounted: got %v, want counting", got["status"])
	}
	got = e.enterBatch(t, id, 200, countOf(2, "", "", "5"))
	if got["status"] != "counted" {
		t.Fatalf("the status: got %v, want counted", got["status"])
	}
	posted := e.postDiffs(t, id, 200)
	if got, want := diffs(t, posted), "1 -2 -2.00 true; 2 0 0.00 false; 3 2 2.00 true"; got != want {
		t.Errorf("the differences: got %s, want %s", got, want)
	}
	byBatch, byLocation := e.byBatch(t)
	if want := "S1 L1 8, S1 L2 5, S1 L3 2"; byBatch != want {
		t.Errorf("the stock by batch: got %s, want %s", byBatch, want)
	}
	if want := "S1 15"; byLocation != want {
		t.Errorf("the stock: got %s, want %s", byLocation, want)
	}
	for no, want := range map[int]string{0: "1:L1:-2", 2: "1:L3:2"} {
		md, _ := e.Must(200, "GET", docs+"/"+rows(t, posted, "items")[no]["material_document_id"].(string), "", "")
		if got := batchLines(md); got != want {
			t.Errorf("item %d's material document: got %s, want %s", no+1, got, want)
		}
	}
	audit := e.audits(t, id, "inventory.count_document.count")
	items := audit[0]["items"].([]any)
	if got := items[2].(map[string]any); got["batch_id"] != l3 || got["batch_number"] != "L3" || got["added"] != true {
		t.Errorf("the audit's added item: got %v, want batch L3 added", got)
	}
}

// TestCountByBatchRefused (S2c5): a batch-managed material holding no
// batch's stock at the location is refused, as is a document of more
// items than it holds; an entry names an item or a batch found, not both
// nor neither; a batch found is of a material the document counts, not
// handed over, and manages in batches, one of its batches, not an item
// already, and named once; a recount document takes all of a material's
// batches.
func TestCountByBatchRefused(t *testing.T) {
	e := batchCountSetup(t)
	empty := e.batchMaterial(t, "Empty sealant")
	e.batch(t, empty, "E1", "2026-11-01", "")
	status, p, _ := e.Do("POST", counts, e.countBody(t, e.p1, e.s2, e.sealant), "")
	if status != 422 || p["code"] != "inventory.no_batch_stock" || field(p) != "items[0].material_id" {
		t.Errorf("a count of the sealant where it holds no batch: got %d %v %v, want 422 inventory.no_batch_stock naming items[0].material_id",
			status, p["code"], field(p))
	}
	t.Run("too many items", func(t *testing.T) {
		inventory.SetMaxCountItems(t, 2)
		status, p, _ := e.Do("POST", counts, e.countBody(t, e.p1, e.s1, e.sealant, e.bracket), "")
		if status != 422 || p["code"] != "inventory.too_many_items" {
			t.Errorf("three items where two are the most: got %d %v, want 422 inventory.too_many_items", status, p["code"])
		}
	})
	e.post(t, "561", e.item("4", "EA", nil))
	id := e.count(t, e.sealant, e.bracket)["id"].(string) // items L1, L2 and the bracket
	for name, c := range map[string]struct {
		entries     []map[string]any
		status      int
		code, field string
	}{
		"both":                   {[]map[string]any{countOf(1, e.sealant, "L3", "1")}, 422, "inventory.item_required", "items[0].item_no"},
		"neither":                {[]map[string]any{countOf(0, "", "", "1")}, 422, "inventory.item_required", "items[0].item_no"},
		"no batch number":        {[]map[string]any{countOf(0, e.sealant, "", "1")}, 422, "inventory.item_required", "items[0].item_no"},
		"a material not counted": {[]map[string]any{countOf(0, empty, "E1", "1")}, 422, "inventory.material_not_counted", "items[0].material_id"},
		"a material without batches": {[]map[string]any{countOf(0, e.bracket, "L1", "1")}, 422, "inventory.batch_not_allowed",
			"items[0].batch_number"},
		"an unknown batch": {[]map[string]any{countOf(0, e.sealant, "L9", "1")}, 422, "inventory.batch_invalid", "items[1].batch_number"},
		"a batch that is an item": {[]map[string]any{countOf(0, e.sealant, "L2", "1")}, 422, "inventory.batch_counted",
			"items[0].batch_number"},
		"a batch twice": {[]map[string]any{countOf(0, e.sealant, "L9", "1"), countOf(0, e.sealant, "L9", "1")}, 422, "inventory.duplicate_item",
			"items[1].batch_number"},
		"too many items": {[]map[string]any{countOf(0, e.sealant, "L9", "1")}, 422, "inventory.too_many_items", "items"},
	} {
		t.Run(name, func(t *testing.T) {
			entries := c.entries
			if name == "an unknown batch" {
				entries = append([]map[string]any{countOf(1, "", "", "10")}, entries...)
			}
			if name == "too many items" {
				inventory.SetMaxCountItems(t, 3)
			}
			_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
			status, p, _ := e.Do("POST", counts+"/"+id+":enterCount", mustJSON(t, map[string]any{"items": entries}), tag)
			if status != c.status || p["code"] != c.code || field(p) != c.field {
				t.Errorf("got %d %v %v, want %d %s naming %s", status, p["code"], field(p), c.status, c.code, c.field)
			}
		})
	}
	if got := e.enterBatch(t, id, 200, countOf(1, "", "", "10"), countOf(2, "", "", "5"), countOf(3, "", "", "4")); got["status"] != "counted" {
		t.Fatalf("the counts: got %v, want counted", got["status"])
	}
	if got, _ := e.recountDoc(t, id, 422, 2); got["code"] != "inventory.batches_together" || !strings.Contains(fmt.Sprint(got["detail"]), "Item 1 ") {
		t.Errorf("L2 handed over without L1: got %v %v, want inventory.batches_together naming item 1", got["code"], got["detail"])
	}
	e.recountDoc(t, id, 201, 1, 2)
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	e.Must(200, "POST", counts+"/"+id+":recount", `{"items": [{"item_no": 3}]}`, tag) // the bracket: the first is counting again
	_, tag = e.Must(200, "GET", counts+"/"+id, "", "")
	status, p, _ = e.Do("POST", counts+"/"+id+":enterCount", mustJSON(t, map[string]any{"items": []any{countOf(0, e.sealant, "L9", "1")}}), tag)
	if status != 422 || p["code"] != "inventory.material_not_counted" {
		t.Errorf("a batch found of a material the first handed over: got %d %v, want 422 inventory.material_not_counted", status, p["code"])
	}
}

// TestBatchRecountDocument (S2c5, S2d5): a batch's item, and one the count
// added, handed to a recount document are counted there as the same
// batches, the added one still added; the recount document adds a batch
// it finds itself.
func TestBatchRecountDocument(t *testing.T) {
	e := batchCountSetup(t)
	e.batch(t, e.sealant, "L3", "2026-11-12", "")
	e.batch(t, e.sealant, "L4", "2026-11-13", "")
	id := e.count(t, e.sealant)["id"].(string)
	e.enterBatch(t, id, 200, countOf(1, "", "", "9"), countOf(2, "", "", "5"), countOf(0, e.sealant, "L3", "1"))
	recount, _ := e.recountDoc(t, id, 201, 1, 2, 3)
	if got, want := batchItems(t, recount), "1 L1 10 - false; 2 L2 5 - false; 3 L3 0 - true"; got != want {
		t.Fatalf("the recount document's items: got %s, want %s", got, want)
	}
	rid := recount["id"].(string)
	got := e.enterBatch(t, rid, 200, countOf(1, "", "", "10"), countOf(2, "", "", "5"), countOf(3, "", "", "1"), countOf(0, e.sealant, "L4", "2"))
	if got, want := batchItems(t, got), "1 L1 10 10 false; 2 L2 5 5 false; 3 L3 0 1 true; 4 L4 0 2 true"; got != want {
		t.Errorf("the recount document counted: got %s, want %s", got, want)
	}
	if got := diffs(t, e.postDiffs(t, rid, 200)); got != "1 0 0.00 false; 2 0 0.00 false; 3 1 1.00 true; 4 2 2.00 true" {
		t.Errorf("the recount document's differences: got %s", got)
	}
}

// TestCountByBatchFailures: the database errors of a batch count's
// creation and of a batch found are answered as errors.
func TestCountByBatchFailures(t *testing.T) {
	e := batchCountSetup(t)
	h := endpoints(t)
	e.batch(t, e.sealant, "L3", "2026-11-12", "")
	id := uuid.MustParse(e.count(t, e.sealant)["id"].(string))
	_, tag := e.Must(200, "GET", counts+"/"+id.String(), "", "")
	sealant, l3 := uuid.MustParse(e.sealant), "L3"
	other := e.batchMaterial(t, "Other sealant")
	e.batch(t, other, "O1", "2026-11-01", "")
	e.post(t, "561", e.of("", "3", map[string]any{"material_id": other, "batch_id": e.batch(t, other, "O2", "2026-11-01", "")["id"]}))
	calls := map[string]func(ctx context.Context) error{
		"create": func(ctx context.Context) error {
			_, err := h.CreatePhysicalInventoryDocument(ctx, &gen.PhysicalInventoryDocumentCreate{PlantID: e.p1, StorageLocationID: e.s1,
				Items: []gen.PhysicalInventoryItemInput{{MaterialID: uuid.MustParse(other)}}}, gen.CreatePhysicalInventoryDocumentParams{})
			return err
		},
		"a batch found": func(ctx context.Context) error {
			_, err := h.EnterPhysicalInventoryCount(ctx, &gen.PhysicalInventoryCountEntry{Items: []gen.PhysicalInventoryCountInput{{
				MaterialID: gen.NewOptUUID(sealant), BatchNumber: gen.NewOptString(l3), Quantity: gen.Quantity{Value: "1", Unit: "EA"}}}},
				gen.EnterPhysicalInventoryCountParams{ID: id, IfMatch: tag})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) { apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call) })
	}
}
