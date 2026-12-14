package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// metricComponents are the lane metrics's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func metricComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"MetricWatchers":           MetricWatchers(signedIn(), metricListOf(true)),
		"metric list plain":        metricWatchersPage(metricListOf(false)),
		"metric list refused":      metricWatchersPage(MetricWatcherList{Refusal: &r}),
		"metric list invalid":      metricWatchersPage(MetricWatcherList{Invalid: true, Snoozed: "x"}),
		"MetricWatcherDocument":    MetricWatcherDocument(signedIn(), metricPageOf(true)),
		"metric page held":         metricWatcherPage(metricPageOf(false)),
		"metric page failed":       metricWatcherPage(MetricWatcherPage{Status: "failed", FailureCode: "analytics.watcher_metric_removed", Why: i18n.MetricInactive, NoAlerts: true}),
		"metric page failed other": metricWatcherPage(MetricWatcherPage{Status: "x", FailureCode: "x.y", Failure: "gone", AlertsRefusal: &r}),
		"MetricAlerts":             MetricAlerts(signedIn(), MetricAlertList{Tabs: metricTabsOf(), Watcher: "w1", Status: "open", Rows: metricAlertRowsOf(), More: "/metric-alerts?page=t"}),
		"metric alerts plain":      metricAlertsPage(MetricAlertList{}),
		"metric alerts refused":    metricAlertsPage(MetricAlertList{Refusal: &r}),
		"metric alerts invalid":    metricAlertsPage(MetricAlertList{Invalid: true, Watcher: "x"}),
		"MetricAlertDocument":      MetricAlertDocument(signedIn(), metricAlertOf(true)),
		"metric alert plain":       metricAlertPage(metricAlertOf(false)),
		"MetricWatcherFormPage":    MetricWatcherFormPage(signedIn(), metricFormOf(true)),
		"metric form typed":        metricWatcherFormPage(metricFormOf(false)),
		"metric form barred":       metricWatcherFormPage(MetricWatcherForm{Barred: true}),
		"metric eval nothing":      metricEvaluation(MetricEvaluation{}),
		"metric eval before":       metricEvaluation(MetricEvaluation{Year: 2026, Alert: "/metric-alerts/a1"}),
		"metric eval none":         metricEvaluation(MetricEvaluation{Year: 2026, Series: []MetricSeriesRow{{Company: "3000", Figure: "1"}}}),
	}
}

// metricTabsOf are a list's tabs, the first current.
func metricTabsOf() []StatusTab {
	return []StatusTab{{Label: i18n.MetricStatusActive, Path: "/metric-watchers?status=active", Current: true},
		{Label: i18n.MetricTabAll, Path: "/metric-watchers?status=all"}}
}

// metricListOf is the watchers' list: one of each condition and status
// with a snooze, a next page and the way to a new one; or one row alone.
func metricListOf(full bool) MetricWatcherList {
	row := MetricWatcherRow{Path: "/metric-watchers/1", Name: "Spend above 50,000", Metric: "spend", Company: "3000", Grain: "month", Status: "active",
		Condition: MetricCondition{Kind: "above", Value: "50000.00", Currency: "CAD"}}
	if !full {
		return MetricWatcherList{Rows: []MetricWatcherRow{row}}
	}
	rows := []MetricWatcherRow{row}
	for i, c := range []struct {
		kind, status, grain string
	}{{"below", "paused", "year"}, {"change", "removed", "x"}, {"deviation", "failed", "month"}, {"x", "y", "month"}} {
		r := row
		r.Condition, r.Status, r.Grain, r.Company = MetricCondition{Kind: c.kind, Value: "1", Percent: "25", Periods: 3}, c.status, c.grain, ""
		if i == 0 {
			r.Snoozed = &day
		}
		rows = append(rows, r)
	}
	return MetricWatcherList{Tabs: metricTabsOf(), Status: "active", Metric: "spend", Snoozed: "true", Rows: rows, More: "/metric-watchers?page=t",
		New: NewMetricWatcherPath}
}

