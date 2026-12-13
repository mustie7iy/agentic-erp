package web

import (
	"context"
	"net/http"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Plan against actual by cost or profit center (listCostCenterPlanActual,
// listProfitCenterPlanActual) and the comparison of two plan versions by
// cost or profit center or on the accounts planned without one (the three
// plan comparisons), ADR-0050 §8: a page of the API's rows, the
// comparison's totals with its first page.

// coReportPlanActual is plan against actual by the kind's centers: the
// company's (the first until chosen) in its year (the clock's until
// chosen) in a plan version (the first by code until chosen).
func (s *Server) coReportPlanActual(kind string) func(http.ResponseWriter, *http.Request, *person) {
	run := coRun{spec: coSpec{path: ui.PlanActualPath, kind: kind, versions: 1}, op: "listCostCenterPlanActual",
		refused: i18n.CoReportPlanActualRefused, read: func(ctx context.Context, cq coQuery, token gen.OptString) (any, error) {
			return s.API.ListCostCenterPlanActual(ctx, gen.ListCostCenterPlanActualParams{PlanCategoryID: cq.version, LegalEntityID: cq.company,
				FiscalYear: cq.year, FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to, CostCenterID: cq.center, HierarchyNodeID: cq.node,
				PageSize: gen.NewOptInt32(coReportPageSize), PageToken: token})
		}}
	if kind == ui.CoReportProfit {
		run.spec.path, run.op = ui.PlanActualProfitPath, "listProfitCenterPlanActual"
		run.read = func(ctx context.Context, cq coQuery, token gen.OptString) (any, error) {
			return s.API.ListProfitCenterPlanActual(ctx, gen.ListProfitCenterPlanActualParams{PlanCategoryID: cq.version, LegalEntityID: cq.company,
				FiscalYear: cq.year, FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to, ProfitCenterID: cq.center, HierarchyNodeID: cq.node,
				PageSize: gen.NewOptInt32(coReportPageSize), PageToken: token})
		}
	}
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		pg := ui.CoReportPlanActualPage{Kind: kind}
		m, status, ok := s.coReportRun(w, r, p, run, &pg.Filters, &pg.State, &pg.More, func(res any, m me, _ coQuery) (gen.OptString, bool) {
			return coPlanActualOf(res, m, &pg)
		})
		if ok {
			s.render(w, r, status, ui.CoReportPlanActual(s.page(i18n.CoReportPlanActualTitle, ui.PlanActualPath, p, m), pg))
		}
	}
}

// coPlanActualOf puts a page of plan against actual into the page, each
// center linked to its page when the person may read centers; false when
// the answer is none.
func coPlanActualOf(res any, m me, pg *ui.CoReportPlanActualPage) (gen.OptString, bool) {
	links := m.may(permReadCenters)
	switch page := res.(type) {
	case *gen.CostCenterPlanActualPage:
		for _, r := range page.Items {
			pg.Rows = append(pg.Rows, ui.CoReportPlanActualRow{Center: r.CostCenterCode, CenterName: r.CostCenterName,
				CenterPath: coCenterPath(links, ui.CostCenterPath, r.CostCenterID), Account: r.AccountNumber, AccountName: r.AccountName,
				Plan: moneyOf(r.Plan), Actual: moneyOf(r.Actual), Variance: moneyOf(r.Variance), Percent: string(r.VariancePercent.Or(""))})
		}
		pg.Read = true
		return page.NextPageToken, true
	case *gen.ProfitCenterPlanActualPage:
		for _, r := range page.Items {
			pg.Rows = append(pg.Rows, ui.CoReportPlanActualRow{Center: r.ProfitCenterCode, CenterName: r.ProfitCenterName,
				CenterPath: coCenterPath(links, ui.ProfitCenterPath, r.ProfitCenterID), Account: r.AccountNumber, AccountName: r.AccountName,
				Plan: moneyOf(r.Plan), Actual: moneyOf(r.Actual), Variance: moneyOf(r.Variance), Percent: string(r.VariancePercent.Or(""))})
		}
		pg.Read = true
		return page.NextPageToken, true
	}
	return gen.OptString{}, false
}

// coReportComparison compares two plan versions by the kind's centers or
// on accounts: the company's year in the version chosen (the first by
// code until chosen) and the one compared with it (the next other until
// chosen). The one on accounts offers an account and no center, and reads
// the company's day for its default year.
func (s *Server) coReportComparison(kind string) func(http.ResponseWriter, *http.Request, *person) {
	run := coRun{spec: coSpec{path: ui.PlanComparisonPath, kind: kind, versions: 2}, op: "listCostCenterPlanComparison",
		refused: i18n.CoReportComparisonRefused, read: s.coComparisonRead(kind)}
	switch kind {
	case ui.CoReportProfit:
		run.spec.path, run.op = ui.PlanComparisonProfitPath, "listProfitCenterPlanComparison"
	case ui.CoReportAccount:
		run.spec = coSpec{path: ui.PlanComparisonAccountsPath, kind: kind, versions: 2, accounts: true, today: true}
		run.op = "listAccountPlanComparison"
	}
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		pg := ui.CoReportComparisonPage{Kind: kind}
		m, status, ok := s.coReportRun(w, r, p, run, &pg.Filters, &pg.State, &pg.More, func(res any, m me, _ coQuery) (gen.OptString, bool) {
			return coComparisonOf(res, m, &pg)
		})
		if ok {
			s.render(w, r, status, ui.CoReportComparison(s.page(i18n.CoReportComparisonTitle, ui.PlanComparisonPath, p, m), pg))
		}
	}
}

