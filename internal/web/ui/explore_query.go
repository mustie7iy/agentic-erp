package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ExploreQuery is the explorer as asked: what the form offers and what
// was chosen, then the answer or what stands in its place.
type ExploreQuery struct {
	Choices    ExploreChoices
	Metric     string
	Dimensions []string // the dimensions chosen, in order, at most ExploreDimensions
	Company    string   // a company's code; "": every company the person may read
	Year       string
	Years      Lookup // the fiscal years to choose from: the company's, or those of the companies offered
	YearError  i18n.Key
	Desc       bool
	Invalid    bool
	Refusal    *Refusal
	Hint       i18n.Key // what to choose before anything is asked
	Answer     *ExploreAnswer
	SaveAs     string // the new saved report holding the query; "" for a person who may not save one
	Forecast   string // the forecast of the metric, with the query's company
}

// ExploreAnswer is the API's answer: its lineage, the metric's label and
// type, the dimensions' labels, the rows in the API's order, and the
// rows asked for at most when it held that many or said it was cut (0
// otherwise).
type ExploreAnswer struct {
	Lineage SpendLineage
	Metric  string
	Type    string // money, count, ratio, quantity or number
	Columns []string
	Rows    []ExploreRow
	Cut     int
}

// ExploreRow is a row of the answer: its value of each dimension, its
// figure in its own currency or unit (nil where the API could not
// compute it) and the documents behind it ("" where they are not listed).
type ExploreRow struct {
	Cells     []string
	Figure    *Money
	Documents string
}

// exploreBars is the most rows a chart draws.
const exploreBars = 12

// ExploreMostRows is the most rows the explorer asks for: with a link to
// its documents each, more would take the page over its weight
// (TestExploreWeighs).
const ExploreMostRows = 50

// The measure types the explorer draws as bars: amounts and quantities
// by their whole units, counts as they are. A ratio and a plain number
// are not added across rows, and their whole units say nothing.
var exploreCharted = map[string]bool{"money": true, "count": true, "quantity": true}

// Explore is the explorer (runAnalyticsQuery, ADR-0044): a metric broken
// down by up to three dimensions, for a company or every one and a
// fiscal year or every one; its rows as a table with the documents
// behind each, its first rows as a chart per currency, and what the
// figures cover in the API's words.
func Explore(s Shell, e ExploreQuery) templ.Component { return Screen(s, explorePage(e)) }

// explorePage fills the dashboard.
func explorePage(e ExploreQuery) ds.DashboardPage {
	p := ds.DashboardPage{Header: ds.PageHeader{Title: ds.M(i18n.ExploreTitle), Sub: ds.M(i18n.ExploreLead), Actions: exploreActions(e)},
		Notice: exploreNotice(exploreBar(e), e.Invalid, e.Refusal, e.Hint)}
	if e.Answer == nil {
		return p
	}
	a := *e.Answer
	p.Header.Facts = ds.Facts{Items: exploreFacts(a.Lineage)}
	if exploreCharted[a.Type] {
		p.Cards = exploreCharts(a)
	}
	p.Cards = append(p.Cards, ds.Card{Title: ds.Raw(a.Metric), Body: exploreTable(a), Foot: exploreFoot(a), Span: 12},
		exploreCover(a.Lineage.Definitions))
	return p
}

// exploreActions are the ways on from an answer: the query saved as a
// report, and the metric forecast; before a query, the forecast of a
// metric to choose.
func exploreActions(e ExploreQuery) templ.Component {
	var buttons []templ.Component
	if e.SaveAs != "" {
		buttons = append(buttons, ds.Button{Label: ds.M(i18n.ExploreSaveAs), Icon: "save", Href: e.SaveAs})
	}
	if e.Forecast != "" {
		label := i18n.ExploreForecastLink
		if e.Metric == "" {
			label = i18n.ExploreForecastAny
		}
		buttons = append(buttons, ds.Button{Label: ds.M(label), Icon: "data-trending", Href: e.Forecast})
	}
	if len(buttons) == 0 {
		return nil
	}
	return ds.Group(buttons...)
}

