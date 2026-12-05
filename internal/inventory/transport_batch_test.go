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
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Batches in stock transport orders (S2f4; ADR-0082 As built S2f4),
// through the API: the sealant, batch-managed, 10 EA of L1 and 3 EA of L2
// at S1 of P1, goes to S3 of P2 by a stock transport order whose goods
// issue names its batch, which its stock in transit keeps and its goods
// receipt takes in.

// stoBatchEnv is batchSetup's with the stock transport order permissions,
// the sealant's batches received at S1 and an order of 4 EA of it.
type stoBatchEnv struct {
	batchEnv
	order map[string]any
}

func stoBatchSetup(t *testing.T, configure func(*config.Config)) stoBatchEnv {
	t.Helper()
	e := batchEnv{env: setupConfigured(t, configure, append(slices.Clone(transportPerms), "inventory.batch.write")...)}
	e.sealant = e.batchMaterial(t, "Thread sealant")
	e.l1 = e.batch(t, e.sealant, "L1", "2026-11-01", "")["id"].(string)
	e.l2 = e.batch(t, e.sealant, "L2", "2026-11-10", "")["id"].(string)
	e.post(t, "501", e.of(e.l1, "10", nil), e.of(e.l2, "3", nil))
	return stoBatchEnv{batchEnv: e, order: e.transport(t, e.transportItem(e.sealant, "4", "EA", nil))}
}

// move posts the order's goods issue or receipt at its version, naming
// the batches, with the status it answers.
func (e stoBatchEnv) move(t *testing.T, action string, status int, batches ...any) map[string]any {
	t.Helper()
	_, tag := e.Must(200, "GET", transports+"/"+e.order["id"].(string), "", "")
	body := ""
	if batches != nil {
		body = mustJSON(t, map[string]any{"items": batches})
	}
	got, _ := e.Must(status, "POST", transports+"/"+e.order["id"].(string)+":"+action, body, tag)
	return got
}

// named is a body's entry naming the batch of the order's item.
func named(item int, batch string) map[string]any {
	return map[string]any{"item_no": item, "batch_number": batch}
}

// refused posts the order's goods issue or receipt naming the batches,
// refused with the status and code naming the field.
func (e stoBatchEnv) refused(t *testing.T, action string, status int, code, at string, batches ...any) {
	t.Helper()
	p := e.move(t, action, status, batches...)
	if got := fmt.Sprint(field(p)); p["code"] != code || got != at {
		t.Errorf("%s naming %v: got %v %v, want %s naming %s", action, batches, p["code"], got, code, at)
	}
}

