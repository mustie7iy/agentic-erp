package inventory_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
)

// byType is the bracket's stock at the storage location as "unrestricted
// / quality inspection / blocked", "none" when it is not listed; query
// adds to the list's.
func (e env) byType(t *testing.T, location uuid.UUID, query string) string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/stock?material_id="+e.bracket+"&storage_location_id="+location.String()+query, "", "")
	items := rows(t, page, "items")
	if len(items) == 0 {
		return "none"
	}
	return typed(items[0])
}

// typed is a stock row's quantities as "unrestricted / quality inspection
// / blocked".
func typed(r map[string]any) string {
	q := func(f string) any { return r[f].(map[string]any)["value"] }
	return fmt.Sprintf("%v / %v / %v", q("quantity"), q("quality_inspection_quantity"), q("blocked_quantity"))
}

// stockTypes are a document's lines as "stock type quantity".
func stockTypes(t *testing.T, d map[string]any) string {
	t.Helper()
	var out []string
	for _, l := range rows(t, d, "lines") {
		q := l["quantity"] // a decimal string in the event and the audit
		if m, ok := q.(map[string]any); ok {
			q = m["value"]
		}
		out = append(out, fmt.Sprintf("%v %v", l["stock_type"], q))
	}
	return strings.Join(out, ", ")
}

// TestStockTypes (S1c3): each transfer between stock types moves the
// item's quantity out of one type into another at its storage location,
// two lines of one item, and posts nothing to the ledger; the stock list
// shows each type, now and as at a day; the valuation still counts every
// type; every other movement moves unrestricted stock; the event and the
// audit name each line's type.
func TestStockTypes(t *testing.T) {
	e := setup(t)
	e.post(t, "561", e.item("100", "EA", nil))
	steps := []struct {
		movementType, qty, lines, stock string
	}{
		{"322", "30", "unrestricted -30, quality_inspection 30", "70 / 30 / 0"},
		{"344", "10", "unrestricted -10, blocked 10", "60 / 30 / 10"},
		{"350", "5", "quality_inspection -5, blocked 5", "60 / 25 / 15"},
		{"349", "2", "blocked -2, quality_inspection 2", "60 / 27 / 13"},
		{"343", "3", "blocked -3, unrestricted 3", "63 / 27 / 10"},
		{"321", "7", "quality_inspection -7, unrestricted 7", "70 / 20 / 10"},
	}
	var last map[string]any
	for _, s := range steps {
		t.Run(s.movementType, func(t *testing.T) {
			d := e.post(t, s.movementType, e.item(s.qty, "EA", nil))
			last = d
			if got := stockTypes(t, d); got != s.lines {
				t.Errorf("lines: got %s, want %s", got, s.lines)
			}
			if got := e.lines(t, d); got != "P1:S1 -"+s.qty+" EA ("+s.qty+" EA); P1:S1 "+s.qty+" EA ("+s.qty+" EA)" {
				t.Errorf("locations: got %s, want both at P1:S1", got)
			}
			if got := e.entry(t, d); got != "none" {
				t.Errorf("journal entry: got %s, want none", got)
			}
			if got := e.byType(t, e.s1, ""); got != s.stock {
				t.Errorf("stock: got %s, want %s", got, s.stock)
			}
		})
	}
	if got := e.valuation(t, e.bracket, e.p1); got != "100 EA 200.00 2.00/1" {
		t.Errorf("valuation: got %s, want 100 EA 200.00 2.00/1, every stock type", got)
	}
	if got := e.byType(t, e.s1, "&as_of=2099-12-31"); got != "70 / 20 / 10" {
		t.Errorf("stock as at a later day: got %s, want 70 / 20 / 10", got)
	}
	e.post(t, "561", e.item("4", "EA", map[string]any{"storage_location_id": e.s2}))
	for filter, want := range map[string]string{"": "S1 S2", "unrestricted": "S1 S2", "quality_inspection": "S1", "blocked": "S1", "restricted": ""} {
		t.Run("stock type "+filter, func(t *testing.T) {
			page, _ := e.Must(200, "GET", "/v1/stock?material_id="+e.bracket+"&stock_type="+filter, "", "")
			var got []string
			for _, r := range rows(t, page, "items") {
				got = append(got, fmt.Sprint(r["storage_location_code"]))
			}
			if strings.Join(got, " ") != want {
				t.Errorf("got %v, want %s", got, want)
			}
		})
	}
	issued := e.post(t, "201", e.item("5", "EA", map[string]any{"cost_center_id": e.c1}))
	if got := stockTypes(t, issued); got != "unrestricted -5" {
		t.Errorf("an issue's line: got %s, want unrestricted -5", got)
	}
	if got := e.byType(t, e.s1, ""); got != "65 / 20 / 10" {
		t.Errorf("stock after the issue: got %s, want 65 / 20 / 10", got)
	}
	id := last["id"].(string)
	for name, got := range map[string][]map[string]any{"event": e.events(t, id), "audit": e.audits(t, id, "inventory.material_document.post")} {
		if len(got) != 1 {
			t.Fatalf("%s: got %d, want 1", name, len(got))
		}
		if got := stockTypes(t, got[0]); got != "quality_inspection -7, unrestricted 7" {
			t.Errorf("%s's lines: got %s, want quality_inspection -7, unrestricted 7", name, got)
		}
	}
}