// coComparisonRead reads a page of the comparison of the kind.
func (s *Server) coComparisonRead(kind string) func(context.Context, coQuery, gen.OptString) (any, error) {
	size := gen.NewOptInt32(coReportPageSize)
	return func(ctx context.Context, cq coQuery, token gen.OptString) (any, error) {
		switch kind {
		case ui.CoReportProfit:
			return s.API.ListProfitCenterPlanComparison(ctx, gen.ListProfitCenterPlanComparisonParams{PlanCategoryID: cq.version,
				ComparePlanCategoryID: cq.compare, LegalEntityID: cq.company, FiscalYear: cq.year, FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to,
				ProfitCenterID: cq.center, HierarchyNodeID: cq.node, PageSize: size, PageToken: token})
		case ui.CoReportAccount:
			return s.API.ListAccountPlanComparison(ctx, gen.ListAccountPlanComparisonParams{PlanCategoryID: cq.version,
				ComparePlanCategoryID: cq.compare, LegalEntityID: cq.company, FiscalYear: cq.year, FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to,
				AccountID: cq.account, PageSize: size, PageToken: token})
		}
		return s.API.ListCostCenterPlanComparison(ctx, gen.ListCostCenterPlanComparisonParams{PlanCategoryID: cq.version,
			ComparePlanCategoryID: cq.compare, LegalEntityID: cq.company, FiscalYear: cq.year, FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to,
			CostCenterID: cq.center, HierarchyNodeID: cq.node, PageSize: size, PageToken: token})
	}
}

// The versions a comparison's line may be missing in, as the catalog
// names them.
var coMissing = map[string]i18n.Key{"plan_category": i18n.CoReportMissingFirst, "compare_plan_category": i18n.CoReportMissingSecond}

// coComparisonLine is the part of a comparison's line every kind has.
func coComparisonLine(account, name string, period int32, amount, compare, difference gen.Money, percent gen.OptDecimal,
	missing gen.OptString) ui.CoReportComparisonRow {
	return ui.CoReportComparisonRow{Account: account, AccountName: name, Period: period, Amount: moneyOf(amount), Compare: moneyOf(compare),
		Difference: moneyOf(difference), Percent: string(percent.Or("")), Missing: labelOf(coMissing, missing.Or(""))}
}

// coComparisonOf puts a page of the comparison into the page, with its
// totals when the API gave them (the first page); false when the answer
// is none.
func coComparisonOf(res any, m me, pg *ui.CoReportComparisonPage) (gen.OptString, bool) {
	links := m.may(permReadCenters)
	var totals gen.OptPlanComparisonTotals
	var next gen.OptString
	switch page := res.(type) {
	case *gen.CostCenterPlanComparisonPage:
		for _, r := range page.Items {
			row := coComparisonLine(r.AccountNumber, r.AccountName, r.FiscalPeriod, r.Amount, r.CompareAmount, r.Difference, r.DifferencePercent, r.MissingIn)
			row.Center, row.CenterName, row.CenterPath = r.CostCenterCode, r.CostCenterName, coCenterPath(links, ui.CostCenterPath, r.CostCenterID)
			pg.Rows = append(pg.Rows, row)
		}
		totals, next = page.Totals, page.NextPageToken
	case *gen.ProfitCenterPlanComparisonPage:
		for _, r := range page.Items {
			row := coComparisonLine(r.AccountNumber, r.AccountName, r.FiscalPeriod, r.Amount, r.CompareAmount, r.Difference, r.DifferencePercent, r.MissingIn)
			row.Center, row.CenterName, row.CenterPath = r.ProfitCenterCode, r.ProfitCenterName, coCenterPath(links, ui.ProfitCenterPath, r.ProfitCenterID)
			pg.Rows = append(pg.Rows, row)
		}
		totals, next = page.Totals, page.NextPageToken
	case *gen.AccountPlanComparisonPage:
		for _, r := range page.Items {
			pg.Rows = append(pg.Rows, coComparisonLine(r.AccountNumber, r.AccountName, r.FiscalPeriod, r.Amount, r.CompareAmount, r.Difference,
				r.DifferencePercent, r.MissingIn))
		}
		totals, next = page.Totals, page.NextPageToken
	default:
		return gen.OptString{}, false
	}
	pg.Read = true
	if t, ok := totals.Get(); ok {
		pg.Totals = coComparisonTotals(t)
	}
	return next, true
}

// coComparisonTotals are the comparison's totals as the page shows them.
func coComparisonTotals(t gen.PlanComparisonTotals) *ui.CoReportComparisonTotals {
	out := &ui.CoReportComparisonTotals{Amount: moneyOf(t.Amount), Compare: moneyOf(t.CompareAmount), Difference: moneyOf(t.Difference)}
	for _, a := range t.Accounts {
		out.Accounts = append(out.Accounts, ui.CoReportComparisonAccount{Account: a.AccountNumber, AccountName: a.AccountName, Amount: moneyOf(a.Amount),
			Compare: moneyOf(a.CompareAmount), Difference: moneyOf(a.Difference)})
	}
	return out
}
