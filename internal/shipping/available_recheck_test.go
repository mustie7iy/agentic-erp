package shipping_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// A recheck on a changed requested delivery date (ADR-0082 As built, a
// recheck on a changed requested date), on the lead time tests' clock
// (available_lead_test.go): the bracket has 10 days' lead time at P1,
// which ends on 11 January 2099, and P1 holds 200 EA, 10 of its boxes.

// redated is a change of the requested delivery date alone to the day
// ("": cleared).
func redated(t *testing.T, day string) sales.OrderChangeInput {
	t.Helper()
	if day == "" {
		return sales.OrderChangeInput{DeliveryDateSet: true}
	}
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	return sales.OrderChangeInput{DeliveryDateSet: true, DeliveryDate: &d}
}

// checkedItem is the availability check of the first item in the order's
// last change's audit record, nil when the change checked nothing.
func (e env) checkedItem(t *testing.T, id uuid.UUID) map[string]any {
	t.Helper()
	a := e.audits(t, id.String(), "sales.sales_order.change")
	if len(a) == 0 {
		t.Fatal("got no change's audit record, want one")
	}
	checked, ok := a[len(a)-1]["availability"].(map[string]any)
	if !ok {
		return nil
	}
	return checked["items"].([]any)[0].(map[string]any)
}

