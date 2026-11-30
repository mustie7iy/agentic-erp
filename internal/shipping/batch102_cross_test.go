package shipping_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// Batch 102S's lanes together (stock types, S1c3; proofs of delivery,
// S2a2; confirmation on a later date, S2j3) and with batch 100S's partial
// goods issues (S2b5) and batch 98S's customer returns (S2b4).

// moved posts a transfer of the bracket between stock types at S1, of
// quantity EA, by the movement type (S1c3).
func (e env) moved(t *testing.T, movementType, quantity string) {
	t.Helper()
	e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": movementType, "items": []any{map[string]any{
		"material_id": e.bracket, "plant_id": e.p1, "storage_location_id": e.s1, "quantity": map[string]any{"value": quantity, "unit": "EA"}}}}), "")
}

// TestLaterConfirmationOfUnrestrictedStock: where the company confirms
// later, stock in quality inspection or blocked is not available on the
// requested date: of P1's 200 EA, 100 in inspection and 20 blocked leave
// 80, 4 boxes, so an order of 12 boxes is confirmed as 4 on the requested
// date and 8 on the day the lead time ends. Once both are released, a
// change lowering the quantity takes the cut off the later line and
// keeps both lines on their days (S2j5, product owner 2026-11-30):
// bringing the later line forward as stock arrives is a recheck, Later.
func TestLaterConfirmationOfUnrestrictedStock(t *testing.T) {
	e := confirmingLater(t)
	e.moved(t, "322", "100")
	e.moved(t, "344", "20")
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	o := e.confirmedOn(t, id)
	if got := confirmedOf(t, o) + "; " + linesOf(t, o); got != "12 BOX; 1:2099-01-05 4 BOX + 2:2099-01-11 8 BOX" {
		t.Errorf("with 120 EA not unrestricted: got %s, want the 4 boxes unrestricted on the requested date and 8 later", got)
	}
	e.moved(t, "321", "100")
	e.moved(t, "343", "20")
	unit, q := "BOX", "10"
	o = e.changedOn(t, id, sales.OrderChangeInput{Items: []sales.ItemChangeInput{{ItemNo: 1, Quantity: &q, Unit: &unit}}})
	if got := confirmedOf(t, o) + "; " + linesOf(t, o); got != "10 BOX; 1:2099-01-05 4 BOX + 2:2099-01-11 6 BOX" {
		t.Errorf("after the release and a cut to 10: got %s, want the 4 boxes kept on the requested date and 6 later", got)
	}
}

// TestProofOfFirstScheduleLine: a delivery of an order confirmed in two
// schedule lines takes the first line's 10 boxes; it is goods-issued and
// confirmed as received, and the later line's 2 boxes are delivered on
// their day all the same.
func TestProofOfFirstScheduleLine(t *testing.T) {
	e := confirmingLater(t)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	e.confirmedOn(t, id)
	d, tag := e.Must(201, "POST", deliveries, e.create(id.String()), "")
	delivery := d["id"].(string)
	_, tag = e.Must(200, "POST", deliveries+"/"+delivery+":pick", pick("1 10 BOX"), tag)
	issued, tag := e.issued(t, delivery, tag)
	got, _ := e.confirm(t, delivery, tag, proofBody(t, day(t, issued, 0), ""))
	if r := proofItems(t, got["proof_of_delivery"].(map[string]any)); r != "1: 10, 10, 0 <nil>" {
		t.Errorf("the first line's proof: got %s, want its 10 boxes issued and received", r)
	}
	later := ""
	if err := e.inRequest(t, func(ctx context.Context) error {
		shipped, err := endpointsOn(t, time.Date(2099, 1, 11, 12, 0, 0, 0, time.UTC)).Ship(ctx, sales.ShipInput{OrderID: id, DeliveryID: uuid.New(),
			DeliveryNumber: "OD9", PlantID: e.p1, Open: []int32{1}})
		if err == nil {
			later = shipped.Items[0].Quantity + " " + shipped.Items[0].Unit
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if later != "2 BOX" {
		t.Errorf("the later line on its day: got %s, want its 2 boxes", later)
	}
}

// TestReturnAfterProofOfPartialGoodsIssues: a delivery of 10 EA issued
// as 6 and 4 and confirmed as 9 received, 1 short, refuses reversing
// either part; its customer's return is of what was issued and billed,
// all 10, the shortfall reported not limiting it (ADR-0083 As built
// S2a2: a difference raises no return, credit memo or claim).
func TestReturnAfterProofOfPartialGoodsIssues(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	_, tag = e.partly(t, id, tag, part("1 6 EA", ""))
	issued, tag := e.issued(t, id, tag)
	_, tag = e.confirm(t, id, tag, proofBody(t, day(t, issued, 0), "", "1 9 EA short"))
	e.Problem(409, "shipping.proof_of_delivery_recorded", "POST", deliveries+"/"+id+":reversePartialGoodsIssue", `{"goods_issue_no": 1}`, tag)
	e.Problem(409, "shipping.proof_of_delivery_recorded", "POST", deliveries+"/"+id+":reverseGoodsIssue", "", tag)
	doc := e.posted(t, order)
	back, _ := e.returning(t, doc, "1 10 EA")
	got, _ := e.Must(201, "POST", returnsOrders+"/"+back+"/receipts", receipt(t, day(t, issued, 0), received("1 10 EA", at(e.s1))), "")
	if q := rows(t, got, "items")[0]["quantity"].(map[string]any)["value"]; q != "10" {
		t.Errorf("the return's receipt: got %v EA, want all 10 issued", q)
	}
}

// TestPartialGoodsIssueOfUnrestrictedStock: a partial goods issue takes
// unrestricted stock alone: with 195 of P1's 200 EA in quality
// inspection, a part of 6 is refused naming the shortage and one of 5
// is issued.
func TestPartialGoodsIssueOfUnrestrictedStock(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	e.moved(t, "322", "195")
	p := e.Problem(409, "inventory.insufficient_stock", "POST", deliveries+"/"+id+":postPartialGoodsIssue", issueBody(t, part("1 6 EA", "")), tag)
	if d, _ := p["detail"].(string); !strings.Contains(d, "has 5 EA unrestricted at") || !strings.Contains(d, "takes 6,") {
		t.Errorf("the refusal: got %q, want it to name the 5 EA unrestricted and the 6 taken", d)
	}
	if got, _ := e.partly(t, id, tag, part("1 5 EA", "")); opens(t, got) != "5" {
		t.Errorf("the part of 5: got %s open, want 5", opens(t, got))
	}
}
