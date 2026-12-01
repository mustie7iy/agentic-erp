package shipping_test

import (
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// Batch 106S's cross-lane check of closing a delivery short (S2b6)
// against the expired batch's check at goods issue (S2f3, batch 105S).

// TestCloseShortOfAnExpiredRest (batch 106S: S2b6 × S2f3): where company
// 2000 checks batch expiry, a delivery of 7 EA of the sealant picked in
// full is issued in part from the 3 of batch GOOD; the rest is held only
// in batch OLD, expired, so its goods issue is refused
// (inventory.batch_expired). Closing it short is refused while the 4 are
// picked and not issued (shipping.picked_not_issued): the clerk picks it
// down to the 3 issued, then closes it short, and the 4 are open on the
// order again; OLD's stock is untouched.
func TestCloseShortOfAnExpiredRest(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Company("2000").Batches.ExpiryCheck = true
	})
	sealant := e.trackedMaterial(t, "Thread sealant", true, false)
	today := time.Now().UTC() // a month either side, so no company's time zone moves a date across its day
	day := func(months int) string { return today.AddDate(0, months, 0).Format(time.DateOnly) }
	for number, b := range map[string][2]string{"OLD": {day(-1), "10"}, "GOOD": {day(12), "3"}} {
		id := e.datedBatch(t, sealant, number, day(-3), b[0])
		e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": "561", "items": []any{
			e.stockItem(sealant, b[1], map[string]any{"batch_id": id})}}), "")
	}
	order := e.order(t, false, e.ofMaterial(sealant, "7 EA"))
	id, tag := e.picked(t, order, "1 7 EA")
	_, tag = e.partly(t, id, tag, part("1 3 EA", "GOOD"))
	e.Problem(422, "inventory.batch_expired", "POST", deliveries+"/"+id+":postGoodsIssue", issueBody(t, part("1 4 EA", "OLD")), tag)
	e.Problem(409, "shipping.picked_not_issued", "POST", deliveries+"/"+id+":closeShort", "", tag)
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 3 EA"), tag)
	got, _ := e.closeShort(t, id, tag)
	if got["status"] != "closed_short" {
		t.Errorf("the delivery: got %v, want closed_short", got["status"])
	}
	if o := e.orderItem(t, order); o != "3 delivered, 0 in delivery, 0 billed" {
		t.Errorf("the order's item: got %s, want 3 delivered and the 4 open again", o)
	}
	if s := e.stockByBatch(t, sealant); s != "OLD 10" {
		t.Errorf("stock by batch: got %q, want GOOD all issued (not listed) and OLD untouched", s)
	}
}

// TestRecheckAfterCloseShort (batch 106S: S2b6 × S2j4, S2j3): the
// bracket has 10 days' lead time at P1 and an order of 12 BOX asked for on
// 5 January 2099 is confirmed the 10 BOX in stock. Its delivery of the
// 10, issued in part (4 BOX) and closed short, gives the 6 back to the
// order item, which keeps the confirmation it had, as what a goods issue
// gives back keeps it. A later change of the requested date checks the
// open part again as for any open item: moved past the lead time it is
// confirmed in full on the new date, and moved sooner again it keeps what
// it was promised, never later.
func TestRecheckAfterCloseShort(t *testing.T) {
	e := setup(t)
	e.leadTime(t, e.bracket, 10)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	if got := confirmedOf(t, e.confirmedOn(t, id)); got != "10 BOX" {
		t.Fatalf("confirmed: got %s, want the stock alone, 10 BOX", got)
	}
	d, tag := e.picked(t, id.String(), "1 10 BOX")
	_, tag = e.partly(t, d, tag, part("1 4 BOX", ""))
	_, tag = e.Must(200, "POST", deliveries+"/"+d+":pick", pick("1 4 BOX"), tag)
	e.closeShort(t, d, tag)
	o, _ := e.Must(200, "GET", "/v1/sales-orders/"+id.String(), "", "")
	if got, want := confirmedOf(t, o)+": "+linesOf(t, o)+": "+e.orderItem(t, id.String()), "10 BOX: 1:2099-01-05 10 BOX: 4 delivered, 0 in delivery, 0 billed"; got != want {
		t.Errorf("closed short: got %s, want %s", got, want)
	}
	for _, c := range []struct{ name, day, want string }{
		{"moved past the lead time", "2099-01-20", "12 BOX: 2 BOX until 2099-01-11: 1:2099-01-20 12 BOX"},
		{"moved sooner again: the promise kept", "2099-01-05", "12 BOX: 2 BOX until 2099-01-11: 1:2099-01-05 12 BOX"},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := e.changedOn(t, id, redated(t, c.day))
			if got := confirmedOf(t, o) + ": " + onLeadOf(t, o) + ": " + linesOf(t, o); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}