// metricAction is an action's form.
func metricAction(verb string) *MetricAction {
	return &MetricAction{Action: "/metric-watchers/1/" + verb, CSRF: "c", ETag: `"2"`, Key: "k"}
}

// metricPageOf is a watcher: active, snoozed, with its every action, a
// plan category, a filter, the evaluation that raised an alert and its
// alerts; or paused and held with its evaluation that raised nothing.
func metricPageOf(full bool) MetricWatcherPage {
	w := MetricWatcherPage{ID: "1", Name: "Spend above 50,000", Metric: "spend", Grain: "month", Status: "paused", Created: day, Updated: day,
		Condition: MetricCondition{Kind: "change", Percent: "25"}, Evaluate: metricAction(MetricEvaluate), Resume: metricAction(MetricResume),
		Remove: metricAction(MetricRemove), Evaluation: &MetricEvaluation{Year: 2026, Period: 3, Held: true}, AlertsAll: "/metric-alerts?watcher_id=1"}
	if !full {
		return w
	}
	snooze := metricAction(MetricSnooze)
	snooze.Until, snooze.UntilError = "x", i18n.MetricUntilInvalid
	w.Status, w.Company, w.PlanCategory, w.Snoozed, w.Done, w.Audit = "active", "3000", "PLAN", &day, i18n.MetricDonePaused, "/audit?object_id=1"
	w.Pause, w.Snooze = metricAction(MetricPause), snooze
	w.Filters = []MetricFilter{{Dim: "supplier", Op: "in", Values: []string{"V1", "V2"}}}
	w.Evaluation = &MetricEvaluation{Year: 2026, Period: 3, Raised: true, Alert: "/metric-alerts/a1", Series: []MetricSeriesRow{
		{Company: "3000", Currency: "CAD", Figure: "60000.00", ComparedWith: "50000.00", Holds: true},
		{Company: "1000", Figure: "7", Percent: "-12.50"}}}
	w.Alerts = metricAlertRowsOf()
	return w
}

// metricAlertRowsOf are an alert by month and one by year.
func metricAlertRowsOf() []MetricAlertRow {
	return []MetricAlertRow{{Path: "/metric-alerts/a1", Watcher: "Spend", Metric: "spend", Status: "open", Year: 2026, Period: 3, Companies: []string{"3000", "1000"},
		Raised: day}, {Path: "/metric-alerts/a2", Watcher: "Spend", Metric: "spend", Status: "acknowledged", Year: 2025, Raised: day}}
}

// metricAlertOf is an alert: open with its acknowledgement, a plan
// category and the way to its watcher; or acknowledged by year.
func metricAlertOf(open bool) MetricAlertPage {
	a := MetricAlertPage{ID: "a1", Watcher: "Spend", Metric: "spend", Grain: "year", Status: "acknowledged", Year: 2025, Raised: day,
		RaisedAs: "Ada Approver", Acked: &day, AckedBy: "Ben", Condition: MetricCondition{Kind: "below", Value: "10"},
		Findings: []MetricSeriesRow{{Company: "3000", Figure: "5", ComparedWith: "10"}}}
	if open {
		a.Status, a.Period, a.Grain, a.Acked, a.AckedBy, a.PlanCategory = "open", 3, "month", nil, "", "PLAN"
		a.WatcherPath, a.Audit, a.Done = "/metric-watchers/1", "/audit?object_id=a1", i18n.MetricDoneAcknowledged
		a.Ack = &MetricAction{Action: "/metric-alerts/a1/acknowledge", CSRF: "c", ETag: `"1"`, Key: "k"}
	}
	return a
}

// metricFormOf is the form: with the model's and the companies' choices,
// what is wrong and the API's refusal; or every field typed.
func metricFormOf(choices bool) MetricWatcherForm {
	f := MetricWatcherForm{CSRF: "c", Key: "k", Values: map[string]string{FieldMetricMetric: "spend", FieldMetricGrain: "year", FieldMetricKind: "deviation"}}
	if !choices {
		return f
	}
	r := refusal()
	f.Refusal = &r
	f.Metrics = []Option{{Value: "spend", Text: "Spend (spend)"}, {Value: "revenue", Text: "Revenue (revenue)"}}
	f.Dimensions = []Option{{Value: "supplier", Text: "Supplier (supplier)"}}
	f.Companies = []Option{{Value: "3000", Text: "3000 Acme"}}
	f.Errors = map[string]FormSaid{FieldMetricName: {Key: i18n.MetricNameNeeded}, FieldMetricValues: {Key: i18n.MetricValuesNeeded},
		FieldMetricPercent: {Code: "analytics.invalid_watcher"}}
	return f
}

