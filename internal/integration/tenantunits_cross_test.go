package integration_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// TestMigratedBatchMaterialInTenantUnit (batch 114 S: V336 x S2f5): a
// material SAP manages in batches whose base unit is one of the tenant's
// own (ADR-0082 As built V336) loads in it with its batch stock, the
// load reading the units through the lookup every context uses. The
// tenant then retires the unit: the material and its batch stock keep it,
// a later run takes nothing over again, and a material no run loaded
// before that names it is held back, as the materials context refuses a
// retired unit given anew.
func TestMigratedBatchMaterialInTenantUnit(t *testing.T) {
	e := stockSetup(t)
	unit, tag := e.Must(201, "POST", "/v1/units-of-measure", `{"code": "SHT", "name": "Sheet weight", "dimension": "mass", "decimals": 3}`, "")
	x := withBatchStock()
	inSheets(x, "M-1")
	write(t, e.dir, "batches.json", x)
	conn := e.connector(t, "batches.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	expectFields(t, "loaded", report(got)["loaded"].(map[string]any), map[string]any{"batch_stocks": 3.0})
	steel := e.materialID(t, "Material M-1")
	e.Must(200, "PATCH", "/v1/units-of-measure/"+unit["id"].(string), `{"retired": true}`, tag)

	m, _ := e.Must(200, "GET", "/v1/materials/"+steel, "", "")
	if m["base_unit"] != "SHT" {
		t.Errorf("M-1's base unit after the unit is retired: got %v, want SHT", m["base_unit"])
	}
	stock, _ := e.Must(200, "GET", "/v1/batch-stock?material_id="+steel, "", "")
	if n := len(stock["items"].([]any)); n != 3 {
		t.Errorf("M-1's batch stock after the unit is retired: got %d rows, want 3", n)
	}

	x.MARA = append(x.MARA, sap.MARA{MATNR: "M-20", MTART: "ROH", MATKL: "STEEL", MEINS: "SHT"})
	x.MAKT = append(x.MAKT, sap.MAKT{MATNR: "M-20", SPRAS: "E", MAKTX: "Plate"})
	x.MARC = append(x.MARC, sap.MARC{MATNR: "M-20", WERKS: "P1"})
	write(t, e.dir, "batches.json", x)
	_, got = e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("a second run: got %v (%s %v), want loaded", got["status"], quality(got), report(got)["issues"])
	}
	if q := quality(got); !strings.Contains(q, `warning MARA M-20: held back: base unit "SHT" is retired by the tenant`) {
		t.Errorf("quality: got\n%s\nwant M-20 held back for its retired unit", q)
	}
	if strings.Contains(quality(got), "MARA M-1:") {
		t.Errorf("quality: got\n%s\nwant nothing about M-1, which keeps its unit", quality(got))
	}
	if n := report(got)["loaded"].(map[string]any)["batch_stocks"]; n != nil {
		t.Errorf("a second run's batch stocks: got %v, want none", n)
	}
}

// inSheets gives the extract's material matnr the tenant's unit SHT as
// its base unit, its base unit's own MARM row with it.
func inSheets(x *sap.Extract, matnr string) {
	i := slices.IndexFunc(x.MARA, func(r sap.MARA) bool { return r.MATNR == matnr })
	base := x.MARA[i].MEINS
	x.MARA[i].MEINS = "SHT"
	for j := range x.MARM {
		if x.MARM[j].MATNR == matnr && x.MARM[j].MEINH == base {
			x.MARM[j].MEINH = "SHT"
		}
	}
}