// inTransitByBatch is the sealant's batch stock in transit as "location
// batch quantity in_transit", sorted.
func (e stoBatchEnv) inTransitByBatch(t *testing.T) string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/batch-stock?in_transit=true&material_id="+e.sealant, "", "")
	var out []string
	for _, r := range rows(t, page, "items") {
		out = append(out, fmt.Sprintf("%v %v %v %v", r["storage_location_code"], r["batch_number"], r["quantity"].(map[string]any)["value"], r["in_transit"]))
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// docBatches are a material document's lines as "location batch quantity
// in_transit".
func (e stoBatchEnv) docBatches(t *testing.T, id string) string {
	t.Helper()
	d, _ := e.Must(200, "GET", docs+"/"+id, "", "")
	var out []string
	for _, l := range rows(t, d, "lines") {
		out = append(out, fmt.Sprintf("%v %v %v %v", l["storage_location_code"], l["batch_number"], l["quantity"].(map[string]any)["value"], l["in_transit"]))
	}
	return strings.Join(out, "; ")
}

// TestStockTransportBatches (S2f4): the order is created without a batch;
// its goods issue names the batch, by item, and is refused without one or
// naming an item twice or one the order lacks; the batch leaves S1 and is
// in transit to S3 under the same batch, which the batch stock list shows
// in transit and not at S3; the goods receipt is refused without a batch
// or naming another than was issued, and takes in the batch issued at S3,
// its stock in transit back to none; the batches at each location still
// add up to its stock.
func TestStockTransportBatches(t *testing.T) {
	e := stoBatchSetup(t, valued)
	e.refused(t, "postGoodsIssue", 422, "inventory.batch_required", "items")
	e.refused(t, "postGoodsIssue", 422, "procurement.stock_transport_batch_item", "items[0].item_no", named(2, "L1"))
	e.refused(t, "postGoodsIssue", 422, "procurement.stock_transport_batch_item", "items[1].item_no", named(1, "L1"), named(1, "L2"))
	e.refused(t, "postGoodsIssue", 422, "inventory.batch_invalid", "items[0].batch_number", named(1, "L9"))
	e.refused(t, "postGoodsIssue", 409, "inventory.insufficient_stock", "<nil>", named(1, "L2"))
	issued := e.move(t, "postGoodsIssue", 200, named(1, "L1"))
	if got, want := e.docBatches(t, issued["issue_document_id"].(string)), "S1 L1 -4 false; S3 L1 4 true"; got != want {
		t.Errorf("the goods issue: got %s, want %s", got, want)
	}
	byBatch, byLocation := e.byBatch(t)
	if got, want := byBatch+"|"+byLocation+"|"+e.inTransitByBatch(t), "S1 L1 6, S1 L2 3|S1 9|S3 L1 4 true"; got != want {
		t.Errorf("after the issue, by batch|by location|in transit: got %s, want %s", got, want)
	}
	e.refused(t, "postGoodsReceipt", 422, "inventory.batch_required", "items")
	e.refused(t, "postGoodsReceipt", 422, "procurement.stock_transport_batch_item", "items[0].item_no", named(3, "L1"))
	e.refused(t, "postGoodsReceipt", 422, "procurement.batch_not_issued", "items[0].batch_number", named(1, "L2"))
	received := e.move(t, "postGoodsReceipt", 200, named(1, "L1"))
	if got, want := e.docBatches(t, received["receipt_document_id"].(string)), "S3 L1 -4 true; S3 L1 4 false"; got != want {
		t.Errorf("the goods receipt: got %s, want %s", got, want)
	}
	byBatch, byLocation = e.byBatch(t)
	if got, want := byBatch+"|"+byLocation+"|"+e.inTransitByBatch(t), "S1 L1 6, S1 L2 3, S3 L1 4|S1 9, S3 4|"; got != want {
		t.Errorf("after the receipt, by batch|by location|in transit: got %s, want %s", got, want)
	}
}

// TestStockTransportBatchExpiry (S2f4): where the company checks batch
// expiry, a stock transport order's goods issue from an expired batch is
// refused naming its batch_number, and the same order issues from a good
// one.
func TestStockTransportBatchExpiry(t *testing.T) {
	e := stoBatchSetup(t, func(c *config.Config) {
		valued(c)
		c.Company("2000").Batches.ExpiryCheck = true
	})
	// About a month either side of the host's day, so no company's time
	// zone moves the batch across it.
	today := time.Now().UTC()
	old := e.batch(t, e.sealant, "OLD", today.AddDate(0, -3, 0).Format(time.DateOnly), today.AddDate(0, -1, 0).Format(time.DateOnly))["id"].(string)
	e.post(t, "501", e.of(old, "10", nil))
	e.refused(t, "postGoodsIssue", 422, "inventory.batch_expired", "items[0].batch_number", named(1, "OLD"))
	e.move(t, "postGoodsIssue", 200, named(1, "L1"))
	// An intercompany order's 643 out of the same company's stock is
	// checked alike.
	h := endpoints(t)
	err := e.inRequest(t, func(ctx context.Context) error {
		_, err := h.IssueForIntercompany(ctx, "PO1", []inventory.DeliveryItem{{MaterialID: uuid.MustParse(e.sealant), PlantID: e.p1, StorageLocationID: e.s1,
			Quantity: "1", Unit: "EA", Batch: "OLD"}})
		return err
	})
	if p := problem.From(err); p.Code != "inventory.batch_expired" || len(p.Errors) != 1 || p.Errors[0].Field != "items[0].batch_number" {
		t.Errorf("a 643 from OLD: got %v, want inventory.batch_expired naming items[0].batch_number", err)
	}
}

// TestStockTransportBatchDatabaseFailures: the goods issue and receipt
// naming a batch, the batches in transit and an intercompany order's
// receipt reading its goods issue's batches fail with their transaction.
func TestStockTransportBatchDatabaseFailures(t *testing.T) {
	e := stoBatchSetup(t, valued)
	pages, err := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	if err != nil {
		t.Fatal(err)
	}
	h, inv := app.Procurement(app.Config{Pages: pages}), endpoints(t)
	open := uuid.MustParse(e.order["id"].(string))
	e.order = e.transport(t, e.transportItem(e.sealant, "1", "EA", nil))
	issued := uuid.MustParse(e.move(t, "postGoodsIssue", 200, named(1, "L1"))["id"].(string))
	batch := gen.NewOptStockTransportGoodsMovement(gen.StockTransportGoodsMovement{Items: []gen.StockTransportGoodsMovementItemsItem{{ItemNo: 1,
		BatchNumber: gen.NewOptString("L1")}}})
	calls := map[string]func(ctx context.Context) error{
		"goods issue": func(ctx context.Context) error {
			_, err := h.PostStockTransportGoodsIssue(ctx, batch, gen.PostStockTransportGoodsIssueParams{ID: open, IfMatch: `"1"`})
			return err
		},
		"goods receipt": func(ctx context.Context) error {
			_, err := h.PostStockTransportGoodsReceipt(ctx, batch, gen.PostStockTransportGoodsReceiptParams{ID: issued, IfMatch: `"2"`})
			return err
		},
		"in transit": func(ctx context.Context) error {
			_, err := inv.ListBatchStock(ctx, gen.ListBatchStockParams{InTransit: gen.NewOptBool(true)})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}

// icBatchEnv is setupIntercompany's with the sealant, batch-managed, kept
// at S1 of P1 (company 2000) and S4 of P3 (company 1000), 6 EA of its
// batch LX and 6 EA of LY in stock at S4, and a released intercompany
// order of 5 EA of it.
type icBatchEnv struct {
	icEnv
	sealant string
	order   map[string]any
}

func icBatchSetup(t *testing.T) icBatchEnv {
	t.Helper()
	e := icBatchEnv{icEnv: setupIntercompanyWith(t, intercompany, "inventory.batch.write")}
	m, _ := e.Must(201, "POST", "/v1/materials", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "description": "Sealant", "base_unit": "EA",
		"material_type": "trading_good", "material_group": "BRACKETS", "confirm_duplicate": true, "batch_managed": true, "plants": []any{
			map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}}, map[string]any{"plant_id": e.p3, "storage_location_ids": []any{e.s4}}}}), "")
	e.Approve(t, m["pending_change_id"].(string))
	e.sealant = m["id"].(string)
	e.value(t, e.sealant, e.p1, "moving_average", "2.00")
	e.Must(201, "POST", "/v1/material-valuations", mustJSON(t, map[string]any{"material_id": e.sealant, "plant_id": e.p3, "valuation_class": "3000",
		"price_control": "moving_average", "price": map[string]any{"amount": "1.50", "currency": "USD"}}), "")
	lx, ly := e.batch(t, e.sealant, "LX", "2026-11-01", "")["id"], e.batch(t, e.sealant, "LY", "2026-11-02", "")["id"]
	at := map[string]any{"material_id": e.sealant, "plant_id": e.p3, "storage_location_id": e.s4}
	e.post(t, "561", e.item("6", "EA", with(at, "batch_id", lx)), e.item("6", "EA", with(at, "batch_id", ly)))
	o, tag := e.Must(201, "POST", orders, e.icOrder(t, e.sister, e.p3, e.icItem(map[string]any{"material_id": e.sealant, "description": "Sealant",
		"quantity": map[string]any{"value": "5", "unit": "EA"}})), "")
	e.order, _ = e.Must(200, "POST", orders+"/"+o["id"].(string)+":release", "", tag)
	return e
}