// exploreBar is the query, a plain GET form: the metric, the three
// dimensions, the company, the fiscal year and the order.
func exploreBar(e ExploreQuery) ds.FilterBar {
	bar := ds.FilterBar{Action: ExplorePath, Clear: ExplorePath}
	c := e.Choices
	bar.Fields = append(bar.Fields, metricListed(exploreChoice("explore-metric", FieldExploreMetric, i18n.ExploreMetric, c.Metrics, e.Metric,
		i18n.ExploreChooseMetric), c.Metrics, c.MetricList, e.Metric, true))
	labels := [ExploreDimensions]i18n.Key{i18n.ExploreDimension, i18n.ExploreThenBy, i18n.ExploreAndBy}
	for i, label := range labels {
		chosen := ""
		if i < len(e.Dimensions) {
			chosen = e.Dimensions[i]
		}
		bar.Fields = append(bar.Fields, exploreChoice("explore-dimension-"+strconv.Itoa(i+1), FieldExploreDimension, label, c.Dimensions, chosen,
			i18n.ExploreNoDimension))
	}
	bar.Fields = append(bar.Fields,
		exploreChoice("explore-company", FieldExploreCompany, i18n.ExploreCompany, c.Companies, e.Company, i18n.ExploreEveryCompany),
		yearFilter(msgError(ds.Field{ID: "explore-year", Name: FieldYear, Label: ds.M(i18n.PeriodYear), Help: ds.M(i18n.ExploreYearHint), Value: e.Year,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, e.YearError), e.Years, i18n.ExploreEveryYear, ""),
		ds.Field{Kind: ds.CheckboxField, ID: "explore-desc", Name: FieldExploreDesc, Value: "true", Label: ds.M(i18n.ExploreDesc), Checked: e.Desc})
	return bar
}

// exploreRowLabel is a row as a chart names it: its value of each
// dimension (a blank one the dash), or the metric's label for a query
// broken down by none.
func exploreRowLabel(a ExploreAnswer, r ExploreRow) string {
	if len(r.Cells) == 0 {
		return a.Metric
	}
	parts := make([]string, 0, len(r.Cells))
	for _, v := range r.Cells {
		parts = append(parts, cmp.Or(v, "–"))
	}
	return strings.Join(parts, " · ")
}

// exploreCharts are a bar chart per currency or unit of the first rows,
// in the API's order (spendPoint): two currencies never share a chart,
// so no bar stands beside one in another currency.
func exploreCharts(a ExploreAnswer) []templ.Component {
	var series []spendSeries
	for _, r := range a.Rows {
		series = spendPoint(series, exploreRowLabel(a, r), r.Figure, exploreBars)
	}
	cards := make([]templ.Component, 0, len(series))
	for _, s := range series {
		title := ds.M(i18n.ExploreChart, a.Metric, s.currency)
		if s.currency == "" {
			title = ds.Raw(a.Metric)
		}
		cards = append(cards, ds.SignedChart{Title: title, Sub: ds.M(i18n.ExploreChartSub, exploreBars), Category: ds.M(i18n.ExploreRow),
			Series: ds.Raw(a.Metric), Points: s.points, Span: 12})
	}
	return cards
}

// exploreCell is a row's value of a dimension, which is data; a blank
// one is said so.
func exploreCell(v string) templ.Component {
	if v == "" {
		return ds.M(i18n.ExploreBlank)
	}
	return ds.Data(v)
}

// exploreTable is the rows in the API's order, each a link to the
// documents behind it when they are listed: a column per dimension,
// then the figure in its own currency or unit.
func exploreTable(a ExploreAnswer) ds.Table {
	t := ds.Table{Caption: ds.Raw(a.Metric), Density: "compact", Empty: ds.Empty{Icon: "data-pie", Title: ds.M(i18n.ExploreEmpty),
		Body: ds.M(i18n.ExploreEmptyBody)}}
	for _, c := range a.Columns {
		t.Columns = append(t.Columns, ds.Column{Label: ds.Raw(c)})
	}
	t.Columns = append(t.Columns, ds.Column{Label: ds.Raw(a.Metric), Numeric: true})
	for _, r := range a.Rows {
		cells := make([]templ.Component, 0, len(r.Cells)+1)
		for _, v := range r.Cells {
			cells = append(cells, exploreCell(v))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: append(cells, optionalMoney(r.Figure)), Href: r.Documents})
	}
	return t
}

// exploreFoot says under the table that it may not hold every row, and
// that a row leads to its documents when the rows do.
func exploreFoot(a ExploreAnswer) templ.Component {
	var notes []templ.Component
	if a.Cut > 0 {
		notes = append(notes, ds.Note{Body: ds.M(i18n.ExploreCut, a.Cut), Muted: true})
	}
	if slices.ContainsFunc(a.Rows, func(r ExploreRow) bool { return r.Documents != "" }) {
		notes = append(notes, ds.Note{Body: ds.M(i18n.ExploreRowLinks), Muted: true})
	}
	return ds.Group(notes...)
}
