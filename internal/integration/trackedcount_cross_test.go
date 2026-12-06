package integration_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// Batch 112 S's cross check of the SAP takeover of batch and serial stock
// (S2f5, S2g4) with the counts of such stock (S2c5, S2c6): what a run took
// over is counted as any other batch or unit.

// withBatchAndSerialStock is withBatchStock with M-2 serial-managed
// instead of in batches: its units SH01 to SH04 at P1/S2 and SH05 to SH10
// at P2/S3 (withSerialStock's, but for the one in special stock and M-1's).
func withBatchAndSerialStock() *sap.Extract {
	x := withBatchStock()
	for i := range x.MARA {
		if x.MARA[i].MATNR == "M-2" {
			x.MARA[i].XCHPF = ""
		}
	}
	for i := range x.MARC {
		if x.MARC[i].MATNR == "M-2" {
			x.MARC[i].SERNP = "0001"
		}
	}
	x.MCHB = slices.DeleteFunc(x.MCHB, func(b sap.MCHB) bool { return b.MATNR == "M-2" })
	units := withSerialStock()
	for i, u := range units.EQUI {
		if u.MATNR == "M-2" && units.EQBS[i].SOBKZ == "" {
			x.EQUI, x.EQBS = append(x.EQUI, u), append(x.EQBS, units.EQBS[i])
		}
	}
	return x
}

// countDifferences gives valuation class 3000 its inventory difference
// account 519000 and company 2000 a difference tolerance of EUR 100.00, so
// a count's differences post at once.
func countDifferences(c *config.Config) {
	de := c.Company("2000")
	de.InventoryDifferenceTolerance = "100.00"
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "519000", Name: "Inventory differences", Type: config.Expense})
	for i := range de.AccountDetermination.Inventory {
		if de.AccountDetermination.Inventory[i].ValuationClass == "3000" {
			de.AccountDetermination.Inventory[i].Difference = "519000"
		}
	}
}

// countItems are a count document's items as "material description batch
// book units", the units the book holds in number order.
func countItems(d map[string]any) []string {
	var out []string
	for _, it := range d["items"].([]any) {
		m := it.(map[string]any)
		var units []string
		book, _ := m["serial_numbers"].([]any) // absent for a batch's item
		for _, s := range book {
			if u := s.(map[string]any); u["book"] == true {
				units = append(units, fmt.Sprint(u["serial_number"]))
			}
		}
		out = append(out, fmt.Sprintf("%v %v %v %s", m["material_description"], m["batch_number"], m["book_quantity"].(map[string]any)["value"],
			strings.Join(units, " ")))
	}
	return out
}

// counted enters the count document's counts at its version and posts its
// differences, and returns the posted document.
func (e env) counted(t *testing.T, id string, entries ...map[string]any) map[string]any {
	t.Helper()
	_, tag := e.Must(200, "GET", "/v1/physical-inventory-documents/"+id, "", "")
	body, err := json.Marshal(map[string]any{"items": entries})
	if err != nil {
		t.Fatal(err)
	}
	_, tag = e.Must(200, "POST", "/v1/physical-inventory-documents/"+id+":enterCount", string(body), tag)
	posted, _ := e.Must(200, "POST", "/v1/physical-inventory-documents/"+id+":postDifferences", "", tag)
	return posted
}

