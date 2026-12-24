package ui

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// exploreComponents are the lane explore's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func exploreComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Explore":                   Explore(signedIn(), exploreQueryOf(true)),
		"explore typed":             explorePage(exploreQueryOf(false)),
		"explore hint":              explorePage(ExploreQuery{Hint: i18n.ExploreChoose}),
		"explore refused":           explorePage(ExploreQuery{Metric: "spend", Refusal: &r}),
		"explore invalid":           explorePage(ExploreQuery{Metric: "spend", Invalid: true}),
		"explore ratio":             explorePage(ExploreQuery{Metric: "share", Answer: &ExploreAnswer{Metric: "Share", Type: "ratio"}}),
		"ExploreDocuments":          ExploreDocuments(signedIn(), exploreDrillOf(true)),
		"explore documents plain":   exploreDocumentsPage(exploreDrillOf(false)),
		"explore documents refused": exploreDocumentsPage(ExploreDrill{Back: ExplorePath, Metric: "m", Refusal: &r}),
		"explore documents invalid": exploreDocumentsPage(ExploreDrill{Back: ExplorePath, Invalid: true}),
		"ExploreForecastPage":       ExploreForecastPage(signedIn(), exploreForecastOf(true)),
		"explore forecast signed":   exploreForecastPage(exploreForecastOf(false)),
		"explore forecast count":    exploreForecastPage(ExploreForecastForm{Forecast: &ExploreForecast{Metric: "Invoices", Ahead: []ExploreForecastPoint{{Label: "2026-10", Value: Money{Amount: "4"}}}}}),
		"explore forecast hint":     exploreForecastPage(ExploreForecastForm{Hint: i18n.ExploreChooseForecast, Grain: "month"}),
		"explore forecast invalid":  exploreForecastPage(ExploreForecastForm{Invalid: true}),
		"ExploreProcessMaps":        ExploreProcessMaps(signedIn(), exploreProcessOf(true)),
		"explore process plain":     exploreProcessPage(exploreProcessOf(false)),
		"explore process refused":   exploreProcessPage(ExploreProcess{Refusal: &r}),
	}
}

// exploreQueryOf is the explorer: a money metric by two dimensions in two
// currencies, a blank value, a figure the API could not compute, the
// rows cut and linked to their documents, a lineage and both ways on;
// or a count by none, each choice typed for want of a model.
func exploreQueryOf(full bool) ExploreQuery {
	lineage := SpendLineage{Source: Label{Key: i18n.SpendSourceStore}, AsOf: day, DataThrough: "2026-10-21",
		Definitions: []SpendDefinition{{Label: "Spend", Description: "Net amount of posted supplier invoices"}}}
	if !full {
		return ExploreQuery{Metric: "invoice_count", Year: "x", YearError: i18n.PeriodYearInvalid, Answer: &ExploreAnswer{Lineage: lineage,
			Metric: "Invoices", Type: "count", Rows: []ExploreRow{{Figure: &Money{Amount: "12"}}}}}
	}
	return ExploreQuery{Choices: ExploreChoices{Metrics: []Option{{Value: "spend", Text: "Spend (spend)"}},
		Dimensions: []Option{{Value: "vendor", Text: "Vendor (vendor)"}, {Value: "currency", Text: "Currency (currency)"}},
		Companies:  []Option{{Value: "2000", Text: "2000 Acme Germany"}}}, Metric: "spend", Dimensions: []string{"vendor", "currency"}, Company: "2000",
		Year: "2026", Desc: true, SaveAs: "/saved-reports/new?metric=spend", Forecast: "/analytics/forecast?metric=spend",
		Answer: &ExploreAnswer{Lineage: lineage, Metric: "Spend", Type: "money", Columns: []string{"Vendor", "Currency"}, Cut: 100, Rows: []ExploreRow{
			{Cells: []string{"BP1", "EUR"}, Figure: &Money{Amount: "1200.00", Currency: "EUR"}, Documents: "/analytics/documents?metric=spend&row.vendor=BP1"},
			{Cells: []string{"", "CAD"}, Figure: &Money{Amount: "-50.00", Currency: "CAD"}, Documents: "/analytics/documents?metric=spend"},
			{Cells: []string{"BP2", "EUR"}}}}}
}

// exploreDrillOf is a page of documents of every kind with a next page,
// and its figure; or one the workspace has no page for, without one.
func exploreDrillOf(full bool) ExploreDrill {
	d := ExploreDrill{Back: "/analytics?metric=spend", Metric: "spend", Row: []ExploreDimValue{{Dim: "vendor", Value: "BP1"}, {Dim: "cost_center"}},
		Answered: true, Lineage: SpendLineage{Source: Label{Raw: "lake"}, AsOf: day}}
	if !full {
		d.Docs = []ExploreDoc{{Kind: Label{Raw: "credit_note"}, Number: "CN1", Company: "2000", Amount: Money{Amount: "1.00", Currency: "EUR"}}}
		return d
	}
	d.Total, d.More = &Money{Amount: "1200.00", Currency: "EUR"}, "/analytics/documents?page=t"
	d.Docs = []ExploreDoc{{Kind: Label{Key: i18n.ExploreKindInvoice}, Number: "SI1", Path: "/invoices/1", Company: "2000", Amount: Money{Amount: "1000.00",
		Currency: "EUR"}}, {Kind: Label{Key: i18n.ExploreKindOrder}, Number: "PO1", Path: "/purchasing/orders/1", Company: "2000",
		Amount: Money{Amount: "200.00", Currency: "EUR"}}}
	return d
}

