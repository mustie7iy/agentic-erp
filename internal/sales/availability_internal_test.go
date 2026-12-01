package sales

import (
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// TestConfirm: an item is confirmed as far as its material is available,
// in its own unit rounded down to six decimals, never below what it had
// confirmed (up to its quantity) nor above its quantity, and what it
// promises and has not delivered is counted out of what is available. A
// material of which a promise cannot be valued, its unit no longer one of
// the material's, has nothing available; an item in such a unit keeps
// what it had.
func TestConfirm(t *testing.T) {
	m := materials.Material{ID: uuid.New(), BaseUnit: "EA", Units: []materials.Unit{{Code: "PAK", Numerator: 3, Denominator: 1}}}
	confirmed := func(q string) *string { return &q }
	for _, c := range []struct {
		name                 string
		free                 string
		unknown              bool
		item                 OrderItem
		want, wantLeft       string
		wantUnknownAfterTake bool
	}{
		{"all of it", "10", false, OrderItem{Item: Item{Quantity: "4", Unit: "EA"}, Delivered: "0"}, "4", "6", false},
		{"part, rounded down in the item's unit", "1", false, OrderItem{Item: Item{Quantity: "2", Unit: "PAK"}, Delivered: "0"}, "0.333333", "0.000001", false},
		{"nothing available", "-5", false, OrderItem{Item: Item{Quantity: "2", Unit: "EA"}, Delivered: "0"}, "0", "-5", false},
		{"an increase keeps what was confirmed", "0", false, OrderItem{Item: Item{Quantity: "9", Unit: "EA"}, Delivered: "1", Confirmed: confirmed("3")},
			"3", "-2", false},
		{"a decrease to below what was confirmed", "0", false, OrderItem{Item: Item{Quantity: "2", Unit: "EA"}, Delivered: "1", Confirmed: confirmed("3")},
			"2", "-1", false},
		{"delivered counts as reached", "2", false, OrderItem{Item: Item{Quantity: "9", Unit: "EA"}, Delivered: "4", Confirmed: confirmed("4")}, "6", "0", false},
		{"a promise of the material could not be valued", "10", true, OrderItem{Item: Item{Quantity: "2", Unit: "EA"}, Delivered: "0"}, "0", "10", true},
		{"its own unit no longer the material's", "10", false, OrderItem{Item: Item{Quantity: "5", Unit: "BOX"}, Delivered: "0", Confirmed: confirmed("1")},
			"1", "10", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := stockLeft{left: map[uuid.UUID]*big.Rat{m.ID: money.ParseRat(c.free)}, unknown: map[uuid.UUID]bool{m.ID: c.unknown}}
			c.item.MaterialID = &m.ID
			p := s.confirm(c.item, m, leadTime{}, false, false, nil)
			if p.confirmed != c.want {
				t.Errorf("confirmed: got %s, want %s", p.confirmed, c.want)
			}
			if left := money.PlainQuantity(s.left[m.ID]); left != c.wantLeft {
				t.Errorf("left: got %s, want %s", left, c.wantLeft)
			}
			if p.unvalued != (c.item.Unit == "BOX") {
				t.Errorf("unvalued: got %v, want it only for a unit the material lacks", p.unvalued)
			}
			if s.unknown[m.ID] != c.wantUnknownAfterTake {
				t.Errorf("unknown: got %v, want %v", s.unknown[m.ID], c.wantUnknownAfterTake)
			}
		})
	}
}

