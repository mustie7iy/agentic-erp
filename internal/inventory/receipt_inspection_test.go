package inventory_test

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Goods receipts into quality inspection (S1c4; ADR-0082 As built S1c4),
// through the API.

// inspectAtP1 has the bracket's plant P1 send its receipts into quality
// inspection, as an approved material change sets it (materials' tests
// cover the change).
func (e orderEnv) inspectAtP1(t *testing.T) {
	t.Helper()
	pgtest.Exec(t, `UPDATE materials.plant_data SET receipts_to_quality_inspection = true WHERE tenant_id = $1 AND material_id = $2 AND plant_id = $3`,
		e.Tenant.ID, e.bracket, e.p1)
}

// typedReceipt is a goods receipt request of the order's items, each an
// item number, a quantity in EA and a stock type ("" for none), in turn;
// a return when movementType is 122.
func (e orderEnv) typedReceipt(t *testing.T, po uuid.UUID, movementType string, items ...any) string {
	t.Helper()
	var list []map[string]any
	for i := 0; i < len(items); i += 3 {
		it := map[string]any{"purchase_order_id": po, "po_item_no": items[i], "quantity": map[string]any{"value": items[i+1], "unit": "EA"}}
		if items[i+2] != "" {
			it["stock_type"] = items[i+2]
		}
		list = append(list, it)
	}
	b := map[string]any{"legal_entity_id": e.DE, "document_date": e.day, "posting_date": e.day, "items": list}
	if movementType != "" {
		b["movement_type"], b["reason"] = movementType, "Damaged"
	}
	return mustJSON(t, b)
}

// receiptTypes are a goods receipt's items as "po item:stock type" each,
// "-" for none.
func receiptTypes(t *testing.T, gr map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range rows(t, gr, "items") {
		st, ok := it["stock_type"]
		if !ok {
			st = "-"
		}
		out = append(out, fmt.Sprintf("%v:%v", it["po_item_no"], st))
	}
	return strings.Join(out, " ")
}

// TestReceiptIntoQualityInspection (S1c4): a stock item's receipt that
// names no stock type goes into quality inspection where its material's
// plant says so, else unrestricted; one that names a type goes into it;
// the receipt, its material document and the event name each item's
// type, an item that is no stock item none; it is valued and posted as a
// receipt into unrestricted stock, and the quantity is not available
// until it is released (321). The receipt's reversal takes it out of the
// type it went into, refused once it has been released, as a receipt
// whose stock has gone is.
func TestReceiptIntoQualityInspection(t *testing.T) {
	e := setupOrders(t)
	e.inspectAtP1(t)
	po := e.stockOrder(t, "PO-1", "EUR")
	gr1, _ := e.Must(201, "POST", "/v1/goods-receipts", e.typedReceipt(t, po, "", 1, "10", "", 2, "5", "blocked", 3, "5", ""), "")
	if got, want := receiptTypes(t, gr1), "1:quality_inspection 2:blocked 3:-"; got != want {
		t.Errorf("the receipt's stock types: got %s, want %s", got, want)
	}
	d1 := e.document(t, gr1)
	if got, want := stockTypes(t, d1), "quality_inspection 10, blocked 5"; got != want {
		t.Errorf("the material document's lines: got %s, want %s", got, want)
	}
	bracket, bolt := e.materialNumber(t, e.bracket), e.materialNumber(t, e.bolt)
	if got, want := fmt.Sprint(values(t, d1)), fmt.Sprintf("[%s 10 25.00 0.00 %s 5 5.00 1.00]", bracket, bolt); got != want {
		t.Errorf("the receipt's values, as into unrestricted stock: got %s, want %s", got, want)
	}
	if got := e.byType(t, e.s1, ""); got != "0 / 10 / 0" {
		t.Errorf("the bracket at S1: got %s, want 0 / 10 / 0", got)
	}
	if got := e.valuation(t, e.bracket, e.p1); got != "10 EA 25.00 2.50/1" {
		t.Errorf("the bracket's valuation, every type: got %s, want 10 EA 25.00 2.50/1", got)
	}
	e.balances(t, map[string]int64{"150000": 3000, "191000": -4100, "517000": 100, "520000": 1000})
	var payload string
	pgtest.Scan(t, `SELECT payload::text FROM procurement.outbox WHERE tenant_id = $1 AND aggregate_id = $2 AND event_type LIKE '%goods_received%'`,
		[]any{e.Tenant.ID, gr1["id"]}, &payload)
	for _, want := range []string{`"stock_type": "quality_inspection"`, `"stock_type": "blocked"`, `"stock_type": null`} {
		if !strings.Contains(payload, want) {
			t.Errorf("GoodsReceived: got %s, want it to hold %s", payload, want)
		}
	}
	e.notAvailable(t, "0")
	e.post(t, "321", e.item("10", "EA", nil))
	e.notAvailable(t, "10")
	e.Problem(409, "inventory.insufficient_stock", "POST", "/v1/goods-receipts/"+gr1["id"].(string)+":reverse", "", e.receiptTag(t, gr1))
	t.Run("reversed in quality inspection", func(t *testing.T) { e.reversedInInspection(t, po) })
	gr3, _ := e.Must(201, "POST", "/v1/goods-receipts", e.typedReceipt(t, po, "", 1, "5", "unrestricted"), "")
	if got := receiptTypes(t, gr3); got != "1:unrestricted" {
		t.Errorf("a receipt naming unrestricted: got %s, want 1:unrestricted, though its plant inspects", got)
	}
	if got := e.byType(t, e.s1, ""); got != "15 / 0 / 0" {
		t.Errorf("the bracket at S1 at last: got %s, want 15 / 0 / 0", got)
	}
}