// with is m with the key set to v.
func with(m map[string]any, key string, v any) map[string]any {
	out := map[string]any{key: v}
	for k, x := range m {
		out[k] = x
	}
	return out
}

// icReceipt is a goods receipt of the order's item of qty EA naming the
// batch by number.
func (e icBatchEnv) icReceipt(t *testing.T, qty, batch string) string {
	t.Helper()
	return mustJSON(t, map[string]any{"legal_entity_id": e.DE, "document_date": e.day, "posting_date": e.day, "items": []any{map[string]any{
		"purchase_order_id": e.order["id"], "po_item_no": 1, "quantity": map[string]any{"value": qty, "unit": "EA"}, "batch": map[string]any{"number": batch}}}})
}

// TestIntercompanyBatches (S2f4): an intercompany order takes a
// batch-managed material; its goods issue (643) names the batch, refused
// without one, and takes it out of S4; the receiving company's goods
// receipt names the batch issued, refused naming another, and takes it in
// at S1 under the same batch; its reversal (102) takes it out again and
// it is received anew under the same batch.
func TestIntercompanyBatches(t *testing.T) {
	e := icBatchSetup(t)
	p := e.issue(t, e.order, 422, map[string]any{"po_item_no": 1, "storage_location_id": e.s4})
	if p["code"] != "inventory.batch_required" || field(p) != "items[0].batch_number" {
		t.Errorf("a goods issue naming no batch: got %v %v, want inventory.batch_required naming items[0].batch_number", p["code"], field(p))
	}
	issued := e.issue(t, e.order, 200, map[string]any{"po_item_no": 1, "storage_location_id": e.s4, "batch_number": "LY"})
	sto := stoBatchEnv{batchEnv: batchEnv{env: e.env}}
	if got, want := sto.docBatches(t, issued["issue_document_id"].(string)), "S4 LY -5 false"; got != want {
		t.Errorf("the goods issue: got %s, want %s", got, want)
	}
	p = e.Problem(422, "procurement.batch_not_issued", "POST", "/v1/goods-receipts", e.icReceipt(t, "5", "LX"), "")
	if field(p) != "items[0].batch.number" {
		t.Errorf("a receipt of LX: got field %v, want items[0].batch.number", field(p))
	}
	r, _ := e.Must(201, "POST", "/v1/goods-receipts", e.icReceipt(t, "5", "LY"), "")
	if got, want := sto.docBatches(t, r["material_document_id"].(string)), "S1 LY 5 false"; got != want {
		t.Errorf("the goods receipt: got %s, want %s", got, want)
	}
	_, tag := e.Must(200, "GET", "/v1/goods-receipts/"+r["id"].(string), "", "")
	e.Must(200, "POST", "/v1/goods-receipts/"+r["id"].(string)+":reverse", "", tag)
	e.Must(201, "POST", "/v1/goods-receipts", e.icReceipt(t, "5", "LY"), "")
	page, _ := e.Must(200, "GET", "/v1/batch-stock?material_id="+e.sealant, "", "")
	var got []string
	for _, s := range rows(t, page, "items") {
		got = append(got, fmt.Sprintf("%v %v %v", s["storage_location_code"], s["batch_number"], s["quantity"].(map[string]any)["value"]))
	}
	slices.Sort(got)
	if want := "S1 LY 5, S4 LX 6, S4 LY 1"; strings.Join(got, ", ") != want {
		t.Errorf("stock by batch: got %s, want %s", strings.Join(got, ", "), want)
	}
}