// exploreForecastOf is a forecast in euros after a history with a period
// without data, drawn as a line; or one going below zero, drawn as bars,
// each setting's error shown.
func exploreForecastOf(line bool) ExploreForecastForm {
	fc := ExploreForecast{Metric: "Revenue", Currency: "EUR", Basis: "An arithmetic projection.", Method: Label{Key: i18n.ExploreMethodMoving},
		Used: []string{"2026-08", "2026-09"}, HistoryTotal: Money{Amount: "300.00", Currency: "EUR"}, ForecastTotal: Money{Amount: "150.00", Currency: "EUR"},
		History: []ExploreForecastPoint{{Label: "2026-08", Value: Money{Amount: "100.00", Currency: "EUR"}},
			{Label: "2026-09", Value: Money{Amount: "0.00", Currency: "EUR"}, NoData: true}},
		Ahead: []ExploreForecastPoint{{Label: "2026-10", Value: Money{Amount: "50.00", Currency: "EUR"}}}, Lineage: SpendLineage{AsOf: day}}
	f := ExploreForecastForm{Choices: ExploreChoices{Metrics: []Option{{Value: "revenue", Text: "Revenue (revenue)"}}}, Metric: "revenue", Grain: "month",
		Method: "moving_average", Ahead: "3", Window: "3", Forecast: &fc}
	if !line {
		fc.Currency, fc.Ahead = "", []ExploreForecastPoint{{Label: "2026-10", Value: Money{Amount: "-5"}}}
		f.Ahead, f.AheadError, f.Window, f.WindowError = "x", i18n.ExplorePeriodsInvalid, "99", i18n.ExplorePeriodsInvalid
	}
	return f
}

// exploreProcessOf is a map of two cases with every kind of row and
// duration, a variant without activity, and the event log; or a company
// that could not be listed, with a date's error.
func exploreProcessOf(full bool) ExploreProcess {
	m := &ExploreProcessMap{Company: "2000", From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), To: day, Cases: 2, OpenCases: 1, Variants: 2,
		Activities: []ExploreActivity{{Name: Label{Key: i18n.ExploreActEnterInvoice, Raw: "Enter invoice"}, Events: 2, Cases: 2},
			{Name: Label{Raw: "Audit invoice"}, Events: 1, Cases: 1}},
		Pairs: []ExplorePair{{From: Label{Key: i18n.ExploreActEnterInvoice}, To: Label{Key: i18n.ExploreActPostInvoice}, Count: 2, Median: 90000},
			{From: Label{Key: i18n.ExploreActPostInvoice}, To: Label{Key: i18n.ExploreActPayInvoice}, Count: 1, Median: 3720},
			{From: Label{Key: i18n.ExploreActPostInvoice}, To: Label{Raw: "Audit invoice"}, Count: 1, Median: 42}},
		Paths: []ExploreVariant{{Activities: []Label{{Key: i18n.ExploreActEnterInvoice}, {Key: i18n.ExploreActPostInvoice}}, Cases: 1, Share: "50.00"},
			{Cases: 1, Open: 1, Share: "50.00"}}}
	if !full {
		return ExploreProcess{From: "x", FromError: i18n.FilterDateInvalid, To: "2026-10-22", Map: m, EventLog: "/process-maps/event-log.csv?legal_entity_id=1"}
	}
	return ExploreProcess{Companies: []Option{{Value: "1", Text: "2000 Acme Germany", Selected: true}}, From: "2026-01-01", To: "2026-10-22", Map: m,
		EventLog: "/process-maps/event-log.csv?legal_entity_id=1"}
}

