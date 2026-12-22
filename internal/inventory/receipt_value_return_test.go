package inventory_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
)

// Returns to the supplier naming the goods receipt they give goods back
// of (V376; ADR-0082 As built V376), through the API: the goods leave the
// stock at the receipt's value rather than the stock's, at a moving price.

// returning is an item of a return: an order item, a quantity in EA and the
// goods receipt item it names, gr's item no; gr nil names none.
type returning struct {
	poItem int
	qty    string
	gr     map[string]any
	no     int
}

// namedReturn is a return request of the order's items.
func (e orderEnv) namedReturn(t *testing.T, po uuid.UUID, items ...returning) string {
	t.Helper()
	list := make([]map[string]any, len(items))
	for i, it := range items {
		list[i] = map[string]any{"purchase_order_id": po, "po_item_no": it.poItem, "quantity": map[string]any{"value": it.qty, "unit": "EA"}}
		if it.gr != nil {
			list[i]["returned_receipt"] = map[string]any{"goods_receipt_id": it.gr["id"], "item_no": it.no}
		}
	}
	return mustJSON(t, map[string]any{"legal_entity_id": e.DE, "document_date": e.day, "posting_date": e.day, "movement_type": "122", "reason": "Damaged",
		"items": list})
}

// TestSupplierReturnAtReceiptValue (V376): a return naming its goods
// receipt takes the moving-priced bracket out of stock at the receipt's
// value, its share by quantity, so GR/IR's debit at the order price leaves
// no price difference and the moving price follows; returns naming the
// receipt take back together exactly its value, never more than it
// received; the standard-priced bolt leaves at its price as always; the
// return and its reversal name the receipt, which is not reversed while
// returns naming it stand; the stock account stays the valuations' value.
func TestSupplierReturnAtReceiptValue(t *testing.T) {
	e := setupOrders(t)
	po := e.stockOrder(t, "PO-1", "EUR")
	gr := e.receive(t, po, 1, "10", 2, "5")
	// Another 10 brackets worth 30.00 without an order, and 10 more on it:
	// the moving price is 2.67, above the receipt's 2.50.
	e.post(t, "501", e.item("10", "EA", map[string]any{"amount": amount("30.00")}))
	e.receive(t, po, 1, "10")
	ret, _ := e.Must(201, "POST", "/v1/goods-receipts", e.namedReturn(t, po, returning{1, "4", gr, 1}, returning{2, "2", gr, 2}), "")
	bracket, bolt := e.materialNumber(t, e.bracket), e.materialNumber(t, e.bolt)
	// Four brackets at 2.50, the receipt's, and no price difference; two
	// bolts at their standard price 1.00, the 0.40 GR/IR moves beyond it a
	// price difference, as without the receipt.
	if got, want := fmt.Sprint(values(t, e.document(t, ret))), fmt.Sprintf("[%s -4 -10.00 0.00 %s -2 -2.00 -0.40]", bracket, bolt); got != want {
		t.Errorf("the return's lines: got %s, want %s", got, want)
	}
	if got, want := e.valuation(t, e.bracket, e.p1), "26 EA 70.00 2.69/1"; got != want {
		t.Errorf("the bracket after the return: got %s, want %s", got, want)
	}
	if got, want := returnedReceipts(t, ret), fmt.Sprintf("1:%s/1 2:%s/2", gr["document_number"], gr["document_number"]); got != want {
		t.Errorf("the receipts the return names: got %s, want %s", got, want)
	}
	ev := apitest.Published(t, e.Tenant, outbox.Event{Context: "procurement", Name: "goods_returned"})
	if got, want := fmt.Sprint(ev[len(ev)-1]["items"].([]any)[0].(map[string]any)["returned_receipt"]),
		fmt.Sprintf("map[document_number:%s goods_receipt_id:%s item_no:1]", gr["document_number"], gr["id"]); got != want {
		t.Errorf("GoodsReturned's first item: got %s, want %s", got, want)
	}
	// Three more: 7 of the 10 together take 17.50 of 25.00, so 7.50.
	second, _ := e.Must(201, "POST", "/v1/goods-receipts", e.namedReturn(t, po, returning{1, "3", gr, 1}), "")
	if got, want := fmt.Sprint(values(t, e.document(t, second))), fmt.Sprintf("[%s -3 -7.50 0.00]", bracket); got != want {
		t.Errorf("the second return's lines: got %s, want %s", got, want)
	}
	got := e.Problem(409, "procurement.return_exceeds_goods_receipt", "POST", "/v1/goods-receipts", e.namedReturn(t, po, returning{1, "2", gr, 1},
		returning{1, "2", gr, 1}), "")
	if d := fmt.Sprint(got["detail"]); !strings.Contains(d, "received 10 EA, of which 9 went back before") {
		t.Errorf("the refusal's detail: got %q, want it to name 10 received and 9 back", d)
	}
	e.Problem(409, "procurement.goods_receipt_returned", "POST", "/v1/goods-receipts/"+gr["id"].(string)+":reverse", "", e.receiptTag(t, gr))
	// The first return reversed puts the four back at what they left at.
	rev, _ := e.Must(200, "POST", "/v1/goods-receipts/"+ret["id"].(string)+":reverse", "", e.receiptTag(t, ret))
	if got, want := returnedReceipts(t, rev), fmt.Sprintf("1:%s/1 2:%s/2", gr["document_number"], gr["document_number"]); got != want {
		t.Errorf("the receipts the reversal names: got %s, want %s", got, want)
	}
	if got, want := fmt.Sprint(values(t, e.document(t, rev))), fmt.Sprintf("[%s 2 2.00 0.40 %s 4 10.00 0.00]", bolt, bracket); got != want {
		t.Errorf("the reversal's lines: got %s, want %s", got, want)
	}
	// The rest of the receipt, 7 brackets, takes the rest of its value:
	// 25.00 less the 7.50 still returned; a bolt beside them, naming no
	// receipt, leaves at its standard price as before.
	last, _ := e.Must(201, "POST", "/v1/goods-receipts", e.namedReturn(t, po, returning{1, "7", gr, 1}, returning{2, "1", nil, 0}), "")
	if got, want := fmt.Sprint(values(t, e.document(t, last))), fmt.Sprintf("[%s -7 -17.50 0.00 %s -1 -1.00 -0.20]", bracket, bolt); got != want {
		t.Errorf("the last return's lines: got %s, want %s", got, want)
	}
	if got, want := e.valuation(t, e.bracket, e.p1), "20 EA 55.00 2.75/1"; got != want {
		t.Errorf("the bracket after the receipt went back whole: got %s, want the 501's and the second receipt's 20 at 55.00", got)
	}
	e.Problem(409, "procurement.return_exceeds_goods_receipt", "POST", "/v1/goods-receipts", e.namedReturn(t, po, returning{1, "1", gr, 1}), "")
	// The stock account holds the bracket's value and the four bolts at 1.00.
	e.balances(t, map[string]int64{"150000": e.valuationValue(t) + 400})
}