// TestStockTypeShortage (S1c3): a stock type is never taken below zero,
// whatever the location's other types hold, and the refusal names the
// type; an issue takes unrestricted stock alone; nothing is posted.
func TestStockTypeShortage(t *testing.T) {
	e := setup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	e.post(t, "322", e.item("8", "EA", nil))
	for _, c := range []struct {
		name, movementType string
		item               map[string]any
		says               string
	}{
		{"more unrestricted stock than there is", "344", e.item("3", "EA", nil), "has 2 EA unrestricted at plant P1"},
		{"more in quality inspection than there is", "321", e.item("9", "EA", nil), "has 8 EA in quality inspection at plant P1"},
		{"blocked stock there is none of", "343", e.item("1", "EA", nil), "has 0 EA blocked at plant P1"},
		{"an issue of stock in quality inspection", "201", e.item("5", "EA", map[string]any{"cost_center_id": e.c1}), "has 2 EA unrestricted"},
	} {
		t.Run(c.name, func(t *testing.T) {
			status, got, _ := e.Do("POST", docs, body(t, c.movementType, c.item), "")
			if status != 409 || got["code"] != "inventory.insufficient_stock" {
				t.Fatalf("got %d %v, want 409 inventory.insufficient_stock", status, got)
			}
			if d := fmt.Sprint(got["detail"]); !strings.Contains(d, c.says) {
				t.Errorf("detail: got %q, want it to say %q", d, c.says)
			}
		})
	}
	if got := e.byType(t, e.s1, ""); got != "2 / 8 / 0" {
		t.Errorf("stock: got %s, want 2 / 8 / 0, nothing posted", got)
	}
}

// TestStockTypeRefusals (S1c3): a transfer between stock types stays at
// its storage location, names no cost center or amount, and does not
// carry serial numbers yet.
func TestStockTypeRefusals(t *testing.T) {
	e := serialSetup(t)
	e.post(t, "561", e.item("10", "EA", nil))
	for _, c := range []struct {
		name  string
		item  map[string]any
		field string
		code  string
	}{
		{"another storage location", e.item("1", "EA", map[string]any{"to_storage_location_id": e.s2}), "items[0].to_storage_location_id",
			"inventory.transfer_not_allowed"},
		{"another plant", e.item("1", "EA", map[string]any{"to_plant_id": e.p2}), "items[0].to_plant_id", "inventory.transfer_not_allowed"},
		{"a cost center", e.item("1", "EA", map[string]any{"cost_center_id": e.c1}), "items[0].cost_center_id", "inventory.cost_center_not_allowed"},
		{"an amount", e.item("1", "EA", map[string]any{"amount": amount("1.00")}), "items[0].amount", "inventory.amount_not_allowed"},
		{"a serial-managed material", e.of(nil, "G1"), "items[0].material_id", "inventory.serial_not_supported"},
	} {
		t.Run(c.name, func(t *testing.T) {
			status, got, _ := e.Do("POST", docs, body(t, "322", c.item), "")
			if status != 422 || got["code"] != c.code || field(got) != c.field {
				t.Errorf("got %d %v, want 422 %s naming %s", status, got, c.code, c.field)
			}
		})
	}
}

