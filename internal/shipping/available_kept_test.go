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

// A quantity change keeps the promise (S2j5; product owner 2026-11-30;
// ADR-0082 As built S2j5), on the lead time tests' clock
// (available_lead_test.go) where company 2000 confirms later
// (available_later_test.go): the bracket has 10 days' lead time at P1,
// which ends on 11 January 2099, and P1 holds 200 EA, 10 of its boxes.

// boxes is a change of the first item's quantity to q BOX.
func boxes(q string) []sales.ItemChangeInput {
	unit := "BOX"
	return []sales.ItemChangeInput{{ItemNo: 1, Quantity: &q, Unit: &unit}}
}

// TestRaiseKeepsThePromise: an item confirmed in full from stock on its
// requested date, raised after stock left for quality inspection, keeps
// its promise on that date, and only the quantity added is checked: it
// has a later line of its own. A delivery takes the first line, the
// planning run counts each line due on its day, and the item lowered
// again loses the later line first.
func TestRaiseKeepsThePromise(t *testing.T) {
	e := confirmingLater(t)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "8 BOX"))
	if got := linesOf(t, e.confirmedOn(t, id)); got != "1:2099-01-05 8 BOX" {
		t.Fatalf("confirmed: got %s, want 8 BOX in one line", got)
	}
	e.moved(t, "322", "100")
	o := e.changedOn(t, id, sales.OrderChangeInput{Items: boxes("9")})
	if got := confirmedOf(t, o) + ": " + linesOf(t, o); got != "9 BOX: 1:2099-01-05 8 BOX + 2:2099-01-11 1 BOX" {
		t.Errorf("raised with 5 BOX unrestricted: got %s, want the 8 BOX kept on 5 January and the added box later", got)
	}
	checked := e.checkedItem(t, id)
	if got := fmt.Sprint(checked["confirmed_before"], " ", checked["lead_time"]); got !=
		"8 map[date:2099-01-11T00:00:00Z later:true quantity:1]" {
		t.Errorf("the change's check: got %s, want 8 BOX before and the added box later", got)
	}
	p := e.Problem(422, "sales.exceeds_open_quantity", "POST", deliveries, e.create(id.String(), "1 9 BOX"), "")
	if d := fmt.Sprint(p["detail"]); !strings.Contains(d, "8 BOX open") {
		t.Errorf("a delivery of all 9 now: got %q, want 8 BOX open", d)
	}
	d, _ := e.Must(201, "POST", deliveries, e.create(id.String()), "")
	if got := fmt.Sprint(rows(t, d, "items")[0]["quantity"]); got != "map[unit:BOX value:8]" {
		t.Errorf("a delivery of what is open today: got %s, want the first line's 8 BOX", got)
	}
	var demand []sales.DueRequirement
	if err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		demand, err = sales.Orders{}.PlantRequirementsDue(ctx, e.p1, []uuid.UUID{uuid.MustParse(e.bracket)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := dueOf(demand); got != "2099-01-05 8 BOX, 2099-01-11 1 BOX" {
		t.Errorf("the demand: got %s, want each line due on its day", got)
	}
	o = e.changedOn(t, id, sales.OrderChangeInput{Items: boxes("8")})
	if got := confirmedOf(t, o) + ": " + linesOf(t, o); got != "8 BOX: 1:2099-01-05 8 BOX" {
		t.Errorf("lowered to 8 again: got %s, want the later line gone", got)
	}
}

// TestRaiseOnALaterDay: an item confirmed in two lines, raised days
// after its confirmation, when the lead time from the change's day ends
// later than its later line, keeps both lines on their days; the box
// added, which would need a third line, is left unconfirmed, as a
// shortage is. Lowered, it loses the later line's quantity first.
func TestRaiseOnALaterDay(t *testing.T) {
	e := confirmingLater(t)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	if got := linesOf(t, e.confirmedOn(t, id)); got != "1:2099-01-05 10 BOX + 2:2099-01-11 2 BOX" {
		t.Fatalf("confirmed: got %s, want the stock then and the rest later", got)
	}
	ninth := time.Date(2099, 1, 9, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, quantity, want string
	}{
		{"raised on the 9th", "13", "12 BOX: 1:2099-01-05 10 BOX + 2:2099-01-11 2 BOX; 2 BOX until 2099-01-11"},
		{"lowered on the 9th", "11", "11 BOX: 1:2099-01-05 10 BOX + 2:2099-01-11 1 BOX; 1 BOX until 2099-01-11"},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := e.changedAt(t, ninth, id, sales.OrderChangeInput{Items: boxes(c.quantity)})
			if got := confirmedOf(t, o) + ": " + linesOf(t, o) + "; " + onLeadOf(t, o); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// TestRaiseAndRedate: a change of the quantity and the requested date in
// one request keeps the promise on its days, as a change of the date
// alone never moves one later (S2j4): on the day of the confirmation,
// asked for sooner and raised, the added box joins the later line; on
// the 9th, asked for after the later line's day and raised, the item is
// in one line on the new date and the box added, which the lead time from
// the 9th would confirm later still, is left unconfirmed; asked for after
// the lead time from the 9th ends, the item is confirmed in full in one
// line, its part on the lead time (no longer later) joined by the box.
func TestRaiseAndRedate(t *testing.T) {
	day := func(s string) *time.Time {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return &d
	}
	for _, c := range []struct {
		name       string
		at         time.Time
		date       string
		want, lead string
	}{
		{"on the day, asked for sooner", checkedOn, "2099-01-04", "13 BOX: 1:2099-01-04 10 BOX + 2:2099-01-11 3 BOX", "3 BOX until 2099-01-11"},
		{"on the 9th, asked for after the later line", time.Date(2099, 1, 9, 12, 0, 0, 0, time.UTC), "2099-01-15", "12 BOX: 1:2099-01-15 12 BOX",
			"2 BOX until 2099-01-11"},
		{"on the 9th, asked for after the lead time from the 9th", time.Date(2099, 1, 9, 12, 0, 0, 0, time.UTC), "2099-01-20",
			"13 BOX: 1:2099-01-20 13 BOX", "3 BOX until 2099-01-19"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := confirmingLater(t)
			id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
			e.confirmedOn(t, id)
			o := e.changedAt(t, c.at, id, sales.OrderChangeInput{Items: boxes("13"), DeliveryDateSet: true, DeliveryDate: day(c.date)})
			if got := confirmedOf(t, o) + ": " + linesOf(t, o); got != c.want {
				t.Errorf("schedule lines: got %s, want %s", got, c.want)
			}
			if got := onLeadOf(t, o); got != c.lead {
				t.Errorf("on the lead time: got %s, want %s", got, c.lead)
			}
		})
	}
}
