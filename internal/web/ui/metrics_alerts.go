package ui

import (
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// MetricAlerts is the metric alerts' list (listMetricAlerts; SAP Fiori's
// KPI alerts): the alerts the person may see by status, the latest
// first, each with its watcher, metric, period and the companies whose
// figures held the condition; of one watcher when the address names it.
func MetricAlerts(s Shell, l MetricAlertList) templ.Component { return Screen(s, metricAlertsPage(l)) }

// metricAlertsPage fills the list: the watcher filter is kept in the
// tabs' addresses, and said when it is not one.
func metricAlertsPage(l MetricAlertList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.MetricAlertsTitle), Sub: ds.M(i18n.MetricAlertsLead),
		Tabs: statusTabs(i18n.MetricAlertTabs, l.Tabs)}}
	if l.Watcher != "" {
		p.Filters = ds.FilterBar{Action: MetricAlertsPath, Clear: MetricAlertsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}},
			Fields: []ds.Field{{ID: "metric-alert-watcher", Name: FieldMetricWatcher, Label: ds.M(i18n.MetricOne), Value: l.Watcher, Code: true,
				Attrs: templ.Attributes{"autocomplete": "off"}}}}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.MetricAlertsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = metricAlertTable(l, true)
	}
	return p
}

// metricAlertTable is a page of alerts, each leading to its page; full
// adds each alert's watcher and metric, which a watcher's own page does
// not repeat.
func metricAlertTable(l MetricAlertList, full bool) ds.Table {
	labels := []i18n.Key{i18n.MetricPeriod, i18n.MetricAlertCompanies, i18n.MetricStatus, i18n.MetricRaisedAt}
	if full {
		labels = append([]i18n.Key{i18n.MetricOne, i18n.MetricMetric}, labels...)
	}
	t := ds.Table{Caption: ds.M(i18n.MetricAlertsTitle), Columns: columns(labels),
		Empty:      ds.Empty{Icon: "alert", Title: ds.M(i18n.MetricAlertsEmpty), Body: ds.M(i18n.MetricAlertsEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		cells := []templ.Component{metricPeriod(r.Year, r.Period), ds.Code(strings.Join(r.Companies, ", ")), metricStatus(r.Status),
			ds.DateTime(r.Raised)}
		if full {
			cells = append([]templ.Component{ds.Data(r.Watcher), code(r.Metric)}, cells...)
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: cells})
	}
	return t
}

// MetricAlertDocument is an alert's page on the document template
// (ADR-0077 §3, §5): its watcher, what it watched, the period, the
// figures that held the condition as the API wrote them, who it was
// raised as and its acknowledgement, with the acknowledge form while it
// is open.
func MetricAlertDocument(s Shell, a MetricAlertPage) templ.Component {
	return Screen(s, metricAlertPage(a))
}

// metricAlertPage fills the document.
func metricAlertPage(a MetricAlertPage) ds.DocumentPage {
	watcher := templ.Component(ds.Data(a.Watcher))
	if a.WatcherPath != "" {
		watcher = ds.Link{Label: ds.Raw(a.Watcher), Href: a.WatcherPath}
	}
	facts := []ds.Fact{{Label: ds.M(i18n.MetricOne), Value: watcher}, {Label: ds.M(i18n.MetricMetric), Value: code(a.Metric)},
		{Label: ds.M(i18n.MetricCondition), Value: metricCondition(a.Condition)}, {Label: ds.M(i18n.MetricGrain), Value: metricGrain(a.Grain)}}
	if a.PlanCategory != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MetricPlan), Value: code(a.PlanCategory)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.MetricRaisedAt), Value: ds.DateTime(a.Raised)},
		ds.Fact{Label: ds.M(i18n.MetricRaisedAs), Value: ds.Data(a.RaisedAs)})
	if a.Acked != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MetricAckedAt), Value: ds.DateTime(*a.Acked)},
			ds.Fact{Label: ds.M(i18n.MetricAckedBy), Value: ds.Data(a.AckedBy)})
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MetricAlertsTitle), Href: MetricAlertsPath}, {Label: metricPeriod(a.Year, a.Period)}},
			Title:      ds.M(i18n.MetricAlertOne), Sub: metricPeriod(a.Year, a.Period), Status: metricStatus(a.Status), Facts: ds.Facts{Items: facts},
		},
		Notice: doneOrRefused("metric-done", a.Done, a.Refusal),
		Body: ds.Group(metricAlertActions(a), ds.Card{Title: ds.M(i18n.MetricFindingsTitle),
			Body: metricSeriesTable(i18n.MetricFindingsTitle, a.Findings, false)}),
	}
	if a.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: a.Audit, Icon: "history"}
	}
	return p
}

// metricAlertActions is the alert's acknowledgement while it is open.
func metricAlertActions(a MetricAlertPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.MetricActionsTitle)}
	if f := a.Ack; f != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "metric-acknowledge", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
			Help: ds.M(i18n.MetricAckHint), Submit: ds.Button{Label: ds.M(i18n.MetricAckButton), Kind: ds.Primary, Icon: "checkmark",
				Attrs: templ.Attributes{"id": "metric-acknowledge-button"}}})
	}
	return d
}
