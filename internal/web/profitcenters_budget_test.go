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

// TestProfitCtrBudgets holds the profit centers' and segments' pages to
// ADR-0052 §10's budgets at their largest: HTML of 100 KB at most and the
// workspace's own time at most 30 ms p95 besides the API's, against a stub
// answering at once with full pages: 25 profit centers named at length in
// three companies each, 25 segments, a profit center's ten hierarchy
// paths six nodes deep and ten changes, and a segment's 25 centers.
func TestProfitCtrBudgets(t *testing.T) {
	nfr.Measure(t)
	ps, b, _ := newProfitCtrStub(t)
	long := strings.Repeat("Named at the length of a long one ", 2)
	centers := gen.ProfitCenterPage{NextPageToken: gen.NewOptString("n2")}
	segments := gen.SegmentPage{NextPageToken: gen.NewOptString("s2")}
	for i := range profitCtrPageSize {
		c := stubbedProfitCtr(uuid.New(), fmt.Sprintf("PC%04d", i), "active", ps.co1, ps.co2, uuid.New())
		c.Name, c.SegmentID, c.ValidFrom, c.ValidTo = long, gen.NewOptUUID(ps.seg), gen.NewOptDate(profitCtrOn(1, 1)), gen.NewOptDate(profitCtrOn(12, 31))
		centers.Items = append(centers.Items, c)
		sg := stubbedSegment(uuid.New(), fmt.Sprintf("SEG%04d", i), long)
		sg.Description = gen.NewOptString(long)
		segments.Items = append(segments.Items, sg)
	}
	paths := gen.CenterPathPage{NextPageToken: gen.NewOptString("p2")}
	changes := gen.CenterChangePage{NextPageToken: gen.NewOptString("c2")}
	for range profitCtrListSize {
		p := gen.CenterPath{HierarchyID: uuid.New(), HierarchyCode: "STANDARD"}
		for i := range 6 {
			p.Nodes = append(p.Nodes, gen.CenterPathNode{ID: uuid.New(), Code: fmt.Sprintf("NODE%d", i), Name: long})
		}
		paths.Items = append(paths.Items, p)
		ch := stubbedChange(uuid.New(), ps.pc, "lock", "applied")
		ch.Reason = long
		changes.Items = append(changes.Items, ch)
	}
	ps.st.routes["GET /v1/profit-centers"] = answerOf(t, &centers)
	ps.st.routes["paths"] = answerOf(t, &paths)
	ps.st.routes["GET /v1/center-changes"] = answerOf(t, &changes)
	ps.st.routes["GET /v1/segments"] = answerOf(t, &segments)
	for _, path := range []string{"/profit-centers", "/profit-centers/" + ps.pc.String(), "/profit-centers/new", "/profit-centers/" + ps.pc.String() + "/assign",
		"/segments", "/segments/" + ps.seg.String()} {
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
