package controlling

import (
	"context"
	"testing"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// TestComparisonOutsideARequest: a plan comparison resolved outside a
// request's unit of work fails rather than read a plan without one.
func TestComparisonOutsideARequest(t *testing.T) {
	p := levelCompareParams{with: gen.NewOptString(compareWithPlan), centers: gen.NewOptString("profit")}
	if err := p.check(); err == nil {
		t.Fatal("a plan without its category: got no refusal, want one")
	}
	p.category.SetTo([16]byte{1})
	if err := p.check(); err != nil {
		t.Fatalf("a plan with its category and kind of line: got %v, want none", err)
	}
	if _, err := (marginBasis{}).comparison(context.Background(), p, 2026); err == nil {
		t.Fatal("outside a request: got no error, want one")
	}
}