// withTransferReasons is valued with a reason for a move into quality
// inspection (322), QI01 Suspected damage.
func withTransferReasons(c *config.Config) {
	valued(c)
	c.Inventory = config.Inventory{MovementTypes: []config.MovementTypeReasons{
		{MovementType: "322", ReasonRequired: true, Reasons: []config.MovementReason{{Code: "QI01", Description: "Suspected damage"}}}}}
}

// TestStockTypeReversed (S1c3): each of a pair reverses the other, both
// ways: the reversal of a 322 is a 321 naming it, with its reason
// described by the 322's list, and the reversal of a 321 posted on its
// own is a 322 naming it, which, since S1c5, names a reason of its own,
// the 322's, as that type requires; a reversal is not reversed, and the
// stock is back as before each.
func TestStockTypeReversed(t *testing.T) {
	e := setupConfigured(t, withTransferReasons, perms...)
	e.post(t, "561", e.item("10", "EA", nil))
	moved := e.post(t, "322", e.item("4", "EA", map[string]any{"reason_code": "QI01"}))
	released := e.post(t, "321", e.item("1", "EA", nil))
	reverse := func(t *testing.T, id, reqBody string) map[string]any {
		t.Helper()
		_, tag := e.Must(200, "GET", docs+"/"+id, "", "")
		got, _ := e.Must(200, "POST", docs+"/"+id+":reverse", reqBody, tag)
		return got
	}
	_, tag := e.Must(200, "GET", docs+"/"+released["id"].(string), "", "")
	if status, got, _ := e.Do("POST", docs+"/"+released["id"].(string)+":reverse", "", tag); status != 422 || got["code"] != "inventory.movement_reason_required" {
		t.Errorf("the 321's reversal without the 322's required reason: got %d %v, want 422 inventory.movement_reason_required", status, got)
	}
	r1 := reverse(t, released["id"].(string), `{"reason_code": "QI01"}`)
	if got, want := fmt.Sprintf("%v of %v: %s; %v", r1["movement_type"], r1["reversal_of_number"], stockTypes(t, r1), r1["reason_code"]),
		fmt.Sprintf("322 of %v: unrestricted -1, quality_inspection 1; QI01", released["number"]); got != want {
		t.Errorf("the 321's reversal: got %s, want %s", got, want)
	}
	if got := e.byType(t, e.s1, ""); got != "6 / 4 / 0" {
		t.Errorf("stock after reversing the 321: got %s, want 6 / 4 / 0", got)
	}
	r2 := reverse(t, moved["id"].(string), "")
	if got, want := fmt.Sprintf("%v of %v: %s; %s", r2["movement_type"], r2["reversal_of_number"], stockTypes(t, r2), reasons(t, r2)),
		fmt.Sprintf("321 of %v: quality_inspection -4, unrestricted 4; QI01 Suspected damage; QI01 Suspected damage", moved["number"]); got != want {
		t.Errorf("the 322's reversal: got %s, want %s", got, want)
	}
	if got := e.byType(t, e.s1, ""); got != "10 / 0 / 0" {
		t.Errorf("stock after reversing the 322: got %s, want 10 / 0 / 0", got)
	}
	for name, id := range map[string]string{"the 321 that reverses": r2["id"].(string), "the 322 that reverses": r1["id"].(string)} {
		t.Run(name, func(t *testing.T) {
			_, tag := e.Must(200, "GET", docs+"/"+id, "", "")
			status, got, _ := e.Do("POST", docs+"/"+id+":reverse", "", tag)
			if status != 409 || got["code"] != "inventory.cannot_reverse_reversal" {
				t.Errorf("got %d %v, want 409 inventory.cannot_reverse_reversal", status, got)
			}
		})
	}
	status, got, _ := e.Do("POST", docs, body(t, "322", e.item("1", "EA", nil)), "")
	if status != 422 || got["code"] != "inventory.movement_reason_required" {
		t.Errorf("a 322 without its required reason: got %d %v, want 422 inventory.movement_reason_required", status, got)
	}
}

