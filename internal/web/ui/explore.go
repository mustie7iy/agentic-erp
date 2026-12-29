package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Explore and process maps (batch 122, lane explore; ADR-0044, ADR-0080,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with Explore. A query's rows are never summed across currencies
// (PO 2026-11-13): every amount is shown in its own currency as the API
// wrote it, and a chart holds one currency's amounts. This file holds
// the addresses and what the pages share; explore_query.go the explorer,
// explore_drill.go the documents behind a row, explore_forecast.go the
// forecast and explore_process.go the process maps.

// ExplorePath is the explorer of the analytics model (its documents and
// forecast pages are under it), ProcessMapsPath the process maps.
const (
	ExplorePath     = "/analytics"
	ProcessMapsPath = "/process-maps"
)

// ExploreDocumentsPath lists the documents behind a row of the
// explorer's answer, ExploreForecastPath forecasts a metric and
// ProcessEventLogPath downloads a process map's event log as CSV.
const (
	ExploreDocumentsPath = ExplorePath + "/documents"
	ExploreForecastPath  = ExplorePath + "/forecast"
	ProcessEventLogPath  = ProcessMapsPath + "/event-log" + CSVSuffix
)

// The explorer's fields: the metric, the dimensions it is broken down by
// (the field repeated, in order), the company by its code, and the
// largest first (order_by the metric, desc); the saved reports' form
// reads the same names (NewSavedReportFor). The forecast's besides: the
// period, how many periods ahead, the method and its window. A row of
// the answer is named in the documents' address by its value of each
// dimension, under FieldExploreRow and the dimension's name.
const (
	FieldExploreMetric    = "metric"
	FieldExploreDimension = "dimension"
	FieldExploreCompany   = "company"
	FieldExploreOrderBy   = "order_by"
	FieldExploreDesc      = "desc"
	FieldExploreGrain     = "grain"
	FieldExploreAhead     = "periods_ahead"
	FieldExploreMethod    = "method"
	FieldExploreWindow    = "window"
	FieldExploreRow       = "row."
)

// ExploreDimensions is how many dimensions the explorer breaks a metric
// down by at most.
const ExploreDimensions = 3

// ExploreFor is one of the lane's addresses with the query, "" values
// left out.
func ExploreFor(base string, q url.Values) string { return listPath(base, q) }

// ExploreChoices are what the explorer's and the forecast's forms offer,
// as metricChoices reads them: the model's metrics and dimensions and the
// companies by code; each nil when it could not be read, so the field is
// typed.
type ExploreChoices struct {
	Metrics, Dimensions, Companies []Option
	MetricList                     Lookup // the metrics' pick list, read when the model could not be (Metrics nil)
}

// exploreFacts are an answer's lineage as a page header's facts.
func exploreFacts(l SpendLineage) []ds.Fact {
	return []ds.Fact{{Label: ds.M(i18n.SpendSource), Value: labelMsg(l.Source)}, {Label: ds.M(i18n.SpendAsOf), Value: ds.DateTime(l.AsOf)},
		{Label: ds.M(i18n.SpendDataThrough), Value: code(l.DataThrough)}}
}

// exploreCover says what the figures cover: that no currency is
// converted or added to another, then each metric as the API defines it,
// which is data.
func exploreCover(definitions []SpendDefinition) templ.Component {
	t := ds.Table{Caption: ds.M(i18n.SpendCoverTitle), Density: "compact", Columns: columns([]i18n.Key{i18n.SpendMetric, i18n.SpendDefinition})}
	for _, d := range definitions {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(d.Label), ds.Data(d.Description)}})
	}
	return ds.Card{Title: ds.M(i18n.SpendCoverTitle), Body: ds.Group(ds.Note{Body: ds.M(i18n.ExploreCoverBody)}, t), Span: 12}
}

// exploreNotice is a page's filters, then what stands in its figures'
// place, if anything does: an address that names nothing valid, the
// API's refusal, or a hint of what to choose.
func exploreNotice(bar ds.FilterBar, invalid bool, refusal *Refusal, hint i18n.Key) templ.Component {
	switch {
	case invalid:
		return ds.Group(bar, reportInvalid())
	case refusal != nil:
		return ds.Group(bar, RefusalMessage(*refusal))
	case hint != "":
		return ds.Group(bar, ds.Message{ID: "explore-hint", Title: ds.M(hint)})
	}
	return bar
}

// exploreChoice is a filter chosen from what could be read, the value
// asked marked, after a first option for none; typed as a code when
// nothing could be read (metricChoice).
func exploreChoice(id, name string, label i18n.Key, choices []Option, value string, first i18n.Key) ds.Field {
	f := metricChoice(ds.Field{ID: id, Name: name, Label: ds.M(label), Value: value}, choices, value, ds.Option{Label: ds.M(first)})
	return f
}
