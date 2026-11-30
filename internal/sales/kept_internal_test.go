package sales

import (
	"math/big"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// TestQuantityChangeKeepsThePromise (S2j5; product owner 2026-11-30): a
// change of an item's quantity keeps what it was promised, each schedule
// line on its day, and checks only the rest: a raise takes the stock its
// promise does not take, then the lead time, the rest joining the item's
// part on it where that part is on the same footing and left unconfirmed
// where it would need a second part; a cut takes the later line first,
// then the first line; what was left unconfirmed is checked with the
// rest; what is delivered stays confirmed. A later part whose day the
// requested date has since reached is not later any more.
func TestQuantityChangeKeepsThePromise(t *testing.T) {
	m := materials.Material{ID: uuid.New(), BaseUnit: "EA"}
	ends, sooner := time.Date(2099, 1, 11, 0, 0, 0, 0, time.UTC), time.Date(2099, 1, 4, 0, 0, 0, 0, time.UTC)
	later, reached, short := leadTime{days: 10, ends: ends, later: true}, leadTime{days: 10, ends: ends, reached: true}, leadTime{days: 10, ends: ends}
	q := func(s string) *string { return &s }
	asked := time.Date(2099, 1, 20, 0, 0, 0, 0, time.UTC)
	item := func(quantity, delivered, confirmed string, part *LeadPart) OrderItem {
		return OrderItem{Item: Item{Quantity: quantity, Unit: "EA"}, Delivered: delivered, Confirmed: q(confirmed), LeadTime: part}
	}
	for _, c := range []struct {
		name     string
		free     string
		item     OrderItem
		lt       leadTime
		want     string // what it confirms, and what of it rests on the lead time ("-": nothing) "until" the day
		wantLeft string
		asked    *time.Time // the order's requested delivery date, nil for none
	}{
		{"raised, stock left since: the promise kept, the added quantity later", "4", item("8", "0", "6", nil), later,
			"8, 2 until 2099-01-11 later", "-4", nil},
		{"raised, the stock holds the added quantity", "10", item("8", "0", "6", nil), later, "8, -", "2", nil},
		{"raised, its later line on the day the rest is confirmed: one later line", "4",
			item("14", "0", "12", &LeadPart{Quantity: "2", Date: ends, Later: true}), later, "14, 4 until 2099-01-11 later", "-10", nil},
		{"raised, its later line sooner: kept, the added quantity unconfirmed", "4",
			item("14", "0", "12", &LeadPart{Quantity: "2", Date: sooner, Later: true}), later, "12, 2 until 2099-01-04 later", "-8", nil},
		{"raised, its part in time and the rest later: the rest unconfirmed", "4",
			item("14", "0", "12", &LeadPart{Quantity: "8", Date: sooner}), later, "12, 8 until 2099-01-04", "-8", nil},
		{"raised, its part in time and the rest in time: one part until the later day", "4",
			item("14", "0", "12", &LeadPart{Quantity: "8", Date: sooner}), reached, "14, 10 until 2099-01-11", "-10", nil},
		{"lowered: the later line first", "8", item("10", "0", "12", &LeadPart{Quantity: "4", Date: ends, Later: true}), later,
			"10, 2 until 2099-01-11 later", "-2", nil},
		{"lowered past the later line: the first line next", "8", item("7", "0", "12", &LeadPart{Quantity: "4", Date: ends, Later: true}), later,
			"7, -", "1", nil},
		{"lowered, what was left unconfirmed checked with the stock", "9", item("10", "0", "6", nil), short, "9, -", "0", nil},
		{"raised, part of it delivered: the delivered part stays confirmed", "0",
			item("10", "6", "8", &LeadPart{Quantity: "2", Date: ends, Later: true}), later, "10, 4 until 2099-01-11 later", "-4", nil},
		{"raised, asked for since after its later line's day: the part not later, the rest joins it", "4",
			item("13", "0", "12", &LeadPart{Quantity: "2", Date: sooner, Later: true}), reached, "13, 3 until 2099-01-11", "-9", &asked},
		{"raised with stock, asked for since after its later line's day: the stock takes the part's place", "11",
			item("13", "0", "12", &LeadPart{Quantity: "2", Date: sooner, Later: true}), reached, "13, 2 until 2099-01-11", "-2", &asked},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := stockLeft{left: map[uuid.UUID]*big.Rat{m.ID: money.ParseRat(c.free)}, unknown: map[uuid.UUID]bool{}}
			c.item.MaterialID = &m.ID
			p := s.confirm(c.item, m, c.lt, true, false, c.asked)
			if got := p.confirmed + ", " + leadOf(p.lead); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
			if left := money.PlainQuantity(s.left[m.ID]); left != c.wantLeft {
				t.Errorf("left: got %s, want %s", left, c.wantLeft)
			}
		})
	}
}