// TestRecheckOnADateChange: a change of a confirmed order's requested
// delivery date alone checks again the items of a material with a lead
// time at the plant, by the rules a change of quantity checks them by:
// an item confirmed the stock alone, its date moved past the lead time,
// is confirmed in full on the new date, the rest on the lead time from
// the change's day; moved sooner again it keeps what it was promised.
// The change is audited with the check and published. An item of a
// material without a lead time keeps what it had, as stock arriving
// confirms nothing by itself; a date cleared, or one before the order's
// date, which stays refused, checks nothing.
func TestRecheckOnADateChange(t *testing.T) {
	e := setup(t)
	e.leadTime(t, e.bracket, 10)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	if got := confirmedOf(t, e.confirmedOn(t, id)); got != "10 BOX" {
		t.Fatalf("confirmed: got %s, want the stock alone, 10 BOX", got)
	}
	for _, c := range []struct {
		name, day, want string
	}{
		{"moved past the lead time", "2099-01-20", "12 BOX: 2 BOX until 2099-01-11: 1:2099-01-20 12 BOX"},
		{"moved sooner again: the promise kept", "2099-01-05", "12 BOX: 2 BOX until 2099-01-11: 1:2099-01-05 12 BOX"},
		{"cleared: nothing checked again", "", "12 BOX: 2 BOX until 2099-01-11: 1:<nil> 12 BOX"},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := e.changedOn(t, id, redated(t, c.day))
			if got := confirmedOf(t, o) + ": " + onLeadOf(t, o) + ": " + linesOf(t, o); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	audits := e.audits(t, id.String(), "sales.sales_order.change")
	if len(audits) != 3 {
		t.Fatalf("got %d change audit records, want 3", len(audits))
	}
	item := audits[0]["availability"].(map[string]any)["items"].([]any)[0].(map[string]any)
	if got := fmt.Sprint(item["confirmed_before"], " ", item["confirmed_quantity"], " ", item["lead_time_days"], " ", item["lead_time"]); got !=
		"10 12 10 map[date:2099-01-11T00:00:00Z quantity:2]" {
		t.Errorf("the date's check: got %s, want 10 BOX before, 12 after, 2 of it on the 10 days' lead time", got)
	}
	if got := e.checkedItem(t, id); got != nil {
		t.Errorf("the date cleared: got the check %v, want none", got)
	}
	var dates []any
	for _, p := range apitest.Published(t, e.Tenant, outbox.Event{Context: "sales", Name: "sales_order_changed"}) {
		if p["sales_order_id"] == id.String() && p["changes"] != float64(0) {
			dates = append(dates, p["requested_delivery_date"])
		}
	}
	if got := fmt.Sprint(dates); got != "[2099-01-20 2099-01-05 <nil>]" {
		t.Errorf("SalesOrderChanged: got the dates %s, want each change's", got)
	}
	t.Run("before the order's date: refused", func(t *testing.T) {
		before, tag := e.Must(200, "GET", "/v1/sales-orders/"+id.String(), "", "")
		e.Problem(422, "sales.invalid_requested_delivery_date", "POST", "/v1/sales-orders/"+id.String()+":change",
			`{"requested_delivery_date": "2020-01-01"}`, tag)
		after, _ := e.Must(200, "GET", "/v1/sales-orders/"+id.String(), "", "")
		if after["version"] != before["version"] || confirmedOf(t, after) != "12 BOX" {
			t.Errorf("after the refusal: got version %v and %s, want version %v and 12 BOX", after["version"], confirmedOf(t, after), before["version"])
		}
	})
	t.Run("a material without a lead time", func(t *testing.T) {
		unplanned := e.material(t, "Unplanned bracket", "trading_good")
		e.value(t, unplanned, "3000", "moving_average", "2.00")
		other := e.askedFor(t, "2099-01-05", e.ofMaterial(unplanned, "3 EA"))
		e.confirmedOn(t, other)
		e.receiveOf(t, unplanned, "5")
		o := e.changedOn(t, other, redated(t, "2099-01-20"))
		if got := confirmedOf(t, o); got != "0 EA" {
			t.Errorf("confirmed: got %s, want 0 EA kept, the stock that arrived confirmed by no date change", got)
		}
		if got := e.checkedItem(t, other); got != nil {
			t.Errorf("the change's check: got %v, want none", got)
		}
	})
}

// TestRecheckOfALaterLine: where the company confirms later, an item
// confirmed in full in time, its date moved before the lead time ends, is
// confirmed in two schedule lines; once its first line is delivered, a
// date moved past the lead time confirms it in one line on the new date
// and one moved sooner in two again: what is delivered keeps its
// confirmation, only the open part is checked again.
func TestRecheckOfALaterLine(t *testing.T) {
	e := confirmingLater(t)
	id := e.askedFor(t, "2099-01-20", e.ofMaterial(e.bracket, "12 BOX"))
	if got := linesOf(t, e.confirmedOn(t, id)); got != "1:2099-01-20 12 BOX" {
		t.Fatalf("confirmed: got %s, want 12 BOX in one line", got)
	}
	if got := linesOf(t, e.changedOn(t, id, redated(t, "2099-01-05"))); got != "1:2099-01-05 10 BOX + 2:2099-01-11 2 BOX" {
		t.Errorf("moved before the lead time ends: got %s, want the stock then and the rest later", got)
	}
	if got := fmt.Sprint(e.checkedItem(t, id)["lead_time"]); got != "map[date:2099-01-11T00:00:00Z later:true quantity:2]" {
		t.Errorf("the change's check: got %s, want 2 BOX confirmed later", got)
	}
	d, tag := e.Must(201, "POST", deliveries, e.create(id.String()), "")
	_, tag = e.Must(200, "POST", deliveries+"/"+d["id"].(string)+":pick", pick("1 10 BOX"), tag)
	e.issued(t, d["id"].(string), tag)
	for _, c := range []struct {
		name, day, want string
	}{
		{"delivered, moved past the lead time", "2099-01-20", "12 BOX: 1:2099-01-20 12 BOX"},
		{"delivered, moved sooner", "2099-01-03", "12 BOX: 1:2099-01-03 10 BOX + 2:2099-01-11 2 BOX"},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := e.changedOn(t, id, redated(t, c.day))
			if got := confirmedOf(t, o) + ": " + linesOf(t, o); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
			if got := rows(t, o, "items")[0]["delivered_quantity"].(map[string]any)["value"]; got != "10" {
				t.Errorf("delivered: got %v, want the 10 BOX issued", got)
			}
		})
	}
}

