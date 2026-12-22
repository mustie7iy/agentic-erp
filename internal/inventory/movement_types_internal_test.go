package inventory

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/analytics/datasets"
)

// TestMovementTypes (batch 98S integration, S1e2 with S2b4): each
// movement type's direction, what posts it and whether a person reverses
// it, and whether it carries batches and serial numbers, as one table, so
// that a type added by one slice keeps every other's rules: 122 and 123
// are an order's goods movement, as 101 and 102 are, posted and reversed
// by procurement alone; 653 is a customer's return, posted by sales'
// return receipt and reversed by its reversal (654, V432) alone; all
// carry batches and serial numbers. A reversal reverses its forward type with the opposite sign.
// The six transfers between stock types (S1c3) are posted by a person and
// each reverses the other of its pair, moving the stock the other way;
// they carry batches, but not serial numbers yet, as the scrappings out
// of quality inspection and blocked stock (553, 555; V354) and their
// reversals do.
func TestMovementTypes(t *testing.T) {
	// kind is who posts the type: "person" through Post, or the document
	// that does.
	kind := func(mt movementType) string {
		switch {
		case mt.byPerson():
			return "person"
		case mt.order:
			return "order"
		case mt.count:
			return "count"
		case mt.delivery:
			return "delivery"
		case mt.transport:
			return "transport"
		case mt.intercompany:
			return "intercompany"
		case mt.customerReturn:
			return "customer return"
		}
		return "reversal"
	}
	want := map[string]string{
		"101": "+ order 102 tracked", "102": "- order of 101 tracked", "122": "- order 123 tracked", "123": "+ order of 122 tracked",
		"201": "- person 202 tracked", "202": "+ reversal of 201 tracked", "301": "- person 302 tracked", "302": "+ reversal of 301 tracked",
		"311": "- person 312 tracked", "312": "+ reversal of 311 tracked", "351": "- transport - tracked",
		"501": "+ person 502 tracked", "502": "- reversal of 501 tracked", "551": "- person 552 tracked", "552": "+ reversal of 551 tracked",
		"553": "- person 554 batches", "554": "+ reversal of 553 batches", "555": "- person 556 batches", "556": "+ reversal of 555 batches",
		"561": "+ person 562 tracked", "562": "- reversal of 561 tracked", "601": "- delivery 602 tracked", "602": "+ delivery of 601 tracked",
		"643": "- intercompany - tracked", "653": "+ customer return 654 tracked",
		"654": "- customer return of 653 tracked", "701": "+ count - untracked", "702": "- count - untracked",
		"321": "- person 322 batches", "322": "- person 321 batches", "343": "- person 344 batches", "344": "- person 343 batches",
		"349": "- person 350 batches", "350": "- person 349 batches",
	}
	codes := slices.Sorted(maps.Keys(movementTypes))
	if got, wantCodes := codes, slices.Sorted(maps.Keys(want)); !slices.Equal(got, wantCodes) {
		t.Fatalf("the movement types: got %v, want %v", got, wantCodes)
	}
	for _, code := range codes {
		t.Run(code, func(t *testing.T) {
			mt := movementTypes[code]
			sign, pair, tracked := "+", mt.reversal, "untracked"
			if mt.sign < 0 {
				sign = "-"
			}
			if mt.reverses != "" {
				pair = "of " + mt.reverses
				if r := movementTypes[mt.reverses]; r.reversal != code || r.sign != -mt.sign {
					t.Errorf("its forward type %s: got reversal %q, sign %d; want %s, %d", mt.reverses, r.reversal, r.sign, code, -mt.sign)
				}
			}
			if pair == "" {
				pair = "-"
			}
			if mt.tracked {
				tracked = "tracked"
			}
			if mt.tracked && !mt.carriesSerials() { // batches without serial numbers (S1c3)
				tracked = "batches"
			}
			if mt.transfer == betweenStockTypes {
				tracked = "batches"
				if mt.carriesSerials() {
					tracked = "tracked"
				}
				if r := movementTypes[mt.reversal]; r.reversal != code || r.from != mt.to || r.to != mt.from || mt.from == mt.to {
					t.Errorf("its pair %s: got reversal %q, %s to %s; want %s, %s to %s", mt.reversal, r.reversal, r.from, r.to, code, mt.to, mt.from)
				}
			}
			if got := fmt.Sprintf("%s %s %s %s", sign, kind(mt), pair, tracked); got != want[code] {
				t.Errorf("got %s, want %s", got, want[code])
			}
		})
	}
}

// TestTransfersNotConsumption (batch 102S integration): the ABC
// analysis's consumption (S2c3, abcConsumes) takes no transfer between
// stock types (S1c3): the stock stays at its location, so moving it into
// quality inspection or blocked stock and back consumes nothing. Nor
// does a count's difference (701, 702), with a reason (S2d3) or without:
// it corrects the book and consumes nothing.
func TestTransfersNotConsumption(t *testing.T) {
	for _, code := range []string{"701", "702"} {
		if slices.Contains(abcConsumes, code) {
			t.Errorf("%s: got it among the ABC analysis's consumption, want a count's difference left out", code)
		}
	}
	transfers := 0
	for _, code := range slices.Sorted(maps.Keys(movementTypes)) {
		if movementTypes[code].transfer != betweenStockTypes {
			continue
		}
		transfers++
		if slices.Contains(abcConsumes, code) {
			t.Errorf("%s: got it among the ABC analysis's consumption, want it left out", code)
		}
	}
	if transfers != 6 {
		t.Errorf("transfers between stock types: got %d, want the six of S1c3", transfers)
	}
}

// TestMovementTypesHaveAnalyticsKinds (ADR-0044 As built V552): every
// movement type inventory posts has a movement kind in the stock's
// movement datasets, so a type added here without its kind there fails
// instead of dropping out of every receipt, issue and consumption figure
// as "other".
func TestMovementTypesHaveAnalyticsKinds(t *testing.T) {
	for _, code := range slices.Sorted(maps.Keys(movementTypes)) {
		t.Run(code, func(t *testing.T) {
			if got := datasets.MovementKind(code, false); got == "other" {
				t.Errorf("got %s, want a kind of its own", got)
			}
		})
	}
}
