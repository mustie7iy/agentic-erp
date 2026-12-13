package web

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The reports read from the ledger and the billing documents: the center
// balances by cost or profit center (listCostCenterBalances,
// listProfitCenterBalances, ADR-0050 §7), the margin report
// (getMarginReport, ADR-0075 §1-§4) and net revenue by profitability
// segment (getProfitabilityReport, ADR-0075 §6).

// coReportBalances are the center balances by the kind's centers: the
// company's (the first until chosen) in its year (the clock's until
// chosen), in the leading ledger, each account by its number and name.
func (s *Server) coReportBalances(kind string) func(http.ResponseWriter, *http.Request, *person) {
	run := coRun{spec: coSpec{path: ui.CenterBalancesPath, kind: kind, accounts: true}, op: "listCostCenterBalances",
		refused: i18n.CoReportBalancesRefused, read: s.coBalancesRead(kind)}
	if kind == ui.CoReportProfit {
		run.spec.path, run.op = ui.CenterBalancesProfitPath, "listProfitCenterBalances"
	}
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		pg := ui.CoReportBalancePage{Kind: kind}
		m, status, ok := s.coReportRun(w, r, p, run, &pg.Filters, &pg.State, &pg.More, func(res any, m me, cq coQuery) (gen.OptString, bool) {
			return coBalancesOf(res, m, cq.chart.names(), &pg)
		})
		if ok {
			s.render(w, r, status, ui.CoReportBalances(s.page(i18n.CoReportBalancesTitle, ui.CenterBalancesPath, p, m), pg))
		}
	}
}

// coBalancesRead reads a page of the balances by the kind's centers.
func (s *Server) coBalancesRead(kind string) func(context.Context, coQuery, gen.OptString) (any, error) {
	return func(ctx context.Context, cq coQuery, token gen.OptString) (any, error) {
		if kind == ui.CoReportProfit {
			return s.API.ListProfitCenterBalances(ctx, gen.ListProfitCenterBalancesParams{LegalEntityID: cq.company, FiscalYear: cq.year,
				FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to, ProfitCenterID: cq.center, HierarchyNodeID: cq.node, AccountID: cq.account,
				PageSize: gen.NewOptInt32(coReportPageSize), PageToken: token})
		}
		return s.API.ListCostCenterBalances(ctx, gen.ListCostCenterBalancesParams{LegalEntityID: cq.company, FiscalYear: cq.year,
			FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to, CostCenterID: cq.center, HierarchyNodeID: cq.node, AccountID: cq.account,
			PageSize: gen.NewOptInt32(coReportPageSize), PageToken: token})
	}
}

// coBalancesOf puts a page of balances into the page, each account by its
// number and name from the chart (its id when the chart does not name
// it); false when the answer is none.
func coBalancesOf(res any, m me, accounts map[uuid.UUID]string, pg *ui.CoReportBalancePage) (gen.OptString, bool) {
	links := m.may(permReadCenters)
	switch page := res.(type) {
	case *gen.CostCenterBalancePage:
		for _, b := range page.Items {
			pg.Rows = append(pg.Rows, ui.CoReportBalanceRow{Period: b.FiscalPeriod, Center: b.CostCenterCode,
				CenterPath: coCenterPath(links, ui.CostCenterPath, b.CostCenterID), Account: accountText(accounts, b.AccountID), Currency: b.Currency,
				Debit: moneyOf(b.Debit), Credit: moneyOf(b.Credit), DebitLocal: moneyOf(b.DebitLc), CreditLocal: moneyOf(b.CreditLc)})
		}
		pg.Read = true
		return page.NextPageToken, true
	case *gen.ProfitCenterBalancePage:
		for _, b := range page.Items {
			pg.Rows = append(pg.Rows, ui.CoReportBalanceRow{Period: b.FiscalPeriod, Center: b.ProfitCenterCode,
				CenterPath: coCenterPath(links, ui.ProfitCenterPath, b.ProfitCenterID), Segment: b.SegmentCode.Or(""),
				Account: accountText(accounts, b.AccountID), Currency: b.Currency, Debit: moneyOf(b.Debit), Credit: moneyOf(b.Credit),
				DebitLocal: moneyOf(b.DebitLc), CreditLocal: moneyOf(b.CreditLc)})
		}
		pg.Read = true
		return page.NextPageToken, true
	}
	return gen.OptString{}, false
}

