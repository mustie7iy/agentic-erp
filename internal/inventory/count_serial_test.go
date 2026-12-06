package inventory_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
)

// serialCountSetup is serialSetup with the permission to post a count's
// differences, and gauges G1, G2 and G3 in stock at S1 of P1, G4 issued
// (in no stock) and G5 at S2.
func serialCountSetup(t *testing.T) serialEnv {
	t.Helper()
	e := serialEnv{env: setupWith(t, append([]string{"inventory.count.write", "inventory.count.post"}, perms...)...)}
	e.gauge = e.serialMaterial(t, "Pressure gauge")
	e.post(t, "501", e.of(nil, "G1", "G2", "G3", "G4"), e.of(map[string]any{"storage_location_id": e.s2}, "G5"))
	e.post(t, "201", e.of(map[string]any{"cost_center_id": e.c1}, "G4"))
	return e
}

// unitsOf are an item's units as "number:book:found:moved", found "-"
// until counted, moved whether a material document names it.
func unitsOf(t *testing.T, d map[string]any, no int) string {
	t.Helper()
	var out []string
	for _, s := range rows(t, rows(t, d, "items")[no-1], "serial_numbers") {
		found := "-"
		if f, ok := s["found"]; ok {
			found = fmt.Sprint(f)
		}
		_, moved := s["material_document_number"].(string)
		out = append(out, fmt.Sprintf("%v:%v:%v:%v", s["serial_number"], s["book"], found, moved))
	}
	return strings.Join(out, " ")
}

// unitsCounted is an entry of item no finding the units named.
func unitsCounted(no int, numbers ...string) map[string]any {
	en := countOf(no, "", "", fmt.Sprint(len(numbers)))
	en["serial_numbers"] = numbers
	return en
}

// TestCountBySerial (S2c6; V412): a count of a serial-managed material
// lists the units in stock at the location by serial number as its book;
// its count names the units found: a unit of the book not found leaves
// stock by a 702, a unit found besides the book (issued earlier) enters it
// by a 701, each naming its unit, so the quantity matches the book and the
// item names no document while each unit moved names its own; the audit
// names the units.
func TestCountBySerial(t *testing.T) {
	e := serialCountSetup(t)
	d := e.count(t, e.gauge)
	id := d["id"].(string)
	if got, want := unitsOf(t, d, 1), "G1:true:-:false G2:true:-:false G3:true:-:false"; got != want {
		t.Fatalf("the book's units: got %s, want %s", got, want)
	}
	counted := e.enterBatch(t, id, 200, unitsCounted(1, "G4", "G1", "G2"))
	if got, want := unitsOf(t, counted, 1), "G1:true:true:false G2:true:true:false G3:true:false:false G4:false:true:false"; got != want {
		t.Fatalf("the units counted: got %s, want %s", got, want)
	}
	posted := e.postDiffs(t, id, 200)
	if got, want := diffs(t, posted), "1 0 0.00 false"; got != want {
		t.Errorf("the difference: got %s, want %s", got, want)
	}
	if got, want := unitsOf(t, posted, 1), "G1:true:true:false G2:true:true:false G3:true:false:true G4:false:true:true"; got != want {
		t.Errorf("the units posted: got %s, want %s", got, want)
	}
	if got, want := e.places(t, ""), "G1:S1 G2:S1 G3:none G4:S1 G5:S2"; got != want {
		t.Errorf("the gauges: got %s, want %s", got, want)
	}
	for _, c := range []struct{ unit, want string }{{"G3", "702 1:-1:[G3]"}, {"G4", "701 1:1:[G4]"}} {
		var doc string
		for _, s := range rows(t, rows(t, posted, "items")[0], "serial_numbers") {
			if s["serial_number"] == c.unit {
				doc = s["material_document_id"].(string)
			}
		}
		md, _ := e.Must(200, "GET", docs+"/"+doc, "", "")
		if got := fmt.Sprint(md["movement_type"], " ", serialLines(md)); got != c.want {
			t.Errorf("%s's material document: got %s, want %s", c.unit, got, c.want)
		}
	}
	audit := e.audits(t, id, "inventory.count_document.count")
	units := audit[0]["items"].([]any)[0].(map[string]any)["serial_numbers"].([]any)
	if got := units[3].(map[string]any); got["number"] != "G4" || got["book"] != false || got["found"] != true {
		t.Errorf("the audit's unit found: got %v, want G4 found besides the book", got)
	}
}