// TestTakenOverStockCounted (batch 112 S, S2f5 × S2c5, S2g4 × S2c6): a
// batch and serial numbers taken over from SAP are counted at their
// storage location as any: the count's items are batch B1's 40 KG and the
// units SH01 to SH04 SAP held there; B1 counted 38 posts a loss of 2 KG
// out of the batch, and SH04 not found leaves stock; a later count that
// finds SH04 there again puts it back into stock, so the unit's history
// runs from the takeover's initial entry (561) through the 702 to the 701.
func TestTakenOverStockCounted(t *testing.T) {
	e := stockSetupWith(t, countDifferences, "inventory.count.write", "inventory.count.post")
	write(t, e.dir, "tracked.json", withBatchAndSerialStock())
	if _, got := e.act(t, e.run(t, e.connector(t, "tracked.json"), "documents", false, e.DE.String()), "start"); got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	steel, shelving := e.materialID(t, "Material M-1"), e.materialID(t, "Material M-2")
	unitOf := func(number string) map[string]any {
		list, _ := e.Must(200, "GET", "/v1/serial-numbers?page_size=50&material_id="+shelving, "", "")
		for _, s := range list["items"].([]any) {
			if u := s.(map[string]any); u["number"] == number {
				got, _ := e.Must(200, "GET", "/v1/serial-numbers/"+u["id"].(string), "", "")
				return got
			}
		}
		t.Fatalf("unit %s: not in %v", number, list["items"])
		return nil
	}
	sh01 := unitOf("SH01")
	at := fmt.Sprintf(`"plant_id": %q, "storage_location_id": %q`, sh01["plant_id"], sh01["storage_location_id"])
	doc, _ := e.Must(201, "POST", "/v1/physical-inventory-documents", fmt.Sprintf(`{%s, "items": [{"material_id": %q}, {"material_id": %q}]}`,
		at, steel, shelving), "")
	if got, want := countItems(doc), []string{"Material M-1 B1 40 ", "Material M-2 <nil> 4 SH01 SH02 SH03 SH04"}; !slices.Equal(got, want) {
		t.Fatalf("the count's items: got %q, want %q", got, want)
	}
	posted := e.counted(t, doc["id"].(string), map[string]any{"item_no": 1, "quantity": map[string]any{"value": "38", "unit": "KG"}},
		map[string]any{"item_no": 2, "quantity": map[string]any{"value": "3", "unit": "EA"}, "serial_numbers": []string{"SH01", "SH02", "SH03"}})
	var differences []string
	for _, it := range posted["items"].([]any) {
		m := it.(map[string]any)
		differences = append(differences, fmt.Sprintf("%v %v", m["item_no"], m["difference"].(map[string]any)["value"]))
	}
	if got, want := strings.Join(differences, ", "), "1 -2, 2 -1"; got != want {
		t.Errorf("the differences: got %s, want %s", got, want)
	}
	if u := unitOf("SH04"); u["in_stock"] != false {
		t.Errorf("SH04 after the count that missed it: got in stock %v, want false", u["in_stock"])
	}
	again, _ := e.Must(201, "POST", "/v1/physical-inventory-documents", fmt.Sprintf(`{%s, "items": [{"material_id": %q}]}`, at, shelving), "")
	e.counted(t, again["id"].(string), map[string]any{"item_no": 1, "quantity": map[string]any{"value": "4", "unit": "EA"},
		"serial_numbers": []string{"SH01", "SH02", "SH03", "SH04"}})
	sh04 := unitOf("SH04")
	var moves []string
	for _, h := range sh04["history"].([]any) {
		moves = append(moves, fmt.Sprint(h.(map[string]any)["movement_type"]))
	}
	if sh04["in_stock"] != true {
		t.Errorf("SH04 found again: got in stock %v, want true", sh04["in_stock"])
	}
	if sh04["storage_location_id"] != sh01["storage_location_id"] {
		t.Errorf("SH04's storage location: got %v, want SH01's %v", sh04["storage_location_id"], sh01["storage_location_id"])
	}
	if got := strings.Join(moves, " "); got != "561 702 701" {
		t.Errorf("SH04's history: got %s, want 561 702 701", got)
	}
}

