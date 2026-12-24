package shipping_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// Requested delivery dates per order item (V253; ADR-0067 As built V253)
// in the availability check, on the lead time tests' clock with company
// 2000 confirming later (available_later_test.go): the bracket's lead
// time of 10 days ends on 11 January 2099, and P1 holds 10 of its boxes.

// askedOn is the item's JSON asking for its own delivery date.
func askedOn(item, day string) string {
	return strings.TrimSuffix(item, "}") + fmt.Sprintf(`, "requested_delivery_date": %q}`, day)
}

// TestItemsCheckedOnTheirOwnDays: each item is checked for the day it is
// asked for, its own or the order's: an item asked for sooner than the
// lead time's end has the stock on its day and the rest later, beside an
// item that takes the order's day, which the lead time reaches, so it is
// confirmed in full on that day; an outbound delivery takes the first
// item's later line only from its day, and the planning run counts each
// item due on its own day. A change of an item's own date checks it
// again; a change of the order's date checks again the items without one
// of their own, and leaves an item with its own date as it is.
func TestItemsCheckedOnTheirOwnDays(t *testing.T) {
	e := confirmingLater(t)
	id := e.askedFor(t, "2099-01-20", askedOn(e.ofMaterial(e.bracket, "12 BOX"), "2099-01-05"), e.ofMaterial(e.bracket, "3 EA"))
	o := e.confirmedOn(t, id)
	if got := linesOf(t, o); got != "1:2099-01-05 10 BOX + 2:2099-01-11 2 BOX, 1:2099-01-20 3 EA" {
		t.Errorf("schedule lines: got %s, want the first item's on its own day and later, the second's on the order's", got)
	}
	p := e.Problem(422, "sales.exceeds_open_quantity", "POST", deliveries, e.create(id.String(), "1 11 BOX"), "")
	if d := fmt.Sprint(p["detail"]); !strings.Contains(d, "2 of it for 2099-01-11") {
		t.Errorf("a delivery of the later line before its day: got %q, want it named", d)
	}
	var demand []sales.DueRequirement
	if err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		demand, err = sales.Orders{}.PlantRequirementsDue(ctx, e.p1, []uuid.UUID{uuid.MustParse(e.bracket)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := dueOf(demand); got != "2099-01-05 10 BOX, 2099-01-11 2 BOX, 2099-01-20 3 EA" {
		t.Errorf("the demand: got %s, want each item due on its own day", got)
	}
	inTime := time.Date(2099, 1, 11, 0, 0, 0, 0, time.UTC)
	o = e.changedOn(t, id, sales.OrderChangeInput{Items: []sales.ItemChangeInput{{ItemNo: 1, DateSet: true, Date: &inTime}}})
	if got := linesOf(t, o); got != "1:2099-01-11 12 BOX, 1:2099-01-20 3 EA" {
		t.Errorf("the first item asked for the lead time's end: got %s, want one line on that day", got)
	}
	moved := time.Date(2099, 1, 25, 0, 0, 0, 0, time.UTC)
	o = e.changedOn(t, id, sales.OrderChangeInput{DeliveryDateSet: true, DeliveryDate: &moved})
	if got := linesOf(t, o); got != "1:2099-01-11 12 BOX, 1:2099-01-25 3 EA" {
		t.Errorf("the order's date moved: got %s, want the second item moved and the first on its own day", got)
	}
	o = e.changedOn(t, id, sales.OrderChangeInput{Items: []sales.ItemChangeInput{{ItemNo: 1, DateSet: true}}})
	if got := linesOf(t, o); got != "1:2099-01-25 12 BOX, 1:2099-01-25 3 EA" {
		t.Errorf("the first item's own date cleared: got %s, want it on the order's day", got)
	}
}

// TestPlannedReceiptsByItemDay: where the company counts planned receipts
// (V445), each item counts those due by its own day (V253), not by its
// order's: an item asked for before a purchase order is due has the stock
// alone, and the item asked for on the order's later day has the receipt
// too, so the order never promises a receipt before it is due. Its audit
// record names each item's day. An order's items asked for on one day,
// the order's, read the receipts once.
func TestPlannedReceiptsByItemDay(t *testing.T) {
	e := countingReceipts(t)
	e.onOrder(t, "4500000001", "released", e.bracket, "100", "EA", "2099-01-10")
	id := e.askedFor(t, "2099-01-20", askedOn(e.ofMaterial(e.bracket, "250 EA"), "2099-01-05"), e.ofMaterial(e.bracket, "50 EA"))
	if got := confirmedOf(t, e.confirmedOn(t, id)); got != "200 EA, 50 EA" {
		t.Errorf("confirmed: got %s, want the stock alone for 5 January and the receipt for the 20th", got)
	}
	a := e.audits(t, id.String(), "sales.sales_order.confirm")
	if len(a) != 1 {
		t.Fatalf("got %d audit records, want 1", len(a))
	}
	var counted []string
	for _, it := range a[0]["availability"].(map[string]any)["items"].([]any) {
		counted = append(counted, fmt.Sprint(it.(map[string]any)["planned_receipts"]))
	}
	if got, want := strings.Join(counted, ", "), "map[due_by:2099-01-05 quantity:0 unit:EA], map[due_by:2099-01-20 quantity:100 unit:EA]"; got != want {
		t.Errorf("counted: got %s, want %s", got, want)
	}
}
