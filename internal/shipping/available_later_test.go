package shipping_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// Confirmation on a later date than asked for (S2j3; ADR-0082 As built
// S2j3), on the lead time tests' clock (available_lead_test.go): company
// 2000 confirms later, the bracket has 10 days' lead time at P1, which
// ends on 11 January 2099, and P1 holds 200 EA, 10 of its boxes.

// confirmingLater is setup with company 2000 confirming on a later date
// than asked for and the bracket's lead time of 10 days.
func confirmingLater(t *testing.T) env {
	t.Helper()
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Company("2000").Availability.LaterConfirmation = true
	})
	e.leadTime(t, e.bracket, 10)
	return e
}

// linesOf are the schedule lines of the order's items, "date quantity
// unit" each joined by " + ", the items by ", "; "-" for an item with
// none.
func linesOf(t *testing.T, o map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range rows(t, o, "items") {
		var lines []string
		for _, l := range rows(t, it, "schedule_lines") {
			q := l["confirmed_quantity"].(map[string]any)
			lines = append(lines, fmt.Sprintf("%v:%v %v %v", l["line_no"], l["date"], q["value"], q["unit"]))
		}
		if len(lines) == 0 {
			lines = []string{"-"}
		}
		out = append(out, strings.Join(lines, " + "))
	}
	return strings.Join(out, ", ")
}

// TestConfirmationOnALaterDate: where the company confirms later, an
// order asked for before the lead time ends is confirmed in full, in two
// schedule lines: the stock on the requested date and the rest on the day
// the lead time ends, which counts as promised; one asked for in time
// keeps one line, as S2j2 confirms it; one asked for no date, and a
// material without a lead time, get the stock alone. The audit record
// says the part is confirmed later.
func TestConfirmationOnALaterDate(t *testing.T) {
	e := confirmingLater(t)
	unplanned := e.material(t, "Unplanned bracket", "trading_good")
	for _, c := range []struct {
		name, date, item, want, wantLines string
	}{
		{"asked for before the lead time ends", "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"), "12 BOX",
			"1:2099-01-05 10 BOX + 2:2099-01-11 2 BOX"},
		{"the next, with nothing left in stock", "2099-01-05", e.ofMaterial(e.bracket, "3 EA"), "3 EA", "1:2099-01-11 3 EA"},
		{"asked for the day it ends: one line", "2099-01-11", e.ofMaterial(e.bracket, "1 BOX"), "1 BOX", "1:2099-01-11 1 BOX"},
		{"asked for no date: the stock alone", "", e.ofMaterial(e.bracket, "1 BOX"), "0 BOX", "-"},
		{"a material without a lead time: the stock alone", "2099-01-05", e.ofMaterial(unplanned, "1 EA"), "0 EA", "-"},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := e.confirmedOn(t, e.askedFor(t, c.date, c.item))
			if got := confirmedOf(t, o); got != c.want {
				t.Errorf("confirmed: got %s, want %s", got, c.want)
			}
			if got := linesOf(t, o); got != c.wantLines {
				t.Errorf("schedule lines: got %s, want %s", got, c.wantLines)
			}
		})
	}
	t.Run("audited", func(t *testing.T) {
		id := e.askedFor(t, "2099-01-02", e.ofMaterial(e.bracket, "1 EA"))
		e.confirmedOn(t, id)
		a := e.audits(t, id.String(), "sales.sales_order.confirm")
		if len(a) != 1 {
			t.Fatalf("got %d audit records, want 1", len(a))
		}
		item := a[0]["availability"].(map[string]any)["items"].([]any)[0].(map[string]any)
		if got := fmt.Sprint(item["lead_time"]); got != "map[date:2099-01-11T00:00:00Z later:true quantity:1]" {
			t.Errorf("the item's check: got %s, want 1 EA confirmed later, for 11 January", got)
		}
	})
}