// TestSerialRecount (S2c6, S2d2, S2d5): a recount counts the units again,
// the book's not counted yet and one found besides it no longer found,
// and its event names the units the count set aside found; a recount
// document lists the book's units, and its count posts the unit not found.
func TestSerialRecount(t *testing.T) {
	e := serialCountSetup(t)
	id := e.count(t, e.gauge)["id"].(string)
	e.enterBatch(t, id, 200, unitsCounted(1, "G1", "G4"))
	again := e.recount(t, id, 200, 1)
	if got, want := unitsOf(t, again, 1), "G1:true:-:false G2:true:-:false G3:true:-:false G4:false:false:false"; got != want {
		t.Errorf("the units sent for a recount: got %s, want %s", got, want)
	}
	recounted := rows(t, e.audits(t, id, "inventory.count_document.recount")[0], "recounted")
	if got := fmt.Sprint(recounted[0]["serial_numbers"]); got != "[G1 G4]" {
		t.Errorf("the units the count set aside found: got %s, want [G1 G4]", got)
	}
	e.enterBatch(t, id, 200, unitsCounted(1, "G1", "G2", "G3"))
	if got, want := diffs(t, e.postDiffs(t, id, 200)), "1 0 0.00 false"; got != want {
		t.Errorf("the recount's difference: got %s, want %s", got, want)
	}
	if got, want := e.places(t, ""), "G1:S1 G2:S1 G3:S1 G4:none G5:S2"; got != want {
		t.Errorf("the gauges after a count matching the book: got %s, want %s", got, want)
	}
	second := e.count(t, e.gauge)["id"].(string)
	e.enterBatch(t, second, 200, unitsCounted(1, "G1"))
	recount, _ := e.recountDoc(t, second, 201, 1)
	if got, want := unitsOf(t, recount, 1), "G1:true:-:false G2:true:-:false G3:true:-:false"; got != want {
		t.Fatalf("the recount document's units: got %s, want %s", got, want)
	}
	rid := recount["id"].(string)
	e.enterBatch(t, rid, 200, unitsCounted(1, "G1", "G2"))
	if got, want := diffs(t, e.postDiffs(t, rid, 200)), "1 -1 -1.00 true"; got != want {
		t.Errorf("the recount document's difference: got %s, want %s", got, want)
	}
	if got, want := e.places(t, ""), "G1:S1 G2:S1 G3:none G4:none G5:S2"; got != want {
		t.Errorf("the gauges after the recount document: got %s, want %s", got, want)
	}
}

// TestCountBySerialRefused (S2c6): a material managed both in batches and
// by serial number is not counted; a count of a serial-managed material
// names a serial number for each whole unit found, each once, one of the
// material's, in stock at the location or in none; another material's
// count names none.
func TestCountBySerialRefused(t *testing.T) {
	e := serialCountSetup(t)
	both, _ := e.Must(201, "POST", "/v1/materials", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "description": "Tracked valve",
		"base_unit": "EA", "material_type": "trading_good", "material_group": "GAUGES", "confirm_duplicate": true, "serial_managed": true,
		"batch_managed": true, "plants": []any{map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}}}}), "")
	e.Approve(t, both["pending_change_id"].(string))
	status, p, _ := e.Do("POST", counts, e.countBody(t, e.p1, e.s1, both["id"].(string)), "")
	if status != 422 || p["code"] != "inventory.serial_not_supported" || field(p) != "items[0].material_id" {
		t.Errorf("a count of a material managed both ways: got %d %v %v, want 422 inventory.serial_not_supported", status, p["code"], field(p))
	}
	e.post(t, "561", e.item("4", "EA", nil))
	id := e.count(t, e.gauge, e.bracket)["id"].(string)
	part := countOf(1, "", "", "1.5")
	part["serial_numbers"] = []string{"G1"}
	bracket := countOf(2, "", "", "4")
	bracket["serial_numbers"] = []string{"G1"}
	for name, c := range map[string]struct {
		entry       map[string]any
		status      int
		code, field string
	}{
		"fewer than the units":      {unitsCounted(1, "G1"), 422, "inventory.serial_required", "items[0].serial_numbers"},
		"a part of a unit":          {part, 422, "inventory.serial_quantity", "items[0].quantity"},
		"a unit twice":              {unitsCounted(1, "G1", "G1"), 422, "inventory.serial_repeated", "items[0].serial_numbers[1]"},
		"an unknown unit":           {unitsCounted(1, "G9"), 422, "inventory.serial_unknown", "items[0].serial_numbers[0]"},
		"a unit elsewhere":          {unitsCounted(1, "G5"), 409, "inventory.serial_elsewhere", "<nil>"},
		"a material without serial": {bracket, 422, "inventory.serial_not_allowed", "items[0].serial_numbers"},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "fewer than the units" {
				c.entry["quantity"] = map[string]any{"value": "2", "unit": "EA"}
			}
			_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
			status, p, _ := e.Do("POST", counts+"/"+id+":enterCount", mustJSON(t, map[string]any{"items": []any{c.entry}}), tag)
			if status != c.status || p["code"] != c.code || fmt.Sprint(field(p)) != c.field {
				t.Errorf("got %d %v %v, want %d %s naming %q", status, p["code"], field(p), c.status, c.code, c.field)
			}
		})
	}
	if got := e.enterBatch(t, id, 200, countOf(1, "", "", "0"), countOf(2, "", "", "4")); got["status"] != "counted" {
		t.Errorf("nothing found: got %v, want counted", got["status"])
	}
}