// TestOnlyUnrestrictedAvailable (S1c3): the reads other contexts promise
// and plan from, the plant's stock (the availability check's and the
// planning run's) and a location's (a delivery's pick), and a count's
// book quantity, count unrestricted stock alone.
func TestOnlyUnrestrictedAvailable(t *testing.T) {
	e := countSetup(t)
	h := endpoints(t)
	e.post(t, "561", e.item("10", "EA", nil))
	e.post(t, "561", e.item("5", "EA", map[string]any{"storage_location_id": e.s2}))
	e.post(t, "322", e.item("3", "EA", nil))
	e.post(t, "344", e.item("5", "EA", map[string]any{"storage_location_id": e.s2}))
	material := uuid.MustParse(e.bracket)
	var plant map[uuid.UUID]string
	var held, emptied string
	if err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		if plant, err = h.PlantStock(ctx, e.p1, []uuid.UUID{material}); err != nil {
			return err
		}
		if held, err = h.Held(ctx, material, e.p1, e.s1); err != nil {
			return err
		}
		emptied, err = h.Held(ctx, material, e.p1, e.s2)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, got, want string }{
		{"the plant's stock", plant[material], "7"},
		{"S1's stock", held, "7"},
		{"S2's stock, all of it blocked", emptied, "0"},
	} {
		if c.got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, c.got, c.want)
		}
	}
	count := e.count(t, e.bracket)
	if got := fmt.Sprint(rows(t, count, "items")[0]["book_quantity"].(map[string]any)["value"]); got != "7" {
		t.Errorf("the count's book quantity: got %s, want 7, unrestricted", got)
	}
	if got := e.byType(t, e.s2, ""); got != "0 / 0 / 5" {
		t.Errorf("S2's stock: got %s, want 0 / 0 / 5, listed though none is unrestricted", got)
	}
}

// TestStockTypesRevalued (S1c3): a standard price change revalues the
// stock of every type, which the valuation counts, and a transfer
// between types of a standard-priced material moves no value.
func TestStockTypesRevalued(t *testing.T) {
	e := setup(t)
	bolt := e.material(t, "Hex bolt M10", "raw_material", true)
	got, _ := e.Must(201, "POST", valuations, mustJSON(t, map[string]any{"material_id": bolt, "plant_id": e.p1, "valuation_class": "3000",
		"price_control": "standard", "price": amount("1.00")}), "")
	id := got["id"].(string)
	item := func(qty string) map[string]any { return e.item(qty, "EA", map[string]any{"material_id": bolt}) }
	e.post(t, "561", item("10"))
	for _, mt := range []string{"322", "344"} {
		if d := e.post(t, mt, item("3")); e.entry(t, d) != "none" {
			t.Errorf("%s: got entry %s, want none", mt, e.entry(t, d))
		}
	}
	if got := e.valuation(t, bolt, e.p1); got != "10 EA 10.00 1.00/1" {
		t.Errorf("valuation: got %s, want 10 EA 10.00 1.00/1", got)
	}
	_, tag := e.Must(200, "GET", valuations+"/"+id, "", "")
	changed, _ := e.Must(200, "POST", valuations+"/"+id+":changePrice", mustJSON(t, map[string]any{"price": amount("1.50")}), tag)
	if got := fmt.Sprint(changed["last_price_change"].(map[string]any)["revaluation"].(map[string]any)["amount"]); got != "5.00" {
		t.Errorf("revaluation: got %s, want 5.00, all 10 EA", got)
	}
}

