package integration_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// TestMigratedPlantStatuses (V335): the load gives a material its status
// at a plant (MARC MMSTA) from the day SAP gives (MMSTD), when the
// configuration lists the status; a status it does not list, or a day
// that is no date, is left out with a warning (in the run's quality, not
// a reconciliation difference) and the material is still extended to the
// plant. A second run gives a plant it adds its status and leaves the
// status of a plant the first run extended the material to as it is, so
// its reconciliation shows SAP's later status as a difference.
func TestMigratedPlantStatuses(t *testing.T) {
	e := materialSetup(t)
	e.configureMaterials(t, `{"plant_statuses": [{"code": "PH", "description": "Phased out at the plant", "purchasing": "refuse"},
		{"code": "NP", "description": "Not purchased at the plant", "purchasing": "refuse"}]}`)
	if !t.Run("first run", func(t *testing.T) { e.firstPlantStatusRun(t) }) {
		return // the second run builds on the first's materials
	}
	t.Run("second run", func(t *testing.T) { e.secondPlantStatusRun(t) })
}

// firstPlantStatusRun loads M-1's status PH at P1 from 1 January 2027, and
// leaves out with a warning M-2's status ZZ at P1, which the configuration
// does not list, and its PH at P2 from a day that is no date.
func (e env) firstPlantStatusRun(t *testing.T) {
	t.Helper()
	x := withMaterials()
	for i, c := range x.MARC {
		switch c.MATNR + "/" + c.WERKS {
		case "M-1/P1":
			x.MARC[i].MMSTA, x.MARC[i].MMSTD = "PH", "20270101"
		case "M-2/P1":
			x.MARC[i].MMSTA = "ZZ"
		case "M-2/P2":
			x.MARC[i].MMSTA, x.MARC[i].MMSTD = "PH", "20271301"
		}
	}
	write(t, e.dir, "materials.json", x)
	_, run := e.act(t, e.run(t, e.connector(t, "materials.json"), "documents", false, e.DE.String()), "start")
	if run["status"] != "loaded" {
		t.Fatalf("status: got %v (%v), want loaded", run["status"], quality(run))
	}
	q := quality(run)
	for _, want := range []string{
		`warning MARC M-2/P1: plant status "ZZ" (MMSTA) is not one of the configuration's (materials.plant_statuses); the material is extended to the plant without it`,
		`warning MARC M-2/P2: plant status PH's valid-from day "20271301" (MMSTD) is no date; the material is extended to the plant without the status`,
	} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
		}
	}
	e.expectPlants(t, map[string]string{"Material M-1": "P1 PH 2027-01-01", "Material M-2": "P1 - -, P2 - -"})
	_, got := e.act(t, run, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
	expectFields(t, "materials with differences", checkOf(t, got, "2000", "Materials: materials with differences"), map[string]any{"sap": "0",
		"platform": "0", "pass": true})
}

// secondPlantStatusRun adds plant P3 to M-2 with its status NP, and gives
// M-1 SAP's later status NP at P1, which the platform keeps as PH: the
// reconciliation names M-1's status at P1 as its one difference.
func (e env) secondPlantStatusRun(t *testing.T) {
	t.Helper()
	more := withMaterials()
	more.T001W = append(more.T001W, sap.T001W{WERKS: "P3", NAME1: "Plant three", BUKRS: "2000"})
	more.T001L = append(more.T001L, sap.T001L{WERKS: "P3", LGORT: "S4", LGOBE: "Store four"})
	more.MARC = append(more.MARC, sap.MARC{MATNR: "M-2", WERKS: "P3", MMSTA: "NP", MMSTD: "20270301"})
	more.MARD = append(more.MARD, sap.MARD{MATNR: "M-2", WERKS: "P3", LGORT: "S4"})
	for i, c := range more.MARC {
		if c.MATNR+"/"+c.WERKS == "M-1/P1" {
			more.MARC[i].MMSTA, more.MARC[i].MMSTD = "NP", "20280101"
		}
	}
	write(t, e.dir, "more.json", more)
	_, run := e.act(t, e.run(t, e.connector(t, "more.json"), "documents", false, e.DE.String()), "start")
	if run["status"] != "loaded" {
		t.Fatalf("run 2: got %v (%v), want loaded", run["status"], quality(run))
	}
	expectFields(t, "run 2 loaded", report(run)["loaded"].(map[string]any), map[string]any{"materials": nil, "materials_extended": 1.0})
	e.expectPlants(t, map[string]string{"Material M-1": "P1 PH 2027-01-01", "Material M-2": "P1 - -, P2 - -, P3 NP 2027-03-01"})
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
	if !strings.Contains(sapSide, "plant P1 (S1) status NP from 2028-01-01") {
		t.Errorf("SAP's side: got %s, want P1's status NP from 2028-01-01", sapSide)
	}
	if !strings.Contains(platformSide, "plant P1 (S1) status PH from 2027-01-01") {
		t.Errorf("the platform's side: got %s, want P1's status PH from 2027-01-01", platformSide)
	}
}

// expectPlants checks each material's plants, named by its description,
// as "<plant> <status's code> <its valid-from day>" ("-" for none) in the
// read's order.
func (e env) expectPlants(t *testing.T, want map[string]string) {
	t.Helper()
	for name, w := range want {
		m, _ := e.Must(200, "GET", "/v1/materials/"+e.materialID(t, name), "", "")
		var plants []string
		for _, p := range m["plants"].([]any) {
			p := p.(map[string]any)
			status, _ := p["status"].(map[string]any) // absent for none
			plants = append(plants, fmt.Sprintf("%v %v %v", p["plant_code"], orDash(status["code"]), orDash(status["valid_from"])))
		}
		if got := strings.Join(plants, ", "); got != w {
			t.Errorf("%s's plants: got %s, want %s", name, got, w)
		}
	}
}

// orDash is a read's optional field, "-" when absent.
func orDash(v any) any {
	if v == nil {
		return "-"
	}
	return v
}
