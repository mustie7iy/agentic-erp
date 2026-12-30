package ui

import (
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// metricStatuses are a watcher's and an alert's statuses in their words
// and tones; a status the API adds later is shown as it wrote it.
var metricStatuses = map[string]struct {
	key  i18n.Key
	tone string
}{
	"active": {i18n.MetricStatusActive, ds.Success}, "paused": {i18n.MetricStatusPaused, ds.Warning},
	"removed": {i18n.MetricStatusRemoved, ds.Neutral}, "failed": {i18n.MetricStatusFailed, ds.Danger},
	"open": {i18n.MetricStatusOpen, ds.Warning}, "acknowledged": {i18n.MetricStatusAcknowledged, ds.Success},
}

// metricStatus is a status as a tag, in its word.
func metricStatus(status string) ds.Tag {
	if s, ok := metricStatuses[status]; ok {
		return ds.Tag{Label: ds.M(s.key), Tone: s.tone}
	}
	return ds.Tag{Label: ds.Raw(status)}
}

// metricGrain is a watcher's period in words: by month or by year.
func metricGrain(grain string) ds.Msg {
	switch grain {
	case "month":
		return ds.M(i18n.MetricGrainMonth)
	case "year":
		return ds.M(i18n.MetricGrainYear)
	}
	return ds.Raw(grain)
}

// metricCondition is a condition in words with the API's value,
// percentage or periods as it wrote them; a kind the API adds later is
// shown by its name.
func metricCondition(c MetricCondition) ds.Msg {
	value := strings.TrimSpace(c.Value + " " + c.Currency)
	switch c.Kind {
	case "above":
		return ds.M(i18n.MetricConditionAbove, value)
	case "below":
		return ds.M(i18n.MetricConditionBelow, value)
	case "change":
		return ds.M(i18n.MetricConditionChange, c.Percent)
	case "deviation":
		return ds.M(i18n.MetricConditionDeviation, c.Percent, c.Periods)
	}
	return ds.Raw(c.Kind)
}

// metricPeriod is a fiscal period: the year and month, or the year of a
// watcher by year.
func metricPeriod(year, period int32) ds.Msg {
	y := strconv.FormatInt(int64(year), 10)
	if period == 0 {
		return ds.M(i18n.MetricPeriodYear, y)
	}
	return ds.M(i18n.MetricPeriodMonth, y, period)
}

// metricCompany is the company watched by its code, or every company the
// creator may read.
func metricCompany(company string) templ.Component {
	if company == "" {
		return ds.M(i18n.MetricEveryCompany)
	}
	return ds.Code(company)
}

// metricSnoozed is the instant a snooze holds a watcher until, the dash
// for none.
func metricSnoozed(until *time.Time) templ.Component {
	if until == nil {
		return none
	}
	return ds.DateTime(*until)
}

// MetricWatchers is the metric watchers' list (listMetricWatchers; SAP
// Fiori's KPI alerts): the person's own watchers by status, each with
// its metric, company, condition, period and snooze, by name.
func MetricWatchers(s Shell, l MetricWatcherList) templ.Component {
	return Screen(s, metricWatchersPage(l))
}

// metricWatchersPage fills the list: a new watcher is its primary
// action; a filter that is not one or the API's refusal takes the
// table's place.
func metricWatchersPage(l MetricWatcherList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.MetricTitle), Sub: ds.M(i18n.MetricLead), Tabs: statusTabs(i18n.MetricTabs, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.MetricNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	snoozed := ds.Field{Kind: ds.SelectField, ID: "metric-snoozed", Name: FieldMetricSnoozed, Label: ds.M(i18n.MetricSnoozedFilter),
		Options: []ds.Option{{Label: ds.M(i18n.MetricSnoozedAny)}, {Value: "true", Label: ds.M(i18n.MetricSnoozedYes), Selected: l.Snoozed == "true"},
			{Value: "false", Label: ds.M(i18n.MetricSnoozedNo), Selected: l.Snoozed == "false"}}}
	p := ds.ListPage{Header: header, Filters: ds.FilterBar{Action: MetricWatchersPath, Clear: MetricWatchersPath,
		Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}},
		Fields: []ds.Field{listFilter(ds.Field{ID: "metric-metric", Name: FieldMetricMetric, Label: ds.M(i18n.MetricMetric), Help: ds.M(i18n.MetricMetricHint),
			Value: l.Metric, Code: true, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}}, l.Metrics, i18n.InvoicesStatusAll), snoozed}}}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.MetricRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = metricWatcherTable(l)
	}
	return p
}