// TestBatchStockTypes (S1c3): a batch's stock is held by stock type as
// its location's is, a transfer between types moves the item's batch,
// and a batch's type is never taken below zero.
func TestBatchStockTypes(t *testing.T) {
	e := batchSetup(t)
	e.post(t, "561", e.of(e.l1, "10", nil), e.of(e.l2, "4", nil))
	e.post(t, "322", e.of(e.l1, "6", nil))
	page, _ := e.Must(200, "GET", "/v1/batch-stock?material_id="+e.sealant, "", "")
	var got []string
	for _, r := range rows(t, page, "items") {
		got = append(got, fmt.Sprintf("%v %s", r["batch_number"], typed(r)))
	}
	if strings.Join(got, ", ") != "L1 4 / 6 / 0, L2 4 / 0 / 0" {
		t.Errorf("batch stock: got %v, want L1 4 / 6 / 0, L2 4 / 0 / 0", got)
	}
	status, refused, _ := e.Do("POST", docs, body(t, "321", e.of(e.l2, "1", nil)), "")
	if status != 409 {
		t.Errorf("a release of L2: got %d %v, want 409", status, refused)
	}
	for _, says := range []string{"Batch L2 of material", "0 EA in quality inspection"} {
		if d := fmt.Sprint(refused["detail"]); !strings.Contains(d, says) {
			t.Errorf("a release of L2's detail: got %q, want it to say %q", d, says)
		}
	}
	for filter, want := range map[string]string{"quality_inspection": "L1", "blocked": "", "unrestricted": "L1 L2"} {
		t.Run("batches of stock type "+filter, func(t *testing.T) {
			page, _ := e.Must(200, "GET", "/v1/batch-stock?material_id="+e.sealant+"&stock_type="+filter, "", "")
			var got []string
			for _, r := range rows(t, page, "items") {
				got = append(got, fmt.Sprint(r["batch_number"]))
			}
			if strings.Join(got, " ") != want {
				t.Errorf("got %v, want %s", got, want)
			}
		})
	}
	page, _ = e.Must(200, "GET", "/v1/stock?material_id="+e.sealant, "", "")
	if got := typed(rows(t, page, "items")[0]); got != "8 / 6 / 0" {
		t.Errorf("the location's stock: got %s, want 8 / 6 / 0, the batches' sum", got)
	}
}

// TestStockTypeFailures: a transfer between stock types, its reversal,
// the stock as at a day and the batch stock fail with each of their
// database statements in turn.
func TestStockTypeFailures(t *testing.T) {
	e := batchSetup(t)
	h := endpoints(t)
	e.post(t, "561", e.item("10", "EA", nil), e.of(e.l1, "5", nil))
	moved := e.post(t, "322", e.item("2", "EA", nil))
	id := uuid.MustParse(moved["id"].(string))
	material := uuid.MustParse(e.bracket)
	asOf := gen.NewOptDate(time.Date(2099, 12, 31, 0, 0, 0, 0, time.UTC))
	_, tag := e.Must(200, "GET", docs+"/"+moved["id"].(string), "", "")
	for name, call := range map[string]func(ctx context.Context) error{
		"post a 344": func(ctx context.Context) error {
			_, err := h.CreateMaterialDocument(ctx, &gen.MaterialDocumentCreate{MovementType: "344", Items: []gen.MaterialDocumentItemInput{{MaterialID: material,
				PlantID: e.p1, StorageLocationID: e.s1, Quantity: gen.Quantity{Value: "1", Unit: "EA"}}, {MaterialID: uuid.MustParse(e.sealant),
				PlantID: e.p1, StorageLocationID: e.s1, Quantity: gen.Quantity{Value: "1", Unit: "EA"}, BatchID: gen.NewOptUUID(uuid.MustParse(e.l1))}}},
				gen.CreateMaterialDocumentParams{})
			return err
		},
		"reverse the 322": func(ctx context.Context) error {
			_, err := h.ReverseMaterialDocument(ctx, gen.OptMaterialDocumentReversal{}, gen.ReverseMaterialDocumentParams{ID: id, IfMatch: tag})
			return err
		},
		"stock as at a day": func(ctx context.Context) error {
			_, err := h.ListStock(ctx, gen.ListStockParams{MaterialID: gen.NewOptUUID(material), AsOf: asOf})
			return err
		},
		"batch stock": func(ctx context.Context) error {
			_, err := h.ListBatchStock(ctx, gen.ListBatchStockParams{})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call) })
	}
}