// TestIntercompanyBatchDatabaseFailures: the receiving company's goods
// receipt, which reads the batches its order's goods issue issued, fails
// with its transaction.
func TestIntercompanyBatchDatabaseFailures(t *testing.T) {
	e := icBatchSetup(t)
	e.issue(t, e.order, 200, map[string]any{"po_item_no": 1, "storage_location_id": e.s4, "batch_number": "LY"})
	pages, err := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	if err != nil {
		t.Fatal(err)
	}
	h := app.Procurement(app.Config{Pages: pages, Now: time.Now})
	day, err := time.Parse(time.DateOnly, e.day)
	if err != nil {
		t.Fatal(err)
	}
	receive := func(ctx context.Context) error {
		_, err := h.PostGoodsReceipt(ctx, &gen.GoodsReceiptCreate{LegalEntityID: e.DE, DocumentDate: day, PostingDate: day,
			Items: []gen.GoodsReceiptItemInput{{PurchaseOrderID: uuid.MustParse(e.order["id"].(string)), PoItemNo: 1, Quantity: gen.Quantity{Value: "1", Unit: "EA"},
				Batch: gen.NewOptGoodsReceiptBatch(gen.GoodsReceiptBatch{Number: "LY"})}}}, gen.PostGoodsReceiptParams{})
		return err
	}
	inv := endpoints(t)
	if _, err := inv.IssuedBatches(context.Background(), uuid.New()); err == nil {
		t.Error("the batches issued, outside a unit of work: got nil error, want an error")
	}
	if _, _, err := inv.TransportQuantities(context.Background(), nil); err == nil {
		t.Error("an order's quantities, outside a unit of work: got nil error, want an error")
	}
	if err := receive(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "receive", receive)
}

