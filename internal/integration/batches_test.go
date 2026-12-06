package integration_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// withBatchStock is withStock with steel sheet M-1 managed in batches
// (MARA XCHPF): batch B1 (made 1 March 2026, expiring 28 February 2028)
// 40 KG at P1/S1 and 40 at P1/S2, batch B2 (made 1 April 2026, no
// expiry) 20 at P1/S1; and shelving M-2 managed in batches with stock of
// a batch B9 that has no batch master, which holds it back.
func withBatchStock() *sap.Extract {
	x := withStock()
	for i := range x.MARA {
		if x.MARA[i].MATNR == "M-1" || x.MARA[i].MATNR == "M-2" {
			x.MARA[i].XCHPF = "X"
		}
	}
	x.MCH1 = []sap.MCH1{{MATNR: "M-1", CHARG: "B1", HSDAT: "20260301", VFDAT: "20280228"}, {MATNR: "M-1", CHARG: "B2", HSDAT: "20260401"}}
	x.MCHB = []sap.MCHB{{MATNR: "M-1", WERKS: "P1", LGORT: "S1", CHARG: "B1", CLABS: "40.000"}, {MATNR: "M-1", WERKS: "P1", LGORT: "S1", CHARG: "B2", CLABS: "20.000"},
		{MATNR: "M-1", WERKS: "P1", LGORT: "S2", CHARG: "B1", CLABS: "40.000"}, {MATNR: "M-2", WERKS: "P1", LGORT: "S2", CHARG: "B9", CLABS: "4.000"}}
	return x
}

// TestMigratedBatchStock (S2f5): a material SAP manages in batches loads
// batch-managed and its stock is taken over by batch, each batch created
// with SAP's dates, in one initial entry valued at SAP's value; a material
// whose batches the platform cannot hold is held back with its reason and
// the rest loads. The reconciliation compares each batch's stock at each
// storage location, and a run of the same extract takes nothing over
// again and still reconciles.
func TestMigratedBatchStock(t *testing.T) {
	e := stockSetup(t)
	write(t, e.dir, "batches.json", withBatchStock())
	conn := e.connector(t, "batches.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	expectFields(t, "loaded", report(got)["loaded"].(map[string]any), map[string]any{"material_valuations": 1.0, "initial_entries": 1.0, "batch_stocks": 3.0})
	expectFields(t, "extract", report(got)["extract"].(map[string]any), map[string]any{"mch1": 2.0, "mcha": 0.0, "mchb": 4.0})
	if q := quality(got); !strings.Contains(q, "warning MARA M-2: held back: batch B9 at plant P1 has no batch master (MCHA, MCH1)") {
		t.Errorf("quality: got\n%s\nwant M-2 held back for its batch without a master", q)
	}
	steel := e.materialID(t, "Material M-1")
	m, _ := e.Must(200, "GET", "/v1/materials/"+steel, "", "")
	if m["batch_managed"] != true {
		t.Errorf("M-1's batch management: got %v, want true", m["batch_managed"])
	}
	stock, _ := e.Must(200, "GET", "/v1/batch-stock?material_id="+steel, "", "")
	var at []string
	for _, s := range stock["items"].([]any) {
		b := s.(map[string]any)
		at = append(at, fmt.Sprintf("%v/%v %v %v made %v expires %v", b["plant_code"], b["storage_location_code"], b["batch_number"],
			b["quantity"].(map[string]any)["value"], b["manufacture_date"], b["expiry_date"]))
	}
	slices.Sort(at)
	if want := "P1/S1 B1 40 made 2026-03-01 expires 2028-02-28, P1/S1 B2 20 made 2026-04-01 expires <nil>, P1/S2 B1 40 made 2026-03-01 expires 2028-02-28"; strings.Join(at, ", ") != want {
		t.Errorf("M-1's batch stock: got %v, want %s", at, want)
	}
	_, got = e.act(t, got, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
	for name, want := range map[string]string{"Batch stock": "3", "Batch stock: batches with differences": "0", "Stock": "1",
		"Materials: materials with differences": "0"} {
		expectFields(t, "check "+name, checkOf(t, got, "2000", name), map[string]any{"sap": want, "platform": want, "pass": true})
	}
	_, got = e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("a second run: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	for _, kind := range []string{"materials", "material_valuations", "batch_stocks"} {
		if n := report(got)["loaded"].(map[string]any)[kind]; n != nil {
			t.Errorf("a second run's %s: got %v, want none", kind, n)
		}
	}
	if _, got = e.act(t, got, "reconcile"); got["status"] != "reconciled" {
		t.Errorf("the second run reconciled: got %v (%v)", got["status"], report(got)["diffs"])
	}
}

// TestBatchStockDifferences (S2f5): a batch moved on the platform after
// the take-over shows in the batch stock's control, by its key, with
// both sides' quantity and dates.
func TestBatchStockDifferences(t *testing.T) {
	e := stockSetup(t)
	write(t, e.dir, "batches.json", withBatchStock())
	conn := e.connector(t, "batches.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	x := withBatchStock()
	x.MCHB[0].CLABS, x.MARD[0].LABST = "39.000", "59.000"
	for i := range x.MBEW {
		if x.MBEW[i].MATNR == "M-1" {
			x.MBEW[i].LBKUM = "99.000"
		}
	}
	write(t, e.dir, "batches.json", x)
	_, got = e.act(t, got, "reconcile")
	if got["status"] == "reconciled" {
		t.Fatal("reconciled with a batch's stock other than SAP's: got reconciled, want differences")
	}
	expectFields(t, "check Batch stock: batches with differences", checkOf(t, got, "2000", "Batch stock: batches with differences"),
		map[string]any{"sap": "0", "platform": "1", "pass": false})
	var diff string
	for _, d := range report(got)["diffs"].([]any) {
		if m := d.(map[string]any); m["key"] == "batch P1/M-1/S1/B1" {
			diff = fmt.Sprintf("%v | %v", m["sap"], m["platform"])
		}
	}
	if want := "39, made 2026-03-01, expires 2028-02-28 | 40, made 2026-03-01, expires 2028-02-28"; diff != want {
		t.Errorf("the batch's difference: got %q, want %q", diff, want)
	}
}
