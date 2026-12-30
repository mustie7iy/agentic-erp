package web

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Explore: an analytics query over the model's metrics and dimensions
// (table and chart), the documents behind a row, a forecast, and process
// maps with their event log (batch 122, lane explore; ADR-0044, ADR-0077
// §7, ADR-0080, ADR-0085). Amounts are never summed across currencies
// (PO 2026-11-13): every figure is the API's, in its own currency, and
// the API refuses a query that would add two currencies together.
// spend.go's query helpers (spendAnswer, spendCells, spendCut) and the
// metric watchers' choices (metricChoices) are called, never copied.
// This file is the lane's routes, inventory and what its pages share;
// explore_query.go is the explorer, explore_drill.go the documents
// behind a row, explore_forecast.go the forecast and explore_process.go
// the process maps and their event log. routes.go and operations.go
// already call both and need no further change.
//
// Every read here changes nothing, and none is x-agent: false. The query,
// the drill-through and the forecast are POSTs used as reads: each is sent
// with a new Idempotency-Key, since a replayed answer would not be the
// figures as they are now.

// permExploreProcess is getProcessMap's and getProcessEventLog's
// x-permission, which the process maps' row is shown by.
const permExploreProcess = "processmining.log.read"

// The most rows the explorer asks for, and the documents a page of the
// drill-through holds.
const (
	exploreRows     = ui.ExploreMostRows
	explorePageSize = 25
)

// exploreProcess is the only process the API maps so far.
const exploreProcess = "purchase_to_pay"

// The lane's reads besides the person, the model and the companies.
var (
	opExploreDrill    = Operation{ID: "drillAnalyticsQuery", HiddenBy: permSpendAnalytics}
	opExploreForecast = Operation{ID: "runAnalyticsForecast", HiddenBy: permSpendAnalytics}
	opExploreMap      = Operation{ID: "getProcessMap", HiddenBy: permExploreProcess}
	opExploreLog      = Operation{ID: "getProcessEventLog", HiddenBy: permExploreProcess, Export: true}
)

// exploreRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) exploreRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ExplorePath, s.signedIn(s.explore))
	route("GET "+ui.ExploreDocumentsPath, s.signedIn(s.exploreDocuments))
	route("GET "+ui.ExploreForecastPath, s.signedIn(s.exploreForecast))
	route("GET "+ui.ProcessMapsPath, s.signedIn(s.exploreProcessMap))
	route("GET "+ui.ProcessEventLogPath, s.signedIn(s.exploreEventLog))
}

// exploreScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var exploreScreens = map[string][]Operation{
	"GET " + ui.ExplorePath:          {opMe, opMetricModel, opCompanies, opSpendQuery, opPickList},
	"GET " + ui.ExploreDocumentsPath: {opMe, opExploreDrill},
	"GET " + ui.ExploreForecastPath:  {opMe, opMetricModel, opCompanies, opExploreForecast, opPickList},
	"GET " + ui.ProcessMapsPath:      {opMe, opCompanies, opToday, opExploreMap},
	"GET " + ui.ProcessEventLogPath:  {opMe, opExploreLog},
}

// exploreChoices are what the explorer's and the forecast's forms offer:
// the model's metrics and dimensions and the companies by code, as the
// metric watchers' form reads them, with the companies read, by id.
func (s *Server) exploreChoices(ctx context.Context, m me) (ui.ExploreChoices, map[uuid.UUID]gen.LegalEntity) {
	var f ui.MetricWatcherForm
	entities := s.metricChoices(ctx, m, &f)
	return ui.ExploreChoices{Metrics: f.Metrics, Dimensions: f.Dimensions, Companies: f.Companies, MetricList: f.MetricList}, entities
}

// exploreYears are the fiscal years the explorer's year is chosen from
// (fiscalYears): those of the company the query names by its code, else
// of every company offered, each year once.
func (s *Server) exploreYears(ctx context.Context, m me, entities map[uuid.UUID]gen.LegalEntity, code string) ui.Lookup {
	var every []ui.Option
	for id, e := range entities {
		if e.Code == code {
			return s.fiscalYears(ctx, m, id.String(), nil)
		}
		if code == "" {
			every = append(every, ui.Option{Value: id.String()})
		}
	}
	return s.fiscalYears(ctx, m, "", every)
}

// exploreAsk is the explorer's query as its address asks it: the metric,
// the dimensions in order (blanks and repeats left out, at most
// ui.ExploreDimensions), the company by its code, the fiscal year and
// the largest first.
type exploreAsk struct {
	metric, company, year string
	dims                  []string
	desc                  bool
}

