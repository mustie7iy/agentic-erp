package inventory_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// day is a date of a batch.
func day(t *testing.T, s string) *time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}
	return &d
}

// heldBatchesText is a held stock's batches at a storage location.
func heldBatchesText(bs []inventory.HeldBatch) string {
	var out []string
	for _, b := range bs {
		expires := "none"
		if b.ExpiryDate != nil {
			expires = b.ExpiryDate.Format(time.DateOnly)
		}
		out = append(out, b.Number+" "+b.Quantity+" "+b.ManufactureDate.Format(time.DateOnly)+" "+expires)
	}
	return strings.Join(out, ", ")
}

// TestTakeOverBatches (S2f5): a batch-managed material's take-over names
// each item's batch by number, creating a new one with the dates given
// and taking an existing one whose dates they are, two batches at one
// storage location as two items; TakenOver reads the batches' stock back
// by storage location with their dates. An existing batch named with
// other dates is refused and posts nothing.
func TestTakeOverBatches(t *testing.T) {
	e := setupWith(t, batchPerms...)
	h := endpoints(t)
	sealant := e.batchManaged(t, "Taken-over sealant")
	e.batch(t, sealant, "B0", "2025-01-01", "")
	newBatch := &inventory.ReceiptBatch{Number: "B1", ManufactureDate: day(t, "2025-03-01"), ExpiryDate: day(t, "2027-03-01")}
	var taken inventory.TakenOverStock
	var held map[uuid.UUID]inventory.HeldStock
	err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		if taken, err = h.TakeOver(ctx, e.takeOver(sealant, inventory.MovingAverage, "1.00",
			inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "6", Amount: &inventory.Amount{Value: "6.00", Currency: "EUR"}, Batch: newBatch},
			inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "4", Amount: &inventory.Amount{Value: "4.00", Currency: "EUR"},
				Batch: &inventory.ReceiptBatch{Number: "B0", ManufactureDate: day(t, "2025-01-01")}},
			inventory.TakeOverItem{StorageLocationID: e.s2, Quantity: "2", Amount: &inventory.Amount{Value: "2.00", Currency: "EUR"}, Batch: newBatch})); err != nil {
			return err
		}
		held, _, err = h.TakenOver(ctx, []uuid.UUID{taken.Valuation.ID}, nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got := held[taken.Valuation.ID]
	cases := []struct{ name, got, want string }{
		{"the valuation", got.Valuation.Quantity + " " + got.Valuation.Value.Plain(2), "12 12.00"},
		{"the stock at S1", got.Locations[e.s1], "10"},
		{"the batches at S1", heldBatchesText(got.Batches[e.s1]), "B0 4 2025-01-01 none, B1 6 2025-03-01 2027-03-01"},
		{"the batches at S2", heldBatchesText(got.Batches[e.s2]), "B1 2 2025-03-01 2027-03-01"},
		{"the document's items", strings.Join(itemBatches(taken.Document), ", "), "B1 6, B0 4, B1 2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.got != c.want {
				t.Errorf("got %q, want %q", c.got, c.want)
			}
		})
	}
	err = e.inRequest(t, func(ctx context.Context) error {
		_, err := h.TakeOver(ctx, inventory.StockTakeOver{Valuation: inventory.ValuationInput{MaterialID: uuid.MustParse(sealant), PlantID: e.p2,
			ValuationClass: "3000", PriceControl: inventory.MovingAverage, Price: "1.00", Currency: "EUR", PriceUnit: 1}, HeaderText: "Migration run: SAP stock",
			Items: []inventory.TakeOverItem{{StorageLocationID: e.s3, Quantity: "1", Amount: &inventory.Amount{Value: "1.00", Currency: "EUR"},
				Batch: &inventory.ReceiptBatch{Number: "B0", ManufactureDate: day(t, "2025-02-01")}}}})
		return err
	})
	if p := problem.From(err); p.Code != "inventory.batch_dates_differ" {
		t.Errorf("an existing batch with other dates: got %v, want inventory.batch_dates_differ", err)
	}
}

// itemBatches are a document's items as their batch numbers and
// quantities.
func itemBatches(d *inventory.Document) []string {
	var out []string
	for _, it := range d.Lines {
		number := "none"
		if it.BatchNumber != nil {
			number = *it.BatchNumber
		}
		out = append(out, number+" "+it.Quantity)
	}
	return out
}
