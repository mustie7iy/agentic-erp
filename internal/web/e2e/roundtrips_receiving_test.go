package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// The round trips of purchasing's receiving forms (PO 2026-12-16, ADR-0052
// As built 2026-12-16: the form ledger): goods received against an
// order, some of them returned to the supplier, and the return reversed.
// Each form is filled in as its page draws it, sent wrong once and then
// right, its result read on the list, on the detail page and through the
// API.

// goodsHeld are the order's goods movements as the API holds them, each
// "number type on posting date reference for reason: item quantity unit", the
// fixture's first receipt left out.
func goodsHeld(t *testing.T, s receipts) string {
	t.Helper()
	var out []string
	for _, m := range apiItems(t, s.stack, s.ten.Human, "/v1/goods-receipts?purchase_order_id="+s.order.String()) {
		if m["id"] == s.received.String() {
			continue
		}
		raw, _ := m["items"].([]any) // a movement without items holds none
		var items []string
		for _, it := range raw {
			i, _ := it.(map[string]any) // an item is an object
			q, _ := i["quantity"].(map[string]any)
			items = append(items, fmt.Sprint(i["po_item_no"], " ", q["value"], " ", q["unit"]))
		}
		out = append(out, fmt.Sprintf("%v %v on %v %v for %v: %s", m["document_number"], m["movement_type"], m["posting_date"], m["reference"], m["reason"],
			strings.Join(items, ", ")))
	}
	return strings.Join(out, "; ")
}

// TestRoundTripsOfGoodsReceipts: the order's open paper and some of its
// toner received (refused first for a quantity that is no number), two of
// the paper returned with a reason (refused first without one), and the
// return reversed on a date (refused first for a date that is none).
func TestRoundTripsOfGoodsReceipts(t *testing.T) {
	endToEnd(t)
	s := newReceipts(t)
	v := visiting(t, s.stack)
	movements := func(t *testing.T) string { t.Helper(); return goodsHeld(t, s) }
	day := daysFromNow(0)
	// Every movement is posted today: numbered from today's year's range.
	gr, ret, rev := todays("GR", 0, 0), todays("GR", 1, 1), todays("GR", 2, 2)
	returned := "; " + ret + " 122 on " + day + " <nil> for Damaged in transit: 1 -2 EA"
	received := gr + " 101 on " + day + " DN-4711 for <nil>: 1 6 EA, 2 1.5 KG"
	roundTrip(t, v, trip{route: "POST /purchasing/receipts/new", page: s.receive(), form: "/purchasing/receipts/new",
		wrong: map[string]string{"posting_date": day, "document_date": day, "reference": "DN-4711", "quantity_1": "six", "quantity_2": "1.5"},
		field: "quantity_1", right: map[string]string{"quantity_1": "6"},
		read: movements, want: received, done: "The goods receipt is posted.",
		shown: []string{gr, "DN-4711", day}, list: "/purchasing/receipts?order=" + s.order.String(), listed: []string{gr, "DN-4711"}})

	roundTrip(t, v, trip{route: "POST /purchasing/receipts/return", page: s.giveBack(), form: "/purchasing/receipts/return",
		wrong: map[string]string{"posting_date": day, "document_date": day, "quantity_1": "2", "reason": ""},
		field: "reason", right: map[string]string{"reason": "Damaged in transit"},
		read: movements, want: received + returned, done: "The return to the supplier is posted.",
		shown: []string{ret, day, "Damaged in transit"}, list: "/purchasing/receipts?order=" + s.order.String(), listed: []string{ret}})

	var id string
	for _, m := range apiItems(t, s.stack, s.ten.Human, "/v1/goods-receipts?purchase_order_id="+s.order.String()) {
		if m["document_number"] == ret {
			id = fmt.Sprint(m["id"])
		}
	}
	roundTrip(t, v, trip{route: "POST /purchasing/receipts/{id}/reverse", page: "/purchasing/receipts/" + id, form: "gr-reverse",
		wrong: map[string]string{"posting_date": "tomorrow"}, field: "posting_date", right: map[string]string{"posting_date": day},
		read: movements, want: received + returned + "; " + rev + " 123 on " + day + " <nil> for <nil>: 1 2 EA", done: "The movement is reversed: this is its reversal.",
		shown: []string{rev, "Reversal of a return (123)", day}, list: "/purchasing/receipts?order=" + s.order.String(), listed: []string{rev}})
}