// TestCountBySerialInTransit (S2c6 with S2g3): a unit a stock transport
// order's goods issue put in transit is in no stock but on its way to the
// receiving plant, so a count at the supplying location naming it is
// refused as one elsewhere (409 inventory.serial_elsewhere, naming the
// transit) and its book holds only the unit left; once the order's goods
// receipt takes it in at the receiving location, that location's count
// finds it in its book.
func TestCountBySerialInTransit(t *testing.T) {
	e := stoSerialSetup(t)
	e.move(t, "postGoodsIssue", 200, units(1, "G1", "G2"))
	d := e.count(t, e.gauge)
	if got, want := unitsOf(t, d, 1), "G3:true:-:false"; got != want {
		t.Errorf("the supplying location's book: got %s, want %s", got, want)
	}
	id := d["id"].(string)
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	status, p, _ := e.Do("POST", counts+"/"+id+":enterCount", mustJSON(t, map[string]any{"items": []any{unitsCounted(1, "G1")}}), tag)
	if status != 409 || p["code"] != "inventory.serial_elsewhere" {
		t.Errorf("a count naming a unit in transit: got %d %v, want 409 inventory.serial_elsewhere", status, p["code"])
	}
	if detail := fmt.Sprint(p["detail"]); !strings.Contains(detail, "in transit") {
		t.Errorf("the refusal's detail: got %q, want it to say the unit is in transit", detail)
	}
	if got := e.enterBatch(t, id, 200, unitsCounted(1, "G3")); got["status"] != "counted" {
		t.Errorf("the unit left counted: got %v, want counted", got["status"])
	}
	e.move(t, "postGoodsReceipt", 200, units(1, "G1", "G2"))
	there, _ := e.Must(201, "POST", counts, e.countBody(t, e.p2, e.s3, e.gauge), "")
	if got, want := unitsOf(t, there, 1), "G1:true:-:false G2:true:-:false"; got != want {
		t.Errorf("the receiving location's book: got %s, want %s", got, want)
	}
}

