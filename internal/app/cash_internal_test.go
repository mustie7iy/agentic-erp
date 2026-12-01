package app

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/cash"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// TestTermFallback: sales' fallbacks for an order's payment term take the
// forecast's names, its own term none, and a fallback the map does not
// know keeps its code, so the order is still an exception (PO 2026-11-30).
func TestTermFallback(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"own term", "", ""},
		{"customer's term", sales.TermFallbackCustomer, cash.FallbackCustomerTerm},
		{"no term", sales.TermFallbackNone, cash.FallbackNoTerm},
		{"a later fallback", "plant_term", "plant_term"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := termFallback(c.in); got != c.want {
				t.Errorf("termFallback(%q): got %q, want %q", c.in, got, c.want)
			}
		})
	}
}
