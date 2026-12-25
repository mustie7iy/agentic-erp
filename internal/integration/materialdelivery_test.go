package integration_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// TestMigratedPlannedDeliveryTimes (V474): the load gives a material its
// planned delivery time at a plant (MARC PLIFZ, from memory) in days; SAP's zero is
// none, and a value that is no whole number of days up to 999 is left
// out with a warning (in the run's quality, not a reconciliation
// difference) and the material is still extended to the plant. A second
// run gives a plant it adds its days and leaves the days of a plant the
// first run extended the material to as they are, so its reconciliation
// shows SAP's later days as a difference.
func TestMigratedPlannedDeliveryTimes(t *testing.T) {
	e := materialSetup(t)
	if !t.Run("first run", func(t *testing.T) { e.firstDeliveryRun(t) }) {
		return // the second run builds on the first's materials
	}
	t.Run("second run", func(t *testing.T) { e.secondDeliveryRun(t) })
}

// firstDeliveryRun loads M-1's 14 days at P1, takes M-2's zero at P1 as
// none, and leaves out with a warning M-2's 1000 days at P2.
func (e env) firstDeliveryRun(t *testing.T) {
	t.Helper()
	x := withMaterials()
	setDelivery(x, map[string]string{"M-1/P1": "14", "M-2/P1": "000", "M-2/P2": "1000"})
	write(t, e.dir, "materials.json", x)
	_, run := e.act(t, e.run(t, e.connector(t, "materials.json"), "documents", false, e.DE.String()), "start")
	if run["status"] != "loaded" {
		t.Fatalf("status: got %v (%v), want loaded", run["status"], quality(run))
	}
	q := quality(run)
	if want := `warning MARC M-2/P2: planned delivery time "1000" (PLIFZ) is no whole number of days up to 999; ` +
		`the material is extended to the plant without it`; !strings.Contains(q, want) {
		t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
	}
	if strings.Contains(q, "MARC M-2/P1") {
		t.Errorf("quality: got\n%s\nwant no word of M-2 at P1, whose zero is no planned delivery time", q)
	}
	e.expectDeliveries(t, map[string]string{"Material M-1": "P1 14", "Material M-2": "P1 -, P2 -"})
	_, got := e.act(t, run, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
	expectFields(t, "materials with differences", checkOf(t, got, "2000", "Materials: materials with differences"), map[string]any{"sap": "0",
		"platform": "0", "pass": true})
}

// secondDeliveryRun adds plant P3 to M-2 with the longest time, 999 days,
// gives M-2 a time at P1 that is no whole number, left out with its
// warning, and gives M-1 SAP's later 30 days at P1, which the platform
// keeps as 14: the reconciliation names M-1's days at P1 as its one
// difference.
func (e env) secondDeliveryRun(t *testing.T) {
	t.Helper()
	more := withMaterials()
	more.T001W = append(more.T001W, sap.T001W{WERKS: "P3", NAME1: "Plant three", BUKRS: "2000"})
	more.T001L = append(more.T001L, sap.T001L{WERKS: "P3", LGORT: "S4", LGOBE: "Store four"})
	more.MARC = append(more.MARC, sap.MARC{MATNR: "M-2", WERKS: "P3"})
	more.MARD = append(more.MARD, sap.MARD{MATNR: "M-2", WERKS: "P3", LGORT: "S4"})
	setDelivery(more, map[string]string{"M-1/P1": "30", "M-2/P1": "1.5", "M-2/P3": "999"})
	write(t, e.dir, "more.json", more)
	_, run := e.act(t, e.run(t, e.connector(t, "more.json"), "documents", false, e.DE.String()), "start")
	if run["status"] != "loaded" {
		t.Fatalf("run 2: got %v (%v), want loaded", run["status"], quality(run))
	}
	if q, want := quality(run), `warning MARC M-2/P1: planned delivery time "1.5" (PLIFZ) is no whole number of days up to 999; `+
		`the material is extended to the plant without it`; !strings.Contains(q, want) {
		t.Errorf("run 2's quality: got\n%s\nwant it to hold %s", q, want)
	}
	expectFields(t, "run 2 loaded", report(run)["loaded"].(map[string]any), map[string]any{"materials": nil, "materials_extended": 1.0})
	e.expectDeliveries(t, map[string]string{"Material M-1": "P1 14", "Material M-2": "P1 -, P2 -, P3 999"})
	_, got := e.act(t, run, "reconcile")
	expectFields(t, "run 2's materials with differences", checkOf(t, got, "2000", "Materials: materials with differences"), map[string]any{"sap": "0",
		"platform": "1", "pass": false})
	diffs := diffsOf(got)
	if len(diffs) != 1 {
		t.Fatalf("differences: got %d (%v), want M-1's alone", len(diffs), diffs)
	}
	sapSide, platformSide, _ := strings.Cut(diffs[0], " | ")
	if !strings.HasPrefix(sapSide, "material M-1:") {
		t.Errorf("the difference's key: got %s, want material M-1", sapSide)
	}
	if !strings.Contains(sapSide, "plant P1 (S1) planned delivery 30 days") {
		t.Errorf("SAP's side: got %s, want P1's planned delivery of 30 days", sapSide)
	}
	if !strings.Contains(platformSide, "plant P1 (S1) planned delivery 14 days") {
		t.Errorf("the platform's side: got %s, want P1's planned delivery of 14 days", platformSide)
	}
}

// setDelivery gives the extract's plant data (MARC), by "<material>/<plant>",
// its planned delivery time (PLIFZ).
func setDelivery(x *sap.Extract, days map[string]string) {
	for i, c := range x.MARC {
		if d, ok := days[c.MATNR+"/"+c.WERKS]; ok {
			x.MARC[i].PLIFZ = d
		}
	}
}

// expectDeliveries checks each material's plants, named by its
// description, as "<plant> <its planned delivery days>" ("-" for none)
// in the read's order.
func (e env) expectDeliveries(t *testing.T, want map[string]string) {
	t.Helper()
	for name, w := range want {
		m, _ := e.Must(200, "GET", "/v1/materials/"+e.materialID(t, name), "", "")
		var plants []string
		for _, p := range m["plants"].([]any) {
			p := p.(map[string]any)
			plants = append(plants, fmt.Sprintf("%v %v", p["plant_code"], orDash(p["planned_delivery_days"])))
		}
		if got := strings.Join(plants, ", "); got != w {
			t.Errorf("%s's plants: got %s, want %s", name, got, w)
		}
	}
}
