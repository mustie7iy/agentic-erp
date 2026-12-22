package datasets

import (
	"fmt"
	"testing"
)

// TestMovementKind: a movement type and its reversal are of one kind; a
// stock transport order's receipt in transit is a transfer, a purchase
// order's a purchase receipt; a type the rule does not know is other.
func TestMovementKind(t *testing.T) {
	for _, c := range []struct {
		movementType string
		inTransit    bool
		want         string
	}{
		{"101", false, "purchase_receipt"}, {"102", false, "purchase_receipt"}, {"122", false, "purchase_receipt"},
		{"101", true, "transfer"}, {"351", false, "transfer"}, {"311", false, "transfer"},
		{"201", false, "consumption"}, {"202", false, "consumption"}, {"601", false, "sales_issue"}, {"643", false, "sales_issue"},
		{"551", false, "scrapping"}, {"561", false, "initial_entry"}, {"501", false, "other_receipt"}, {"653", false, "customer_return"}, {"654", false, "customer_return"},
		{"701", false, "count_difference"}, {"999", false, "other"},
	} {
		t.Run(fmt.Sprintf("%s in transit %v", c.movementType, c.inTransit), func(t *testing.T) {
			if got := MovementKind(c.movementType, c.inTransit); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// TestStockPlace: a line at a storage location keeps its location and
// stock type; a line in transit is at none, of stock type in_transit.
func TestStockPlace(t *testing.T) {
	for _, c := range []struct {
		location, stockType string
		inTransit           bool
		want                string
	}{
		{"SL01", "unrestricted", false, "SL01 unrestricted"},
		{"SL01", "quality_inspection", false, "SL01 quality_inspection"},
		{"SL03", "unrestricted", true, " in_transit"},
	} {
		t.Run(c.want, func(t *testing.T) {
			if location, typ := StockPlace(c.location, c.stockType, c.inTransit); location+" "+typ != c.want {
				t.Errorf("got %q %q, want %q", location, typ, c.want)
			}
		})
	}
}
