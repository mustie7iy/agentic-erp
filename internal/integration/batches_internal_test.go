package integration

import (
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/uom"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// batchExtract is stockExtract with M-1 managed in batches (MARA XCHPF):
// batch B1 (made 1 January 2025, expiring 1 January 2027) 40 KG at P1/S1
// and 40 at P1/S2, batch B2 (made 1 February 2025, no expiry) 20 at P1/S1
// and 6 at P2/S3, valued at a moving price at P1 and a standard one at P2.
func batchExtract() *sap.Extract {
	std := sap.MBEW{MATNR: "M-1", BWKEY: "P2", VPRSV: "S", VERPR: "9.00", STPRS: "10.00", PEINH: "1", BKLAS: "3000", LBKUM: "6", SALK3: "60.00"}
	x := stockExtract(map[string]string{"P1/S1": "60", "P1/S2": "40", "P2/S3": "6", "NL": "0"}, moving("P1", "100", "250.01"), std)
	x.MARA[0].XCHPF = "X"
	x.MCH1 = []sap.MCH1{{MATNR: "M-1", CHARG: "B1", HSDAT: "20250101", VFDAT: "20270101"}, {MATNR: "M-1", CHARG: "B2", HSDAT: "20250201", VFDAT: "00000000"}}
	x.MCHB = []sap.MCHB{{MATNR: "M-1", WERKS: "P1", LGORT: "S1", CHARG: "B1", CLABS: "40.000"}, {MATNR: "M-1", WERKS: "P1", LGORT: "S1", CHARG: "B2", CLABS: "20"},
		{MATNR: "M-1", WERKS: "P1", LGORT: "S2", CHARG: "B1", CLABS: "40"}, {MATNR: "M-1", WERKS: "P2", LGORT: "S3", CHARG: "B2", CLABS: "6"},
		{MATNR: "M-1", WERKS: "P2", LGORT: "S3", CHARG: "B3", CLABS: "0"}}
	return x
}

// kgOnly are the units the tests' materials name: the standard KG, of
// mass, in six decimals as every standard unit.
func kgOnly() map[string]uom.Unit {
	return map[string]uom.Unit{"KG": {Code: "KG", Dimension: "mass", Decimals: 6}}
}

// planned plans the extract's material master and stock as stocks does,
// answering both plans' issues.
func planned(x *sap.Extract) ([]sapStock, []string) {
	plants, _ := plantsOf(x)
	mats, issues := materialsOf(x, target{units: kgOnly()}, plants)
	got, more := stocksOf(x, stockTarget(), plants, mats)
	var out []string
	for _, i := range append(issues, more...) {
		out = append(out, i.Severity+" "+i.Table+" "+i.Key+": "+i.Message)
	}
	return got, out
}

// lotsText is a stock's batches at each storage location with their
// shares of a moving price's value.
func lotsText(s sapStock) string {
	var out []string
	for _, at := range s.locations {
		for _, l := range at.lots {
			b := s.batches[l.batch]
			expires := "none"
			if b.expires != nil {
				expires = b.expires.Format("2006-01-02")
			}
			out = append(out, at.lgort+" "+l.batch+" "+l.quantity+" "+l.amount.Plain(2)+" "+b.made.Format("2006-01-02")+" "+expires)
		}
	}
	return strings.Join(out, ", ")
}

// TestBatchStockPlan (S2f5): a batch-managed material's stock is planned
// by batch at each storage location, each batch with SAP's dates, a
// moving price's value shared out over the batches by quantity and
// adding up to SAP's; a batch with no stock is left out.
func TestBatchStockPlan(t *testing.T) {
	x := batchExtract()
	plants, _ := plantsOf(x)
	mats, issues := materialsOf(x, target{units: kgOnly()}, plants)
	if len(issues) != 0 {
		t.Fatalf("material issues: got %v, want none", issues)
	}
	if !mats[0].batched {
		t.Errorf("M-1 batch-managed: got false, want true")
	}
	got, out := stocks(x)
	if len(out) != 0 {
		t.Fatalf("stock issues: got %v, want none", out)
	}
	cases := []struct{ name, got, want string }{
		{"P1's batches", lotsText(got[0]), "S1 B1 40 100.01 2025-01-01 2027-01-01, S1 B2 20 50.00 2025-02-01 none, S2 B1 40 100.00 2025-01-01 2027-01-01"},
		{"P1's locations", sharesText(got[0]), "S1 60 0.00, S2 40 0.00"},
		{"P2's batches", lotsText(got[1]), "S3 B2 6 0.00 2025-02-01 none"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.got != c.want {
				t.Errorf("got %q, want %q", c.got, c.want)
			}
		})
	}
}

