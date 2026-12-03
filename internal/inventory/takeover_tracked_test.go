package inventory_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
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

// TestTakeOverSerials (S2g4): a serial-managed material's take-over names
// the serial number of each unit, which it writes and puts in stock at
// the item's storage location, their history starting with the initial
// entry; TakenOver reads them back by storage location. A serial number
// in stock already and a count other than the quantity are refused.
func TestTakeOverSerials(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	gauge := e.serialManaged(t, "Taken-over gauge")
	refused := func(ctx context.Context, item inventory.TakeOverItem) error {
		_, err := h.TakeOver(ctx, inventory.StockTakeOver{Valuation: inventory.ValuationInput{MaterialID: uuid.MustParse(gauge), PlantID: e.p2,
			ValuationClass: "3000", PriceControl: inventory.Standard, Price: "10.00", Currency: "EUR", PriceUnit: 1}, HeaderText: "Migration run: SAP stock",
			Items: []inventory.TakeOverItem{item}})
		return err
	}
	var got inventory.HeldStock
	var history []string
	var inStock error
	err := e.inRequest(t, func(ctx context.Context) error {
		taken, err := h.TakeOver(ctx, e.takeOver(gauge, inventory.Standard, "10.00",
			inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "2", SerialNumbers: []string{"G-2", "G-1"}},
			inventory.TakeOverItem{StorageLocationID: e.s2, Quantity: "1", SerialNumbers: []string{"G-3"}}))
		if err != nil {
			return err
		}
		held, _, err := h.TakenOver(ctx, []uuid.UUID{taken.Valuation.ID}, nil)
		if err != nil {
			return err
		}
		got = held[taken.Valuation.ID]
		if history, err = serialHistory(ctx); err != nil {
			return err
		}
		inStock = refused(ctx, inventory.TakeOverItem{StorageLocationID: e.s3, Quantity: "1", SerialNumbers: []string{"G-1"}})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	short := e.inRequest(t, func(ctx context.Context) error {
		return refused(ctx, inventory.TakeOverItem{StorageLocationID: e.s3, Quantity: "2", SerialNumbers: []string{"G-9"}})
	})
	cases := []struct{ name, got, want string }{
		{"the valuation", got.Valuation.Quantity + " " + got.Valuation.Value.Plain(2), "3 30.00"},
		{"the units at S1", strings.Join(got.Serials[e.s1], " "), "G-1 G-2"},
		{"the units at S2", strings.Join(got.Serials[e.s2], " "), "G-3"},
		{"the units' history", strings.Join(history, ", "), "G-1 561, G-2 561, G-3 561"},
		{"a unit short", problem.From(short).Code, "inventory.serial_required"},
		{"a unit in stock", problem.From(inStock).Code, "inventory.serial_in_stock"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.got != c.want {
				t.Errorf("got %q, want %q", c.got, c.want)
			}
		})
	}
}

// serialHistory is each serial number's movements in the request's
// transaction, by number: its number and its document's movement type.
func serialHistory(ctx context.Context) ([]string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT s.number || ' ' || d.movement_type FROM inventory.movement_serial ms
		JOIN inventory.serial s ON s.id = ms.serial_id
		JOIN inventory.material_document d ON d.id = ms.material_document_id
		ORDER BY s.number COLLATE "C"`)
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// trackedState is the request's serial numbers, each with whether it is
// out of stock, and its batches' numbers.
func trackedState(ctx context.Context) (string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return "", err
	}
	var state string
	err = tx.QueryRow(ctx, `SELECT (SELECT string_agg(number || ' ' || (plant_id IS NULL)::text, ',' ORDER BY number) FROM inventory.serial)
		|| ' ' || (SELECT string_agg(number, ',' ORDER BY number) FROM inventory.batch)`).Scan(&state)
	return state, err
}

// TestPrepareTakeOver (S2g4): PrepareTakeOver creates the take-overs'
// batches and writes their serial numbers, out of stock, together, checked as
// TakeOver checks them; the take-over then finds them and puts them in
// stock. What TakeOver refuses of its items it refuses too.
func TestPrepareTakeOver(t *testing.T) {
	e := setupWith(t, batchPerms...)
	h := endpoints(t)
	gauge, sealant := e.serialManaged(t, "Prepared gauge"), e.batchManaged(t, "Prepared sealant")
	gauges := e.takeOver(gauge, inventory.Standard, "10.00", inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "1", SerialNumbers: []string{"P-1"}},
		inventory.TakeOverItem{StorageLocationID: e.s2, Quantity: "1", SerialNumbers: []string{"P-2"}})
	sealants := e.takeOver(sealant, inventory.Standard, "4.00", inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "5",
		Batch: &inventory.ReceiptBatch{Number: "P1", ManufactureDate: day(t, "2025-05-01")}})
	var prepared, taken string
	err := e.inRequest(t, func(ctx context.Context) error {
		for _, ins := range [][]inventory.StockTakeOver{{sealants}, {gauges, sealants}} { // batches alone, then both again
			if err := h.PrepareTakeOver(ctx, ins); err != nil {
				return err
			}
		}
		var err error
		if prepared, err = trackedState(ctx); err != nil {
			return err
		}
		for _, in := range []inventory.StockTakeOver{gauges, sealants} {
			if _, err := h.TakeOver(ctx, in); err != nil {
				return err
			}
		}
		taken, err = trackedState(ctx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	refusals := map[string]struct {
		in   inventory.StockTakeOver
		want string
	}{
		"no such material": {e.takeOver(uuid.NewString(), inventory.Standard, "1.00", inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "1"}),
			"inventory.material_invalid"},
		"no batch": {e.takeOver(sealant, inventory.Standard, "1.00", inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "1"}), "inventory.batch_required"},
		"a unit short": {e.takeOver(gauge, inventory.Standard, "1.00", inventory.TakeOverItem{StorageLocationID: e.s1, Quantity: "2", SerialNumbers: []string{"P-2"}}),
			"inventory.serial_required"},
	}
	cases := []struct{ name, got, want string }{
		{"prepared: out of stock", prepared, "P-1 true,P-2 true P1"},
		{"taken over: in stock", taken, "P-1 false,P-2 false P1"},
	}
	for name, c := range refusals {
		err := e.inRequest(t, func(ctx context.Context) error { return h.PrepareTakeOver(ctx, []inventory.StockTakeOver{c.in}) })
		cases = append(cases, struct{ name, got, want string }{name, problem.From(err).Code, c.want})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.got != c.want {
				t.Errorf("got %q, want %q", c.got, c.want)
			}
		})
	}
}
