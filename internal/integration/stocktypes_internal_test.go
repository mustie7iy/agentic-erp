package integration

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/sap"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// typedExtract is stockExtract with M-1 holding 60 KG unrestricted, 30 in
// quality inspection and 10 blocked at P1/S1, 100 KG worth 250.01 EUR at
// a moving price.
func typedExtract() *sap.Extract {
	x := stockExtract(map[string]string{"P1/S1": "60", "P2/S3": "0", "NL": "0"}, moving("P1", "100", "250.01"))
	x.MARD[0].INSME, x.MARD[0].SPEME = "30.000", "10"
	return x
}

// typedText is a stock's storage locations by type with their shares,
// and their batches by type.
func typedText(s sapStock) string {
	var out []string
	for _, at := range s.locations {
		text := at.lgort + " " + at.quantity + typeText(at.stockType) + " " + at.amount.Plain(2)
		for _, l := range at.lots {
			text += " [" + l.batch + " " + l.stockType + " " + l.quantity + " " + l.amount.Plain(2) + "]"
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

// TestStockTypesPlanned (V358): SAP's stock in quality inspection and
// blocked stock at a storage location (MARD INSME, SPEME) is taken over
// in its own type beside the unrestricted stock, each worth its share of
// the moving price's value by quantity, LBKUM being the sum of all three.
func TestStockTypesPlanned(t *testing.T) {
	got, issues := stocks(typedExtract())
	if len(issues) != 0 || len(got) != 1 {
		t.Fatalf("plan: got %d stocks and issues %v, want one stock and none", len(got), issues)
	}
	if want := "S1 60 150.01, S1 30 in quality inspection 75.00, S1 10 blocked 25.00"; typedText(got[0]) != want {
		t.Errorf("P1's stock: got %q, want %q", typedText(got[0]), want)
	}
	if want := "class 3000, moving_average, stock 100 worth 250.01 (S1 10 blocked, S1 30 in quality inspection, S1 60)"; sapStockText(got[0],
		func(m money.Minor) string { return m.Plain(2) }) != want {
		t.Errorf("SAP's side: got %q, want %q", sapStockText(got[0], func(m money.Minor) string { return m.Plain(2) }), want)
	}
}

// TestStockTypesRefused (V358): what the platform cannot take over of
// SAP's stock in quality inspection or blocked stock refuses the run, as
// the unrestricted stock's does; restricted stock and stock in transfer
// are still not taken over, so a stock (LBKUM) holding them is not the
// sum of the three types.
func TestStockTypesRefused(t *testing.T) {
	cases := []struct {
		name string
		edit func(x *sap.Extract)
		want string
	}{
		{"not a quantity", func(x *sap.Extract) { x.MARD[0].INSME = "x" }, `the stock "x" at storage location S1 (MARD INSME) is not a plain quantity`},
		{"deleted location", func(x *sap.Extract) { x.MARD[0].LVORM = sap.Deleted },
			"storage location S1, flagged for deletion (MARD LVORM), holds stock 10 blocked"},
		{"sum", func(x *sap.Extract) { x.MARD[0].SPEME = "" }, "its stock 100 (LBKUM) is not the sum of its storage locations' unrestricted stock, " +
			"stock in quality inspection and blocked stock (MARD LABST, INSME, SPEME), 90: restricted stock and stock in transfer are not taken over"},
		{"no valuation", func(x *sap.Extract) { x.MBEW = nil },
			`error MARD M-1/P1/S1: the stock "30.000" in quality inspection of material M-1 has no valuation (MBEW) at plant P1`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x := typedExtract()
			c.edit(x)
			if _, issues := stocks(x); !slices.ContainsFunc(issues, func(s string) bool { return strings.Contains(s, c.want) }) {
				t.Errorf("issues: got %v, want one holding %s", issues, c.want)
			}
		})
	}
}

// typedBatchExtract is batchExtract with 15 KG in quality inspection at
// P1/S1 (MARD INSME), 10 of batch B1 and 5 of batch B2 (MCHB CINSM), and
// 2 of B1 blocked at P1/S2 (MARD SPEME, MCHB CSPEM), 117 KG at P1 worth
// 292.50 at a moving price.
func typedBatchExtract() *sap.Extract {
	x := batchExtract()
	x.MBEW[0] = moving("P1", "117", "292.50")
	x.MARD[0].INSME, x.MARD[1].SPEME = "15", "2"
	x.MCHB[0].CINSM, x.MCHB[1].CINSM, x.MCHB[2].CSPEM = "10", "5", "2.000"
	return x
}

// TestBatchStockTypesPlanned (V358): a batch-managed material's stock in
// quality inspection and blocked stock is taken over by batch (MCHB
// CINSM, CSPEM), each batch's stock of a type an item of its own worth
// its share of the value.
func TestBatchStockTypesPlanned(t *testing.T) {
	got, out := planned(typedBatchExtract())
	if len(out) != 0 {
		t.Fatalf("issues: got %v, want none", out)
	}
	want := "S1 60 0.00 [B1 unrestricted 40 100.00] [B2 unrestricted 20 50.00], " + // a location's value is its batches'
		"S1 15 in quality inspection 0.00 [B1 quality_inspection 10 25.00] [B2 quality_inspection 5 12.50], " +
		"S2 40 0.00 [B1 unrestricted 40 100.00], S2 2 blocked 0.00 [B1 blocked 2 5.00]"
	if typedText(got[0]) != want {
		t.Errorf("P1's batches: got %q, want %q", typedText(got[0]), want)
	}
}

// TestBatchStockTypesHeldBack (V358): batches whose stock of a type does
// not add up to the storage location's, or that is no quantity, hold the
// material back.
func TestBatchStockTypesHeldBack(t *testing.T) {
	cases := []struct {
		name string
		edit func(x *sap.Extract)
		want string
	}{
		{"sum", func(x *sap.Extract) { x.MCHB[1].CINSM = "4" }, "its batches' stock in quality inspection at P1/S1 (MCHB CINSM) is 14, not the " +
			"storage location's stock in quality inspection 15 (MARD INSME)"},
		{"batches without the location's", func(x *sap.Extract) { x.MARD[1].SPEME = "" }, "its batches' blocked stock at P1/S2 (MCHB CSPEM) is 2, " +
			"not the storage location's blocked stock 0 (MARD SPEME)"},
		{"the location's no quantity", func(x *sap.Extract) { x.MARD[1].SPEME = "x" }, "its batches' blocked stock at P1/S2 (MCHB CSPEM) is 2, " +
			"not the storage location's blocked stock 0 (MARD SPEME)"},
		{"not a quantity", func(x *sap.Extract) { x.MCHB[2].CSPEM = "x" }, `the stock "x" of batch B1 at P1/S2 (MCHB CSPEM) is not a plain quantity`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x := typedBatchExtract()
			c.edit(x)
			if _, out := planned(x); !strings.Contains(strings.Join(out, "\n"), c.want) {
				t.Errorf("issues: got %v, want M-1 held back: %s", out, c.want)
			}
		})
	}
}

// TestSerialStockTypesHeldBack (V358): a serial-managed material holding
// stock in quality inspection or blocked stock is held back: the platform
// holds its units in unrestricted stock alone.
func TestSerialStockTypesHeldBack(t *testing.T) {
	x := serialExtract()
	x.MARD[1].SPEME = "1"
	want := "it holds stock in quality inspection or blocked stock at P1/S2 (MARD INSME, SPEME); the platform holds a serial-managed " +
		"material's units in unrestricted stock alone (V358)"
	if _, out := planned(x); !strings.Contains(strings.Join(out, "\n"), want) {
		t.Errorf("issues: got %v, want M-1 held back: %s", out, want)
	}
}

// TestHeldStockTypesText (V358): the platform's stock in quality
// inspection and blocked stock shows as SAP's does, in the same order.
func TestHeldStockTypesText(t *testing.T) {
	s1 := uuid.New()
	h := inventory.HeldStock{Valuation: inventory.Valuation{ValuationClass: "3000", PriceControl: "moving_average", Quantity: "100", Value: 25001},
		Locations: map[uuid.UUID]string{s1: "60"}, QualityInspection: map[uuid.UUID]string{s1: "30"}, Blocked: map[uuid.UUID]string{s1: "10"}}
	ms := &materialStates{units: map[uuid.UUID]tenancy.Unit{s1: {Code: "S1"}}}
	want := "class 3000, moving_average, stock 100 worth 250.01 (S1 10 blocked, S1 30 in quality inspection, S1 60)"
	if got := heldStockText(h, ms, func(m money.Minor) string { return m.Plain(2) }); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
