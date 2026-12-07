package integration

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/uom"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// serialExtract is stockExtract with M-1 given serial number profile 0001
// at both its plants (MARC SERNP): units SN1 and SN2 at P1/S1 and SN3 at
// P1/S2, 3 KG at a moving price worth 7.50.
func serialExtract() *sap.Extract {
	x := stockExtract(map[string]string{"P1/S1": "2.000", "P1/S2": "1", "P2/S3": "0", "NL": "0"}, moving("P1", "3", "7.50"))
	x.MARC[0].SERNP, x.MARC[1].SERNP = "0001", "0001"
	x.EQUI = []sap.EQUI{{EQUNR: "E3", MATNR: "M-1", SERNR: "SN3"}, {EQUNR: "E1", MATNR: "M-1", SERNR: "SN1"}, {EQUNR: "E2", MATNR: "M-1", SERNR: "SN2"}}
	x.EQBS = []sap.EQBS{{EQUNR: "E1", B_WERK: "P1", B_LAGER: "S1"}, {EQUNR: "E2", B_WERK: "P1", B_LAGER: "S1"}, {EQUNR: "E3", B_WERK: "P1", B_LAGER: "S2"}}
	return x
}

// unitsText is a stock's items with their serial numbers and shares.
func unitsText(s sapStock) string {
	var out []string
	for _, at := range s.locations {
		for _, l := range at.lots {
			out = append(out, at.lgort+" "+l.batch+" "+l.quantity+" "+l.amount.Plain(2)+" ["+strings.Join(l.serials, " ")+"]")
		}
	}
	return strings.Join(out, ", ")
}

// TestSerialStockPlan (S2g4): a serial-managed material's stock at each
// storage location is one item naming the units SAP holds there, in
// number order, each item worth its share of a moving price's value; a
// unit in special stock is left out, a warning.
func TestSerialStockPlan(t *testing.T) {
	x := serialExtract()
	x.EQUI = append(x.EQUI, sap.EQUI{EQUNR: "E9", MATNR: "M-1", SERNR: "SN9"})
	x.EQBS = append(x.EQBS, sap.EQBS{EQUNR: "E9", B_WERK: "P1", B_LAGER: "S1", SOBKZ: "K"})
	got, out := planned(x)
	if want := "warning EQBS M-1: 1 units of material M-1 in special stock (EQBS SOBKZ) are not taken over"; len(out) != 1 || !strings.HasPrefix(out[0], want) {
		t.Fatalf("issues: got %v, want %q alone", out, want)
	}
	if want := "S1  2 5.00 [SN1 SN2], S2  1 2.50 [SN3]"; unitsText(got[0]) != want {
		t.Errorf("P1's units: got %q, want %q", unitsText(got[0]), want)
	}
}

// TestSerialsInBatches (S2g4): a material managed in batches and with a
// serial number profile has each batch's stock at a storage location
// name the units of that batch there.
func TestSerialsInBatches(t *testing.T) {
	x := stockExtract(map[string]string{"P1/S1": "3", "P1/S2": "1", "P2/S3": "0", "NL": "0"}, moving("P1", "4", "10.00"))
	x.MARA[0].XCHPF, x.MARC[0].SERNP, x.MARC[1].SERNP = "X", "0001", "0001"
	x.MCH1 = []sap.MCH1{{MATNR: "M-1", CHARG: "B1", HSDAT: "20250101"}, {MATNR: "M-1", CHARG: "B2", HSDAT: "20250201"}}
	x.MCHB = []sap.MCHB{{MATNR: "M-1", WERKS: "P1", LGORT: "S1", CHARG: "B1", CLABS: "2"}, {MATNR: "M-1", WERKS: "P1", LGORT: "S1", CHARG: "B2", CLABS: "1"},
		{MATNR: "M-1", WERKS: "P1", LGORT: "S2", CHARG: "B1", CLABS: "1"}}
	for i, u := range []string{"P1/S1/B1", "P1/S1/B2", "P1/S1/B1", "P1/S2/B1"} {
		p := strings.Split(u, "/")
		n := string(rune('1' + i))
		x.EQUI = append(x.EQUI, sap.EQUI{EQUNR: "E" + n, MATNR: "M-1", SERNR: "SN" + n})
		x.EQBS = append(x.EQBS, sap.EQBS{EQUNR: "E" + n, B_WERK: p[0], B_LAGER: p[1], B_CHARGE: p[2]})
	}
	got, out := planned(x)
	if len(out) != 0 {
		t.Fatalf("issues: got %v, want none", out)
	}
	if want := "S1 B1 2 5.00 [SN1 SN3], S1 B2 1 2.50 [SN2], S2 B1 1 2.50 [SN4]"; unitsText(got[0]) != want {
		t.Errorf("P1's units: got %q, want %q", unitsText(got[0]), want)
	}
	x.EQBS[3].B_CHARGE = "B2"
	if _, out = planned(x); !strings.Contains(strings.Join(out, "\n"), `serial number SN4 is in stock at P1/S2 of batch "B2" (EQBS B_CHARGE), which holds no stock there`) {
		t.Errorf("a unit of a batch with no stock there: got %v, want M-1 held back for it", out)
	}
	x.EQBS[3].B_CHARGE = "B1"
	x.EQBS = x.EQBS[:3]
	if _, out = planned(x); !strings.Contains(strings.Join(out, "\n"), "its 0 serial numbers in stock at P1/S2 of batch B1 (EQBS) are not its stock 1 there (MCHB CLABS)") {
		t.Errorf("a batch's units short: got %v, want M-1 held back for it", out)
	}
}

