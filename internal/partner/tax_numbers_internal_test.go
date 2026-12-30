package partner

import (
	"context"
	"testing"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// TestDescribePattern: a pattern without words for it is told apart from
// one with them.
func TestDescribePattern(t *testing.T) {
	for pattern, want := range map[string]string{
		`^\d{9}RT\d{4}$`: "9 digits, RT and 4 digits",
		"(":              "",
		"^$":             "",
		"^[A-F]+$":       "",
	} {
		t.Run(pattern, func(t *testing.T) {
			if words, _, ok := describePattern(pattern); words != want || ok != (want != "") {
				t.Errorf("got %q, %v, want %q", words, ok, want)
			}
		})
	}
}

// TestTaxNumbersOutsideAUnitOfWork: the flag and the pick list need the
// request's transaction.
func TestTaxNumbersOutsideAUnitOfWork(t *testing.T) {
	quebec := gen.BusinessPartner{TaxIdentifiers: []gen.TaxIdentifier{{Scheme: canadaQST}}}
	if err := flagNonResidents(context.Background(), nil, &quebec); err == nil {
		t.Error("flag: got no error, want one")
	}
	if _, err := LookupTaxNumberSchemes(context.Background(), lookup.Query{Limit: 10}); err == nil {
		t.Error("pick list: got no error, want one")
	}
}
