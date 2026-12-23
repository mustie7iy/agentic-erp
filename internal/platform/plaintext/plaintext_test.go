package plaintext_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/plaintext"
)

// TestLine: line breaks, separators and bidirectional controls become
// spaces; letters, joiners and Arabic stay.
func TestLine(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"plain text", "Northwind Traders", "Northwind Traders"},
		{"a header forged", "Acme\r\nBcc: x@evil.example", "Acme  Bcc: x@evil.example"},
		{"a tab", "a\tb", "a b"},
		{"a line separator", "a\u2028b\u2029c", "a b c"},
		{"an override", "total \u202e00.001", "total  00.001"},
		{"an isolate and a mark", "\u2066a\u2069\u200f\u061c", " a   "},
		{"a joiner kept", "a\u200db", "a\u200db"},
		{"Arabic kept", "شركة", "شركة"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := plaintext.Line(c.in); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
