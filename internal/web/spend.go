package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Purchasing's analysis: the spend by supplier and month, under and off contract, and the suppliers' delivery performance (batch 118, lane spend; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory and the spend's dashboard;
// spend_delivery.go holds the delivery performance. Every figure is the
// API's (ADR-0044 As built T91b): the workspace adds no amounts up,
// converts none and never puts two currencies into one figure, so each
// query is broken down by currency.

// The permissions the lane's reads are hidden by, each the x-permission
// of its operation. Named after the lane: another lane may declare the
// same permission under its own name, and integration makes them one.
const (
	permSpendAnalytics = "analytics.query.run"
	permSpendMaterials = "materials.material.read"
)

// The most rows the dashboard asks for: the suppliers with the most
// spend, and the fiscal months (five years of one currency).
const (
	spendVendorRows = 25
	spendMonthRows  = 60
)

// The metrics and dimensions of the semantic model the dashboard names
// (internal/analytics/semantic.yaml).
const (
	metricSpend      = "spend"
	metricUnder      = "spend_under_contract"
	metricOff        = "spend_off_contract"
	dimCurrency      = "currency"
	dimVendor        = "vendor"
	dimVendorName    = "vendor_name"
	dimFiscalYear    = "fiscal_year"
	dimFiscalMonth   = "fiscal_month"
	codeAnalyticBusy = "analytics.busy"
)

// opSpendQuery is a query of the analytics: a POST that changes nothing,
// which a page lists as any other read, once per query it runs.
var opSpendQuery = Operation{ID: "runAnalyticsQuery", HiddenBy: permSpendAnalytics}

// spendRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) spendRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.SpendPath, s.signedIn(s.spend))
	route("GET "+ui.DeliveryPerformancePath, s.signedIn(s.deliveryPerformance))
}

// spendScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. The dashboard
// makes five calls: three queries besides the person and the companies.
// The delivery performance makes at most five: the plant's materials are
// listed once to suggest them, and once more by the number typed when
// that first page does not hold it.
var spendScreens = map[string][]Operation{
	"GET " + ui.SpendPath: {opMe, opCompanies, opSpendQuery, opSpendQuery, opSpendQuery},
	"GET " + ui.DeliveryPerformancePath: {opMe, {ID: "listOrgUnits", HiddenBy: permReadCompanies}, {ID: "listMaterials", HiddenBy: permSpendMaterials},
		{ID: "listMaterials", HiddenBy: permSpendMaterials}, {ID: "getSupplierDeliveryPerformance", HiddenBy: permReadOrders}},
}

// spendScope is the dashboard's company filter: its choices, and the
// code of the company the address names, which is what a query is
// narrowed by (none: every company the person may read). ok is false
// when the address names a company that is none of those listed.
func spendScope(entities map[uuid.UUID]gen.LegalEntity, asked string) (options []ui.Option, codes []string, ok bool) {
	if entities != nil {
		names := make(map[uuid.UUID]string, len(entities))
		for id, e := range entities {
			names[id] = e.Name
		}
		options = companyOptions(names, asked)
	}
	if asked == "" {
		return options, nil, true
	}
	id, err := uuid.Parse(asked)
	e, listed := entities[id]
	if err != nil || !listed {
		return options, nil, false
	}
	return options, []string{e.Code}, true
}

// spendQueries are the dashboard's three queries, each by currency: the
// totals, the suppliers with the most spend first, and the fiscal months
// in their order; all narrowed to the companies and the fiscal year, when
// one is given.
func spendQueries(companies []string, year string) (totals, vendors, months gen.AnalyticsQuery) {
	query := func(measures, by []string) gen.AnalyticsQuery {
		q := gen.AnalyticsQuery{Measures: measures, By: by, Companies: companies}
		if year != "" {
			q.Where = []gen.AnalyticsFilter{{Dim: dimFiscalYear, Op: "in", Values: []string{year}}}
		}
		return q
	}
	parts := []string{metricSpend, metricUnder, metricOff}
	totals = query(parts, []string{dimCurrency})
	vendors = query(parts, []string{dimVendor, dimVendorName, dimCurrency})
	vendors.OrderBy, vendors.Desc, vendors.Limit = gen.NewOptString(metricSpend), gen.NewOptBool(true), gen.NewOptInt(spendVendorRows)
	months = query([]string{metricSpend, metricUnder}, []string{dimCurrency, dimFiscalYear, dimFiscalMonth})
	months.Limit = gen.NewOptInt(spendMonthRows)
	return totals, vendors, months
}

// spendAnswer is one query's answer. ok is false when there is none:
// then refused is why, as the page says it with its status, or nil when
// the answer was written instead (apiFailed). Too many queries at once
// (503 analytics.busy) is said on the page, since trying again helps.
func (s *Server) spendAnswer(w http.ResponseWriter, r *http.Request, p *person, m me, q gen.AnalyticsQuery) (res *gen.AnalyticsResult, refused *ui.Refusal, status int, ok bool) {
	// The key is new for each call: a query changes nothing, and an answer
	// replayed from an earlier page would not be the figures as they are.
	answer, err := s.API.RunAnalyticsQuery(r.Context(), &q, gen.RunAnalyticsQueryParams{IdempotencyKey: uuid.NewString()})
	if result, isResult := answer.(*gen.AnalyticsResultHeaders); isResult {
		return &result.Response, nil, http.StatusOK, true
	}
	if prob, isProblem := problemOf(answer); err == nil && isProblem && prob.Code == codeAnalyticBusy {
		return nil, explainIn(i18n.SpendProblems, i18n.SpendRefusedTitle, prob, m), http.StatusServiceUnavailable, false
	}
	prob, show := s.refusal(w, r, p, "runAnalyticsQuery", answer, err)
	if !show {
		return nil, nil, 0, false
	}
	return nil, explainIn(i18n.SpendProblems, i18n.SpendRefusedTitle, prob, m), int(prob.Status), false
}

