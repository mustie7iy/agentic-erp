package integration_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// stockPlaces is company 2000's stock as the semantic layer answers it,
// stock_quantity_as_at by material, plant, storage location, batch and
// stock type, as at the key date ("" for now), each row "description
// plant location batch type quantity" (fixture.QuantityRows; V550).
func (e env) stockPlaces(t *testing.T, key string) []string {
	t.Helper()
	q := `{"measures": ["stock_quantity_as_at"], "by": ["material_description", "plant", "storage_location", "batch", "stock_type"], "companies": ["2000"]`
	if key != "" {
		q += fmt.Sprintf(`, "key_date": %q`, key)
	}
	res, _ := e.Must(200, "POST", "/v1/analytics-queries", q+"}", "")
	return fixture.QuantityRows(res)
}

// TestTakenOverStockInStockViews (batch 113 S, V549 and V550 x S2f5, S2g4
// and S2c5 of batch 112 S): the batch and serial stock a run takes over
// from SAP is in the stock by storage location, batch and stock type
// (V550) as its initial entry posted it, each batch at its location, the
// serial-managed material by its units' count; as at the day before the
// takeover there is none (V549). A count of batch B1 and of the units at
// one location, short by 2 KG and by a unit, lowers the views there and
// nowhere else, and a later count that finds the unit again puts it
// back.
func TestTakenOverStockInStockViews(t *testing.T) {
	e := stockSetupWith(t, countDifferences, "inventory.count.write", "inventory.count.post", "analytics.query.run")
	write(t, e.dir, "tracked.json", withBatchAndSerialStock())
	if _, got := e.act(t, e.run(t, e.connector(t, "tracked.json"), "documents", false, e.DE.String()), "start"); got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	takenOver := []string{"Material M-1 P1 S1 B1 unrestricted 40", "Material M-1 P1 S1 B2 unrestricted 20", "Material M-1 P1 S2 B1 unrestricted 40",
		"Material M-2 P1 S2  unrestricted 4", "Material M-2 P2 S3  unrestricted 6"}
	today := stockDay.Format("2006-01-02")
	for key, want := range map[string][]string{"": takenOver, today: takenOver, stockDay.AddDate(0, 0, -1).Format("2006-01-02"): nil} {
		if got := e.stockPlaces(t, key); !slices.Equal(got, want) {
			t.Errorf("the stock taken over as at %q: got %q, want %q", key, got, want)
		}
	}
	steel, shelving := e.materialID(t, "Material M-1"), e.materialID(t, "Material M-2")
	units, _ := e.Must(200, "GET", "/v1/serial-numbers?page_size=50&material_id="+shelving, "", "")
	var at string
	for _, s := range units["items"].([]any) {
		if u := s.(map[string]any); u["number"] == "SH01" {
			at = fmt.Sprintf(`"plant_id": %q, "storage_location_id": %q`, u["plant_id"], u["storage_location_id"])
		}
	}
	doc, _ := e.Must(201, "POST", "/v1/physical-inventory-documents", fmt.Sprintf(`{%s, "items": [{"material_id": %q}, {"material_id": %q}]}`,
		at, steel, shelving), "")
	e.counted(t, doc["id"].(string), map[string]any{"item_no": 1, "quantity": map[string]any{"value": "38", "unit": "KG"}},
		map[string]any{"item_no": 2, "quantity": map[string]any{"value": "3", "unit": "EA"}, "serial_numbers": []string{"SH01", "SH02", "SH03"}})
	counted := []string{"Material M-1 P1 S1 B1 unrestricted 40", "Material M-1 P1 S1 B2 unrestricted 20", "Material M-1 P1 S2 B1 unrestricted 38",
		"Material M-2 P1 S2  unrestricted 3", "Material M-2 P2 S3  unrestricted 6"}
	if got := e.stockPlaces(t, today); !slices.Equal(got, counted) {
		t.Errorf("the stock after the count: got %q, want %q", got, counted)
	}
	again, _ := e.Must(201, "POST", "/v1/physical-inventory-documents", fmt.Sprintf(`{%s, "items": [{"material_id": %q}]}`, at, shelving), "")
	e.counted(t, again["id"].(string), map[string]any{"item_no": 1, "quantity": map[string]any{"value": "4", "unit": "EA"},
		"serial_numbers": []string{"SH01", "SH02", "SH03", "SH04"}})
	counted[3] = "Material M-2 P1 S2  unrestricted 4"
	if got := e.stockPlaces(t, ""); !slices.Equal(got, counted) {
		t.Errorf("the stock after SH04 was found: got %q, want %q", got, counted)
	}
}
