package mrp_test

import (
	"testing"
)

// TestPlanningRunReschedulingWithPlannedDelivery (batch 149: V462 × S2l2,
// batch 106S's planned delivery time): the bracket, planned lot for lot
// with a planned delivery time of 10 days at P1, is ordered 250 for a
// week after the run's day with 200 in stock and an open purchase order
// of 30 due in two weeks. Both dates show on the run's line and neither
// changes the other: the 50 the run proposes are needed on the run's
// day, as a lot-for-lot shortage is, so they are to be ordered that day
// and are late; the order is proposed to be brought forward to the
// demand's day, the day it is needed, which is not dated back by the
// planned delivery time (it is the day of the receipt, not of ordering)
// and not checked against it: a day nearer than the delivery time is
// still proposed, for the buyer to ask the supplier.
func TestPlanningRunReschedulingWithPlannedDelivery(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "0")
	day := e.runDay(t)
	e.deliverIn(t, 10)
	e.confirmedOn(t, "250", day(7))
	e.orderedBy(t, "PO1", "released", "30", day(14))
	r := e.run(t)
	if got, want := dating(t, r, e.bracket), "10 "+day(0)+" 50"; got != want {
		t.Errorf("the line's dating: got %s, want %s", got, want)
	}
	if got, want := rescheduling(t, r, e.bracket), "-; bring_forward purchase_order PO1 1 30 EA 14>7 sales_order"; got != want {
		t.Errorf("the line's rescheduling: got %s, want %s", got, want)
	}
}