// spend is the spend's dashboard (runAnalyticsQuery, three times): the
// first query the API refuses is the page's refusal, and no later one is
// run.
func (s *Server) spend(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	sp := ui.SpendPage{Filters: ui.SpendFilters{Year: strings.TrimSpace(q.Get(ui.FieldYear))}}
	var companies []string
	var valid bool
	sp.Filters.Companies, companies, valid = spendScope(s.entities(ctx, m), q.Get(ui.FieldCompany))
	if sp.Filters.Year != "" {
		_, _, sp.Filters.YearError = yearOf(sp.Filters.Year)
	}
	var status int
	switch {
	case !valid:
		sp.Invalid, status = true, http.StatusBadRequest
	case sp.Filters.YearError != "":
		status = http.StatusUnprocessableEntity
	default:
		var written bool
		if sp.Figures, sp.Refusal, status, written = s.spendFigures(w, r, p, m, companies, sp.Filters.Year); written {
			return
		}
	}
	s.render(w, r, status, ui.Spend(s.page(i18n.SpendTitle, ui.SpendPath, p, m), sp))
}

// spendFigures runs the three queries in turn. written is true when an
// answer was written instead of the page (apiFailed).
func (s *Server) spendFigures(w http.ResponseWriter, r *http.Request, p *person, m me, companies []string, year string) (figures *ui.SpendFigures,
	refused *ui.Refusal, status int, written bool) {
	totals, vendors, months := spendQueries(companies, year)
	var answers [3]*gen.AnalyticsResult
	for i, q := range []gen.AnalyticsQuery{totals, vendors, months} {
		var ok bool
		if answers[i], refused, status, ok = s.spendAnswer(w, r, p, m, q); !ok {
			return nil, refused, status, refused == nil
		}
	}
	return spendFiguresOf(m, answers[0], answers[1], answers[2]), nil, http.StatusOK, false
}

// spendCells are an answer's rows, each cell under its column's name, so
// a figure is read by the name the query gave it and never by position.
func spendCells(res *gen.AnalyticsResult) []map[string]gen.AnalyticsCell {
	out := make([]map[string]gen.AnalyticsCell, 0, len(res.Rows))
	for _, row := range res.Rows {
		cells := make(map[string]gen.AnalyticsCell, len(row))
		for i, c := range res.Columns {
			if i < len(row) {
				cells[c.Name] = row[i]
			}
		}
		out = append(out, cells)
	}
	return out
}

// spendMoney is a row's amount of a metric in the row's currency, as the
// API wrote it; nil when it gave none (a figure it could not compute, or
// a column the answer does not hold).
func spendMoney(row map[string]gen.AnalyticsCell, metric string) *ui.Money {
	cell, held := row[metric]
	amount, ok := cell.Value.Get()
	if !held || !ok {
		return nil
	}
	return &ui.Money{Amount: amount, Currency: row[dimCurrency].Value.Or("")}
}

// spendCut is the limit when the answer holds that many rows, so there
// may be more; else 0.
func spendCut(res *gen.AnalyticsResult, limit int) int {
	if len(res.Rows) < limit {
		return 0
	}
	return limit
}

// spendFiguresOf are the three answers as the page shows them. The
// lineage is the totals': the three are read one after the other from
// the same data. A supplier's name leads to the suppliers' list narrowed
// to its number for a person who may read suppliers.
func spendFiguresOf(m me, totals, vendors, months *gen.AnalyticsResult) *ui.SpendFigures {
	f := &ui.SpendFigures{Lineage: ui.SpendLineage{Source: labelOf(ui.SpendSources, totals.Source), AsOf: totals.AsOf, DataThrough: totals.DataThrough},
		VendorsCut: spendCut(vendors, spendVendorRows), MonthsCut: spendCut(months, spendMonthRows)}
	labels := map[string]string{}
	for _, c := range totals.Columns {
		labels[c.Name] = c.Label
	}
	for _, d := range totals.Definitions {
		f.Lineage.Definitions = append(f.Lineage.Definitions, ui.SpendDefinition{Label: labels[d.Name], Description: d.Description})
	}
	for _, row := range spendCells(totals) {
		f.Totals = append(f.Totals, ui.SpendTotal{Currency: row[dimCurrency].Value.Or(""), Spend: spendMoney(row, metricSpend),
			Under: spendMoney(row, metricUnder), Of: spendMoney(row, metricOff)})
	}
	for _, row := range spendCells(vendors) {
		v := ui.SpendVendor{Number: row[dimVendor].Value.Or(""), Name: row[dimVendorName].Value.Or(""), Currency: row[dimCurrency].Value.Or(""),
			Spend: spendMoney(row, metricSpend), Under: spendMoney(row, metricUnder), Of: spendMoney(row, metricOff)}
		if m.may(permReadSuppliers) && v.Number != "" {
			v.Path = ui.SuppliersListPath(url.Values{ui.FieldSupplierNumber: {v.Number}})
		}
		f.Vendors = append(f.Vendors, v)
	}
	for _, row := range spendCells(months) {
		f.Months = append(f.Months, ui.SpendMonth{Year: row[dimFiscalYear].Value.Or(""), Month: row[dimFiscalMonth].Value.Or(""),
			Currency: row[dimCurrency].Value.Or(""), Spend: spendMoney(row, metricSpend), Under: spendMoney(row, metricUnder)})
	}
	return f
}
