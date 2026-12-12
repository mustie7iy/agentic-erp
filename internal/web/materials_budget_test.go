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
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestMaterialBudgets holds the materials' pages to ADR-0052 §10's
// budgets at their largest (TestReportBudgets' bounds): HTML of 100 KB at
// most and the workspace's own time at most 30 ms p95 besides the API's,
// against a stub answering at once with full pages: 25 materials
// described at length in ten plants each, a material in ten plants with
// 25 rows of each part, 25 changes, and a change with twenty possible
// duplicates.
func TestMaterialBudgets(t *testing.T) {
	nfr.Measure(t)
	me, id, plant, change := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	st := materialStubs(t, me, id, plant, change)
	long := strings.Repeat("A material described at the length of a long one ", 4)
	wide := materialMasterJSON(id, plant)
	for i := range 9 {
		p := wide.Plants[0]
		p.PlantCode = fmt.Sprintf("P%03d", i)
		wide.Plants = append(wide.Plants, p)
	}
	list := gen.MaterialPage{NextPageToken: gen.NewOptString("p2")}
	stock := gen.StockPage{NextPageToken: gen.NewOptString("s2")}
	changes := gen.MaterialChangePage{NextPageToken: gen.NewOptString("c2")}
	for i := range materialPageSize {
		m := *wide
		m.ID, m.Number, m.Description = uuid.New(), fmt.Sprintf("MA%08d", i), long
		list.Items = append(list.Items, m)
		stock.Items = append(stock.Items, gen.Stock{MaterialID: id, PlantID: plant, PlantCode: "P100", PlantName: "A plant named at length",
			StorageLocationCode: "SL01", StorageLocationName: "A storage location named at length", CompanyCode: "2000",
			Quantity: gen.Quantity{Value: "123456789.123456", Unit: "EA"}, QualityInspectionQuantity: gen.Quantity{Value: "2", Unit: "EA"},
			BlockedQuantity: gen.Quantity{Value: "0", Unit: "EA"}})
		c := *materialChangeJSON(uuid.New(), id, me, "pending")
		c.Reason = long
		changes.Items = append(changes.Items, c)
	}
	one := materialChangeJSON(change, id, me, "pending")
	for range 19 {
		one.PossibleDuplicates = append(one.PossibleDuplicates, one.PossibleDuplicates[0])
	}
	st.routes["GET /v1/materials"] = answerOf(t, &list)
	st.routes["GET /v1/materials/"+id.String()] = answerOf(t, wide)
	st.routes["GET /v1/stock"] = answerOf(t, &stock)
	st.routes["GET /v1/material-changes"] = answerOf(t, &changes)
	st.routes["GET /v1/material-changes/"+change.String()] = answerOf(t, one)
	_, b, _ := stubStack(t, st)
	for _, path := range []string{ui.MaterialsPath, materialPath(id), ui.MaterialTabPath(id.String(), ui.MaterialTabStock),
		ui.MaterialTabPath(id.String(), ui.MaterialTabChanges), ui.MaterialChangesPath, materialChangePath(change)} {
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
