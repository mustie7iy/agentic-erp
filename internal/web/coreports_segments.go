package web

import (
	"context"
	"net/http"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The contribution margin by profitability segment
// (getSegmentMarginReport, ADR-0075 As built V157) and the margin by
// levels and account groups (getMarginLevelReport, As built V163), beside
// the margin and the profitability reports and asked for as they are: the
// company (the first until chosen), its year (the company's today's until
// chosen) and the periods.

// coSegmentRoutes routes the two reports' pages.
func (s *Server) coSegmentRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.SegmentMarginPath, s.signedIn(s.coReportSegments))
	route("GET "+ui.MarginLevelsPath, s.signedIn(s.coReportLevels))
}

// coSegmentScreens are the operations each of the two pages calls: the
// person, the companies, the company's day for the default year, a
// customer typed by its number, and the report.
var coSegmentScreens = map[string][]Operation{
	"GET " + ui.SegmentMarginPath: {opMe, opCompanies, opToday, opSupplier,
		{ID: "getSegmentMarginReport", HiddenBy: permCoReportProfitability}, opPickList},
	"GET " + ui.MarginLevelsPath: {opMe, opCompanies, opToday, {ID: "getMarginLevelReport", HiddenBy: permCoReportMargin}, opPickList},
}

// coReportSegments is the contribution margin by segment, of every
// customer or the one typed, and of every item key or the one typed.
func (s *Server) coReportSegments(w http.ResponseWriter, r *http.Request, p *person) {
	run := coRun{spec: coSpec{path: ui.SegmentMarginPath, customers: true, itemKeys: true, today: true}, op: "getSegmentMarginReport",
		refused: i18n.CoReportSegRefused, read: func(ctx context.Context, cq coQuery, token gen.OptString) (any, error) {
			return s.API.GetSegmentMarginReport(ctx, gen.GetSegmentMarginReportParams{LegalEntityID: cq.company, FiscalYear: cq.year,
				FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to, CustomerID: cq.customer, ItemKey: cq.itemKey,
				PageSize: gen.NewOptInt32(coReportPageSize), PageToken: token})
		}}
	pg := ui.CoReportSegmentPage{}
	m, status, ok := s.coReportRun(w, r, p, run, &pg.Filters, &pg.State, &pg.More, func(res any, m me, _ coQuery) (gen.OptString, bool) {
		report, read := res.(*gen.SegmentMarginReport)
		if !read {
			return gen.OptString{}, false
		}
		pg.Report = coSegmentsOf(*report, m)
		return report.NextPageToken, true
	})
	if ok {
		s.render(w, r, status, ui.CoReportSegmentMargin(s.page(i18n.CoReportSegTitle, ui.SegmentMarginPath, p, m), pg))
	}
}

// coSegmentsOf is the segment margin as the page shows it, each customer
// linked to its page when the person may read customers.
func coSegmentsOf(sr gen.SegmentMarginReport, m me) *ui.CoReportSegments {
	links := m.may(permReadSuppliers)
	out := &ui.CoReportSegments{Currency: sr.Currency, Named: sr.CostOfSalesNamed, CostAccounts: sr.CostOfSalesAccounts,
		Totals: ui.CoReportMarginRow{Revenue: moneyOf(sr.Totals.Revenue), CostOfSales: moneyOf(sr.Totals.CostOfSales), Margin: moneyOf(sr.Totals.Margin)}}
	for _, r := range sr.Items {
		row := ui.CoReportSegmentRow{Number: r.CustomerNumber.Or(""), Name: r.CustomerName.Or(""), ItemKey: r.ItemKey.Or(""),
			Region: r.Region.Or(""), SalesOrg: r.SalesOrganizationCode.Or(""), ProductGroup: r.ProductGroup.Or(""), Unassigned: r.Unassigned,
			Revenue: moneyOf(r.Revenue), CostOfSales: moneyOf(r.CostOfSales), Margin: moneyOf(r.Margin)}
		if id, ok := r.CustomerID.Get(); ok && links {
			row.Path = ui.CustomerPath(id.String())
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

// coReportLevels is the margin by levels and account groups.
func (s *Server) coReportLevels(w http.ResponseWriter, r *http.Request, p *person) {
	run := coRun{spec: coSpec{path: ui.MarginLevelsPath, today: true}, op: "getMarginLevelReport", refused: i18n.CoReportLevelRefused,
		read: func(ctx context.Context, cq coQuery, _ gen.OptString) (any, error) {
			return s.API.GetMarginLevelReport(ctx, gen.GetMarginLevelReportParams{LegalEntityID: cq.company, FiscalYear: cq.year,
				FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to})
		}}
	pg := ui.CoReportLevelPage{}
	var more string // the report is one page
	m, status, ok := s.coReportRun(w, r, p, run, &pg.Filters, &pg.State, &more, func(res any, _ me, _ coQuery) (gen.OptString, bool) {
		report, read := res.(*gen.MarginLevelReport)
		if !read {
			return gen.OptString{}, false
		}
		pg.Report = coLevelsOf(*report)
		return gen.OptString{}, true
	})
	if ok {
		s.render(w, r, status, ui.CoReportMarginLevels(s.page(i18n.CoReportLevelTitle, ui.MarginLevelsPath, p, m), pg))
	}
}

// coLevelsOf is the margin by levels as the page shows it.
func coLevelsOf(lr gen.MarginLevelReport) *ui.CoReportLevels {
	out := &ui.CoReportLevels{Currency: lr.Currency, Named: lr.LevelsNamed, NotGrouped: moneyOf(lr.NotGrouped), PeriodResult: moneyOf(lr.PeriodResult)}
	for _, l := range lr.Lines {
		out.Lines = append(out.Lines, ui.CoReportLevelLine{Kind: l.Kind, Code: l.Code, Name: l.Name, Revenue: l.Revenue.Or(false), Accounts: l.Accounts,
			Amount: moneyOf(l.Amount)})
	}
	return out
}