// TestConfirmedRuleAnswered: the database's refusal of a delivery beyond
// what an item confirmed (sales_order_item_confirmed) is answered as the
// application's own refusal, 409 sales.exceeds_open_quantity.
func TestConfirmedRuleAnswered(t *testing.T) {
	p := problem.From(fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23514", ConstraintName: "sales_order_item_confirmed"}))
	if p == nil || p.Status != 409 || p.Code != "sales.exceeds_open_quantity" {
		t.Errorf("got %+v, want 409 sales.exceeds_open_quantity", p)
	}
}

// TestConfirmOnTheLeadTime (S2j2): an item of a material whose lead time
// the order's date reaches is confirmed in full, the stock first and the
// rest on the lead time until it ends, and all of it counts as promised;
// a check of stock alone keeps no more on the lead time than rested on it
// before, less the stock that arrived since, and moves nothing onto it;
// a later line stays as it is, and an item checked again has its rest
// confirmed on the lead time only beside a part on the same footing
// (S2j5); an item in a unit the material lacks keeps what it had, with
// what of it rested on the lead time.
func TestConfirmOnTheLeadTime(t *testing.T) {
	m := materials.Material{ID: uuid.New(), BaseUnit: "EA", Units: []materials.Unit{{Code: "PAK", Numerator: 3, Denominator: 1}}}
	ends, before := time.Date(2099, 1, 11, 0, 0, 0, 0, time.UTC), time.Date(2099, 1, 4, 0, 0, 0, 0, time.UTC)
	reached, short := leadTime{days: 10, ends: ends, reached: true}, leadTime{days: 10, ends: ends}
	later := leadTime{days: 10, ends: ends, later: true}
	q := func(s string) *string { return &s }
	rested := func(s string) *LeadPart { return &LeadPart{Quantity: s, Date: before} }
	restedLater := func(s string) *LeadPart { return &LeadPart{Quantity: s, Date: before, Later: true} }
	for _, c := range []struct {
		name          string
		free          string
		item          OrderItem
		lt            leadTime
		hasLead       bool
		want, wantFor string // what it confirms, and what of it rests on the lead time ("-": nothing) "until" the day
		wantLeft      string
	}{
		{"reached: the stock first, the rest on the lead time", "4", OrderItem{Item: Item{Quantity: "10", Unit: "EA"}, Delivered: "0"}, reached, true,
			"10", "6 until 2099-01-11", "-6"},
		{"reached, all of it in stock", "20", OrderItem{Item: Item{Quantity: "10", Unit: "EA"}, Delivered: "0"}, reached, true, "10", "-", "10"},
		{"reached with nothing in stock", "-3", OrderItem{Item: Item{Quantity: "2", Unit: "EA"}, Delivered: "0"}, reached, true,
			"2", "2 until 2099-01-11", "-5"},
		{"not reached: the stock alone", "4", OrderItem{Item: Item{Quantity: "10", Unit: "EA"}, Delivered: "0"}, short, true, "4", "-", "0"},
		{"no lead time", "4", OrderItem{Item: Item{Quantity: "10", Unit: "EA"}, Delivered: "0"}, leadTime{}, false, "4", "-", "0"},
		{"reached, in packs rounded down", "4", OrderItem{Item: Item{Quantity: "2", Unit: "PAK"}, Delivered: "0"}, reached, true,
			"2", "0.666667 until 2099-01-11", "-2"},
		{"reached, part of it delivered", "0", OrderItem{Item: Item{Quantity: "8", Unit: "EA"}, Delivered: "5", Confirmed: q("5")}, reached, true,
			"8", "3 until 2099-01-11", "-3"},
		{"checked again short: what rested on it stays", "4", OrderItem{Item: Item{Quantity: "12", Unit: "EA"}, Delivered: "0", Confirmed: q("10"),
			LeadTime: rested("6")}, short, true, "10", "6 until 2099-01-04", "-6"},
		{"checked again short, stock arrived: less rests on it", "7", OrderItem{Item: Item{Quantity: "12", Unit: "EA"}, Delivered: "0", Confirmed: q("10"),
			LeadTime: rested("6")}, short, true, "10", "3 until 2099-01-04", "-3"},
		{"checked again short, all in stock now", "12", OrderItem{Item: Item{Quantity: "12", Unit: "EA"}, Delivered: "0", Confirmed: q("10"),
			LeadTime: rested("6")}, short, true, "12", "-", "0"},
		{"checked again with stock alone: nothing moves onto it", "4", OrderItem{Item: Item{Quantity: "12", Unit: "EA"}, Delivered: "0", Confirmed: q("10")},
			short, true, "10", "-", "-6"},
		{"checked again reached: the new end", "4", OrderItem{Item: Item{Quantity: "12", Unit: "EA"}, Delivered: "0", Confirmed: q("10"),
			LeadTime: rested("6")}, reached, true, "12", "8 until 2099-01-11", "-8"},
		{"a unit the material lacks keeps what rested on it", "10", OrderItem{Item: Item{Quantity: "5", Unit: "BOX"}, Delivered: "0", Confirmed: q("2"),
			LeadTime: rested("1")}, reached, true, "2", "1 until 2099-01-04", "10"},
		// S2j3: the company confirms on a later date than asked for.
		{"later: the stock first, the rest later", "4", OrderItem{Item: Item{Quantity: "10", Unit: "EA"}, Delivered: "0"}, later, true,
			"10", "6 until 2099-01-11 later", "-6"},
		{"later, all of it in stock", "20", OrderItem{Item: Item{Quantity: "10", Unit: "EA"}, Delivered: "0"}, later, true, "10", "-", "10"},
		{"later checked again on its line's day: the rest joins it", "4", OrderItem{Item: Item{Quantity: "12", Unit: "EA"}, Delivered: "0",
			Confirmed: q("10"), LeadTime: &LeadPart{Quantity: "6", Date: ends, Later: true}}, later, true, "12", "8 until 2099-01-11 later", "-8"},
		{"later checked again, its line sooner: kept, the rest unconfirmed", "4", OrderItem{Item: Item{Quantity: "12", Unit: "EA"}, Delivered: "0",
			Confirmed: q("10"), LeadTime: restedLater("6")}, later, true, "10", "6 until 2099-01-04 later", "-6"},
		{"later, checked again with stock alone: the later line stays as it is", "7", OrderItem{Item: Item{Quantity: "12", Unit: "EA"}, Delivered: "0",
			Confirmed: q("10"), LeadTime: restedLater("6")}, short, true, "10", "6 until 2099-01-04 later", "-3"},
		{"later, a unit the material lacks keeps what it had", "10", OrderItem{Item: Item{Quantity: "5", Unit: "BOX"}, Delivered: "0", Confirmed: q("2")},
			later, true, "2", "-", "10"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := stockLeft{left: map[uuid.UUID]*big.Rat{m.ID: money.ParseRat(c.free)}, unknown: map[uuid.UUID]bool{}}
			c.item.MaterialID = &m.ID
			p := s.confirm(c.item, m, c.lt, c.hasLead, false, nil)
			if p.confirmed != c.want {
				t.Errorf("confirmed: got %s, want %s", p.confirmed, c.want)
			}
			lead := "-"
			if p.lead != nil {
				lead = p.lead.Quantity + " until " + p.lead.Date.Format(time.DateOnly)
				if p.lead.Later {
					lead += " later"
				}
			}
			if lead != c.wantFor {
				t.Errorf("on the lead time: got %s, want %s", lead, c.wantFor)
			}
			if left := money.PlainQuantity(s.left[m.ID]); left != c.wantLeft {
				t.Errorf("left: got %s, want %s", left, c.wantLeft)
			}
			if (p.leadDays != nil) != c.hasLead {
				t.Errorf("the lead time judged on: got %v, want it only for a material with one", p.leadDays)
			}
		})
	}
}

