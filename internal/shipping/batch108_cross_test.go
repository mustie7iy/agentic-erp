package shipping_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// Batch 108S's cross-lane check of an item's rest rejected (T78f) against
// a quantity change keeping the promise (S2j5, batch 107S), on the lead
// time tests' clock where company 2000 confirms later
// (available_later_test.go): the bracket has 10 days' lead time at P1,
// which ends on 11 January 2099, and P1 holds 10 of its boxes.

// TestRejectionCutsTheLaterLineFirst (batch 108S: T78f × S2j5): an order
// of 12 BOX asked for on 5 January 2099 is confirmed in two schedule
// lines, the 10 in stock on the 5th and 2 on the lead time's end. 4 BOX
// delivered, the item's rest rejected: its promise is cut to the 4 it
// keeps as a lower quantity cuts it, the later line first, then the first
// line, and nothing is promised for the rejected rest, so a new order is
// confirmed the 6 BOX the stock still holds on its requested date; the
// planning run's demand (PlantRequirementsDue) holds the new order's
// lines and nothing of the first order, whose rest is not demand any more
// (T78f × S2n3: a plan month is consumed only by what stays ordered).
func TestRejectionCutsTheLaterLineFirst(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Company("2000").Availability.LaterConfirmation = true
		c.Sales.RejectionReasons = []config.RejectionReason{{Code: "LATE", Description: "Delivery too late"}}
	})
	e.leadTime(t, e.bracket, 10)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	if got := linesOf(t, e.confirmedOn(t, id)); got != "1:2099-01-05 10 BOX + 2:2099-01-11 2 BOX" {
		t.Fatalf("confirmed: got %s, want the stock on the 5th and the rest on the lead time's end", got)
	}
	d, tag := e.picked(t, id.String(), "1 4 BOX")
	e.issued(t, d, tag)
	o := e.changedOn(t, id, sales.OrderChangeInput{Rejected: []sales.ItemRejectionInput{{ItemNo: 1, ReasonCode: "LATE"}}})
	if got := confirmedOf(t, o) + ": " + linesOf(t, o) + "; " + onLeadOf(t, o) + ": " + e.orderItem(t, id.String()); got !=
		"4 BOX: 1:2099-01-05 4 BOX; - <nil>: 4 delivered, 0 in delivery, 0 billed" {
		t.Errorf("rejected: got %s, want the 4 delivered kept on the 5th, the later line gone and nothing on the lead time", got)
	}
	other := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "6 BOX"))
	if got := linesOf(t, e.confirmedOn(t, other)); got != "1:2099-01-05 6 BOX" {
		t.Errorf("a new order: got %s, want the 6 BOX left in stock on the 5th", got)
	}
	var demand []sales.DueRequirement
	if err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		demand, err = sales.Orders{}.PlantRequirementsDue(ctx, e.p1, []uuid.UUID{uuid.MustParse(e.bracket)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := dueOf(demand); got != "2099-01-05 6 BOX" {
		t.Errorf("the demand: got %s, want the new order's line alone", got)
	}
}
