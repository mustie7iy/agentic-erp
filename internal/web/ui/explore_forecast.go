package ui

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The forecast's periods and methods as the API names them, the first of
// each the form's default.
var (
	ExploreGrains = []EnumValue{{Value: "month", Label: i18n.ExploreGrainMonth}, {Value: "quarter", Label: i18n.ExploreGrainQuarter},
		{Value: "year", Label: i18n.ExploreGrainYear}}
	ExploreMethods = []EnumValue{{Value: "moving_average", Label: i18n.ExploreMethodMoving},
		{Value: "same_period_last_year", Label: i18n.ExploreMethodLastYear}}
)

// ExploreMethodLabels are the methods' labels by the API's names.
var ExploreMethodLabels = map[string]i18n.Key{"moving_average": i18n.ExploreMethodMoving, "same_period_last_year": i18n.ExploreMethodLastYear}

// ExploreForecastForm is the forecast as asked: what the form offers and
// what was typed, each setting's error, then the forecast or what stands
// in its place.
type ExploreForecastForm struct {
	Choices                        ExploreChoices
	Metric, Company, Grain, Method string
	Ahead, Window                  string
	AheadError, WindowError        i18n.Key
	Invalid                        bool
	Refusal                        *Refusal
	Hint                           i18n.Key
	Forecast                       *ExploreForecast
}

// ExploreForecast is the API's forecast (runAnalyticsForecast, ADR-0077
// §7): the metric's label, its currency for an amount, the method's
// label, the periods it used, the API's own words on what it is, the
// totals and every period of history and forecast as the API wrote
// them.
type ExploreForecast struct {
	Metric, Currency, Basis     string
	Method                      Label
	Used                        []string
	HistoryTotal, ForecastTotal Money
	History, Ahead              []ExploreForecastPoint
	Lineage                     SpendLineage
}

// ExploreForecastPoint is a period's figure; NoData marks a period of the
// history without data, which counts as zero.
type ExploreForecastPoint struct {
	Label  string
	Value  Money
	NoData bool
}

// ExploreForecastPage is the forecast's page: the form, the totals as
// tiles, history and forecast as one chart and as a table.
func ExploreForecastPage(s Shell, f ExploreForecastForm) templ.Component {
	return Screen(s, exploreForecastPage(f))
}

// exploreForecastPage fills the dashboard.
func exploreForecastPage(f ExploreForecastForm) ds.DashboardPage {
	p := ds.DashboardPage{Header: ds.PageHeader{Title: ds.M(i18n.ExploreForecastTitle), Sub: ds.M(i18n.ExploreForecastLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ExploreTitle), Href: ExplorePath}, {Label: ds.M(i18n.ExploreForecastTitle)}}},
		Notice: exploreNotice(exploreForecastBar(f), f.Invalid, f.Refusal, f.Hint)}
	if f.Forecast == nil {
		return p
	}
	fc := *f.Forecast
	p.Header.Facts = ds.Facts{Items: append([]ds.Fact{{Label: ds.M(i18n.ExploreMethod), Value: labelMsg(fc.Method)},
		{Label: ds.M(i18n.ExploreUsed), Value: ds.Raw(strings.Join(fc.Used, ", "))}}, exploreFacts(fc.Lineage)...)}
	p.Tiles = []ds.Stat{cashTile(ds.M(i18n.ExploreHistoryTotal), fc.HistoryTotal, ds.Raw(fc.Metric), 6),
		cashTile(ds.M(i18n.ExploreForecastTotal), fc.ForecastTotal, ds.Raw(fc.Metric), 6)}
	p.Cards = []templ.Component{exploreForecastChart(fc), ds.Card{Title: ds.M(i18n.ExploreForecastTable), Body: exploreForecastTable(fc),
		Foot: ds.Note{Body: ds.Data(fc.Basis), Muted: true}, Span: 12}}
	return p
}