// TestCountBySerialFailures: the database errors of a serial count's
// creation, entry, recounts and posting are answered as errors.
func TestCountBySerialFailures(t *testing.T) {
	e := serialCountSetup(t)
	h := endpoints(t)
	gauge := uuid.MustParse(e.gauge)
	create := func(ctx context.Context) error {
		_, err := h.CreatePhysicalInventoryDocument(ctx, &gen.PhysicalInventoryDocumentCreate{PlantID: e.p1, StorageLocationID: e.s1,
			Items: []gen.PhysicalInventoryItemInput{{MaterialID: gauge}}}, gen.CreatePhysicalInventoryDocumentParams{})
		return err
	}
	t.Run("create", func(t *testing.T) { apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "create", create) })
	id := e.count(t, e.gauge)["id"].(string)
	doc := uuid.MustParse(id)
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	t.Run("enter", func(t *testing.T) {
		apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "enter", func(ctx context.Context) error {
			_, err := h.EnterPhysicalInventoryCount(ctx, &gen.PhysicalInventoryCountEntry{Items: []gen.PhysicalInventoryCountInput{{
				ItemNo: gen.NewOptInt32(1), Quantity: gen.Quantity{Value: "2", Unit: "EA"}, SerialNumbers: []string{"G1", "G4"}}}},
				gen.EnterPhysicalInventoryCountParams{ID: doc, IfMatch: tag})
			return err
		})
	})
	e.enterBatch(t, id, 200, unitsCounted(1, "G1", "G4"))
	_, tag = e.Must(200, "GET", counts+"/"+id, "", "")
	items := []gen.PhysicalInventoryRecountInput{{ItemNo: 1}}
	calls := map[string]func(ctx context.Context) error{
		"recount": func(ctx context.Context) error {
			_, err := h.RecountPhysicalInventoryItems(ctx, &gen.PhysicalInventoryRecount{Items: items}, gen.RecountPhysicalInventoryItemsParams{ID: doc,
				IfMatch: tag})
			return err
		},
		"recount document": func(ctx context.Context) error {
			_, err := h.CreatePhysicalInventoryRecountDocument(ctx, &gen.PhysicalInventoryRecount{Items: items},
				gen.CreatePhysicalInventoryRecountDocumentParams{ID: doc, IfMatch: tag})
			return err
		},
		"post": func(ctx context.Context) error {
			_, err := h.PostPhysicalInventoryDifferences(ctx, gen.OptPhysicalInventoryDifferencePosting{}, gen.PostPhysicalInventoryDifferencesParams{ID: doc,
				IfMatch: tag})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) { apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call) })
	}
}

// TestSerialExchangeReasons (S2c6, S2d3): a serial-managed material's
// item posts the movement types of the units it moves, both when it
// exchanges units though its quantity matches, and its reason is checked
// against them: one is required where a type requires it, it is a reason
// of a type the item posts and of each that requires one, and each line
// carries it where it is a reason of the line's type; an item matching the
// book unit by unit names none.
func TestSerialExchangeReasons(t *testing.T) {
	e := serialEnv{env: setupConfigured(t, withCountReasons, append([]string{"inventory.count.write", "inventory.count.post"}, perms...)...)}
	e.gauge = e.serialMaterial(t, "Pressure gauge")
	e.post(t, "501", e.of(nil, "G1", "G2", "G3", "G4"))
	e.post(t, "201", e.of(map[string]any{"cost_center_id": e.c1}, "G4"))
	id := e.count(t, e.gauge)["id"].(string)
	exchange := func(reason string) map[string]any {
		en := unitsCounted(1, "G1", "G2", "G4") // G3 missing, G4 back
		if reason != "" {
			en["reason_code"] = reason
		}
		return en
	}
	same := unitsCounted(1, "G1", "G2", "G3")
	same["reason_code"] = "MISS"
	for name, c := range map[string]struct {
		entry map[string]any
		code  string
	}{
		"no reason for the loss":       {exchange(""), "inventory.movement_reason_required"},
		"a reason of neither type":     {exchange("NOPE"), "inventory.unknown_movement_reason"},
		"the gain's reason alone":      {exchange("FOUND"), "inventory.unknown_movement_reason"},
		"a reason on the book's units": {same, "inventory.reason_without_difference"},
	} {
		t.Run(name, func(t *testing.T) {
			_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
			status, p, _ := e.Do("POST", counts+"/"+id+":enterCount", mustJSON(t, map[string]any{"items": []any{c.entry}}), tag)
			if status != 422 || p["code"] != c.code {
				t.Errorf("got %d %v, want 422 %s", status, p["code"], c.code)
			}
		})
	}
	counted := e.enterBatch(t, id, 200, exchange("MISS"))
	if got := rows(t, counted, "items")[0]["reason_description"]; got != "Missing" {
		t.Errorf("the exchange's reason: got %v, want Missing", got)
	}
	posted := e.postDiffs(t, id, 200)
	if got, want := diffs(t, posted), "1 0 0.00 false"; got != want {
		t.Errorf("units exchanged: got %s, want %s", got, want)
	}
	if got, want := e.unitReasons(t, posted), "G3:702 MISS Missing G4:701 -"; got != want {
		t.Errorf("the units' lines: got %s, want %s", got, want)
	}
	// A gain of one with two units missing names the loss's reason,
	// described as the loss's.
	e.post(t, "501", e.of(nil, "G6", "G7"))
	e.post(t, "201", e.of(map[string]any{"cost_center_id": e.c1}, "G6", "G7"))
	id = e.count(t, e.gauge)["id"].(string) // G1, G2 and G4
	gain := unitsCounted(1, "G1", "G3", "G6", "G7")
	gain["reason_code"] = "MISS"
	if got := rows(t, e.enterBatch(t, id, 200, gain), "items")[0]["reason_description"]; got != "Missing" {
		t.Errorf("a gain's loss reason: got %v, want Missing", got)
	}
}