// reversedInInspection: a receipt into quality inspection reversed while
// its stock is still there takes it back out of quality inspection, the
// reversal naming its type.
func (e orderEnv) reversedInInspection(t *testing.T, po uuid.UUID) {
	t.Helper()
	gr, _ := e.Must(201, "POST", "/v1/goods-receipts", e.typedReceipt(t, po, "", 1, "6", ""), "")
	if got := e.byType(t, e.s1, ""); got != "10 / 6 / 0" {
		t.Errorf("the bracket at S1 after the second receipt: got %s, want 10 / 6 / 0", got)
	}
	rev, _ := e.Must(200, "POST", "/v1/goods-receipts/"+gr["id"].(string)+":reverse", "", e.receiptTag(t, gr))
	if got := receiptTypes(t, rev); got != "1:quality_inspection" {
		t.Errorf("the reversal's stock types: got %s, want 1:quality_inspection", got)
	}
	if got := stockTypes(t, e.document(t, rev)); got != "quality_inspection -6" {
		t.Errorf("the reversal's lines: got %s, want quality_inspection -6", got)
	}
	if got := e.byType(t, e.s1, ""); got != "10 / 0 / 0" {
		t.Errorf("the bracket at S1 after the reversal: got %s, want 10 / 0 / 0", got)
	}
}

