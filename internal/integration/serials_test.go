package integration_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// withSerialStock is withStock with shelving M-2 given serial number
// profile 0001 at its plants (MARC SERNP): units SH01 to SH04 at P1/S2
// and SH05 to SH10 at P2/S3, and one unit in consignment stock at P2/S3,
// which is not the plant's own; and steel sheet M-1 given the profile too
// with a single unit listed for its 100 KG, which holds it back.
func withSerialStock() *sap.Extract {
	x := withStock()
	for i := range x.MARC {
		if x.MARC[i].MATNR == "M-2" || x.MARC[i].MATNR == "M-1" {
			x.MARC[i].SERNP = "0001"
		}
	}
	unit := func(equnr, matnr, sernr, werks, lgort, sobkz string) {
		x.EQUI = append(x.EQUI, sap.EQUI{EQUNR: equnr, MATNR: matnr, SERNR: sernr})
		x.EQBS = append(x.EQBS, sap.EQBS{EQUNR: equnr, B_WERK: werks, B_LAGER: lgort, SOBKZ: sobkz})
	}
	for i := 1; i <= 10; i++ {
		werks, lgort := "P1", "S2"
		if i > 4 {
			werks, lgort = "P2", "S3"
		}
		unit(fmt.Sprintf("E%02d", i), "M-2", fmt.Sprintf("SH%02d", i), werks, lgort, "")
	}
	unit("E11", "M-2", "SH11", "P2", "S3", "K")
	unit("E20", "M-1", "ST01", "P1", "S1", "")
	return x
}

// TestMigratedSerialNumbers (S2g4): a material with a serial number
// profile loads serial-managed and each of its units in stock is taken
// over by serial number at its storage location, its history starting
// with the initial entry; a unit in special stock is a warning, and a
// material whose units do not count its stock is held back with its
// reason while the rest loads. The reconciliation compares each unit,
// and a run of the same extract takes nothing over again.
func TestMigratedSerialNumbers(t *testing.T) {
	e := stockSetup(t)
	write(t, e.dir, "serials.json", withSerialStock())
	conn := e.connector(t, "serials.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	expectFields(t, "loaded", report(got)["loaded"].(map[string]any), map[string]any{"material_valuations": 2.0, "initial_entries": 2.0, "serial_numbers": 10.0})
	expectFields(t, "extract", report(got)["extract"].(map[string]any), map[string]any{"equi": 12.0, "eqbs": 12.0})
	q := quality(got)
	for _, want := range []string{"warning MARA M-1: held back: its 1 serial numbers in stock at P1/S1 (EQBS) are not its unrestricted stock 60 there (MARD LABST)",
		"warning EQBS M-2: 1 units of material M-2 in special stock (EQBS SOBKZ) are not taken over"} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant %q", q, want)
		}
	}
	shelving := e.materialID(t, "Material M-2")
	m, _ := e.Must(200, "GET", "/v1/materials/"+shelving, "", "")
	if m["serial_managed"] != true {
		t.Errorf("M-2's serial number profile: got %v, want true", m["serial_managed"])
	}
	list, _ := e.Must(200, "GET", "/v1/serial-numbers?page_size=50&material_id="+shelving, "", "")
	var at []string
	var first string
	for _, s := range list["items"].([]any) {
		u := s.(map[string]any)
		at = append(at, fmt.Sprintf("%v %v/%v", u["number"], u["plant_code"], u["storage_location_code"]))
		if u["number"] == "SH01" {
			first = u["id"].(string)
		}
	}
	slices.Sort(at)
	if want := "SH01 P1/S2, SH02 P1/S2, SH03 P1/S2, SH04 P1/S2, SH05 P2/S3, SH06 P2/S3, SH07 P2/S3, SH08 P2/S3, SH09 P2/S3, SH10 P2/S3"; strings.Join(at, ", ") != want {
		t.Errorf("M-2's units: got %v, want %s", at, want)
	}
	unit, _ := e.Must(200, "GET", "/v1/serial-numbers/"+first, "", "")
	history := unit["history"].([]any)
	if len(history) != 1 || history[0].(map[string]any)["movement_type"] != "561" {
		t.Errorf("SH01's history: got %v, want the initial entry (561) alone", history)
	}
	_, got = e.act(t, got, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
	for name, want := range map[string]string{"Serial numbers": "10", "Serial numbers: serial numbers with differences": "0", "Stock": "2",
		"Materials: materials with differences": "0"} {
		expectFields(t, "check "+name, checkOf(t, got, "2000", name), map[string]any{"sap": want, "platform": want, "pass": true})
	}
	_, got = e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("a second run: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	if n := report(got)["loaded"].(map[string]any)["serial_numbers"]; n != nil {
		t.Errorf("a second run's serial numbers: got %v, want none", n)
	}
	if _, got = e.act(t, got, "reconcile"); got["status"] != "reconciled" {
		t.Errorf("the second run reconciled: got %v (%v)", got["status"], report(got)["diffs"])
	}
}

