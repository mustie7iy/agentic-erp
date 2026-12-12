package web

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/nfr"
)

// TestStockBudgets holds the stock's lists to ADR-0052 §10's budgets at
// their largest (TestReportBudgets' bounds): HTML of 100 KB at most and
// the workspace's own time at most 30 ms p95 besides the API's, against
// a stub answering at once with full pages of 25 rows named at length,
// a plant with a hundred storage locations to choose from.
func TestStockBudgets(t *testing.T) {
	nfr.Measure(t)
	plant, company, day := uuid.New(), uuid.New(), time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	long := "A material described at the length of a long description, grade A"
	var stock gen.StockPage
	var batches gen.BatchStockPage
	var serials gen.SerialNumberPage
	units := []string{orgUnitJSON(plant, company, "plant", "P100", "")}
	for i := range stockPageSize {
		number := fmt.Sprintf("MA%08d", i)
		stock.Items = append(stock.Items, gen.Stock{MaterialID: uuid.New(), MaterialNumber: number, MaterialDescription: long, PlantID: plant,
			PlantCode: "P100", PlantName: "A plant named at length, main works", StorageLocationID: uuid.New(), StorageLocationCode: "P100S",
			StorageLocationName: "A storage location named at length", LegalEntityID: company, CompanyCode: "2000", Quantity: stockQty("1234567.125"),
			QualityInspectionQuantity: stockQty("12.5"), BlockedQuantity: stockQty("3")})
		batches.Items = append(batches.Items, gen.BatchStock{MaterialID: uuid.New(), MaterialNumber: number, MaterialDescription: long, BatchID: uuid.New(),
			BatchNumber: "L2026-1101", ManufactureDate: day, ExpiryDate: gen.NewOptDate(day), PlantID: plant, PlantCode: "P100",
			PlantName: "A plant named at length, main works", StorageLocationID: uuid.New(), StorageLocationCode: "P100S",
			StorageLocationName: "A storage location named at length", LegalEntityID: company, CompanyCode: "2000", Quantity: stockQty("1234567.125"),
			QualityInspectionQuantity: stockQty("12.5"), BlockedQuantity: stockQty("3")})
		serials.Items = append(serials.Items, gen.SerialNumber{ID: uuid.New(), MaterialID: uuid.New(), MaterialNumber: number, MaterialDescription: long,
			Number: "PG-000000000000123", InStock: true, PlantCode: gen.NewOptString("P100"), PlantName: gen.NewOptString("A plant named at length"),
			StorageLocationCode: gen.NewOptString("P100S"), StorageLocationName: gen.NewOptString("A storage location named at length"),
			LegalEntityID: company, CompanyCode: "2000", CreatedAt: day, UpdatedAt: day})
	}
	for i := range 100 {
		units = append(units, orgUnitJSON(uuid.New(), company, "storage_location", fmt.Sprintf("S%03d", i), plant.String()))
	}
	stock.NextPageToken, batches.NextPageToken, serials.NextPageToken = gen.NewOptString("n2"), gen.NewOptString("n2"), gen.NewOptString("n2")
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(stockPerms...)),
		"GET /v1/org-units":      answer(200, `{"items":[`+strings.Join(units, ",")+`]}`),
		"GET /v1/stock":          answerOf(t, &stock),
		"GET /v1/batch-stock":    answerOf(t, &batches),
		"GET /v1/serial-numbers": answerOf(t, &serials),
	}}
	_, b, _ := stubStack(t, st)
	for _, path := range []string{"/stock?plant_id=" + plant.String(), "/stock/batches?plant_id=" + plant.String(),
		"/stock/serial-numbers?plant_id=" + plant.String()} {
		var times []time.Duration
		size := 0
		for range 20 {
			start := time.Now()
			r := b.get(path)
			times = append(times, time.Since(start))
			if r.status != http.StatusOK {
				t.Fatalf("%s: got %d", path, r.status)
			}
			size = len(r.body)
		}
		slices.Sort(times)
		p95 := times[len(times)*95/100]
		t.Logf("%s: %d bytes, median %v, p95 %v", path, size, times[len(times)/2], p95)
		if size > 100*1024 {
			t.Errorf("%s: %d bytes of HTML, want at most 100 KB", path, size)
		}
		if budget := nfr.Budget(30 * time.Millisecond); p95 > budget {
			t.Errorf("%s: p95 %v with an API answering at once, want at most %v (30 ms scaled by ERP_BUDGET_SCALE)", path, p95, budget)
		}
	}
}
