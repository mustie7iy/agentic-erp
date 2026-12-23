package web

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// marginLines are a configuration's two lines: revenue and the first
// contribution margin.
func marginLines() []gen.MarginLevelLine {
	return []gen.MarginLevelLine{{Kind: "group", Code: "REV", Name: "Revenue", Amount: eur("900.00")},
		{Kind: "level", Code: "CM1", Name: "Contribution I", Amount: eur("500.00")}}
}

// segmentLevels is a page of the segments' layout with a next one:
// customer BP100042's segment (its second line left out, shown as none
// of it) and the lines without a segment.
func (x coReportStub) segmentLevels() *gen.SegmentMarginLevelReport {
	return &gen.SegmentMarginLevelReport{LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriodFrom: 1, FiscalPeriodTo: 12, Currency: "EUR",
		LevelsNamed: true, Lines: marginLines(), NotGrouped: eur("10.00"), PeriodResult: eur("510.00"), NextPageToken: gen.NewOptString("t2"),
		Items: []gen.SegmentMarginLevelRow{{CustomerID: gen.NewOptUUID(x.customer), CustomerNumber: gen.NewOptString("BP100042"),
			CustomerName: gen.NewOptString("Northwind Traders"), ItemKey: gen.NewOptString("K-1"), Region: gen.NewOptString("DE-BY"),
			Lines: []gen.MarginLevelAmount{{Code: "REV", Amount: eur("900.00")}}, NotGrouped: eur("10.00"), PeriodResult: eur("510.00")},
			{Unassigned: true, Lines: []gen.MarginLevelAmount{{Code: "REV", Amount: eur("0.00")}, {Code: "CM1", Amount: eur("-7.00")}},
				NotGrouped: eur("0.00"), PeriodResult: eur("-7.00")}}}
}

// nodeLevels is the nodes' layout of hierarchy REGIONS from its root: the
// root and a child, and what the root does not hold.
func (x coReportStub) nodeLevels(child uuid.UUID) *gen.HierarchyMarginLevelReport {
	amounts := []gen.MarginLevelAmount{{Code: "REV", Amount: eur("900.00")}, {Code: "CM1", Amount: eur("500.00")}}
	return &gen.HierarchyMarginLevelReport{LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriodFrom: 1, FiscalPeriodTo: 12, Currency: "EUR",
		HierarchyID: x.profitNode, HierarchyCode: "REGIONS", HierarchyName: "Regions", HierarchyNodeID: x.profitNode, LevelsNamed: false,
		Lines: marginLines(), NotGrouped: eur("10.00"), PeriodResult: eur("510.00"),
		OutsideNode: gen.MarginLevelFigures{Lines: []gen.MarginLevelAmount{{Code: "REV", Amount: eur("-3.00")}, {Code: "CM1", Amount: eur("-3.00")}},
			NotGrouped: eur("0.00"), PeriodResult: eur("-3.00")},
		Items: []gen.HierarchyMarginLevelRow{{HierarchyNodeID: x.profitNode, Code: "ROOT", Name: "All regions", Level: 1, Lines: amounts,
			NotGrouped: eur("10.00"), PeriodResult: eur("510.00")},
			{HierarchyNodeID: child, ParentNodeID: gen.NewOptUUID(x.profitNode), Code: "EU", Name: "Europe", Level: 2, Lines: amounts,
				NotGrouped: eur("10.00"), PeriodResult: eur("510.00")}}}
}

// levelsStub is the controlling stub with the two layouts.
func (x coReportStub) levelsStub(t *testing.T, child uuid.UUID) *stubbed {
	t.Helper()
	st := x.stub(t)
	st.routes["GET /v1/segment-margin-level-report"] = answerOf(t, x.segmentLevels())
	st.routes["GET /v1/hierarchy-margin-level-report"] = answerOf(t, x.nodeLevels(child))
	return st
}