// TestKeptPromiseInAUnitTheMaterialLacks: an item in a unit that is no
// longer its material's, lowered, keeps its part on the lead time less
// what the cut takes, as no stock can be counted against it, and is
// confirmed nothing more.
func TestKeptPromiseInAUnitTheMaterialLacks(t *testing.T) {
	m := materials.Material{ID: uuid.New(), BaseUnit: "EA"}
	ends := time.Date(2099, 1, 11, 0, 0, 0, 0, time.UTC)
	confirmed := "3"
	it := OrderItem{Item: Item{Quantity: "2", Unit: "BOX", MaterialID: &m.ID}, Delivered: "0", Confirmed: &confirmed,
		LeadTime: &LeadPart{Quantity: "2", Date: ends}}
	s := stockLeft{left: map[uuid.UUID]*big.Rat{m.ID: money.ParseRat("10")}, unknown: map[uuid.UUID]bool{}}
	p := s.confirm(it, m, leadTime{days: 10, ends: ends, reached: true}, true, false, nil)
	if got := p.confirmed + ", " + leadOf(p.lead); got != "2, 1 until 2099-01-11" {
		t.Errorf("got %s, want 2, 1 until 2099-01-11", got)
	}
	if !p.unvalued {
		t.Error("unvalued: got false, want true for a unit the material lacks")
	}
}

// leadOf is a part on the lead time as the tests word it: "quantity until
// day", " later" when it is later; "-" for none.
func leadOf(l *LeadPart) string {
	if l == nil {
		return "-"
	}
	out := l.Quantity + " until " + l.Date.Format(time.DateOnly)
	if l.Later {
		out += " later"
	}
	return out
}

// TestRedated (S2j4): an item checked again for its date alone keeps
// what it had confirmed; in a unit the material lacks it keeps what
// rested on the lead time, on its day, as no stock can be counted, and
// one with nothing on the lead time and a date the lead time does not
// decide gets nothing onto it.
func TestRedated(t *testing.T) {
	m := materials.Material{ID: uuid.New(), BaseUnit: "EA"}
	ends, sooner := time.Date(2099, 1, 11, 0, 0, 0, 0, time.UTC), time.Date(2099, 1, 4, 0, 0, 0, 0, time.UTC)
	q := func(s string) *string { return &s }
	for _, c := range []struct {
		name string
		item OrderItem
		lt   leadTime
		want string
	}{
		{"a unit the material lacks", OrderItem{Item: Item{Quantity: "5", Unit: "BOX"}, Delivered: "0", Confirmed: q("2"),
			LeadTime: &LeadPart{Quantity: "1", Date: sooner}}, leadTime{days: 10, ends: ends, reached: true}, "2, 1 until 2099-01-04"},
		{"nothing on the lead time, not decided by it", OrderItem{Item: Item{Quantity: "12", Unit: "EA"}, Delivered: "0", Confirmed: q("10")},
			leadTime{days: 10, ends: ends}, "10, -"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := stockLeft{left: map[uuid.UUID]*big.Rat{m.ID: money.ParseRat("4")}, unknown: map[uuid.UUID]bool{}}
			c.item.MaterialID = &m.ID
			p := s.confirm(c.item, m, c.lt, true, true, nil)
			if got := p.confirmed + ", " + leadOf(p.lead); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}
