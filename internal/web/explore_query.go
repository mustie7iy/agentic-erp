package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The explorer (runAnalyticsQuery as a read, ADR-0044): a metric of the
// governed model broken down by up to three of its dimensions, for a
// company or every one the person may read and a fiscal year or every
// one. The page asks nothing of the API but the model and the companies
// until a metric is chosen.

// explore is the explorer's page.
func (s *Server) explore(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	a, bad := exploreAskOf(r.URL.Query())
	choices, entities := s.exploreChoices(r.Context(), m)
	e := ui.ExploreQuery{Choices: choices, Metric: a.metric, Dimensions: a.dims, Company: a.company, Year: a.year,
		Years: s.exploreYears(r.Context(), m, entities, a.company), YearError: bad, Desc: a.desc}
	status := http.StatusOK
	switch {
	case a.metric == "":
		// The forecast is a page of its own, with its own choice of metric:
		// offered before a query too (the crawl's orphan).
		e.Hint, e.Forecast = i18n.ExploreChoose, ui.ExploreForecastPath
	case bad != "":
		status = http.StatusUnprocessableEntity
	default:
		var written bool
		if e.Answer, e.Refusal, status, written = s.exploreAnswer(w, r, p, m, a); written {
			return
		}
		e.Forecast = ui.ExploreFor(ui.ExploreForecastPath, map[string][]string{ui.FieldExploreMetric: {a.metric}, ui.FieldExploreCompany: {a.company}})
		if e.Answer != nil && m.may(permWriteReports) {
			e.SaveAs = ui.NewSavedReportFor(a.report())
		}
	}
	s.render(w, r, status, ui.Explore(s.page(i18n.ExploreTitle, ui.ExplorePath, p, m), e))
}

// exploreAnswer runs the query (spendAnswer) and gives its answer as the
// page shows it, or the API's refusal in the explorer's words with its
// status. written is true when an answer was written instead (apiFailed).
func (s *Server) exploreAnswer(w http.ResponseWriter, r *http.Request, p *person, m me, a exploreAsk) (answer *ui.ExploreAnswer, refused *ui.Refusal,
	status int, written bool) {
	q := a.query()
	q.Limit = gen.NewOptInt(exploreRows)
	res, refused, status, ok := s.spendAnswer(w, r, p, m, q)
	if !ok {
		if refused == nil {
			return nil, nil, 0, true
		}
		return nil, exploreRetitled(refused, i18n.ExploreProblems, i18n.ExploreRefused), status, false
	}
	return exploreAnswerOf(a, res), nil, http.StatusOK, false
}

// exploreMeasure is the answer's column of the metric; the zero column
// when it holds none.
func exploreMeasure(res *gen.AnalyticsResult, metric string) gen.AnalyticsColumn {
	for _, c := range res.Columns {
		if c.Kind == "measure" && c.Name == metric {
			return c
		}
	}
	return gen.AnalyticsColumn{Name: metric, Label: metric}
}

// exploreDrillable is whether the documents behind the metric's rows are
// listed: a metric derived from others (a difference, a ratio) has none
// of its own, so the API would refuse it; the cash metrics' are refused
// with their reason when asked.
func exploreDrillable(res *gen.AnalyticsResult, metric string) bool {
	for _, d := range res.Definitions {
		if d.Name == metric && d.Derived.Set {
			return false
		}
	}
	return true
}

// exploreFigure is a row's figure as the API wrote it, in the row's
// currency for an amount, in its unit for a quantity, and alone for a
// count, a ratio or a number; nil where the API could not compute it.
func exploreFigure(cell gen.AnalyticsCell, column gen.AnalyticsColumn) *ui.Money {
	v, ok := cell.Value.Get()
	if !ok {
		return nil
	}
	switch column.Type.Or("") {
	case "money":
		return &ui.Money{Amount: v, Currency: cell.Currency.Or(column.Currency.Or(""))}
	case "quantity":
		return &ui.Money{Amount: v, Currency: cell.Unit.Or(column.Unit.Or(""))}
	}
	return &ui.Money{Amount: v}
}

// exploreAnswerOf is the answer as the page shows it: the dimensions'
// labels, each row's values and figure and, where the documents are
// listed, the way to them.
func exploreAnswerOf(a exploreAsk, res *gen.AnalyticsResult) *ui.ExploreAnswer {
	measure := exploreMeasure(res, a.metric)
	out := &ui.ExploreAnswer{Lineage: exploreLineage(res), Metric: measure.Label, Type: measure.Type.Or(""), Cut: spendCut(res, exploreRows)}
	if res.Truncated {
		out.Cut = exploreRows
	}
	labels := map[string]string{}
	for _, c := range res.Columns {
		labels[c.Name] = c.Label
	}
	for _, d := range a.dims {
		out.Columns = append(out.Columns, labels[d])
	}
	drill := exploreDrillable(res, a.metric)
	for _, cells := range spendCells(res) {
		row := ui.ExploreRow{Figure: exploreFigure(cells[a.metric], measure)}
		at := a.values()
		for _, d := range a.dims {
			v := cells[d].Value.Or("")
			row.Cells = append(row.Cells, v)
			at.Set(ui.FieldExploreRow+d, v)
		}
		if drill {
			row.Documents = ui.ExploreFor(ui.ExploreDocumentsPath, at)
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}