// TestCoLevelsStubbed: the segments' layout shows each line's amount by
// its code in the order of the configuration, a customer linked, the
// selection's figures in the foot and the next page; the nodes' layout
// asks for the first profit center hierarchy, links a node below to the
// report from it, and shows what the node does not hold on its last page;
// the margin and profitability reports lead to them.
func TestCoLevelsStubbed(t *testing.T) {
	t.Parallel()
	x, child := newCoReportStub(), uuid.New()
	st := x.levelsStub(t, child)
	_, b, _ := stubStack(t, st)
	c := x.company.String()

	sp := b.get(ui.SegmentLevelsPath).page(t)
	holds(t, "the segments", sp.mainText(), "Margin levels by segment", "Revenue", "Contribution I",
		"BP100042 Northwind Traders K-1 · DE-BY 900.00 EUR – 10.00 EUR 510.00 EUR", "Without a profit center – 0.00 EUR (7.00) EUR",
		"Selection – 900.00 EUR 500.00 EUR 10.00 EUR 510.00 EUR")
	wantAsked(t, "the segments", st.asked("fiscal_year"), map[string]string{"legal_entity_id": c, "fiscal_year": "2025", "page_size": "25"})
	if !linked(sp, ui.CustomerPath(x.customer.String())) || !strings.Contains(nextPageOf(sp, 0), "page=t2") {
		t.Error("the segments: got no link to the customer or no next page")
	}
	b.get(ui.SegmentLevelsPath + "?customer=" + x.customer.String())
	wantAsked(t, "a customer's segments", st.asked("customer_id"), map[string]string{"customer_id": x.customer.String()})

	np := b.get(ui.NodeLevelsPath + "?period_from=2").page(t)
	holds(t, "the nodes", np.mainText(), "Margin levels by hierarchy node", "REGIONS Regions", "No account groups configured",
		"ROOT All regions 900.00 EUR", "EU Level 2 Europe", "Outside the node – (3.00) EUR (3.00) EUR 0.00 EUR (3.00) EUR")
	asked := st.asked("hierarchy_id")
	wantAsked(t, "the nodes", asked, map[string]string{"hierarchy_node_id": "", "fiscal_period_from": "2"})
	if _, err := uuid.Parse(asked.Get("hierarchy_id")); err != nil {
		t.Errorf("the nodes: got hierarchy %q asked, want the first hierarchy's id", asked.Get("hierarchy_id"))
	}
	var down string
	for _, a := range np.all("a", "") {
		if h := attrOf(a, "href"); strings.Contains(h, "hierarchy_node_id="+child.String()) {
			down = h
		}
	}
	if down == "" || !strings.Contains(down, "hierarchy_id="+x.profitNode.String()) || !strings.Contains(down, "period_from=2") {
		t.Fatalf("the nodes: got the child's link %q, want one keeping the hierarchy and the periods", down)
	}
	b.get(down)
	wantAsked(t, "a node's layout", st.asked("hierarchy_node_id"), map[string]string{"hierarchy_node_id": child.String()})

	for path, want := range map[string]string{ui.MarginReportPath: ui.NodeLevelsPath, ui.ProfitabilityPath: ui.SegmentLevelsPath} {
		found := false
		for _, a := range b.get(path).page(t).all("a", "") {
			found = found || strings.HasPrefix(attrOf(a, "href"), want)
		}
		if !found {
			t.Errorf("%s: no link to %s", path, want)
		}
	}
}

// TestCoLevelsRefused: an address naming a hierarchy or a node that is
// no id is said without asking; no profit center hierarchy to read is
// said without asking; the API's refusal is said in the report's words;
// the person unavailable.
func TestCoLevelsRefused(t *testing.T) {
	t.Parallel()
	x := newCoReportStub()
	for name, tc := range map[string]struct {
		route  string
		answer http.HandlerFunc
		path   string
		status int
		want   string
		asked  bool
	}{
		"a hierarchy no id": {"", nil, ui.NodeLevelsPath + "?hierarchy_id=x", 400, "A filter in the address is not valid.", false},
		"a node no id":      {"", nil, ui.NodeLevelsPath + "?hierarchy_node_id=x", 400, "A filter in the address is not valid.", false},
		"no hierarchy":      {"GET /v1/hierarchies", answer(200, `{"items":[]}`), ui.NodeLevelsPath, 200, "No profit center hierarchy", false},
		"hierarchies refused": {"GET /v1/hierarchies", answer(403, problemJSON(403, "identity.permission_missing")), ui.NodeLevelsPath, 200,
			"No profit center hierarchy", false},
		"not set up": {"GET /v1/hierarchy-margin-level-report", answer(409, problemJSON(409, "config.not_bootstrapped")), ui.NodeLevelsPath, 409,
			"not set up yet", true},
		"segments refused": {"GET /v1/segment-margin-level-report", answer(403, problemJSON(403, "identity.permission_missing")),
			ui.SegmentLevelsPath, 403, "The margin levels could not be shown", true},
		"segments down": {"GET /v1/segment-margin-level-report", answer(500, problemJSON(500, "platform.internal")), ui.SegmentLevelsPath, 503, "",
			true},
		"no company":      {"GET /v1/legal-entities", answer(200, `{"items":[]}`), ui.NodeLevelsPath, 200, "No company to show", false},
		"who am I":        {"GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), ui.SegmentLevelsPath, 503, "", false},
		"nodes, who am I": {"GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), ui.NodeLevelsPath, 503, "", false},
		"nodes down": {"GET /v1/hierarchy-margin-level-report", answer(500, problemJSON(500, "platform.internal")), ui.NodeLevelsPath, 503, "",
			true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := x.levelsStub(t, uuid.New())
			if tc.route != "" {
				st.routes[tc.route] = tc.answer
			}
			var calls atomic.Int32
			for _, rep := range []string{"GET /v1/segment-margin-level-report", "GET /v1/hierarchy-margin-level-report"} {
				h := st.routes[rep]
				st.routes[rep] = func(w http.ResponseWriter, r *http.Request) { calls.Add(1); h(w, r) }
			}
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
			if got := calls.Load() > 0; got != tc.asked {
				t.Errorf("the report asked: got %v, want %v", got, tc.asked)
			}
		})
	}
}
