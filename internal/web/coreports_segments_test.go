package web

import (
	"net/http"
	"testing"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// segmentMargin is a page of the segment margin: a segment of a customer
// with every characteristic, one of an item key alone, the lines without
// a segment, and a next page.
func (x coReportStub) segmentMargin() *gen.SegmentMarginReport {
	return &gen.SegmentMarginReport{LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriodFrom: 1, FiscalPeriodTo: 12, Currency: "EUR",
		CostOfSalesNamed: true, CostOfSalesAccounts: []string{"500000"}, NextPageToken: gen.NewOptString("s2"),
		Totals: gen.MarginReportTotals{Revenue: eur("900.00"), CostOfSales: eur("400.00"), Margin: eur("500.00")},
		Items: []gen.SegmentMarginRow{{ProfitabilitySegmentID: gen.NewOptUUID(x.plan), CustomerID: gen.NewOptUUID(x.customer),
			CustomerNumber: gen.NewOptString("BP100042"), CustomerName: gen.NewOptString("Northwind Traders"), ItemKey: gen.NewOptString("K-1"),
			Region: gen.NewOptString("BY"), SalesOrganizationCode: gen.NewOptString("S100"), ProductGroup: gen.NewOptString("PG7"),
			Revenue: eur("1000.00"), CostOfSales: eur("400.00"), Margin: eur("600.00")},
			{ProfitabilitySegmentID: gen.NewOptUUID(x.forecast), ItemKey: gen.NewOptString("K-2"), Revenue: eur("0.00"), CostOfSales: eur("0.00"),
				Margin: eur("0.00")},
			{Unassigned: true, Revenue: eur("-100.00"), CostOfSales: eur("0.00"), Margin: eur("-100.00")}}}
}

// marginLevels are a revenue group, an expense group closing a level, and
// what no group holds.
func (x coReportStub) marginLevels() *gen.MarginLevelReport {
	return &gen.MarginLevelReport{LegalEntityID: x.company, FiscalYear: 2026, FiscalPeriodFrom: 1, FiscalPeriodTo: 12, Currency: "EUR", LevelsNamed: true,
		Lines: []gen.MarginLevelLine{{Kind: "group", Code: "REV", Name: "Net revenue", Revenue: gen.NewOptBool(true), Accounts: []string{"400000", "410000"},
			Amount: eur("900.00")}, {Kind: "group", Code: "COGS", Name: "Cost of goods", Revenue: gen.NewOptBool(false), Accounts: []string{"500000"},
			Amount: eur("400.00")}, {Kind: "level", Code: "M1", Name: "Margin I", Amount: eur("500.00")}},
		NotGrouped: eur("-20.00"), PeriodResult: eur("480.00")}
}

// segmentStub is coReportStub's API with the two reports.
func (x coReportStub) segmentStub(t *testing.T) *stubbed {
	t.Helper()
	st := x.stub(t)
	st.routes["GET /v1/segment-margin-report"] = answerOf(t, x.segmentMargin())
	st.routes["GET /v1/margin-level-report"] = answerOf(t, x.marginLevels())
	return st
}

// TestCoSegmentReportsStubbed: the segment margin shows each segment by
// its characteristics, the customer linked to its page, the lines
// without a segment and the selection's totals, asked for the company's
// year, a customer and an item key typed, with its next page; the margin
// levels show each group and level with its accounts and the period's
// result; a person who may not read customers sees them unlinked.
func TestCoSegmentReportsStubbed(t *testing.T) {
	t.Parallel()
	x := newCoReportStub()
	st := x.segmentStub(t)
	_, b, _ := stubStack(t, st)

	p := b.get("/segment-margin?customer=BP100042&item_key=K-1").page(t)
	holds(t, "the segment margin", p.mainText(), "Northwind Traders BP100042 K-1 BY S100 PG7 1,000.00 EUR 400.00 EUR 600.00 EUR",
		"Without a segment", "Total – – – – 900.00 EUR 400.00 EUR 500.00 EUR", "500000")
	wantAsked(t, "the segment margin", st.asked("fiscal_year"), map[string]string{"fiscal_year": "2025", "legal_entity_id": x.company.String(),
		"customer_id": x.customer.String(), "item_key": "K-1"})
	if !hasLink(p, "/customers/"+x.customer.String()) {
		t.Errorf("the segment margin: no link to the customer's page")
	}
	b.get(nextPageOf(p, 0))
	wantAsked(t, "the segment margin's next page", st.asked("page_token"), map[string]string{"page_token": "s2", "item_key": "K-1"})

	holds(t, "the margin levels", b.get("/margin-levels").page(t).mainText(), "REV Net revenue Revenue group 400000 410000 900.00 EUR",
		"COGS Cost of goods Expense group 500000 400.00 EUR", "M1 Margin I Margin level – 500.00 EUR", "Revenue and expenses in no group",
		"(20.00) EUR", "Period result – – – 480.00 EUR")
	wantAsked(t, "the margin levels", st.asked("fiscal_year"), map[string]string{"fiscal_year": "2025", "legal_entity_id": x.company.String()})

	st.routes["GET /v1/me"] = answer(200, meJSON(permReadCompanies, permCoReportProfitability, permReadEntries))
	if p := b.get("/segment-margin").page(t); hasLink(p, "/customers/"+x.customer.String()) {
		t.Errorf("the segment margin for a person who may not read customers: got a link to the customer, want none")
	}
}

// hasLink reports whether the page links to href.
func hasLink(p page, href string) bool {
	for _, a := range p.all("a", "") {
		if attrOf(a, "href") == href {
			return true
		}
	}
	return false
}

// TestCoSegmentReportsRefused: the API's refusal of either report is said
// with its status, and an item key is not offered on the margin levels.
func TestCoSegmentReportsRefused(t *testing.T) {
	t.Parallel()
	x := newCoReportStub()
	for name, tc := range map[string]struct {
		route, path string
		answer      http.HandlerFunc
		status      int
		want        string
	}{
		"segments refused": {"GET /v1/segment-margin-report", "/segment-margin", answer(403, problemJSON(403, "identity.permission_missing")), 403,
			"The segment margin could not be shown"},
		"levels refused": {"GET /v1/margin-level-report", "/margin-levels", answer(403, problemJSON(403, "identity.permission_missing")), 403,
			"The margin levels could not be shown"},
		"levels down": {"GET /v1/margin-level-report", "/margin-levels", answer(500, problemJSON(500, "platform.internal")), 503, ""},
		"unnamed": {"GET /v1/margin-level-report", "/margin-levels", answerOf(t, &gen.MarginLevelReport{LegalEntityID: x.company, FiscalYear: 2026,
			FiscalPeriodFrom: 1, FiscalPeriodTo: 16, Currency: "EUR", Lines: []gen.MarginLevelLine{}, NotGrouped: eur("5.00"),
			PeriodResult: eur("5.00")}), 200, "No account groups"},
		"segments unnamed": {"GET /v1/segment-margin-report", "/segment-margin", answerOf(t, &gen.SegmentMarginReport{LegalEntityID: x.company,
			FiscalYear: 2026, FiscalPeriodFrom: 1, FiscalPeriodTo: 16, Currency: "EUR", CostOfSalesAccounts: []string{},
			Totals: gen.MarginReportTotals{Revenue: eur("0.00"), CostOfSales: eur("0.00"), Margin: eur("0.00")}, Items: []gen.SegmentMarginRow{}}), 200,
			"No cost of sales accounts"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := x.segmentStub(t)
			st.routes[tc.route] = tc.answer
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
		})
	}
}