// metricWatcherTable is a page of watchers, each leading to its page.
func metricWatcherTable(l MetricWatcherList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.MetricCaption),
		Columns: columns([]i18n.Key{i18n.MetricName, i18n.MetricMetric, i18n.MetricCompany, i18n.MetricCondition, i18n.MetricGrain, i18n.MetricStatus,
			i18n.MetricSnoozedUntil}),
		Empty:      ds.Empty{Icon: "eye", Title: ds.M(i18n.MetricEmpty), Body: ds.M(i18n.MetricEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Data(r.Name), code(r.Metric), metricCompany(r.Company),
			metricCondition(r.Condition), metricGrain(r.Grain), metricStatus(r.Status), metricSnoozed(r.Snoozed)}})
	}
	return t
}

// MetricWatcherDocument is a watcher's page on the document template
// (ADR-0077; SAP Fiori's KPI alert definition): what it watches and how,
// its status, its actions first, the evaluation just made, its alerts,
// and its audit history. The page computes nothing: every figure is the
// API's.
func MetricWatcherDocument(s Shell, w MetricWatcherPage) templ.Component {
	return Screen(s, metricWatcherPage(w))
}

// metricWatcherPage fills the document.
func metricWatcherPage(w MetricWatcherPage) ds.DocumentPage {
	facts := []ds.Fact{{Label: ds.M(i18n.MetricMetric), Value: code(w.Metric)}, {Label: ds.M(i18n.MetricCompany), Value: metricCompany(w.Company)},
		{Label: ds.M(i18n.MetricCondition), Value: metricCondition(w.Condition)}, {Label: ds.M(i18n.MetricGrain), Value: metricGrain(w.Grain)}}
	if w.PlanCategory != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MetricPlan), Value: code(w.PlanCategory)})
	}
	if w.Snoozed != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MetricSnoozedUntil), Value: ds.DateTime(*w.Snoozed)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.MetricCreated), Value: ds.DateTime(w.Created)},
		ds.Fact{Label: ds.M(i18n.MetricUpdated), Value: ds.DateTime(w.Updated)})
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MetricTitle), Href: MetricWatchersPath}, {Label: ds.Raw(w.Name)}},
			Title:      ds.M(i18n.MetricOne), Sub: ds.Raw(w.Name), Status: metricStatus(w.Status), Facts: ds.Facts{Items: facts},
		},
		Notice: doneOrRefused("metric-done", w.Done, w.Refusal),
		Body:   ds.Group(metricWatcherCards(w)...),
	}
	if w.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: w.Audit, Icon: "history"}
	}
	return p
}

// metricWatcherCards are the page's sections: its decisions first
// (polish 2), why it failed, the evaluation just made, its filters and
// its alerts.
func metricWatcherCards(w MetricWatcherPage) []templ.Component {
	cards := []templ.Component{metricWatcherActions(w)}
	if w.FailureCode != "" {
		why := templ.Component(ds.Data(w.Failure))
		if k, ok := i18n.MetricFailures[w.FailureCode]; ok {
			why = ds.M(k)
		}
		cards = append(cards, ds.Message{Tone: ds.Danger, ID: "metric-failed", Title: ds.M(i18n.MetricFailedTitle),
			Body: ds.Group(why, ds.Code(w.FailureCode))})
	}
	if e := w.Evaluation; e != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.MetricEvaluationTitle), Body: metricEvaluation(*e)})
	}
	if len(w.Filters) > 0 {
		cards = append(cards, ds.Card{Title: ds.M(i18n.MetricFiltersTitle), Body: metricFilterTable(w.Filters)})
	}
	if !w.NoAlerts {
		cards = append(cards, ds.Card{Title: ds.M(i18n.MetricAlertsTitle), Body: metricWatcherAlerts(w)})
	}
	return cards
}

// metricWatcherActions are the watcher's actions, or why there are none.
// Removing it is for good, so it is the dangerous kind.
func metricWatcherActions(w MetricWatcherPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.MetricActionsTitle)}
	if w.Why != "" {
		d.Note = ds.Note{Body: ds.M(w.Why)}
	}
	plain := func(id string, a *MetricAction, label, help i18n.Key, kind string) {
		if a != nil {
			d.Forms = append(d.Forms, ds.ActionForm{ID: "metric-" + id, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
				Help: ds.M(help), Submit: ds.Button{Label: ds.M(label), Kind: kind, Attrs: templ.Attributes{"id": "metric-" + id + "-button"}}})
		}
	}
	plain(MetricEvaluate, w.Evaluate, i18n.MetricEvaluateButton, i18n.MetricEvaluateHint, "")
	plain(MetricPause, w.Pause, i18n.MetricPauseButton, i18n.MetricPauseHint, "")
	plain(MetricResume, w.Resume, i18n.MetricResumeButton, i18n.MetricResumeHint, "")
	if a := w.Snooze; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "metric-snooze", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.MetricSnoozeHint), Fields: []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: "metric-until", Name: FieldMetricUntil,
				Label: ds.M(i18n.MetricUntil), Value: a.Until, Required: true}, a.UntilError)},
			Submit: ds.Button{Label: ds.M(i18n.MetricSnoozeButton), Attrs: templ.Attributes{"id": "metric-snooze-button"}}})
	}
	plain(MetricRemove, w.Remove, i18n.MetricRemoveButton, i18n.MetricRemoveHint, ds.DangerKind)
	return d
}