// returnedReceipts are a goods movement's items as "item:receipt/its item"
// each, "-" for one naming none.
func returnedReceipts(t *testing.T, g map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range rows(t, g, "items") {
		r, ok := it["returned_receipt"].(map[string]any)
		if !ok {
			out = append(out, fmt.Sprintf("%v:-", it["po_item_no"]))
			continue
		}
		out = append(out, fmt.Sprintf("%v:%v/%v", it["po_item_no"], r["document_number"], r["item_no"]))
	}
	return strings.Join(out, " ")
}

// TestSupplierReturnAtReceiptValueEdges (V376): the receipt's value is
// not taken where it would leave the stock worth nothing, nor when the
// return takes the whole stock: then the goods leave as without it, the
// rest a price difference.
func TestSupplierReturnAtReceiptValueEdges(t *testing.T) {
	e := setupOrders(t)
	po := e.stockOrder(t, "PO-1", "EUR")
	gr := e.receive(t, po, 1, "10")
	bracket := e.materialNumber(t, e.bracket)
	// Revalued down to 1.00: the receipt's 12.50 for five is more than the
	// stock's 10.00.
	e.changePrice(t, e.bracket, "1.00")
	ret, _ := e.Must(201, "POST", "/v1/goods-receipts", e.namedReturn(t, po, returning{1, "5", gr, 1}), "")
	if got, want := fmt.Sprint(values(t, e.document(t, ret))), fmt.Sprintf("[%s -5 -5.00 -7.50]", bracket); got != want {
		t.Errorf("a return worth more than the stock: got %s, want %s", got, want)
	}
	// The rest, the whole stock left, takes its whole value, 5.00, not
	// the receipt's 12.50.
	rest, _ := e.Must(201, "POST", "/v1/goods-receipts", e.namedReturn(t, po, returning{1, "5", gr, 1}), "")
	if got, want := fmt.Sprint(values(t, e.document(t, rest))), fmt.Sprintf("[%s -5 -5.00 -7.50]", bracket); got != want {
		t.Errorf("a return of the whole stock: got %s, want %s", got, want)
	}
	if got, want := e.valuation(t, e.bracket, e.p1), "0 EA 0.00 1.00/1"; got != want {
		t.Errorf("the bracket after the returns: got %s, want %s", got, want)
	}
}