// TestSerialsHeldBack (S2g4): what the platform cannot hold of a
// material's serial numbers holds it back with the reason, a warning,
// and its stock is then not taken over.
func TestSerialsHeldBack(t *testing.T) {
	cases := []struct {
		name string
		edit func(x *sap.Extract)
		want string
	}{
		{"a unit short", func(x *sap.Extract) { x.EQBS = x.EQBS[:2] },
			"its 0 serial numbers in stock at P1/S2 (EQBS) are not its unrestricted stock 1 there (MARD LABST)"},
		{"a unit too many", func(x *sap.Extract) { x.EQBS[2].B_LAGER = "S1" },
			"its 3 serial numbers in stock at P1/S1 (EQBS) are not its unrestricted stock 2 there (MARD LABST)"},
		{"a unit where SAP holds no stock", func(x *sap.Extract) { x.MARD[1].LABST = "" },
			"its 1 serial numbers in stock at P1/S2 (EQBS) are not its unrestricted stock 0 there (MARD LABST)"},
		{"number", func(x *sap.Extract) { x.EQUI[0].SERNR = "sn3" }, `serial number "sn3" is not 1 to 18 capitals, digits, - or _`},
		{"some plants", func(x *sap.Extract) { x.MARC[1].SERNP = "" },
			"it has a serial number profile at plant P1 but not at plant P2 (MARC SERNP); the platform gives a material serial numbers at every plant or none"},
		{"no profile", func(x *sap.Extract) { x.MARC[0].SERNP, x.MARC[1].SERNP = "", "" },
			"SAP holds serial numbers of it in stock (EQBS) but it has no serial number profile (MARC SERNP)"},
		{"a batch named", func(x *sap.Extract) { x.EQBS[0].B_CHARGE = "B1" }, "serial number SN1 names batch B1 (EQBS B_CHARGE) but the material is not managed in batches"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x := serialExtract()
			c.edit(x)
			_, out := planned(x)
			joined := strings.Join(out, "\n")
			if !strings.Contains(joined, "warning MARA M-1: held back: ") {
				t.Errorf("issues: got %q, want M-1 held back", joined)
			}
			if !strings.Contains(joined, c.want) {
				t.Errorf("issues: got %q, want the reason %q", joined, c.want)
			}
			if !strings.Contains(joined, "warning MBEW P1/M-1: the stock of 3 M-1") {
				t.Errorf("issues: got %q, want M-1's stock at P1 not taken over", joined)
			}
		})
	}
}

// TestSerialsOfAMaterialWithoutStock (S2g4): a material of a type that
// keeps no stock is held back when SAP gives it a serial number profile.
func TestSerialsOfAMaterialWithoutStock(t *testing.T) {
	x := serialExtract()
	x.MARC[2].SERNP = "0001"
	_, out := planned(x)
	if want := "warning MARA NL: held back: it has a serial number profile (MARC SERNP) but its type non_stock keeps no stock"; !strings.Contains(strings.Join(out, "\n"), want) {
		t.Errorf("issues: got %q, want %q", out, want)
	}
}