// exploreAskOf reads the query from the address; bad is the fiscal
// year's error, if it is no year.
func exploreAskOf(q url.Values) (a exploreAsk, bad i18n.Key) {
	a = exploreAsk{metric: strings.TrimSpace(q.Get(ui.FieldExploreMetric)), company: strings.TrimSpace(q.Get(ui.FieldExploreCompany)),
		year: strings.TrimSpace(q.Get(ui.FieldYear)), desc: q.Get(ui.FieldExploreDesc) == "true", dims: []string{}}
	for _, d := range q[ui.FieldExploreDimension] {
		if d = strings.TrimSpace(d); d != "" && !slices.Contains(a.dims, d) && len(a.dims) < ui.ExploreDimensions {
			a.dims = append(a.dims, d)
		}
	}
	if a.year != "" {
		_, _, bad = yearOf(a.year)
	}
	return a, bad
}

// query is the API's query: the metric by the dimensions, narrowed to the
// company and the fiscal year when they are given, the largest first when
// asked.
func (a exploreAsk) query() gen.AnalyticsQuery {
	q := gen.AnalyticsQuery{Measures: []string{a.metric}, By: slices.Clone(a.dims)}
	if a.company != "" {
		q.Companies = []string{a.company}
	}
	if a.year != "" {
		q.Where = []gen.AnalyticsFilter{{Dim: dimFiscalYear, Op: "in", Values: []string{a.year}}}
	}
	if a.desc {
		q.OrderBy, q.Desc = gen.NewOptString(a.metric), gen.NewOptBool(true)
	}
	return q
}

// values are the query as the explorer's address holds it.
func (a exploreAsk) values() url.Values {
	v := url.Values{ui.FieldExploreMetric: {a.metric}, ui.FieldExploreCompany: {a.company}, ui.FieldYear: {a.year}}
	if len(a.dims) > 0 {
		v[ui.FieldExploreDimension] = slices.Clone(a.dims)
	}
	if a.desc {
		v.Set(ui.FieldExploreDesc, "true")
	}
	return v
}

// report is the query as the saved reports' form reads it: the metric,
// the dimensions and the order, which are all the fields it takes from
// the explorer (its company is the schedule's, ADR-0076).
func (a exploreAsk) report() url.Values {
	v := url.Values{ui.FieldExploreMetric: {a.metric}}
	if len(a.dims) > 0 {
		v[ui.FieldExploreDimension] = slices.Clone(a.dims)
	}
	if a.desc {
		v.Set(ui.FieldExploreOrderBy, a.metric)
		v.Set(ui.FieldExploreDesc, "true")
	}
	return v
}

// exploreRefused is the API's refusal of a read as the page says it, with
// its status, the screen's catalog looked up first: too many queries at
// once (503 analytics.busy) is said too, since trying again helps. show
// is false when an answer was written instead (apiFailed).
func (s *Server) exploreRefused(w http.ResponseWriter, r *http.Request, p *person, m me, operation string, res any, err error,
	catalog map[string]i18n.Key, title i18n.Key) (refused *ui.Refusal, status int, show bool) {
	if prob, isProblem := problemOf(res); err == nil && isProblem && prob.Code == codeAnalyticBusy {
		return explainIn(catalog, title, prob, m), http.StatusServiceUnavailable, true
	}
	prob, show := s.refusal(w, r, p, operation, res, err)
	if !show {
		return nil, 0, false
	}
	return explainIn(catalog, title, prob, m), int(prob.Status), true
}

// exploreRetitled is a refusal spendAnswer explained in the spend's words,
// said again in the screen's: its title, and its code's message in the
// screen's catalog, else in the shared one.
func exploreRetitled(r *ui.Refusal, catalog map[string]i18n.Key, title i18n.Key) *ui.Refusal {
	r.Title, r.Message = title, cmp.Or(catalog[r.Code], i18n.Problems[r.Code])
	return r
}

// exploreLineage is what an answer says of itself, its metrics by the
// labels of its columns.
func exploreLineage(res *gen.AnalyticsResult) ui.SpendLineage {
	l := ui.SpendLineage{Source: labelOf(ui.SpendSources, res.Source), AsOf: res.AsOf, DataThrough: res.DataThrough}
	labels := map[string]string{}
	for _, c := range res.Columns {
		labels[c.Name] = c.Label
	}
	for _, d := range res.Definitions {
		l.Definitions = append(l.Definitions, ui.SpendDefinition{Label: cmp.Or(labels[d.Name], d.Name), Description: d.Description})
	}
	return l
}
