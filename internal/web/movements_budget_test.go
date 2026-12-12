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

// TestMovementBudgets holds the stock movements' screens to ADR-0052
// §10's budgets of a page at its largest: HTML of 100 KB at most and the
// workspace's own time at most 30 ms p95 besides the API's, against a
// stub that answers at once with full pages: 25 transfers of two
// materials, each with a long text; a transfer of 100 items (the API's
// most), so 200 lines, with everything a line names, its first page of
// lines and its last but one; and the form of an
// issue suggesting 100 materials, 500 org units, 100 cost centers and
// the units, for a person who may read every screen.
func TestMovementBudgets(t *testing.T) {
	nfr.Measure(t)
	may := append([]string{}, movementPerms...)
	for _, row := range ui.Navigation {
		may = append(may, row.Any...)
	}
	o := newMovementStub(t, may...)
	line := func(no int32) gen.MaterialDocumentLine {
		return gen.MaterialDocumentLine{LineNo: no, ItemNo: (no + 1) / 2, MaterialID: uuid.New(), MaterialNumber: "MA2000-100000",
			MaterialDescription: "A material described at the length of a long description", PlantID: uuid.New(), PlantCode: "P100",
			PlantName: "A plant named at length", StorageLocationID: uuid.New(), StorageLocationCode: "P100S", StorageLocationName: "A store named at length",
			Quantity: gen.Quantity{Value: "-1234567.123", Unit: "EA"}, EntryQuantity: gen.Quantity{Value: "1234567.123", Unit: "EA"},
			CostCenterID: gen.NewOptUUID(uuid.New()), CostCenterCode: gen.NewOptString("CC-10000"), BatchID: gen.NewOptUUID(uuid.New()),
			BatchNumber: gen.NewOptString("L2612A-000001"), StockType: "quality_inspection", ReasonCode: gen.NewOptString("0010"),
			ReasonDescription: gen.NewOptString("A reason described at length"), Amount: gen.NewOptMoney(eur("-1234567.89")),
			PriceDifference: gen.NewOptMoney(eur("-1234.56"))}
	}
	doc := func(id uuid.UUID, lines int32) string {
		return movementDocJSON(t, id, "311", func(d *gen.MaterialDocument) {
			d.HeaderText = gen.NewOptString(strings.Repeat("A text written at length ", 8))
			d.JournalEntryID, d.JournalEntryNumber = gen.NewOptUUID(uuid.New()), gen.NewOptString("100000009")
			d.ReversedByID, d.ReversedByNumber = gen.NewOptUUID(uuid.New()), gen.NewOptString("4900000002")
			d.Lines = nil
			for no := int32(1); no <= lines; no++ {
				d.Lines = append(d.Lines, line(no))
			}
		})
	}
	docs := make([]string, movementPageSize)
	for i := range docs {
		docs[i] = doc(uuid.New(), 2)
	}
	id := uuid.New()
	units := make([]string, maxOrgUnits)
	for i := range units {
		units[i] = orderEntryUnitJSON(uuid.New(), o.company, "storage_location", fmt.Sprintf("L%06d", i))
	}
	centers := make([]string, maxSuggestions)
	for i := range centers {
		centers[i] = fmt.Sprintf(`{%s,"legal_entity_id":%q,"code":"CC-%05d","name":"A cost center named at length","responsible":"Avery","status":"active",
			"periods":[]}`, masterAuditJSON(uuid.New()), o.company, i)
	}
	o.routes["GET /v1/material-documents"] = answer(200, `{"items":[`+strings.Join(docs, ",")+`],"next_page_token":"n2"}`)
	o.routes["GET /v1/material-documents/"] = tagged(`"m1"`, doc(id, 200))
	o.routes["GET /v1/org-units"] = answer(200, `{"items":[`+strings.Join(units, ",")+`]}`)
	o.routes["GET /v1/cost-centers"] = answer(200, `{"items":[`+strings.Join(centers, ",")+`]}`)
	_, b, _ := o.stack(t)
	for _, path := range []string{ui.MovementsPath, movementPath(id), movementLinePath(id, 4), ui.NewMovementFor("201")} {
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
