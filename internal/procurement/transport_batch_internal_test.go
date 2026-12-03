package procurement

import (
	"errors"
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// TestBatchEntriesAsRequest (S2f4): a refusal inventory names by the
// order's items is named by the request's entries: an item's batch by its
// entry's, or the entries when none names it; a listed field by its
// entry's; any other field of an item is left out, and a field outside
// the items is kept.
func TestBatchEntriesAsRequest(t *testing.T) {
	named := batchEntries{-1, 0} // the request names the order's second item alone
	for _, c := range []struct{ field, want string }{
		{"items[1].batch_number", "items[0].batch_number"},
		{"items[0].batch_number", "items"},
		{"items[1].storage_location_id", "items[0].storage_location_id"},
		{"items[0].storage_location_id", "<none>"},
		{"items[1].material_id", "<none>"},
		{"posting_date", "posting_date"},
	} {
		t.Run(c.field, func(t *testing.T) {
			var p *problem.Problem
			err := named.asRequest(problem.Invalid("inventory.x", c.field, "refused"), "storage_location_id")
			if !errors.As(err, &p) {
				t.Fatalf("got %v, want a problem", err)
			}
			got := "<none>"
			if len(p.Errors) > 0 {
				got = p.Errors[0].Field
			}
			if got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	if err := named.asRequest(fmt.Errorf("plain")); err == nil || err.Error() != "plain" {
		t.Errorf("an error without a problem: got %v, want it as it is", err)
	}
}