// TestSupplierReturnAtReceiptValueRefused (V376): a return names an item
// of a goods receipt of its own order item that moved its stock, not
// reversed; a receipt and an item that is no stock item name none.
// Nothing is returned.
func TestSupplierReturnAtReceiptValueRefused(t *testing.T) {
	e := setupOrders(t)
	po := e.stockOrder(t, "PO-1", "EUR")
	gr := e.receive(t, po, 1, "10", 2, "5", 3, "5")
	e.receive(t, po, 2, "5")
	ret := e.returned(t, po, 1, "1")
	wrong := e.receive(t, po, 1, "1")
	e.Must(200, "POST", "/v1/goods-receipts/"+wrong["id"].(string)+":reverse", "", e.receiptTag(t, wrong))
	for name, c := range map[string]struct {
		status int
		code   string
		body   string
	}{
		"on a receipt": {422, "procurement.returned_receipt_not_allowed", strings.NewReplacer(`"movement_type":"122",`, "", `,"reason":"Damaged"`, "").Replace(
			e.namedReturn(t, po, returning{1, "1", gr, 1}))},
		"of no stock item":        {422, "procurement.returned_receipt_not_allowed", e.namedReturn(t, po, returning{3, "1", gr, 3})},
		"of another order item":   {422, "procurement.invalid_returned_receipt", e.namedReturn(t, po, returning{1, "1", gr, 2})},
		"of no item of it":        {422, "procurement.invalid_returned_receipt", e.namedReturn(t, po, returning{1, "1", gr, 9})},
		"of a return":             {422, "procurement.invalid_returned_receipt", e.namedReturn(t, po, returning{1, "1", ret, 1})},
		"of no goods receipt":     {422, "procurement.invalid_returned_receipt", e.namedReturn(t, po, returning{1, "1", map[string]any{"id": uuid.NewString()}, 1})},
		"of a reversed receipt":   {409, "procurement.returned_receipt_reversed", e.namedReturn(t, po, returning{1, "1", wrong, 1})},
		"more than it received":   {409, "procurement.return_exceeds_goods_receipt", e.namedReturn(t, po, returning{2, "6", gr, 2})},
		"beyond the order item's": {409, "procurement.return_exceeds_receipts", e.namedReturn(t, po, returning{1, "10", gr, 1})},
	} {
		t.Run(name, func(t *testing.T) {
			got := e.Problem(c.status, c.code, "POST", "/v1/goods-receipts", c.body, "")
			if c.status == 422 && !strings.Contains(fmt.Sprint(got["errors"]), "returned_receipt") {
				t.Errorf("the refusal's field: got %v, want the item's returned_receipt", got["errors"])
			}
		})
	}
	if got := e.received(t, po, 1) + " " + e.received(t, po, 2); got != "9 10" {
		t.Errorf("received after the refusals: got %s, want 9 10", got)
	}
}

// TestSupplierReturnAtReceiptValueDatabaseFailures (V376): every statement
// of a return naming its goods receipt, and of a receipt's reversal that
// checks for such returns, fails with the request.
func TestSupplierReturnAtReceiptValueDatabaseFailures(t *testing.T) {
	e := setupOrders(t)
	pages, err := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	if err != nil {
		t.Fatal(err)
	}
	proc := app.Procurement(app.Config{Pages: pages, Now: time.Now})
	po := e.stockOrder(t, "PO-1", "EUR")
	gr := e.receive(t, po, 1, "10")
	other := e.receive(t, po, 1, "1")
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	for name, call := range map[string]func(ctx context.Context) error{
		"return naming its receipt": func(ctx context.Context) error {
			_, err := proc.PostGoodsReceipt(ctx, &gen.GoodsReceiptCreate{LegalEntityID: e.DE, DocumentDate: day, PostingDate: day,
				MovementType: gen.NewOptString("122"), Reason: gen.NewOptString("Damaged"), Items: []gen.GoodsReceiptItemInput{{PurchaseOrderID: po, PoItemNo: 1,
					Quantity: gen.Quantity{Value: "1", Unit: "EA"}, ReturnedReceipt: gen.NewOptReturnedGoodsReceiptInput(gen.ReturnedGoodsReceiptInput{
						GoodsReceiptID: uuid.MustParse(gr["id"].(string)), ItemNo: 1})}}}, gen.PostGoodsReceiptParams{})
			return err
		},
		"reverse a receipt": func(ctx context.Context) error {
			_, err := proc.ReverseGoodsReceipt(ctx, gen.OptGoodsReceiptReverse{}, gen.ReverseGoodsReceiptParams{ID: uuid.MustParse(other["id"].(string)),
				IfMatch: "*"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call) })
	}
}