// TestExploreShows: the explorer charts each currency apart and links a
// row to its documents; the documents name their kind and link to their
// pages; the forecast says which periods had no data and is drawn as bars
// once a figure is below zero; the process map names the activities in
// the person's words, each time in its largest unit, and the event log.
func TestExploreShows(t *testing.T) {
	for name, tc := range map[string]struct {
		c     templ.Component
		wants []string
	}{
		"explore": {explorePage(exploreQueryOf(true)), []string{"Spend in EUR", "Spend in CAD", "(blank)", "The first 100 rows are shown",
			`href="/analytics/documents?metric=spend&amp;row.vendor=BP1"`, "Save as report", "Forecast this metric", "Open a row to list",
			"never added together", "2000 Acme Germany"}},
		"count": {explorePage(exploreQueryOf(false)), []string{"Invoices", `id="explore-metric" name="metric" translate="no" type="text" value="invoice_count"`}},
		"ratio": {explorePage(ExploreQuery{Answer: &ExploreAnswer{Metric: "Share", Type: "ratio"}}), []string{"Nothing in this selection"}},
		"docs": {exploreDocumentsPage(exploreDrillOf(true)), []string{"Supplier invoice", `href="/invoices/1"`, "Purchase order", "1,200.00", "(blank)",
			`href="/analytics/documents?page=t"`, "Back to the figures"}},
		"doc other": {exploreDocumentsPage(exploreDrillOf(false)), []string{"credit_note", "CN1"}},
		"forecast": {exploreForecastPage(exploreForecastOf(true)), []string{"Revenue in EUR", "Forecast from 2026-10", "No data, counted as zero",
			"2026-08, 2026-09", "Moving average", "An arithmetic projection.", "erp-chart"}},
		"forecast bars": {exploreForecastPage(exploreForecastOf(false)), []string{"Type a whole number from 1 to 36.", "(5)", "c-neg"}},
		"process": {exploreProcessPage(exploreProcessOf(true)), []string{"Enter invoice", "Audit invoice", "1 d 1 h", "1 h 2 min", "42 s", "No activity yet",
			"Enter invoice → Post invoice", "50.00%", "The ten most frequent of 2 paths", `href="/process-maps/event-log.csv?legal_entity_id=1"`,
			"Cases at each step of the most frequent variant", `aria-label="Enter invoice: 2 · 100.0%"`, `aria-label="Post invoice: 0 · 0.0%"`}},
		"process repeats a step": {exploreProcessPage(ExploreProcess{Map: &ExploreProcessMap{Activities: []ExploreActivity{{Name: Label{Raw: "A"}, Cases: 4},
			{Name: Label{Raw: "B"}, Cases: 3}}, Paths: []ExploreVariant{{Activities: []Label{{Raw: "A"}, {Raw: "B"}, {Raw: "A"}}}}}}),
			[]string{`aria-label="B: 3 · 75.0%"`, "<td>B</td><td"}},
		"process without variants": {exploreProcessPage(ExploreProcess{Map: &ExploreProcessMap{}}), []string{"Activities"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.c)
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Errorf("got no %q in %s", want, got)
				}
			}
		})
	}
}

// TestExplorePaths: the lane's addresses, empty values left out.
func TestExplorePaths(t *testing.T) {
	for got, want := range map[string]string{
		ExploreDocumentsPath: "/analytics/documents",
		ExploreForecastPath:  "/analytics/forecast",
		ProcessEventLogPath:  "/process-maps/event-log.csv",
		ExploreFor(ExplorePath, url.Values{FieldExploreMetric: {"spend"}, FieldExploreCompany: {""}}): "/analytics?metric=spend",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// TestExploreWeighs: the explorer at its largest, a model of sixty
// metrics and fifty dimensions offered in four choices and the rows it
// asks for at most by three dimensions, each linked to its documents, in
// the shell of a person who holds every permission (the longest
// navigation, its icons by reference to the sprite as served), stays
// under a page's 100 KB.
func TestExploreWeighs(t *testing.T) {
	s := signedIn()
	s.Nav = NavFor(func(string) bool { return true })
	e := exploreQueryOf(true)
	e.Choices.Metrics, e.Choices.Dimensions = nil, nil
	for i := range 60 {
		e.Choices.Metrics = append(e.Choices.Metrics, Option{Value: "metric_name_" + strconv.Itoa(i), Text: "A metric's label (metric_name_" + strconv.Itoa(i) + ")"})
	}
	for i := range 50 {
		e.Choices.Dimensions = append(e.Choices.Dimensions, Option{Value: "dimension_" + strconv.Itoa(i), Text: "A dimension's label (dimension_" +
			strconv.Itoa(i) + ")"})
	}
	e.Answer.Columns, e.Answer.Rows = []string{"Vendor", "Vendor name", "Currency"}, nil
	for i := range ExploreMostRows {
		e.Answer.Rows = append(e.Answer.Rows, ExploreRow{Cells: []string{"BP100" + strconv.Itoa(i), "Tyrell Office Supply GmbH", "EUR"},
			Figure: &Money{Amount: "1234567.89", Currency: "EUR"}, Documents: "/analytics/documents?company=2000&desc=true&dimension=vendor&" +
				"dimension=vendor_name&dimension=currency&fiscal_year=2026&metric=spend&row.currency=EUR&row.vendor=BP100" + strconv.Itoa(i) +
				"&row.vendor_name=Tyrell+Office+Supply+GmbH"})
	}
	got := len(markupOf(t, ds.WithIconSprite(locale(t), "/static/img/icons.0123456789ab.svg"), Explore(s, e)))
	t.Logf("the explorer at %d rows: %d bytes", ExploreMostRows, got)
	if got >= 100_000 {
		t.Errorf("the explorer at %d rows: got %d bytes of HTML, want under 100,000", ExploreMostRows, got)
	}
}