// notAvailable checks the bracket's stock in P1 the availability check
// and the planning run read (PlantStock), and a pick's at S1 (Held): the
// unrestricted stock alone (TestOnlyUnrestrictedAvailable for the rule).
func (e orderEnv) notAvailable(t *testing.T, want string) {
	t.Helper()
	h, material := endpoints(t), uuid.MustParse(e.bracket)
	var plant map[uuid.UUID]string
	var held string
	if err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		if plant, err = h.PlantStock(ctx, e.p1, []uuid.UUID{material}); err != nil {
			return err
		}
		held, err = h.Held(ctx, material, e.p1, e.s1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := cmp.Or(plant[material], "0") + " " + held; got != want+" "+want { // a plant holding no unrestricted stock is not listed
		t.Errorf("the bracket available in P1 and at S1: got %s, want %s %s", got, want, want)
	}
}

// TestReceiptStockTypeRefused (S1c4): an item that is no stock item names
// no stock type, received or returned (V377: a stock item's return names
// the type it takes its goods out of, TestSupplierReturnFromStockTypes); a
// serial-managed material is received into unrestricted stock alone; a
// batch-managed one goes into its batch's quality inspection stock.
// Nothing of a refused receipt is received.
func TestReceiptStockTypeRefused(t *testing.T) {
	e := setupTracked(t)
	got := e.Problem(422, "procurement.not_stock_item", "POST", "/v1/goods-receipts", e.typedReceipt(t, e.po, "", 3, "1", "quality_inspection"), "")
	if f := field(got); f != "items[0].stock_type" {
		t.Errorf("the field refused for paper: got %v, want items[0].stock_type", f)
	}
	got = e.Problem(422, "inventory.serial_not_supported", "POST", "/v1/goods-receipts", e.trackedReceipt(t, e.tracked(4, "1", nil),
		e.tracked(2, "1", map[string]any{"serial_numbers": []string{"G-1"}, "stock_type": "quality_inspection"})), "")
	if f := field(got); f != "items[1].stock_type" {
		t.Errorf("the field refused for the gauge: got %v, want items[1].stock_type", f)
	}
	gr, _ := e.Must(201, "POST", "/v1/goods-receipts", e.trackedReceipt(t, e.tracked(1, "10", map[string]any{"batch": batchOf("B1", "2026-11-01", ""),
		"stock_type": "quality_inspection"}), e.tracked(4, "2", nil)), "")
	if got, want := receiptTypes(t, gr), "1:quality_inspection 4:unrestricted"; got != want {
		t.Errorf("the receipt's stock types: got %s, want %s", got, want)
	}
	page, _ := e.Must(200, "GET", batches+"?material_id="+e.sealant+"&number=B1", "", "")
	stock, _ := e.Must(200, "GET", "/v1/batch-stock?material_id="+e.sealant+"&batch_id="+rows(t, page, "items")[0]["id"].(string), "", "")
	if got := typed(rows(t, stock, "items")[0]); got != "0 / 10 / 0" {
		t.Errorf("batch B1's stock: got %s, want 0 / 10 / 0", got)
	}
	got = e.Problem(422, "procurement.not_stock_item", "POST", "/v1/goods-receipts", e.typedReceipt(t, e.po, "122", 3, "1", "blocked"), "")
	if f := field(got); f != "items[0].stock_type" {
		t.Errorf("the field refused for a return of paper: got %v, want items[0].stock_type", f)
	}
	order, _ := e.Must(200, "GET", "/v1/purchase-orders/"+e.po.String(), "", "")
	for _, it := range rows(t, order, "items") {
		want := map[float64]string{1: "10", 4: "2"}[it["item_no"].(float64)]
		if q := it["received_quantity"].(map[string]any)["value"]; q != cmp.Or(want, "0") {
			t.Errorf("item %v received: got %v, want %s", it["item_no"], q, cmp.Or(want, "0"))
		}
	}
}

// TestReceiptStockTypeBefore (S1c4): a stock item's receipt recorded
// before receipts named their stock type, which moved unrestricted stock,
// reads unrestricted; an item that is no stock item, and a receipt a
// migration run recorded without a material document, read none.
func TestReceiptStockTypeBefore(t *testing.T) {
	e := setupOrders(t)
	po := e.stockOrder(t, "PO-1", "EUR")
	read := func(document *uuid.UUID) string {
		t.Helper()
		// Numbered by the id's random tail, as mrp's goods movements are: a
		// UUIDv7's head is its millisecond, which the two receipts share.
		id := uuid.Must(uuid.NewV7())
		var number *string
		if document != nil {
			n := "MD-" + id.String()[24:]
			number = &n
		}
		pgtest.Exec(t, `INSERT INTO procurement.goods_movement (tenant_id, id, document_number, legal_entity_id, movement_type, document_date, posting_date,
			posted_by, material_document_id, material_document_number) VALUES ($1, $2, $3, $4, '101', '2026-11-02', '2026-11-02', $5, $6, $7)`,
			e.Tenant.ID, id, "GR"+id.String()[24:], e.DE, e.Tenant.Human.ID, document, number)
		pgtest.Exec(t, `INSERT INTO procurement.goods_movement_item (tenant_id, goods_movement_id, item_no, purchase_order_id, po_item_no, quantity, uom_code)
			VALUES ($1, $2, 1, $3, 1, 1, 'EA'), ($1, $2, 2, $3, 3, 1, 'EA')`, e.Tenant.ID, id, po)
		gr, _ := e.Must(200, "GET", "/v1/goods-receipts/"+id.String(), "", "")
		return receiptTypes(t, gr)
	}
	document := uuid.Must(uuid.NewV7())
	if got, want := read(&document), "1:unrestricted 3:-"; got != want {
		t.Errorf("a receipt from before: got %s, want %s", got, want)
	}
	if got, want := read(nil), "1:- 3:-"; got != want {
		t.Errorf("a migration run's receipt: got %s, want %s", got, want)
	}
}