// coReportMargin is the margin report: the company's (the first until
// chosen) in its year (the company's today's until chosen), by profit
// center.
func (s *Server) coReportMargin(w http.ResponseWriter, r *http.Request, p *person) {
	run := coRun{spec: coSpec{path: ui.MarginReportPath, today: true}, op: "getMarginReport", refused: i18n.CoReportMarginRefused,
		read: func(ctx context.Context, cq coQuery, token gen.OptString) (any, error) {
			return s.API.GetMarginReport(ctx, gen.GetMarginReportParams{LegalEntityID: cq.company, FiscalYear: cq.year, FiscalPeriodFrom: cq.from,
				FiscalPeriodTo: cq.to, PageSize: gen.NewOptInt32(coReportPageSize), PageToken: token})
		}}
	pg := ui.CoReportMarginPage{}
	m, status, ok := s.coReportRun(w, r, p, run, &pg.Filters, &pg.State, &pg.More, func(res any, m me, _ coQuery) (gen.OptString, bool) {
		report, read := res.(*gen.MarginReport)
		if !read {
			return gen.OptString{}, false
		}
		pg.Margin = coMarginOf(*report, m)
		return report.NextPageToken, true
	})
	if ok {
		s.render(w, r, status, ui.CoReportMarginReport(s.page(i18n.CoReportMarginTitle, ui.MarginReportPath, p, m), pg))
	}
}

// coMarginOf is the margin report as the page shows it, each profit center
// linked to its page when the person may read centers.
func coMarginOf(mr gen.MarginReport, m me) *ui.CoReportMargin {
	links := m.may(permReadCenters)
	out := &ui.CoReportMargin{Currency: mr.Currency, From: mr.FiscalPeriodFrom, To: mr.FiscalPeriodTo, Named: mr.CostOfSalesNamed,
		CostAccounts: mr.CostOfSalesAccounts, Totals: ui.CoReportMarginRow{Revenue: moneyOf(mr.Totals.Revenue),
			CostOfSales: moneyOf(mr.Totals.CostOfSales), Margin: moneyOf(mr.Totals.Margin)}}
	for _, r := range mr.Items {
		row := ui.CoReportMarginRow{Code: r.ProfitCenterCode.Or(""), Name: r.ProfitCenterName.Or(""), Unassigned: r.Unassigned,
			Revenue: moneyOf(r.Revenue), CostOfSales: moneyOf(r.CostOfSales), Margin: moneyOf(r.Margin)}
		if id, ok := r.ProfitCenterID.Get(); ok {
			row.Path = coCenterPath(links, ui.ProfitCenterPath, id)
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

// coReportProfitability is net revenue by profitability segment: the
// company's (the first until chosen) in its year (the company's today's
// until chosen), of every customer or the one typed.
func (s *Server) coReportProfitability(w http.ResponseWriter, r *http.Request, p *person) {
	run := coRun{spec: coSpec{path: ui.ProfitabilityPath, customers: true, today: true}, op: "getProfitabilityReport",
		refused: i18n.CoReportProfitRefused, read: func(ctx context.Context, cq coQuery, token gen.OptString) (any, error) {
			return s.API.GetProfitabilityReport(ctx, gen.GetProfitabilityReportParams{LegalEntityID: cq.company, FiscalYear: cq.year,
				FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to, CustomerID: cq.customer, PageSize: gen.NewOptInt32(coReportPageSize), PageToken: token})
		}}
	pg := ui.CoReportProfitPage{}
	m, status, ok := s.coReportRun(w, r, p, run, &pg.Filters, &pg.State, &pg.More, func(res any, m me, _ coQuery) (gen.OptString, bool) {
		report, read := res.(*gen.ProfitabilityReport)
		if !read {
			return gen.OptString{}, false
		}
		pg.Report = coProfitabilityOf(*report, m)
		return report.NextPageToken, true
	})
	if ok {
		s.render(w, r, status, ui.CoReportProfitabilityReport(s.page(i18n.CoReportProfitTitle, ui.ProfitabilityPath, p, m), pg))
	}
}

// coProfitabilityOf is the profitability report as the page shows it, each
// customer linked to its page when the person may read customers.
func coProfitabilityOf(pr gen.ProfitabilityReport, m me) *ui.CoReportProfitability {
	links := m.may(permReadSuppliers)
	row := func(t gen.ProfitabilityTotals) ui.CoReportProfitRow {
		return ui.CoReportProfitRow{Gross: moneyOf(t.GrossValue), Discounts: moneyOf(t.Discounts), Credits: moneyOf(t.CreditMemos),
			Net: moneyOf(t.NetRevenue), CostOfSales: moneyOf(t.CostOfSales), Margin: moneyOf(t.Margin)}
	}
	out := &ui.CoReportProfitability{Currency: pr.Currency, From: pr.FiscalPeriodFrom, To: pr.FiscalPeriodTo, DateFrom: pr.DateFrom, DateTo: pr.DateTo,
		Foreign: pr.ForeignCurrencyDocuments, Totals: row(pr.Totals)}
	for _, r := range pr.Items {
		seg := row(gen.ProfitabilityTotals{GrossValue: r.GrossValue, Discounts: r.Discounts, CreditMemos: r.CreditMemos, NetRevenue: r.NetRevenue,
			CostOfSales: r.CostOfSales, Margin: r.Margin})
		seg.Number, seg.Name, seg.ItemKey = r.CustomerNumber, r.CustomerName, r.ItemKey.Or("")
		if links {
			seg.Path = ui.CustomerPath(r.CustomerID.String())
		}
		out.Rows = append(out.Rows, seg)
	}
	return out
}