// metricEvaluation is what the evaluation answered: whether it raised an
// alert (and the way to it), or why it raised none, then each series.
func metricEvaluation(e MetricEvaluation) templ.Component {
	said := ds.Message{ID: "metric-evaluation", Title: ds.M(i18n.MetricEvaluatedNothing)}
	if e.Year != 0 {
		said.Body = metricPeriod(e.Year, e.Period)
	}
	switch {
	case e.Year == 0:
	case e.Raised:
		said.Tone, said.Title = ds.Warning, ds.M(i18n.MetricEvaluatedRaised)
	case e.Held:
		said.Title = ds.M(i18n.MetricEvaluatedHeld)
	case e.Alert != "":
		said.Title = ds.M(i18n.MetricEvaluatedBefore)
	default:
		said.Tone, said.Title = ds.Success, ds.M(i18n.MetricEvaluatedNone)
	}
	if e.Alert != "" {
		said.Actions = ds.Link{Label: ds.M(i18n.MetricAlertLink), Href: e.Alert}
	}
	if e.Year == 0 {
		return said
	}
	return ds.Group(said, metricSeriesTable(i18n.MetricSeriesCaption, e.Series, true))
}

// metricSeriesTable is an evaluation's series or an alert's findings:
// each company's figure in its currency, what it was compared with and
// the change in percent, as the API wrote them; holds adds whether each
// holds the condition.
func metricSeriesTable(caption i18n.Key, rows []MetricSeriesRow, holds bool) ds.Table {
	labels := []i18n.Key{i18n.MetricCompany, i18n.MetricFigure, i18n.MetricComparedWith, i18n.MetricChangePercent}
	if holds {
		labels = append(labels, i18n.MetricHolds)
	}
	t := ds.Table{Caption: ds.M(caption), Density: "compact", Columns: columns(labels, i18n.MetricFigure, i18n.MetricComparedWith, i18n.MetricChangePercent),
		Empty: ds.Empty{Icon: "table", Title: ds.M(i18n.MetricSeriesEmpty)}}
	for _, r := range rows {
		cells := []templ.Component{code(r.Company), metricFigure(r.Figure, r.Currency), metricFigure(r.ComparedWith, r.Currency),
			metricPercent(r.Percent)}
		if holds {
			cells = append(cells, metricHolds(r.Holds))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	return t
}

// metricFigure is a figure as the API wrote it, in its currency where it
// has one; the dash where the API gave none.
func metricFigure(figure, currency string) templ.Component {
	switch {
	case figure == "":
		return none
	case currency == "":
		return ds.Number(figure)
	}
	return ds.Money(figure, currency)
}

// metricPercent is a change in percent as the API rounded it, in a
// column whose header says so; the dash for none.
func metricPercent(percent string) templ.Component {
	if percent == "" {
		return none
	}
	return ds.Number(percent)
}

// metricHolds says whether a series holds the condition.
func metricHolds(holds bool) ds.Tag {
	if holds {
		return ds.Tag{Label: ds.M(i18n.MetricHoldsYes), Tone: ds.Warning}
	}
	return ds.Tag{Label: ds.M(i18n.MetricHoldsNo)}
}

// metricFilterTable is a watcher's filters, each dimension with its
// comparison and values as the API wrote them.
func metricFilterTable(filters []MetricFilter) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.MetricFiltersTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.MetricDimension, i18n.MetricFilterOp, i18n.MetricValues})}
	for _, f := range filters {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(f.Dim), code(f.Op), ds.Data(strings.Join(f.Values, ", "))}})
	}
	return t
}

// metricWatcherAlerts are the watcher's latest alerts with the way to all
// of them, or the API's refusal in their place.
func metricWatcherAlerts(w MetricWatcherPage) templ.Component {
	if w.AlertsRefusal != nil {
		return RefusalMessage(*w.AlertsRefusal)
	}
	t := metricAlertTable(MetricAlertList{Rows: w.Alerts}, false)
	return ds.Group(t, ds.Link{Label: ds.M(i18n.MetricAlertsAll), Href: w.AlertsAll})
}