// TestJudged (S2j2): a lead time is reached by an order asked for on or
// after the company's date today plus its days, not by one a day sooner.
func TestJudged(t *testing.T) {
	today := time.Date(2099, 12, 25, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name      string
		requested time.Time
		want      bool
	}{
		{"on the day it ends", today.AddDate(0, 0, 10), true},
		{"after it", today.AddDate(1, 0, 0), true},
		{"a day sooner", today.AddDate(0, 0, 9), false},
		{"today", today, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			lt := judged(today, c.requested, 10)
			if lt.reached != c.want {
				t.Errorf("reached: got %v, want %v", lt.reached, c.want)
			}
			if got := lt.ends.Format(time.DateOnly); got != "2100-01-04" {
				t.Errorf("ends: got %s, want 2100-01-04", got)
			}
			if lt.days != 10 {
				t.Errorf("days: got %d, want 10", lt.days)
			}
		})
	}
}

// TestHeld (S2j4): an item checked again for its date alone keeps its
// part on the lead time on its day where that is sooner than the lead
// time from today and the part would not grow, judged on that day: its
// date reached, or later where the company confirms later; otherwise the
// lead time from today stands.
func TestHeld(t *testing.T) {
	today := time.Date(2099, 1, 9, 0, 0, 0, 0, time.UTC)
	day := func(d int) time.Time { return time.Date(2099, 1, d, 0, 0, 0, 0, time.UTC) }
	part := func(q string, d int) OrderItem { return OrderItem{LeadTime: &LeadPart{Quantity: q, Date: day(d)}} }
	for _, c := range []struct {
		name      string
		item      OrderItem
		requested time.Time
		later     bool
		rest      string
		want      string
	}{
		{"no part on the lead time", OrderItem{}, day(15), false, "12", "2099-01-19 false false"},
		{"its day not sooner", part("12", 19), day(15), false, "12", "2099-01-19 false false"},
		{"the part would grow", part("12", 10), day(15), false, "13", "2099-01-19 false false"},
		{"kept on its day, reached", part("12", 10), day(15), false, "12", "2099-01-10 true false"},
		{"kept on its day, later", part("12", 10), day(5), true, "8", "2099-01-10 false true"},
		{"kept on its day, not later", part("12", 10), day(5), false, "8", "2099-01-10 false false"},
	} {
		t.Run(c.name, func(t *testing.T) {
			lt := judged(today, c.requested, 10)
			lt.confirmsLater = c.later
			got := lt.endingOn(lt.ends).held(c.item, money.ParseRat(c.rest))
			if s := fmt.Sprintf("%s %v %v", got.ends.Format(time.DateOnly), got.reached, got.later); s != c.want {
				t.Errorf("got %s, want %s", s, c.want)
			}
		})
	}
}

