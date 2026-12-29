package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The margin by levels per profitability segment and per node of a profit
// center hierarchy (batch 142's screens, lane scr142; V164; ADR-0075 As
// built V164, ADR-0085): getSegmentMarginLevelReport beside the
// profitability report, getHierarchyMarginLevelReport beside the margin
// report. Both take the company, the year and the periods as the other
// controlling reports do (coReportRun); the segments' page also a
// customer, the nodes' page a profit center hierarchy (the first by code
// until chosen) and a node, which a row's link names. Every figure is the
// API's: the pages add up nothing.

// coLevelsRoutes routes the two layouts; routes.go's screenRoutes calls
// it.
func (s *Server) coLevelsRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.SegmentLevelsPath, s.signedIn(s.coSegmentLevels))
	route("GET "+ui.NodeLevelsPath, s.signedIn(s.coNodeLevels))
}

// coLevelsScreens are the operations of the two layouts' pages.
var coLevelsScreens = map[string][]Operation{
	"GET " + ui.SegmentLevelsPath: {opMe, opCompanies, opToday, opSupplier,
		{ID: "getSegmentMarginLevelReport", HiddenBy: permCoReportProfitability}, opPickList},
	"GET " + ui.NodeLevelsPath: {opMe, opCompanies, opToday, opCoReportHierarchies,
		{ID: "getHierarchyMarginLevelReport", HiddenBy: permCoReportMargin}, opPickList},
}

// coSegmentLevels is the margin by levels per profitability segment: the
// company's (the first until chosen) in its year (the company's today's
// until chosen), of every customer or the one typed.
func (s *Server) coSegmentLevels(w http.ResponseWriter, r *http.Request, p *person) {
	pg := ui.CoLevelsPage{}
	into := func(res any, m me, _ coQuery) (gen.OptString, bool) {
		if report, read := res.(*gen.SegmentMarginLevelReport); read {
			pg.Levels = coSegmentLevelsOf(*report, m)
			return report.NextPageToken, true
		}
		return gen.OptString{}, false
	}
	run := coRun{spec: coSpec{path: ui.SegmentLevelsPath, customers: true, today: true}, op: "getSegmentMarginLevelReport",
		refused: i18n.CoLevelsRefused, read: s.segmentLevelsRead}
	if m, status, ok := s.coReportRun(w, r, p, run, &pg.Filters, &pg.State, &pg.More, into); ok {
		s.render(w, r, status, ui.CoSegmentLevels(s.page(i18n.CoLevelsSegmentsTitle, ui.ProfitabilityPath, p, m), pg))
	}
}

// segmentLevelsRead reads a page of the segments' report.
func (s *Server) segmentLevelsRead(ctx context.Context, cq coQuery, token gen.OptString) (any, error) {
	return s.API.GetSegmentMarginLevelReport(ctx, gen.GetSegmentMarginLevelReportParams{LegalEntityID: cq.company, FiscalYear: cq.year,
		FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to, CustomerID: cq.customer, PageSize: gen.NewOptInt32(coReportPageSize), PageToken: token})
}

// coLevelLines are the report's lines as the columns name them, and the
// selection's row.
func coLevelLines(lines []gen.MarginLevelLine, notGrouped, result gen.Money) ([]ui.CoLevelLine, ui.CoLevelRow) {
	out := make([]ui.CoLevelLine, 0, len(lines))
	totals := ui.CoLevelRow{NotGrouped: moneyOf(notGrouped), Result: moneyOf(result)}
	for _, l := range lines {
		out = append(out, ui.CoLevelLine{Code: l.Code, Name: l.Name, Level: l.Kind == "level"})
		totals.Amounts = append(totals.Amounts, moneyOf(l.Amount))
	}
	return out, totals
}

// coLevelAmounts are a row's amounts in the order of the report's lines,
// by their codes; a line the row does not name (the API names every one)
// is the empty amount, shown as the dash rather than a figure the API
// did not give.
func coLevelAmounts(lines []ui.CoLevelLine, amounts []gen.MarginLevelAmount) []ui.Money {
	by := make(map[string]gen.Money, len(amounts))
	for _, a := range amounts {
		by[a.Code] = a.Amount
	}
	out := make([]ui.Money, 0, len(lines))
	for _, l := range lines {
		var shown ui.Money
		if a, ok := by[l.Code]; ok {
			shown = moneyOf(a)
		}
		out = append(out, shown)
	}
	return out
}