// exploreForecastBar is the form, a plain GET form: the metric, the
// company, the period, how many periods ahead, the method and its window.
func exploreForecastBar(f ExploreForecastForm) ds.FilterBar {
	c := f.Choices
	return ds.FilterBar{Action: ExploreForecastPath, Clear: ExploreForecastPath, Fields: []ds.Field{
		metricListed(exploreChoice("forecast-metric", FieldExploreMetric, i18n.ExploreMetric, c.Metrics, f.Metric, i18n.ExploreChooseMetric), c.Metrics,
			c.MetricList, f.Metric, true),
		exploreChoice("forecast-company", FieldExploreCompany, i18n.ExploreCompany, c.Companies, f.Company, i18n.ExploreEveryCompany),
		exploreEnum("forecast-grain", FieldExploreGrain, i18n.ExploreGrain, ExploreGrains, f.Grain),
		reportField("forecast-ahead", FieldExploreAhead, i18n.ExploreAhead, i18n.ExploreAheadHint, f.Ahead, f.AheadError),
		exploreEnum("forecast-method", FieldExploreMethod, i18n.ExploreMethod, ExploreMethods, f.Method),
		reportField("forecast-window", FieldExploreWindow, i18n.ExploreWindow, i18n.ExploreWindowHint, f.Window, f.WindowError),
	}}
}

// exploreEnum is a choice of the API's values, the one asked marked.
func exploreEnum(id, name string, label i18n.Key, values []EnumValue, asked string) ds.Field {
	f := ds.Field{Kind: ds.SelectField, ID: id, Name: name, Label: ds.M(label)}
	for _, v := range values {
		f.Options = append(f.Options, ds.Option{Value: v.Value, Label: ds.M(v.Label), Selected: v.Value == asked})
	}
	return f
}

// exploreForecastPoints are the history's periods, then the forecast's,
// each as a point of the chart at its whole units, the exact figure in
// its tooltip and its table.
func exploreForecastPoints(fc ExploreForecast) []ds.SignedPoint {
	points := make([]ds.SignedPoint, 0, len(fc.History)+len(fc.Ahead))
	for _, pt := range append(append([]ExploreForecastPoint{}, fc.History...), fc.Ahead...) {
		points = append(points, ds.SignedPoint{Label: pt.Label, Value: wholeUnits(pt.Value.Amount), Exact: money(pt.Value)})
	}
	return points
}

// exploreForecastChart is history and forecast in one chart, in the
// metric's one currency: a line while no figure is below zero, else bars
// from the zero line (ds.Chart draws a negative figure as zero).
func exploreForecastChart(fc ExploreForecast) templ.Component {
	title := ds.M(i18n.ExploreChart, fc.Metric, fc.Currency)
	if fc.Currency == "" {
		title = ds.Raw(fc.Metric)
	}
	sub := ds.Msg{}
	if len(fc.Ahead) > 0 {
		sub = ds.M(i18n.ExploreForecastFrom, fc.Ahead[0].Label)
	}
	points := exploreForecastPoints(fc)
	line := ds.Chart{Kind: ds.LineChart, Title: title, Sub: sub, Category: ds.M(i18n.ExplorePeriod), Series: ds.Raw(fc.Metric), Span: 12}
	for _, pt := range points {
		if pt.Value < 0 {
			return ds.SignedChart{Title: title, Sub: sub, Category: ds.M(i18n.ExplorePeriod), Series: ds.Raw(fc.Metric), Points: points, Span: 12}
		}
		line.Points = append(line.Points, ds.Point{Label: pt.Label, Value: pt.Value, Exact: pt.Exact.Value + exploreUnit(pt.Exact.Currency)})
	}
	return line
}

// exploreUnit is a currency after an amount, or nothing for a count.
func exploreUnit(currency string) string {
	if currency == "" {
		return ""
	}
	return " " + currency
}

// exploreForecastTable is every period, the history's first, each said to
// be of the history or forecast.
func exploreForecastTable(fc ExploreForecast) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ExploreForecastTable), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ExplorePeriod, i18n.ExploreFigure, i18n.ExplorePart}, i18n.ExploreFigure)}
	for _, pt := range fc.History {
		var part templ.Component = ds.Tag{Label: ds.M(i18n.ExploreHistory), Tone: ds.Neutral}
		if pt.NoData {
			part = ds.Group(part, ds.Value(" "), ds.Tag{Label: ds.M(i18n.ExploreNoData), Tone: ds.Warning})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Raw(pt.Label), money(pt.Value), part}})
	}
	for _, pt := range fc.Ahead {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Raw(pt.Label), money(pt.Value), ds.Tag{Label: ds.M(i18n.ExploreAheadPart), Tone: ds.Info}}})
	}
	return t
}