// TestSerialRowsRefused (S2g4): equipment, a serial number or a stock
// segment listed twice, a stock segment of equipment EQUI does not have,
// and a unit at a plant where its material has no plant data refuse the
// run.
func TestSerialRowsRefused(t *testing.T) {
	cases := []struct {
		name string
		edit func(x *sap.Extract)
		want string
	}{
		{"equipment twice", func(x *sap.Extract) { x.EQUI = append(x.EQUI, x.EQUI[0]) }, "error EQUI E3: the equipment is listed twice"},
		{"serial number twice", func(x *sap.Extract) { x.EQUI = append(x.EQUI, sap.EQUI{EQUNR: "E8", MATNR: "M-1", SERNR: "SN1"}) },
			"error EQUI M-1/SN1: the serial number is listed twice"},
		{"stock segment twice", func(x *sap.Extract) { x.EQBS = append(x.EQBS, x.EQBS[0]) }, "error EQBS E1: the stock segment is listed twice"},
		{"no equipment", func(x *sap.Extract) { x.EQBS = append(x.EQBS, sap.EQBS{EQUNR: "E7", B_WERK: "P1", B_LAGER: "S1"}) },
			"error EQBS E7: equipment E7 is not in EQUI"},
		{"no plant data", func(x *sap.Extract) {
			x.EQUI = append(x.EQUI, sap.EQUI{EQUNR: "E6", MATNR: "NL", SERNR: "N1"})
			x.EQBS = append(x.EQBS, sap.EQBS{EQUNR: "E6", B_WERK: "P2", B_LAGER: "S3"})
		}, "error EQBS E6: material NL has no plant data (MARC) at plant P2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x := serialExtract()
			c.edit(x)
			_, out := planned(x)
			if !strings.Contains(strings.Join(out, "\n"), c.want) {
				t.Errorf("issues: got %q, want %q", out, c.want)
			}
		})
	}
}

// TestTrackingAtAPlantFlaggedForDeletion (S2f5, S2g4): a plant that flags
// the material for deletion (MARC LVORM) is none of its plants, so its
// batch management and serial number profile there do not count.
func TestTrackingAtAPlantFlaggedForDeletion(t *testing.T) {
	serial := serialExtract()
	serial.MARC[1].SERNP, serial.MARC[1].LVORM = "", sap.Deleted
	batched := serialExtract()
	batched.MARC[0].SERNP, batched.MARC[1].SERNP, batched.EQUI, batched.EQBS = "", "", nil, nil
	batched.MARC[0].XCHPF, batched.MARC[1].LVORM = "X", sap.Deleted
	batched.MCH1 = []sap.MCH1{{MATNR: "M-1", CHARG: "B1", HSDAT: "20250101"}}
	batched.MCHB = []sap.MCHB{{MATNR: "M-1", WERKS: "P1", LGORT: "S1", CHARG: "B1", CLABS: "2"}, {MATNR: "M-1", WERKS: "P1", LGORT: "S2", CHARG: "B1", CLABS: "1"}}
	cases := []struct {
		name string
		x    *sap.Extract
		want string
	}{
		{"serial numbers", serial, "S1  2 5.00 [SN1 SN2], S2  1 2.50 [SN3]"},
		{"batches", batched, "S1 B1 2 5.00 [], S2 B1 1 2.50 []"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, out := planned(c.x)
			if len(out) != 1 || !strings.HasPrefix(out[0], "warning MARC M-1/P2: flagged for deletion at the plant") {
				t.Fatalf("issues: got %v, want P2's deletion flag alone", out)
			}
			if unitsText(got[0]) != c.want {
				t.Errorf("P1's items: got %q, want %q", unitsText(got[0]), c.want)
			}
		})
	}
}

// savepointTx is a transaction whose statements (the loader's savepoints)
// succeed and do nothing.
type savepointTx struct{ pgx.Tx }

func (savepointTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

// failingPreparation is a Stock whose PrepareTakeOver fails as a database
// error does.
type failingPreparation struct{ Stock }

func (failingPreparation) PrepareTakeOver(context.Context, []inventory.StockTakeOver) error {
	return errors.New("connection lost")
}

// TestPrepareTrackedFailure (S2g4): a preparation that fails, not refused,
// fails lockStock, so the run fails before it takes any range.
func TestPrepareTrackedFailure(t *testing.T) {
	x := serialExtract()
	loaded := refs{"MARA/M-1": uuid.New(), "T001W/P1": uuid.New(), "T001W/P2": uuid.New(), "T001L/P1/S1": uuid.New(), "T001L/P1/S2": uuid.New()}
	tg := stockTarget()
	tg.units = map[string]uom.Unit{"KG": {Code: "KG", Dimension: "mass"}}
	l := &loader{e: &Endpoints{Stock: failingPreparation{}}, ext: x, t: tg, refs: loaded, tx: savepointTx{}}
	if err := l.lockStock(context.Background()); err == nil || !strings.Contains(err.Error(), "connection lost") {
		t.Errorf("lockStock: got %v, want the preparation's failure", err)
	}
}