// coSegmentLevelsOf is the segments' report as the page shows it, each
// customer linked to its page when the person may read customers.
func coSegmentLevelsOf(rep gen.SegmentMarginLevelReport, m me) *ui.CoLevels {
	out := &ui.CoLevels{Currency: rep.Currency, Named: rep.LevelsNamed}
	out.Lines, out.Totals = coLevelLines(rep.Lines, rep.NotGrouped, rep.PeriodResult)
	links := m.may(permReadSuppliers)
	for _, r := range rep.Items {
		row := ui.CoLevelRow{Code: r.CustomerNumber.Or(""), Name: r.CustomerName.Or(""), Unassigned: r.Unassigned,
			Amounts: coLevelAmounts(out.Lines, r.Lines), NotGrouped: moneyOf(r.NotGrouped), Result: moneyOf(r.PeriodResult)}
		var detail []string
		for _, d := range []string{r.ItemKey.Or(""), r.Region.Or(""), r.SalesOrganizationCode.Or(""), r.ProductGroup.Or("")} {
			if d != "" {
				detail = append(detail, d)
			}
		}
		row.Detail = strings.Join(detail, " · ")
		if id, ok := r.CustomerID.Get(); ok && links {
			row.Path = ui.CustomerPath(id.String())
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

// coNodeLevels is the margin by levels per node of a profit center
// hierarchy: the company's in its year, of the hierarchy chosen (the
// first by code until chosen) from the node a row's link names (its root
// until one does).
func (s *Server) coNodeLevels(w http.ResponseWriter, r *http.Request, p *person) {
	q := r.URL.Query()
	pg := ui.CoLevelsPage{}
	hierarchy, node, valid, skipped := uuid.Nil, gen.OptUUID{}, true, false
	run := coRun{spec: coSpec{path: ui.NodeLevelsPath, today: true}, op: "getHierarchyMarginLevelReport", refused: i18n.CoLevelsRefused,
		read: func(ctx context.Context, cq coQuery, token gen.OptString) (any, error) {
			pg.Hierarchies = s.coLevelHierarchies(ctx, q.Get(ui.FieldCoHierarchy))
			hierarchy, node, valid = coLevelsChosen(q, pg.Hierarchies)
			if !valid || hierarchy == uuid.Nil {
				skipped = true
				return nil, nil
			}
			return s.API.GetHierarchyMarginLevelReport(ctx, gen.GetHierarchyMarginLevelReportParams{LegalEntityID: cq.company, FiscalYear: cq.year,
				FiscalPeriodFrom: cq.from, FiscalPeriodTo: cq.to, HierarchyID: hierarchy, HierarchyNodeID: node,
				PageSize: gen.NewOptInt32(coReportPageSize), PageToken: token})
		}}
	m, status, ok := s.coReportRun(w, r, p, run, &pg.Filters, &pg.State, &pg.More, func(res any, m me, cq coQuery) (gen.OptString, bool) {
		report, read := res.(*gen.HierarchyMarginLevelReport)
		if !read {
			// No hierarchy to ask of, or an address naming one that is
			// none: said by the page, nothing asked. An answer that is
			// none because the API failed is its refusal, not this.
			return gen.OptString{}, skipped
		}
		pg.Levels = coNodeLevelsOf(*report, coReportKept(q, pg.Filters.Keep))
		return report.NextPageToken, true
	})
	if !ok {
		return
	}
	if !valid {
		pg.State.Invalid, status = true, http.StatusBadRequest
	}
	s.render(w, r, status, ui.CoNodeLevels(s.page(i18n.CoLevelsNodesTitle, ui.MarginReportPath, p, m), pg))
}

// coLevelHierarchies are the tenant's profit center hierarchies by code
// as the filter's choices, the one chosen marked; an empty list when there are none or they could not be read. It is
// asked of whoever opens the page (the read's closure has no person),
// and its refusal is what a person without permReadCenters sees.
func (s *Server) coLevelHierarchies(ctx context.Context, chosen string) []ui.Option {
	res, err := s.API.ListHierarchies(ctx, gen.ListHierarchiesParams{Kind: gen.NewOptString("profit_center"),
		PageSize: gen.NewOptInt32(coReportLookupSize), OrderBy: gen.NewOptString("code")})
	out := []ui.Option{}
	page, ok := res.(*gen.HierarchyPage)
	if !ok {
		// A person who may not read centers is refused them: the page says
		// there is no hierarchy to show (as it does when the read fails,
		// logged).
		s.lookupUnread(ctx, "listHierarchies", res, err)
		return out
	}
	for _, h := range page.Items {
		out = append(out, ui.Option{Value: h.ID.String(), Text: h.Code + " " + h.Name, Selected: h.ID.String() == chosen})
	}
	return out
}

// coLevelsChosen is the hierarchy the address names (the first offered
// until one is) and the node it names, if any; valid is false when
// either is no id.
func coLevelsChosen(q url.Values, offered []ui.Option) (uuid.UUID, gen.OptUUID, bool) {
	chosen := q.Get(ui.FieldCoHierarchy)
	if chosen == "" && len(offered) > 0 {
		chosen = offered[0].Value
		offered[0].Selected = true
	}
	node, nodeValid := idParam(q.Get(ui.FieldCoLevelsNode))
	if chosen == "" {
		return uuid.Nil, node, nodeValid
	}
	hierarchy, err := uuid.Parse(chosen)
	return hierarchy, node, err == nil && nodeValid
}

// coNodeLevelsOf is the nodes' report as the page shows it: each node
// linked to the report from it, what the node asked for does not hold of
// the company's figures last.
func coNodeLevelsOf(rep gen.HierarchyMarginLevelReport, q url.Values) *ui.CoLevels {
	out := &ui.CoLevels{Currency: rep.Currency, Named: rep.LevelsNamed, Hierarchy: rep.HierarchyCode + " " + rep.HierarchyName}
	out.Lines, out.Totals = coLevelLines(rep.Lines, rep.NotGrouped, rep.PeriodResult)
	q = without(without(q, ui.FieldPage), ui.FieldCoLevelsNode)
	q.Set(ui.FieldCoHierarchy, rep.HierarchyID.String())
	for _, r := range rep.Items {
		path := ""
		if r.HierarchyNodeID != rep.HierarchyNodeID {
			path = ui.CoReportFor(ui.NodeLevelsPath, with(q, ui.FieldCoLevelsNode, r.HierarchyNodeID.String()))
		}
		out.Rows = append(out.Rows, ui.CoLevelRow{Code: r.Code, Name: r.Name, Path: path, Indent: r.Level,
			Amounts: coLevelAmounts(out.Lines, r.Lines), NotGrouped: moneyOf(r.NotGrouped), Result: moneyOf(r.PeriodResult)})
	}
	o := rep.OutsideNode
	out.Outside = &ui.CoLevelRow{Amounts: coLevelAmounts(out.Lines, o.Lines), NotGrouped: moneyOf(o.NotGrouped),
		Result: moneyOf(o.PeriodResult)}
	return out
}
