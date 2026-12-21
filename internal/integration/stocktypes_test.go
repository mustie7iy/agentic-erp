package integration_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// TestMigratedStockTypes (V358): a run takes SAP's stock in quality
// inspection and blocked stock (MARD INSME, SPEME) over in those types,
// in the material's initial entry beside its unrestricted stock, each
// storage location's stock of a type worth its share of SAP's value; the
// reconciliation compares each type's stock with SAP's and agrees.
func TestMigratedStockTypes(t *testing.T) {
	e := stockSetup(t)
	x := withStock()
	for i, d := range x.MARD {
		switch d.MATNR + "/" + d.WERKS + "/" + d.LGORT {
		case "M-1/P1/S1":
			x.MARD[i].INSME = "20.000"
		case "M-1/P1/S2":
			x.MARD[i].SPEME = "5"
		}
	}
	x.MBEW[0].LBKUM, x.MBEW[0].SALK3 = "125.000", "312.51"
	write(t, e.dir, "stock.json", x)
	conn := e.connector(t, "stock.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	steel := e.materialID(t, "Material M-1")
	stock, _ := e.Must(200, "GET", "/v1/stock?material_id="+steel, "", "")
	var at []string
	for _, s := range stock["items"].([]any) {
		m := s.(map[string]any)
		at = append(at, fmt.Sprintf("%v %v/%v/%v", m["storage_location_code"], m["quantity"].(map[string]any)["value"],
			m["quality_inspection_quantity"].(map[string]any)["value"], m["blocked_quantity"].(map[string]any)["value"]))
	}
	if slices.Sort(at); strings.Join(at, ", ") != "S1 60/20/0, S2 40/0/5" {
		t.Errorf("M-1's stock by type: got %v, want S1 60/20/0, S2 40/0/5", at)
	}
	docs, _ := e.Must(200, "GET", "/v1/material-documents?material_id="+steel, "", "")
	var lines []string
	for _, l := range docs["items"].([]any)[0].(map[string]any)["lines"].([]any) {
		m := l.(map[string]any)
		lines = append(lines, fmt.Sprintf("%v %v %v %v", m["storage_location_code"], m["quantity"].(map[string]any)["value"], m["stock_type"],
			m["amount"].(map[string]any)["amount"]))
	}
	if want := "S1 20 quality_inspection 50.00, S1 60 unrestricted 150.01, S2 40 unrestricted 100.00, S2 5 blocked 12.50"; strings.Join(sorted(lines), ", ") != want {
		t.Errorf("M-1's initial entry: got %v, want %s", lines, want)
	}
	_, got = e.act(t, got, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
	for name, want := range map[string]string{"Stock: valuations with differences": "0", "Stock value total": "412.51 EUR"} {
		expectFields(t, "check "+name, checkOf(t, got, "2000", name), map[string]any{"sap": want, "platform": want, "pass": true})
	}
}

// sorted is a sorted copy of the strings.
func sorted(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}
