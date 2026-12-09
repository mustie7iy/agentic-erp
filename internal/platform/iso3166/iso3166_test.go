package iso3166_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/iso3166"
)

// TestValid: listed codes pass; 1A and XI, which IBR-012-AE's pattern
// refuses, fail; a code of the right form not in the list,
// lower case and blanks fail.
func TestValid(t *testing.T) {
	for in, want := range map[string]bool{
		"AE": true, "GB": true, "IN": true, "ZW": true,
		"UK": false, "1A": false, "XI": false, "XX": false, "ae": false, "": false, "AED": false, "A": false,
	} {
		t.Run(in, func(t *testing.T) {
			if got := iso3166.Valid(in); got != want {
				t.Errorf("Valid(%q) = %v, want %v", in, got, want)
			}
		})
	}
}