// TestLaterLineDelivered: an outbound delivery takes a later schedule
// line only from its day: before it, what is open is the first line's,
// and a request for more is refused naming the later part; from its day
// the later line is open too. The planning run's demand is due by line.
func TestLaterLineDelivered(t *testing.T) {
	e := confirmingLater(t)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	e.confirmedOn(t, id)
	p := e.Problem(422, "sales.exceeds_open_quantity", "POST", deliveries, e.create(id.String(), "1 11 BOX"), "")
	if d := fmt.Sprint(p["detail"]); !strings.Contains(d, "10 BOX open") || !strings.Contains(d, "2 of it for 2099-01-11") {
		t.Errorf("the refusal: got %q, want 10 BOX open, 2 of it for 11 January", d)
	}
	d, _ := e.Must(201, "POST", deliveries, e.create(id.String()), "")
	if got := fmt.Sprint(rows(t, d, "items")[0]["quantity"]); got != "map[unit:BOX value:10]" {
		t.Errorf("a delivery of what is open today: got %s, want the first line's 10 BOX", got)
	}
	e.Problem(422, "sales.nothing_to_deliver", "POST", deliveries, e.create(id.String()), "")
	var demand []sales.DueRequirement
	if err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		demand, err = sales.Orders{}.PlantRequirementsDue(ctx, e.p1, []uuid.UUID{uuid.MustParse(e.bracket)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := dueOf(demand); got != "2099-01-05 10 BOX, 2099-01-11 2 BOX" {
		t.Errorf("the demand: got %s, want each line due on its day", got)
	}
	for _, c := range []struct {
		name string
		day  time.Time
		want string
	}{
		{"the day before the later line's", time.Date(2099, 1, 10, 12, 0, 0, 0, time.UTC), "nothing to deliver"},
		{"on its day", time.Date(2099, 1, 11, 12, 0, 0, 0, time.UTC), "2 BOX"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ""
			err := e.inRequest(t, func(ctx context.Context) error {
				shipped, err := endpointsOn(t, c.day).Ship(ctx, sales.ShipInput{OrderID: id, DeliveryID: uuid.New(), DeliveryNumber: "OD9", PlantID: e.p1,
					Open: []int32{1}})
				if err == nil {
					got = shipped.Items[0].Quantity + " " + shipped.Items[0].Unit
				}
				return err
			})
			if err != nil {
				got = "nothing to deliver"
				if !strings.Contains(err.Error(), "nothing open") {
					t.Fatal(err)
				}
			}
			if got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// TestLaterLineOnAChange: a change of the item's quantity checks it
// again, the rest later from the change's day; a change of the requested
// date to one on or after the later line's day checks it again too
// (TestRecheckOnADateChange), in time for the lead time, so the part on
// it is no longer later and the item has one line, which a delivery then
// takes at once.
func TestLaterLineOnAChange(t *testing.T) {
	e := confirmingLater(t)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	e.confirmedOn(t, id)
	unit, q := "BOX", "13"
	o := e.changedOn(t, id, sales.OrderChangeInput{Items: []sales.ItemChangeInput{{ItemNo: 1, Quantity: &q, Unit: &unit}}})
	if got := linesOf(t, o); got != "1:2099-01-05 10 BOX + 2:2099-01-11 3 BOX" {
		t.Errorf("raised: got %s, want 3 BOX later", got)
	}
	later := time.Date(2099, 1, 20, 0, 0, 0, 0, time.UTC)
	o = e.changedOn(t, id, sales.OrderChangeInput{DeliveryDateSet: true, DeliveryDate: &later})
	if got := linesOf(t, o) + "; " + onLeadOf(t, o); got != "1:2099-01-20 13 BOX; 3 BOX until 2099-01-11" {
		t.Errorf("asked for after the later line's day: got %s, want one line, the part on the lead time in time", got)
	}
	d, _ := e.Must(201, "POST", deliveries, e.create(id.String()), "")
	if got := fmt.Sprint(rows(t, d, "items")[0]["quantity"]); got != "map[unit:BOX value:13]" {
		t.Errorf("a delivery once the line is on the requested date: got %s, want all 13 BOX", got)
	}
}

// TestLaterConfirmationOff: a company that does not confirm later (the
// default) confirms an order asked for before the lead time ends the
// stock alone, in one line, as S2j2 does.
func TestLaterConfirmationOff(t *testing.T) {
	e := setup(t)
	e.leadTime(t, e.bracket, 10)
	o := e.confirmedOn(t, e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX")))
	if got := confirmedOf(t, o) + "; " + linesOf(t, o); got != "10 BOX; 1:2099-01-05 10 BOX" {
		t.Errorf("got %s, want the stock alone, one line", got)
	}
}

// TestLaterConfirmationDatabaseFailures: a confirmation that confirms
// later, and a delivery of its order, report each of their statements'
// failures.
func TestLaterConfirmationDatabaseFailures(t *testing.T) {
	e := confirmingLater(t)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	h := clocked(t)
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "confirm later", func(ctx context.Context) error {
		_, err := h.ConfirmOrder(ctx, id, etag.IfMatch(`"1"`))
		return err
	})
	e.confirmedOn(t, id)
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "deliver the first line", func(ctx context.Context) error {
		_, err := h.Ship(ctx, sales.ShipInput{OrderID: id, DeliveryID: uuid.New(), DeliveryNumber: "OD9", PlantID: e.p1, Open: []int32{1}})
		return err
	})
}

// endpointsOn are the sales context's endpoints on a clock at the
// instant.
func endpointsOn(t *testing.T, at time.Time) *sales.Endpoints {
	t.Helper()
	pages, err := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	if err != nil {
		t.Fatal(err)
	}
	return app.Sales(app.Config{Pages: pages, Now: func() time.Time { return at }})
}

// dueOf is the demand by day, "day quantity unit" each.
func dueOf(ds []sales.DueRequirement) string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = fmt.Sprintf("%s %s %s", d.Due.Format(time.DateOnly), d.Quantity, d.Unit)
	}
	return strings.Join(out, ", ")
}