// TestSerialGainReason (S2c6): where a loss requires no reason, an item
// exchanging units names the gain's, which its 701 carries and its 702
// does not; a reason the posting names is checked as the count's is.
func TestSerialGainReason(t *testing.T) {
	optional := func(c *config.Config) {
		withCountReasons(c)
		c.Inventory.MovementTypes[1].ReasonRequired = false
	}
	e := serialEnv{env: setupConfigured(t, optional, append([]string{"inventory.count.write", "inventory.count.post"}, perms...)...)}
	e.gauge = e.serialMaterial(t, "Pressure gauge")
	e.post(t, "501", e.of(nil, "G1", "G2"))
	e.post(t, "201", e.of(map[string]any{"cost_center_id": e.c1}, "G2"))
	id := e.count(t, e.gauge)["id"].(string)
	found := unitsCounted(1, "G2")
	found["reason_code"] = "FOUND"
	if got := rows(t, e.enterBatch(t, id, 200, found), "items")[0]["reason_description"]; got != "Found elsewhere" {
		t.Errorf("the exchange's reason: got %v, want Found elsewhere", got)
	}
	if got, want := e.unitReasons(t, e.postDiffs(t, id, 200)), "G1:702 - G2:701 FOUND Found elsewhere"; got != want {
		t.Errorf("the units' lines: got %s, want %s", got, want)
	}
	// A reason named as the differences are posted (S2d4) is checked
	// against the units' types alike: MISS, the loss's, of G3 missing.
	e.post(t, "501", e.of(nil, "G3"))
	id = e.count(t, e.gauge)["id"].(string) // G2 and G3
	e.enterBatch(t, id, 200, unitsCounted(1, "G2", "G1"))
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	posted, _ := e.Must(200, "POST", counts+"/"+id+":postDifferences", `{"items": [{"item_no": 1, "reason_code": "MISS"}]}`, tag)
	if got, want := e.unitReasons(t, posted), "G1:701 - G3:702 MISS Missing"; got != want {
		t.Errorf("the units' lines with the posting's reason: got %s, want %s", got, want)
	}
}

// unitReasons are the units a posted item moved as "number:type reason",
// each its material document's.
func (e serialEnv) unitReasons(t *testing.T, posted map[string]any) string {
	t.Helper()
	var out []string
	for _, s := range rows(t, rows(t, posted, "items")[0], "serial_numbers") {
		doc, ok := s["material_document_id"].(string)
		if !ok {
			continue
		}
		md, _ := e.Must(200, "GET", docs+"/"+doc, "", "")
		out = append(out, fmt.Sprintf("%v:%v %s", s["serial_number"], md["movement_type"], reasons(t, md)))
	}
	return strings.Join(out, " ")
}

// TestSerialMovedBeforePosting (S2c6): a unit found in no stock that a
// receipt puts in stock elsewhere before the differences are posted is
// refused by the posting, which posts nothing and leaves the document
// counted: posting locks and checks the units again.
func TestSerialMovedBeforePosting(t *testing.T) {
	e := serialCountSetup(t)
	id := e.count(t, e.gauge)["id"].(string)
	e.enterBatch(t, id, 200, unitsCounted(1, "G1", "G2", "G3", "G4"))
	e.post(t, "501", e.of(map[string]any{"storage_location_id": e.s2}, "G4"))
	_, tag := e.Must(200, "GET", counts+"/"+id, "", "")
	status, p, _ := e.Do("POST", counts+"/"+id+":postDifferences", "", tag)
	if status != 409 || p["code"] != "inventory.serial_in_stock" {
		t.Errorf("posting a unit received elsewhere since: got %d %v, want 409 inventory.serial_in_stock", status, p["code"])
	}
	d, _ := e.Must(200, "GET", counts+"/"+id, "", "")
	if got, want := fmt.Sprint(d["status"], " ", e.places(t, "")), "counted G1:S1 G2:S1 G3:S1 G4:S2 G5:S2"; got != want {
		t.Errorf("after the refusal: got %s, want %s", got, want)
	}
}