// withCustomersAndTrackedStock is one company's whole cutover extract:
// withBatchAndSerialStock's batch and serial stock with withCustomerItems'
// customers and their open items (both build on tiny).
func withCustomersAndTrackedStock() *sap.Extract {
	x, c, base := withBatchAndSerialStock(), withCustomerItems(), tiny()
	x.KNA1, x.KNB1, x.KNB5, x.KNVV, x.KNVP, x.KNVK, x.KNBK, x.TVKO, x.ADR6 = c.KNA1, c.KNB1, c.KNB5, c.KNVV, c.KNVP, c.KNVK, c.KNBK, c.TVKO, c.ADR6
	x.SKB1 = append(x.SKB1, c.SKB1[len(base.SKB1):]...)
	x.ADRC = append(x.ADRC, c.ADRC[len(base.ADRC):]...)
	x.ACDOCA = append(x.ACDOCA, c.ACDOCA[len(base.ACDOCA):]...)
	return x
}

// allPass names the run's reconciliation checks that did not pass.
func allPass(got map[string]any) []string {
	var failed []string
	for _, c := range report(got)["checks"].([]any) {
		if m := c.(map[string]any); m["pass"] != true {
			failed = append(failed, fmt.Sprintf("%v: %v | %v", m["name"], m["sap"], m["platform"]))
		}
	}
	return failed
}

// TestCustomersAndTrackedStockInOneRun (batch 112 S, V235 and V007 × S2f5
// and S2g4): one run takes the customers, their open items and the batch
// and serial stock over together and reconciles with every check passing;
// the delta run of the same scope, its extract adding SAP's payment that
// cleared Kunde Eins's AR-1 since, loads that payment and its clearing
// alone (no customer, item, batch or unit twice) and reconciles again
// with every check passing.
func TestCustomersAndTrackedStockInOneRun(t *testing.T) {
	e := stockSetupWith(t, customerConfig, customerPerms...)
	write(t, e.dir, "cutover.json", withCustomersAndTrackedStock())
	conn := e.connector(t, "cutover.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	expectFields(t, "loaded", report(got)["loaded"].(map[string]any), map[string]any{"customers": 3.0, "customers_of_suppliers": 1.0,
		"customers_blocked": 1.0, "batch_stocks": 3.0, "serial_numbers": 10.0})
	if _, got = e.act(t, got, "reconcile"); got["status"] != "reconciled" {
		t.Fatalf("the first run reconciled: got %v, want reconciled (failing %v)", got["status"], allPass(got))
	}
	if failed := allPass(got); len(failed) > 0 {
		t.Errorf("the first run's checks: got %v failing, want none", failed)
	}
	delta := withCustomersAndTrackedStock()
	for i, l := range delta.ACDOCA {
		if l.XBLNR == "AR-1" && l.KUNNR != "" {
			delta.ACDOCA[i].AUGBL = "0100000016"
		}
	}
	paid := customerLine("0100000016", "000001", "20260401", "0000120000", "-119.00", kundeEins, "AR-1")
	paid.AUGBL = "0100000016"
	delta.ACDOCA = append(delta.ACDOCA, paid, customerLine("0100000016", "000002", "20260401", "0000100000", "119.00", "", "AR-1"))
	write(t, e.dir, "cutover.json", delta)
	_, got = e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("the delta run: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	loaded := report(got)["loaded"].(map[string]any)
	expectFields(t, "the delta run's loaded", loaded, map[string]any{"journal_entries": 1.0, "clearings": 1.0, "customers": nil, "customers_extended": nil,
		"customers_of_suppliers": nil, "customers_blocked": nil, "batch_stocks": nil, "serial_numbers": nil, "initial_entries": nil})
	if len(loaded) != 2 {
		t.Errorf("the delta run's loaded: got %v, want the payment's entry and its clearing alone", loaded)
	}
	if _, got = e.act(t, got, "reconcile"); got["status"] != "reconciled" {
		t.Fatalf("the delta run reconciled: got %v, want reconciled (failing %v)", got["status"], allPass(got))
	}
	if failed := allPass(got); len(failed) > 0 {
		t.Errorf("the delta run's checks: got %v failing, want none", failed)
	}
	expectFields(t, "check Open receivable items", checkOf(t, got, "2000", "Open receivable items"), map[string]any{"sap": "3", "platform": "3", "pass": true})
}
