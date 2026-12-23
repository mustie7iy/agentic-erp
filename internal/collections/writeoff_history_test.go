package collections_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/collections"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// TestWrittenOffItems (V020): the loss history a provision matrix's rates
// are proposed from is what the company's write-offs posted after the
// first date, up to and including the second, accepted of each item: two
// write-offs of one invoice add up, a credit memo resolution and a
// write-off outside the dates do not count.
func TestWrittenOffItems(t *testing.T) {
	e := setupResolving(t)
	invoice, other := e.invoiceFor(t, "100.00 -"), e.invoiceFor(t, "50.00 -")
	entry := fmt.Sprint(invoice["journal_entry_id"])
	for _, c := range []struct{ resolution, amount, day string }{
		{"write_off", "20.00", "2026-04-15"},
		{"write_off", "30.00", "2026-04-30"},
		{"credit_memo", "10.00", "2026-04-20"},
	} {
		id, tag := e.caseOn(t, entry+" "+c.amount)
		e.Must(200, "POST", "/v1/dispute-cases/"+id+":resolve", fmt.Sprintf(`{"resolution": %q, "reason": "Accepted", "posting_date": %q}`, c.resolution, c.day), tag)
	}
	id, tag := e.caseOn(t, fmt.Sprint(other["journal_entry_id"])+" 50.00")
	e.Must(200, "POST", "/v1/dispute-cases/"+id+":resolve", `{"resolution": "write_off", "reason": "Accepted", "posting_date": "2026-05-01"}`, tag)
	var got map[ledger.ItemRef]money.Minor
	day := func(s string) time.Time {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		var err error
		got, err = collections.WriteOffs{}.WrittenOffItems(ctx, e.DE, day("2026-04-15"), day("2026-04-30"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("items written off: got %v, want the invoice's alone", got)
	}
	for ref, amount := range got {
		if ref.EntryID != uuid.MustParse(entry) {
			t.Errorf("the item's entry: got %v, want the invoice's %s", ref.EntryID, entry)
		}
		if ref.FiscalYear != 2026 {
			t.Errorf("the item's fiscal year: got %d, want 2026", ref.FiscalYear)
		}
		if amount != 3000 {
			t.Errorf("written off: got %d, want 3000 (the write-off of 15 April is on the first date)", amount)
		}
	}
	err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		_, err := collections.WriteOffs{}.WrittenOffItems(ctx, e.DE, day("2026-04-01"), day("2026-04-30"))
		return err
	})
	if err != nil {
		t.Errorf("got %v, want the write-offs", err)
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "written-off items", func(ctx context.Context) error {
		_, err := collections.WriteOffs{}.WrittenOffItems(ctx, e.DE, day("2026-04-01"), day("2026-04-30"))
		return err
	})
	if _, err := (collections.WriteOffs{}).WrittenOffItems(context.Background(), e.DE, day("2026-04-01"), day("2026-04-30")); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
}
