package procurement

import "testing"

// TestDeliveryCompleted: an item is complete once received to within its
// under-delivery tolerance, and values that do not parse count as not
// complete, the ordered quantity open.
func TestDeliveryCompleted(t *testing.T) {
	for name, c := range map[string]struct {
		it        Item
		completed bool
		open      string
	}{
		"nothing received":             {Item{Quantity: "10", Received: "0", UnderDelivery: "5"}, false, "10"},
		"short of the tolerance":       {Item{Quantity: "10", Received: "9.4", UnderDelivery: "5"}, false, "0.6"},
		"at the tolerance":             {Item{Quantity: "10", Received: "9.5", UnderDelivery: "5"}, true, "0"},
		"over the ordered quantity":    {Item{Quantity: "10", Received: "10.5", UnderDelivery: "0"}, true, "0"},
		"a tolerance of all, none in":  {Item{Quantity: "10", Received: "0", UnderDelivery: "100"}, false, "10"},
		"a tolerance of all, some in":  {Item{Quantity: "10", Received: "0.1", UnderDelivery: "100"}, true, "0"},
		"no tolerance recorded, short": {Item{Quantity: "10", Received: "9.9"}, false, "0.1"},
		"no tolerance recorded, full":  {Item{Quantity: "10", Received: "10"}, true, "0"},
		"quantity unparsed":            {Item{Quantity: "x", Received: "1", UnderDelivery: "0"}, false, "x"},
		"received unparsed":            {Item{Quantity: "10", Received: "x", UnderDelivery: "0"}, false, "10"},
		"tolerance unparsed":           {Item{Quantity: "10", Received: "10", UnderDelivery: "x"}, false, "0"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := c.it.deliveryCompleted(); got != c.completed {
				t.Errorf("delivery completed: got %v, want %v", got, c.completed)
			}
			if got := c.it.openQuantity(); got != c.open {
				t.Errorf("open quantity: got %s, want %s", got, c.open)
			}
		})
	}
	if (PurchaseOrder{}).deliveryCompleted() {
		t.Error("an order without items: got delivery completed, want not")
	}
}