// TestScheduleLinesAPI (S2j3): an item not checked has no lines in the
// API (absent), one confirmed nothing an empty list, and the lines are
// numbered from 1 with their dates, none for an order asked for no date.
func TestScheduleLinesAPI(t *testing.T) {
	q := func(s string) *string { return &s }
	day := time.Date(2099, 1, 11, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		item OrderItem
		want string
	}{
		{"not checked: none (absent)", OrderItem{Item: Item{Quantity: "2", Unit: "EA"}}, "absent"},
		{"confirmed nothing: an empty list", OrderItem{Item: Item{Quantity: "2", Unit: "EA"}, Confirmed: q("0")}, "[]"},
		{"two lines, no requested date: line 1 without a date, line 2 on 11 January",
			OrderItem{Item: Item{Quantity: "2", Unit: "EA"}, Confirmed: q("2"), LeadTime: &LeadPart{Quantity: "1", Date: day, Later: true}},
			"[1:- 1 EA, 2:2099-01-11 1 EA]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := scheduleLinesAPI(c.item, nil)
			lines := "absent"
			if got != nil {
				var each []string
				for _, l := range got {
					d := "-"
					if l.Date.Set {
						d = l.Date.Value.Format(time.DateOnly)
					}
					each = append(each, fmt.Sprintf("%d:%s %s %s", l.LineNo, d, l.ConfirmedQuantity.Value, l.ConfirmedQuantity.Unit))
				}
				lines = "[" + strings.Join(each, ", ") + "]"
			}
			if lines != c.want {
				t.Errorf("got %s, want %s", lines, c.want)
			}
		})
	}
}