// TestStockTransportBatchSecondItem (S2f4): of an order of the bracket,
// not batch-managed, and the sealant, the body names the second item's
// batch alone; the goods issue's second item is the order's second, so
// its receipt naming another batch is refused and naming L1 received.
func TestStockTransportBatchSecondItem(t *testing.T) {
	e := stoBatchSetup(t, valued)
	e.post(t, "561", e.item("10", "EA", nil))
	e.order = e.transport(t, e.transportItem(e.bracket, "1", "EA", nil), e.transportItem(e.sealant, "4", "EA", nil))
	issued := e.move(t, "postGoodsIssue", 200, named(2, "L1"))
	if got, want := e.docBatches(t, issued["issue_document_id"].(string)), "S1 <nil> -1 false; S3 <nil> 1 true; S1 L1 -4 false; S3 L1 4 true"; got != want {
		t.Errorf("the goods issue: got %s, want %s", got, want)
	}
	e.refused(t, "postGoodsReceipt", 422, "procurement.batch_not_issued", "items[0].batch_number", named(2, "L2"))
	e.refused(t, "postGoodsReceipt", 422, "inventory.batch_not_allowed", "items[0].batch_number", named(1, "L1"), named(2, "L1"))
	e.move(t, "postGoodsReceipt", 200, named(2, "L1"))
	if got, want := e.inTransitByBatch(t), ""; got != want {
		t.Errorf("in transit after the receipt: got %q, want none", got)
	}
}

// TestIntercompanyBatchSecondItem (S2f4): an intercompany order of the
// widget and the sealant, issued by entries in the reverse order of its
// items: a refusal of the widget's storage location names the request's
// entry for it, items[1]; the sealant's receipt is checked against the
// batch its own item issued.
func TestIntercompanyBatchSecondItem(t *testing.T) {
	e := icBatchSetup(t)
	o, tag := e.Must(201, "POST", orders, e.icOrder(t, e.sister, e.p3, e.icItem(map[string]any{"quantity": map[string]any{"value": "2", "unit": "EA"}}),
		e.icItem(map[string]any{"material_id": e.sealant, "description": "Sealant", "quantity": map[string]any{"value": "3", "unit": "EA"}})), "")
	e.order, _ = e.Must(200, "POST", orders+"/"+o["id"].(string)+":release", "", tag)
	sealant := map[string]any{"po_item_no": 2, "storage_location_id": e.s4, "batch_number": "LY"}
	p := e.issue(t, e.order, 422, sealant, map[string]any{"po_item_no": 1, "storage_location_id": e.s1})
	if field(p) != "items[1].storage_location_id" {
		t.Errorf("the widget from S1: got %v naming %v, want items[1].storage_location_id", p["code"], field(p))
	}
	e.issue(t, e.order, 200, sealant, map[string]any{"po_item_no": 1, "storage_location_id": e.s4})
	receipt := func(batch string) string {
		return mustJSON(t, map[string]any{"legal_entity_id": e.DE, "document_date": e.day, "posting_date": e.day, "items": []any{map[string]any{
			"purchase_order_id": e.order["id"], "po_item_no": 2, "quantity": map[string]any{"value": "3", "unit": "EA"}, "batch": map[string]any{"number": batch}}}})
	}
	e.Problem(422, "procurement.batch_not_issued", "POST", "/v1/goods-receipts", receipt("LX"), "")
	e.Must(201, "POST", "/v1/goods-receipts", receipt("LY"), "")
}
