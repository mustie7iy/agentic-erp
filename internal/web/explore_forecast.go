package web

import (
	"cmp"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The forecast of a metric (runAnalyticsForecast as a read, ADR-0077 §7):
// an arithmetic projection of the metric's history by fiscal period,
// computed on request and stored nowhere. Its history is the metric as
// the query answers it for the person, and two currencies are never
// added into one history: the API refuses such a forecast, and the page
// says so. Its scenarios (ADR-0077 §8) are not offered here (January).

// The forecast's defaults: three periods ahead, the average of the last
// three.
const exploreDefaultPeriods = "3"

// exploreForecast is the forecast's page.
func (s *Server) exploreForecast(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	choices, _ := s.exploreChoices(r.Context(), m)
	f := ui.ExploreForecastForm{Choices: choices, Metric: strings.TrimSpace(q.Get(ui.FieldExploreMetric)),
		Company: strings.TrimSpace(q.Get(ui.FieldExploreCompany)), Grain: cmp.Or(q.Get(ui.FieldExploreGrain), ui.ExploreGrains[0].Value),
		Method: cmp.Or(q.Get(ui.FieldExploreMethod), ui.ExploreMethods[0].Value), Ahead: exploreTyped(q, ui.FieldExploreAhead),
		Window: exploreTyped(q, ui.FieldExploreWindow)}
	ahead := explorePeriods(f.Ahead, &f.AheadError)
	var window int32
	if f.Method == ui.ExploreMethods[0].Value {
		window = explorePeriods(f.Window, &f.WindowError)
	}
	status := http.StatusOK
	switch {
	case !offered(ui.ExploreGrains, f.Grain) || !offered(ui.ExploreMethods, f.Method):
		f.Invalid, status = true, http.StatusBadRequest
	case f.Metric == "":
		f.Hint = i18n.ExploreChooseForecast
	case f.AheadError != "" || f.WindowError != "":
		status = http.StatusUnprocessableEntity
	default:
		req := gen.AnalyticsForecastRequest{Metric: f.Metric, Grain: f.Grain, PeriodsAhead: ahead, Method: f.Method}
		if f.Company != "" {
			req.Companies = []string{f.Company}
		}
		if window > 0 {
			req.Window = gen.NewOptInt32(window)
		}
		var written bool
		if f.Forecast, f.Refusal, status, written = s.exploreForecastRead(w, r, p, m, req); written {
			return
		}
	}
	s.render(w, r, status, ui.ExploreForecastPage(s.page(i18n.ExploreForecastTitle, ui.ExplorePath, p, m), f))
}

// exploreTyped is a number of periods as the address holds it, the
// default when it holds none.
func exploreTyped(q url.Values, field string) string {
	if _, held := q[field]; !held {
		return exploreDefaultPeriods
	}
	return strings.TrimSpace(q.Get(field))
}

// explorePeriods is a number of periods typed, from 1 to 36 as the API
// takes it; else bad is set and it is 0.
func explorePeriods(typed string, bad *i18n.Key) int32 {
	n, err := strconv.ParseInt(typed, 10, 32)
	if err != nil || n < 1 || n > 36 {
		*bad = i18n.ExplorePeriodsInvalid
		return 0
	}
	return int32(n)
}

// exploreForecastRead asks for the forecast and gives it as the page
// shows it, or the API's refusal with its status. written is true when
// an answer was written instead (apiFailed). Its key is new on every
// read: a forecast changes nothing, and a replayed one would not be of
// the history as it is now.
func (s *Server) exploreForecastRead(w http.ResponseWriter, r *http.Request, p *person, m me, req gen.AnalyticsForecastRequest) (forecast *ui.ExploreForecast,
	refused *ui.Refusal, status int, written bool) {
	res, err := s.API.RunAnalyticsForecast(r.Context(), &req, gen.RunAnalyticsForecastParams{IdempotencyKey: uuid.NewString()})
	answer, ok := res.(*gen.AnalyticsForecastHeaders)
	if !ok {
		refused, status, show := s.exploreRefused(w, r, p, m, "runAnalyticsForecast", res, err, i18n.ExploreForecastProblems, i18n.ExploreForecastRefused)
		return nil, refused, status, !show
	}
	return exploreForecastOf(answer.Response), nil, http.StatusOK, false
}

// exploreForecastOf is the forecast as the page shows it, every figure in
// the metric's one currency as the API wrote it.
func exploreForecastOf(fc gen.AnalyticsForecast) *ui.ExploreForecast {
	cur := fc.Currency.Or("")
	out := &ui.ExploreForecast{Metric: fc.MetricLabel, Currency: cur, Basis: fc.Basis, Method: labelOf(ui.ExploreMethodLabels, fc.Method), Used: fc.Used,
		HistoryTotal: ui.Money{Amount: fc.HistoryTotal, Currency: cur}, ForecastTotal: ui.Money{Amount: fc.ForecastTotal, Currency: cur},
		Lineage: ui.SpendLineage{Source: labelOf(ui.SpendSources, fc.Source), AsOf: fc.AsOf, DataThrough: fc.DataThrough}}
	point := func(pt gen.AnalyticsForecastPoint) ui.ExploreForecastPoint {
		return ui.ExploreForecastPoint{Label: pt.Label, Value: ui.Money{Amount: pt.Value, Currency: pt.Currency.Or(cur)}, NoData: !pt.HasData.Or(true)}
	}
	for _, pt := range fc.History {
		out.History = append(out.History, point(pt))
	}
	for _, pt := range fc.Forecast {
		out.Ahead = append(out.Ahead, point(pt))
	}
	return out
}