// TestBatchMasterAtThePlant (S2f5): a batch's master at the plant (MCHA)
// is its master there, before the material's (MCH1).
func TestBatchMasterAtThePlant(t *testing.T) {
	x := batchExtract()
	x.MCHA = []sap.MCHA{{MATNR: "M-1", WERKS: "P2", CHARG: "B2", HSDAT: "20250201", VFDAT: "20260201"}}
	x.MCH1 = x.MCH1[:1]
	x.MCHA = append(x.MCHA, sap.MCHA{MATNR: "M-1", WERKS: "P1", CHARG: "B2", HSDAT: "20250201", VFDAT: "20260201"})
	got, out := stocks(x)
	if len(out) != 0 {
		t.Fatalf("stock issues: got %v, want none", out)
	}
	if want := "S3 B2 6 0.00 2025-02-01 2026-02-01"; lotsText(got[1]) != want {
		t.Errorf("P2's batches: got %q, want %q", lotsText(got[1]), want)
	}
}

// TestBatchesHeldBack (S2f5): what the platform cannot hold of a
// material's batches holds it back with the reason, a warning, and its
// stock is then not taken over; the rest loads.
func TestBatchesHeldBack(t *testing.T) {
	cases := []struct {
		name string
		edit func(x *sap.Extract)
		want string
	}{
		{"batches short of the location's stock", func(x *sap.Extract) { x.MCHB[0].CLABS = "30" },
			"its batches' stock at P1/S1 (MCHB CLABS) is 50, not the storage location's unrestricted stock 60 (MARD LABST)"},
		{"batch stock without the location's", func(x *sap.Extract) { x.MARD[1].LABST = "" },
			"its batches' stock at P1/S2 (MCHB CLABS) is 40, not the storage location's unrestricted stock 0 (MARD LABST)"},
		{"no master", func(x *sap.Extract) { x.MCH1 = x.MCH1[:1] }, "batch B2 at plant P1 has no batch master (MCHA, MCH1)"},
		{"number", func(x *sap.Extract) { x.MCH1[1].CHARG, x.MCHB[1].CHARG, x.MCHB[3].CHARG = "b2", "b2", "b2" },
			`batch number "b2" is not 1 to 10 capitals, digits, - or _`},
		{"no date of manufacture", func(x *sap.Extract) { x.MCH1[0].HSDAT = "" }, `batch B1 has no date of manufacture (MCH1 HSDAT "")`},
		{"expiry no date", func(x *sap.Extract) { x.MCH1[0].VFDAT = "2027-01-01" }, `batch B1's expiry date (MCH1 VFDAT) "2027-01-01" is no date`},
		{"expiry before manufacture", func(x *sap.Extract) { x.MCH1[0].VFDAT = "20241231" },
			"batch B1 expires (MCH1 VFDAT 20241231) before it was made (HSDAT 20250101)"},
		{"restricted", func(x *sap.Extract) { x.MCH1[1].ZUSTD = "X" }, `batch B2 is restricted (MCH1 ZUSTD "X"); the platform holds no batch status`},
		{"other dates at another plant", func(x *sap.Extract) {
			x.MCHA = []sap.MCHA{{MATNR: "M-1", WERKS: "P2", CHARG: "B2", HSDAT: "20250301"}}
		}, "batch B2 has other dates at plant P2 than at another of its plants (MCHA)"},
		{"other expiry at another plant", func(x *sap.Extract) {
			x.MCHA = []sap.MCHA{{MATNR: "M-1", WERKS: "P2", CHARG: "B2", HSDAT: "20250201", VFDAT: "20260101"}}
		}, "batch B2 has other dates at plant P2"},
		{"quantity", func(x *sap.Extract) { x.MCHB[0].CLABS = "4e1" }, `the stock "4e1" of batch B1 at P1/S1 (MCHB CLABS) is not a plain quantity`},
		{"some plants", func(x *sap.Extract) { x.MARA[0].XCHPF, x.MARC[0].XCHPF = "", "X" },
			"it is managed in batches at plant P1 but not at plant P2 (MARC XCHPF); the platform manages a material in batches at every plant or none"},
		{"not managed", func(x *sap.Extract) { x.MARA[0].XCHPF = "" }, "SAP holds batch stock of it (MCHB) but does not manage it in batches (XCHPF)"},
		{"client flag", func(x *sap.Extract) { x.MARA[0].XCHPF = "Y" }, `MARA XCHPF "Y" is neither X nor blank`},
		{"plant flag", func(x *sap.Extract) { x.MARA[0].XCHPF, x.MARC[1].XCHPF = "", "Y" }, `MARC XCHPF at plant P2 "Y" is neither X nor blank`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x := batchExtract()
			c.edit(x)
			_, out := planned(x)
			joined := strings.Join(out, "\n")
			if !strings.Contains(joined, "warning MARA M-1: held back: ") {
				t.Errorf("issues: got %q, want M-1 held back", joined)
			}
			if !strings.Contains(joined, c.want) {
				t.Errorf("issues: got %q, want the reason %q", joined, c.want)
			}
			if !strings.Contains(joined, "warning MBEW P1/M-1: the stock of 100 M-1") {
				t.Errorf("issues: got %q, want M-1's stock at P1 not taken over", joined)
			}
		})
	}
}