// TestRecheckOnALaterDay: a change of the date alone made days after
// the confirmation, when the lead time counted from the change's day ends
// later than the one the item's part on it rests on, keeps that part on
// its day: moved to a date after it, the item is confirmed in one line on
// the new date, not moved to a later line. Once stock leaves, so that more
// would rest on the lead time than did, the part is judged from the
// change's day, as any check judges it.
func TestRecheckOnALaterDay(t *testing.T) {
	e := confirmingLater(t)
	id := e.askedFor(t, "2099-01-12", e.ofMaterial(e.bracket, "22 BOX"))
	if got := linesOf(t, e.confirmedOn(t, id)); got != "1:2099-01-12 22 BOX" {
		t.Fatalf("confirmed: got %s, want 22 BOX in one line, 12 of it on the lead time until 11 January", got)
	}
	ninth := time.Date(2099, 1, 9, 12, 0, 0, 0, time.UTC)
	o := e.changedAt(t, ninth, id, redated(t, "2099-01-15"))
	if got := linesOf(t, o) + "; " + onLeadOf(t, o); got != "1:2099-01-15 22 BOX; 12 BOX until 2099-01-11" {
		t.Errorf("moved later on the 9th: got %s, want one line, the part on the lead time still until 11 January", got)
	}
	e.moved(t, "322", "100")
	o = e.changedAt(t, ninth, id, redated(t, "2099-01-16"))
	if got := linesOf(t, o) + "; " + onLeadOf(t, o); got != "1:2099-01-16 5 BOX + 2:2099-01-19 17 BOX; 17 BOX until 2099-01-19" {
		t.Errorf("with 5 BOX in quality inspection: got %s, want 17 BOX on the lead time from the 9th, later", got)
	}
}

// TestDateChangeAndConfirmationRace: a change of the date that checks an
// item again takes the material's lock at the plant, so another order's
// confirmation waits for it and counts what it promised: the changed
// order, confirmed the 10 BOX in stock and now asked for in time, takes 12
// of the 15 BOX after a receipt, and the other order the 3 left.
func TestDateChangeAndConfirmationRace(t *testing.T) {
	e := setup(t)
	e.leadTime(t, e.bracket, 10)
	changed := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	e.confirmedOn(t, changed)
	e.receive(t, "100")
	_, tag := e.Must(200, "GET", "/v1/sales-orders/"+changed.String(), "", "")
	other := e.otherCustomersOrder(t, `"requested_delivery_date": "2099-01-05", `, e.ofMaterial(e.bracket, "5 BOX"))
	h := clocked(t)
	var moved, second string
	errA, errB := apitest.Serialized(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		o, err := h.ChangeOrder(ctx, changed, etag.IfMatch(tag), redated(t, "2099-01-20"))
		if err == nil {
			moved = *o.Items[0].Confirmed
		}
		return err
	}, func(ctx context.Context) error {
		o, err := h.ConfirmOrder(ctx, uuid.MustParse(other), etag.IfMatch(`"1"`))
		if err == nil {
			second = *o.Items[0].Confirmed
		}
		return err
	})
	if errA != nil || errB != nil {
		t.Fatalf("got %v and %v, want both done", errA, errB)
	}
	if got := moved + " " + second; got != "12 3" {
		t.Errorf("confirmed: got the change's and the other's %s BOX, want 12 and the 3 left", got)
	}
}

// TestRecheckOnADateChangeDatabaseFailures: a change of the date that
// checks an item again reports each of its statements' failures.
func TestRecheckOnADateChangeDatabaseFailures(t *testing.T) {
	e := setup(t)
	e.leadTime(t, e.bracket, 10)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	e.confirmedOn(t, id)
	h := clocked(t)
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "recheck on a date change", func(ctx context.Context) error {
		_, err := h.ChangeOrder(ctx, id, etag.IfMatch(`"2"`), redated(t, "2099-01-20"))
		return err
	})
}
