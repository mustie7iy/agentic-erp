package replenishmentagent_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/replenishmentagent"
)

// TestOrderOf (V466): an order recommendation's first line is read back
// as the order it names, its source a contract's item, a catalog item or
// a purchase order; content not in that form, or naming an id or an item
// number that is none, is no order.
func TestOrderOf(t *testing.T) {
	const (
		supplier = "019b2a1e-4c2b-7a10-9b3e-1f2a3b4c5c01"
		source   = "019b2a1e-4c2b-7a10-9b3e-1f2a3b4c5c02"
		nothing  = "------------------------------------"
	)
	first := func(src string) string {
		return fmt.Sprintf("Order 12.5 BOX from supplier %s by 2099-01-10: %s\nWhy: the run proposed it.", supplier, src)
	}
	show := func(o replenishmentagent.Ordered) string {
		s := fmt.Sprintf("%s %s %s", o.Quantity, o.Unit, o.SupplierID)
		for _, p := range []fmt.Stringer{o.ContractID, o.CatalogItemID, o.PurchaseOrderID} {
			s += fmt.Sprint(" ", p)
		}
		if o.ContractItemNo != nil {
			s += fmt.Sprint(" item ", *o.ContractItemNo)
		}
		return s
	}
	for _, c := range []struct {
		name, content, want string
		ok                  bool
	}{
		{"a contract's item", first("contract " + source + " item 3"), "12.5 BOX " + supplier + " " + source + " <nil> <nil> item 3", true},
		{"a catalog item", first("catalog item " + source), "12.5 BOX " + supplier + " <nil> " + source + " <nil>", true},
		{"a purchase order", first("purchase order " + source), "12.5 BOX " + supplier + " <nil> <nil> " + source, true},
		{"no order", "Source needed: no catalog item", "", false},
		{"a supplier that is no id", strings.Replace(first("catalog item "+source), supplier, nothing, 1), "", false},
		{"a source that is no id", first("catalog item " + nothing), "", false},
		{"an item number beyond any", first("contract " + source + " item 99999999999"), "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, ok := replenishmentagent.OrderOf(c.content)
			if ok != c.ok {
				t.Fatalf("read: got %v, want %v", ok, c.ok)
			}
			if ok && show(o) != c.want {
				t.Errorf("the order: got %s, want %s", show(o), c.want)
			}
		})
	}
}