// TestMetricForms: each form posts what its operation needs: the CSRF
// token first, the watcher's or alert's ETag as If-Match, the form's own
// idempotency key, and the fields the person fills.
func TestMetricForms(t *testing.T) {
	full := metricPageOf(true)
	for name, tc := range map[string]struct {
		form   templ.Component
		fields string
		button string
	}{
		"evaluate": {metricWatcherActions(MetricWatcherPage{Evaluate: full.Evaluate}), "csrf_token if_match idempotency_key", "metric-evaluate-button"},
		"snooze":   {metricWatcherActions(MetricWatcherPage{Snooze: full.Snooze}), "csrf_token if_match idempotency_key until", "metric-snooze-button"},
		"remove":   {metricWatcherActions(MetricWatcherPage{Remove: full.Remove}), "csrf_token if_match idempotency_key", "metric-remove-button"},
		"ack":      {metricAlertActions(metricAlertOf(true)), "csrf_token if_match idempotency_key", "metric-acknowledge-button"},
		"new": {metricWatcherFormPage(metricFormOf(false)), "csrf_token idempotency_key name metric company grain plan_category dimension values kind " +
			"value currency percent periods", "metric-save"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"2"` && got != `"1"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			if got, _ := attr(find(form, "button"), "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
		})
	}
}

// TestMetricShows: a watcher's page offers its actions, the removal the
// dangerous kind, and shows each figure as the API wrote it; a held
// evaluation says nothing was raised; the alert's page leads to its
// watcher; the form offers the model's metrics as a choice and keeps
// the typed one when there is none.
func TestMetricShows(t *testing.T) {
	for name, tc := range map[string]struct {
		c     templ.Component
		wants []string
	}{
		"active": {metricWatcherPage(metricPageOf(true)), []string{"erp-btn--danger", "60,000.00", "50,000.00", "(12.50)", "Open the alert", "V1, V2",
			"Choose a day after today.", "The watcher was paused.", "Fiscal year 2026, month 3", `href="/metric-alerts?watcher_id=1"`}},
		"held":   {metricWatcherPage(metricPageOf(false)), []string{"nothing was raised", "Changes by more than 25 % from the previous period"}},
		"failed": {metricWatcherPage(MetricWatcherPage{Status: "failed", FailureCode: "analytics.watcher_metric_removed"}), []string{"no longer in the governed model"}},
		"list":   {metricWatchersPage(metricListOf(true)), []string{"Above 50000.00 CAD", "Below 1", "Deviates by more than 25 % from the average of the previous 3 periods", "Every company", "Paused", "Failed"}},
		"alert":  {metricAlertPage(metricAlertOf(true)), []string{`href="/metric-watchers/1"`, "The alert was acknowledged."}},
		"form":   {metricWatcherFormPage(metricFormOf(true)), []string{"Revenue (revenue)", "3000 Acme", "Every company", "Correct the fields marked", "analytics.invalid_watcher"}},
		"typed":  {metricWatcherFormPage(metricFormOf(false)), []string{`id="metric-metric" name="metric" translate="no" type="text" value="spend"`}},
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

// TestMetricPaths: the lane's addresses, empty filters left out.
func TestMetricPaths(t *testing.T) {
	for got, want := range map[string]string{
		NewMetricWatcherPath: "/metric-watchers/new",
		MetricWatchersFor(url.Values{FieldStatus: {"paused"}, FieldMetricMetric: {""}}): "/metric-watchers?status=paused",
		MetricAlertsFor(url.Values{FieldMetricWatcher: {"w1"}}):                         "/metric-alerts?watcher_id=w1",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