// TestBatchesOfAMaterialWithoutStock (S2f5): a material of a type that
// keeps no stock is held back when SAP manages it in batches, as the
// platform's material cannot be.
func TestBatchesOfAMaterialWithoutStock(t *testing.T) {
	x := batchExtract()
	x.MARA[1].XCHPF = "X"
	_, out := planned(x)
	if want := "warning MARA NL: held back: it is managed in batches (XCHPF) but its type non_stock keeps no stock"; !strings.Contains(strings.Join(out, "\n"), want) {
		t.Errorf("issues: got %q, want %q", out, want)
	}
}

// TestBatchRowsRefused (S2f5): a batch or batch stock listed twice, and
// batch stock of a material without plant data at its plant, refuse the
// run, as MARD's rows do.
func TestBatchRowsRefused(t *testing.T) {
	cases := []struct {
		name string
		edit func(x *sap.Extract)
		want string
	}{
		{"MCH1 twice", func(x *sap.Extract) { x.MCH1 = append(x.MCH1, x.MCH1[0]) }, "error MCH1 M-1/B1: the batch is listed twice"},
		{"MCHA twice", func(x *sap.Extract) {
			x.MCHA = []sap.MCHA{{MATNR: "M-1", WERKS: "P1", CHARG: "B1"}, {MATNR: "M-1", WERKS: "P1", CHARG: "B1"}}
		}, "error MCHA M-1/P1/B1: the batch is listed twice"},
		{"MCHB twice", func(x *sap.Extract) { x.MCHB = append(x.MCHB, x.MCHB[0]) }, "error MCHB M-1/P1/S1/B1: the batch stock is listed twice"},
		{"MCHB without MARC", func(x *sap.Extract) {
			x.MCHB = append(x.MCHB, sap.MCHB{MATNR: "NL", WERKS: "P2", LGORT: "S3", CHARG: "B1"})
		},
			"error MCHB NL/P2/S3/B1: material NL has no plant data (MARC) at plant P2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x := batchExtract()
			c.edit(x)
			_, out := planned(x)
			if !strings.Contains(strings.Join(out, "\n"), c.want) {
				t.Errorf("issues: got %q, want %q", out, c.want)
			}
		})
	}
}
