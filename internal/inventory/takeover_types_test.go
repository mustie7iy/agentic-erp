package inventory_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// eur is an amount in EUR.
func eur(v string) *inventory.Amount { return &inventory.Amount{Value: v, Currency: "EUR"} }

// TestTakeOverStockTypes (V358): a take-over's item names the stock type
// it is taken into, SAP's stock in quality inspection and blocked stock
// coming over in their own types beside the unrestricted stock, valued
// as it is; a batch's stock of each type is an item of its own.
// TakenOver reads each type back by storage location, and a batch's
// stock by type.
func TestTakeOverStockTypes(t *testing.T) {
	e := setupWith(t, batchPerms...)
	h := endpoints(t)
	bracket := e.material(t, "Typed bracket", "trading_good", true)
	sealant := e.batchManaged(t, "Typed sealant")
	b1 := &inventory.ReceiptBatch{Number: "B1", ManufactureDate: day(t, "2025-03-01")}
	var taken, batched inventory.TakenOverStock
	var held map[uuid.UUID]inventory.HeldStock
	err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		if taken, err = h.TakeOver(ctx, e.takeOver(bracket, inventory.MovingAverage, "2.50",
			inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "60", Amount: eur("150.01")},
			inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "30", Amount: eur("75.00"), StockType: inventory.QualityInspection},
			inventory.TakeOverItem{StorageLocationID: e.s2, Quantity: "10", Amount: eur("25.00"), StockType: inventory.Blocked})); err != nil {
			return err
		}
		if batched, err = h.TakeOver(ctx, e.takeOver(sealant, inventory.MovingAverage, "1.00",
			inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "6", Amount: eur("6.00"), Batch: b1, StockType: inventory.Unrestricted},
			inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "2", Amount: eur("2.00"), Batch: b1, StockType: inventory.Blocked})); err != nil {
			return err
		}
		held, _, err = h.TakenOver(ctx, []uuid.UUID{taken.Valuation.ID, batched.Valuation.ID}, nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, gotBatches := held[taken.Valuation.ID], held[batched.Valuation.ID]
	cases := []struct{ name, got, want string }{
		{"the valuation", got.Valuation.Quantity + " " + got.Valuation.Value.Plain(2), "100 250.01"},
		{"the document's lines", lineTypes(taken.Document), "60 unrestricted, 30 quality_inspection, 10 blocked"},
		{"unrestricted at S1", got.Locations[e.s1], "60"},
		{"in quality inspection at S1", got.QualityInspection[e.s1], "30"},
		{"blocked at S2", got.Blocked[e.s2], "10"},
		{"no other stock in quality inspection or blocked", strings.Join([]string{got.QualityInspection[e.s2], got.Blocked[e.s1]}, "|"), "|"},
		{"the batch's valuation", gotBatches.Valuation.Quantity + " " + gotBatches.Valuation.Value.Plain(2), "8 8.00"},
		{"the batch's stock by type", typedBatchesText(gotBatches.Batches[e.s1]), "B1 unrestricted 6, B1 blocked 2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.got != c.want {
				t.Errorf("got %q, want %q", c.got, c.want)
			}
		})
	}
}

// lineTypes are a document's lines as their quantities and stock types.
func lineTypes(d *inventory.Document) string {
	var out []string
	for _, l := range d.Lines {
		out = append(out, l.Quantity+" "+l.StockType)
	}
	return strings.Join(out, ", ")
}

// typedBatchesText is a held stock's batches at a storage location with
// their stock types.
func typedBatchesText(bs []inventory.HeldBatch) string {
	var out []string
	for _, b := range bs {
		out = append(out, b.Number+" "+b.StockType+" "+b.Quantity)
	}
	return strings.Join(out, ", ")
}

// TestTakeOverStockTypesRefused (V358): a stock type that is none of the
// three is refused, and so is a serial-managed material's stock of
// another type than unrestricted, as a receipt's is.
func TestTakeOverStockTypesRefused(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	bracket := e.material(t, "Refused typed bracket", "trading_good", true)
	gauge := e.serialManaged(t, "Refused typed gauge")
	cases := []struct {
		name, material string
		item           inventory.TakeOverItem
		want           string
	}{
		{"unknown type", bracket, inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "1", Amount: eur("1.00"), StockType: "damaged"},
			"inventory.unknown_stock_type"},
		{"serial-managed", gauge, inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "1", Amount: eur("1.00"), SerialNumbers: []string{"G1"},
			StockType: inventory.QualityInspection}, "inventory.serial_not_supported"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := e.inRequest(t, func(ctx context.Context) error {
				_, err := h.TakeOver(ctx, e.takeOver(c.material, inventory.MovingAverage, "1.00", c.item))
				return err
			})
			if p := problem.From(err); p.Code != c.want {
				t.Errorf("got %v, want %s", err, c.want)
			}
		})
	}
}