// TestSerialNumberDifferences (S2g4): a unit SAP holds elsewhere than the
// platform shows in the serial numbers' control by its key, with both
// sides' storage location.
func TestSerialNumberDifferences(t *testing.T) {
	e := stockSetup(t)
	write(t, e.dir, "serials.json", withSerialStock())
	conn := e.connector(t, "serials.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	x := withSerialStock()
	x.EQUI[0].SERNR = "SH99"
	write(t, e.dir, "serials.json", x)
	_, got = e.act(t, got, "reconcile")
	expectFields(t, "check Serial numbers: serial numbers with differences", checkOf(t, got, "2000", "Serial numbers: serial numbers with differences"),
		map[string]any{"sap": "0", "platform": "2", "pass": false})
	var diffs []string
	for _, d := range report(got)["diffs"].([]any) {
		if m := d.(map[string]any); strings.HasPrefix(fmt.Sprint(m["key"]), "serial number ") {
			diffs = append(diffs, fmt.Sprintf("%v: %v | %v", m["key"], m["sap"], m["platform"]))
		}
	}
	if want := "serial number P1/M-2/SH01: none | at S2, serial number P1/M-2/SH99: at S2 | none"; strings.Join(diffs, ", ") != want {
		t.Errorf("the units' differences: got %v, want %s", diffs, want)
	}
}

// TestTrackedTakeOverRefused (S2f5, S2g4): a take-over naming batches or
// serial numbers is prepared before the run takes the company's range
// (prepareTracked), and what the preparation refuses is reported once and
// not taken over: a batch whose dates SAP changed since an earlier run
// created it, and units at a plant that did not load.
func TestTrackedTakeOverRefused(t *testing.T) {
	e := stockSetup(t)
	first := withBatchStock()
	first.MCH1 = append(first.MCH1, sap.MCH1{MATNR: "M-2", CHARG: "B9", HSDAT: "20260101"})
	first.MBEW = slices.DeleteFunc(first.MBEW, func(v sap.MBEW) bool { return v.MATNR == "M-2" && v.BWKEY == "P2" })
	for i, d := range first.MARD {
		if d.MATNR == "M-2" && d.WERKS == "P2" {
			first.MARD[i].LABST = ""
		}
	}
	write(t, e.dir, "tracked.json", first)
	conn := e.connector(t, "tracked.json")
	if _, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start"); got["status"] != "loaded" {
		t.Fatalf("the first run: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	second := withBatchStock()
	second.MCH1 = append(second.MCH1, sap.MCH1{MATNR: "M-2", CHARG: "B9", HSDAT: "20260201"})
	second.MCHB = append(second.MCHB, sap.MCHB{MATNR: "M-2", WERKS: "P2", LGORT: "S3", CHARG: "B9", CLABS: "6.000"})
	write(t, e.dir, "tracked.json", second)
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if n := countPrefixed(loadIssues(got), "MBEW batches and serial numbers: inventory.batch_dates_differ"); n != 1 {
		t.Errorf("the preparation refused for M-2's batch B9's dates: got %d issues (%v), want 1", n, loadIssues(got))
	}
	other := stockSetup(t)
	p1 := other.unit(t, "plant", "P1", "", false)
	other.unit(t, "storage_location", "S9", p1, false)
	write(t, other.dir, "serials.json", withSerialStock())
	_, got = other.act(t, other.run(t, other.connector(t, "serials.json"), "documents", false, other.DE.String()), "start")
	if n := countPrefixed(loadIssues(got), "MBEW P1/M-2: material M-2 or plant P1 was not loaded"); n != 1 {
		t.Errorf("M-2's units at the refused plant P1: got %d issues (%v), want 1", n, loadIssues(got))
	}
}

// countPrefixed counts the issues starting with prefix.
func countPrefixed(issues []string, prefix string) int {
	n := 0
	for _, s := range issues {
		if strings.HasPrefix(s, prefix) {
			n++
		}
	}
	return n
}
