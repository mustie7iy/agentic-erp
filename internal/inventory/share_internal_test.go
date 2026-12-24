package inventory

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// TestShare (V376): a return's share of its goods receipt's value takes
// what it and the returns before it take together, less what those took,
// so the shares of the whole receipt add up to its value; a return
// reversed out of order gives back its own share, and the next shares
// may then take a minor unit more or less in all (ADR-0082 As built V376).
func TestShare(t *testing.T) {
	for _, c := range []struct {
		name                         string
		returned, quantity, received string
		want                         money.Minor
	}{
		{"the first third", "0", "1", "3", 333},
		{"the second third", "1", "1", "3", 334},
		{"the last third", "2", "1", "3", 333},
		{"the whole", "0", "3", "3", 1000},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := share(1000, c.returned, c.quantity, c.received); got != c.want {
				t.Errorf("got %d, want %d", got, c.want)
			}
		})
	}
	// A takes 333 and B 334; A reversed gives back 333, one third still
	// returned; C and D then take 334 and 333: B, C and D 1001 in all.
	b, c, d := share(1000, "1", "1", "3"), share(1000, "1", "1", "3"), share(1000, "2", "1", "3")
	if got := b + c + d; got != 1001 {
		t.Errorf("after a reversal out of order: got %d in all, want 1001, the minor unit the price difference takes", got)
	}
	// Of 2000: A 667, B 666; A reversed, C and D take 666 and 667: 1999.
	b, c, d = share(2000, "1", "1", "3"), share(2000, "1", "1", "3"), share(2000, "2", "1", "3")
	if got := b + c + d; got != 1999 {
		t.Errorf("after a reversal out of order, of 2000: got %d in all, want 1999, a minor unit less", got)
	}
}