// TestScheduleLines (S2j3): an item's confirmed quantity is one line on
// the requested date, or two where part of it is confirmed later: the
// rest on the requested date and that part on its day, a line of nothing
// left out; a later part whose day the requested date has reached since
// is on the requested date's line. A delivery before the later day takes
// the first line alone, never below nothing; from its day, all.
func TestScheduleLines(t *testing.T) {
	day := func(s string) *time.Time {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return &d
	}
	q := func(s string) *string { return &s }
	later := &LeadPart{Quantity: "4", Date: *day("2099-01-11"), Later: true}
	for _, c := range []struct {
		name      string
		item      OrderItem
		requested *time.Time
		want      string
		before    string // open to a delivery on 10 January, then on 11 January
	}{
		{"not checked", OrderItem{Item: Item{Quantity: "12"}, Delivered: "0", InDelivery: "0"}, day("2099-01-05"), "", "12 12"},
		{"confirmed nothing", OrderItem{Item: Item{Quantity: "12"}, Delivered: "0", InDelivery: "0", Confirmed: q("0")}, day("2099-01-05"), "", "0 0"},
		{"one line", OrderItem{Item: Item{Quantity: "12"}, Delivered: "0", InDelivery: "0", Confirmed: q("12")}, day("2099-01-05"), "2099-01-05:12", "12 12"},
		{"one line, no date", OrderItem{Item: Item{Quantity: "12"}, Delivered: "0", InDelivery: "0", Confirmed: q("12")}, nil, "-:12", "12 12"},
		{"on the lead time in time", OrderItem{Item: Item{Quantity: "12"}, Delivered: "0", InDelivery: "0", Confirmed: q("12"),
			LeadTime: &LeadPart{Quantity: "4", Date: *day("2099-01-11")}}, day("2099-01-05"), "2099-01-05:12", "12 12"},
		{"two lines", OrderItem{Item: Item{Quantity: "12"}, Delivered: "0", InDelivery: "0", Confirmed: q("12"), LeadTime: later}, day("2099-01-05"),
			"2099-01-05:8 2099-01-11:4", "8 12"},
		{"two lines, the first delivered", OrderItem{Item: Item{Quantity: "12"}, Delivered: "6", InDelivery: "2", Confirmed: q("12"), LeadTime: later},
			day("2099-01-05"), "2099-01-05:8 2099-01-11:4", "0 4"},
		{"all of it later", OrderItem{Item: Item{Quantity: "4"}, Delivered: "0", InDelivery: "0", Confirmed: q("4"), LeadTime: later}, day("2099-01-05"),
			"2099-01-11:4", "0 4"},
		{"asked for since on the later day", OrderItem{Item: Item{Quantity: "12"}, Delivered: "0", InDelivery: "0", Confirmed: q("12"), LeadTime: later},
			day("2099-01-11"), "2099-01-11:12", "12 12"},
		{"asked for no date since", OrderItem{Item: Item{Quantity: "12"}, Delivered: "0", InDelivery: "0", Confirmed: q("12"), LeadTime: later}, nil,
			"-:8 2099-01-11:4", "8 12"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, l := range c.item.ScheduleLines(c.requested) {
				d := "-"
				if l.Date != nil {
					d = l.Date.Format(time.DateOnly)
				}
				got = append(got, d+":"+l.Quantity)
			}
			if g := strings.Join(got, " "); g != c.want {
				t.Errorf("lines: got %q, want %q", g, c.want)
			}
			open := money.PlainQuantity(c.item.openOn(c.requested, day("2099-01-10"))) + " " +
				money.PlainQuantity(c.item.openOn(c.requested, day("2099-01-11")))
			if open != c.before {
				t.Errorf("open on 10 and 11 January: got %s, want %s", open, c.before)
			}
			if got := money.PlainQuantity(c.item.openOn(c.requested, nil)); got != money.PlainQuantity(c.item.open()) {
				t.Errorf("open on no day: got %s, want all that is open, %s", got, money.PlainQuantity(c.item.open()))
			}
		})
	}
}
