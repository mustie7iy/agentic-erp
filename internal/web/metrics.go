package web

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Metric watchers (list, new, page with alerts, evaluate, pause, snooze,
// resume, remove) and their alerts (list, page, acknowledge) (batch 122,
// lane metrics; ADR-0077, ADR-0085). This file is the lane's: its
// routes, its inventory and what its pages share; the watchers' list and
// page are in metrics_watchers.go, their actions in metrics_act.go, the
// form of a new one in metrics_form.go and the alerts in
// metrics_alerts.go. routes.go and operations.go already call both and
// need no further change.
//
// A watcher is its creator's own (another person's is neither listed nor
// found): a governed metric, one company or every one the creator may
// read, a period by month or year, and one condition, evaluated on
// demand or after the analytical store's refresh. An alert is raised once
// for a watcher and period. Every write is a person's alone (x-agent:
// false). Every figure is the API's decimal string, shown as it wrote
// it: the workspace adds, rounds and compares none.

// The permissions the lane's screens hide by, each the x-permission of
// the operations it stands for; the model's read is permSpendAnalytics.
const (
	permMetricRead     = "analytics.watcher.read"
	permMetricWrite    = "analytics.watcher.write"
	permMetricAlerts   = "analytics.alert.read"
	permMetricAlertAck = "analytics.alert.acknowledge"
)

// metricPageSize is how many watchers or alerts a page shows.
const metricPageSize = 25

// The lane's operations: the watcher's and the alert's reads, the
// watcher's actions by verb (all people's alone), and the reads of each
// page.
var (
	opMetricWatcher = Operation{ID: "getMetricWatcher", HiddenBy: permMetricRead}
	opMetricAlerts  = Operation{ID: "listMetricAlerts", HiddenBy: permMetricAlerts}
	opMetricAlert   = Operation{ID: "getMetricAlert", HiddenBy: permMetricAlerts}
	opMetricModel   = Operation{ID: "getAnalyticsModel", HiddenBy: permSpendAnalytics}
	opMetricActions = map[string]Operation{
		ui.MetricEvaluate: {ID: "evaluateMetricWatcher", HiddenBy: permMetricWrite, HumanOnly: true},
		ui.MetricPause:    {ID: "pauseMetricWatcher", HiddenBy: permMetricWrite, HumanOnly: true},
		ui.MetricSnooze:   {ID: "snoozeMetricWatcher", HiddenBy: permMetricWrite, HumanOnly: true},
		ui.MetricResume:   {ID: "resumeMetricWatcher", HiddenBy: permMetricWrite, HumanOnly: true},
		ui.MetricRemove:   {ID: "removeMetricWatcher", HiddenBy: permMetricWrite, HumanOnly: true},
	}
	opMetricDocument = []Operation{opMe, opMetricWatcher, opMetricAlerts}
	opMetricForm     = []Operation{opMe, opMetricModel, opCompanies, opPickList}
	opMetricAlertDoc = []Operation{opMe, opMetricAlert}
)

// metricRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) metricRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.MetricWatchersPath, s.signedIn(s.metricWatcherList))
	route("GET "+ui.NewMetricWatcherPath, s.signedIn(s.metricNew))
	route("POST "+ui.NewMetricWatcherPath, s.signedIn(s.csrf(s.metricCreate)))
	route("GET "+ui.MetricWatchersPath+"/{id}", s.signedIn(s.metricWatcherDocument))
	for verb := range opMetricActions {
		route("POST "+ui.MetricWatchersPath+"/{id}/"+verb, s.signedIn(s.csrf(s.metricAct(verb))))
	}
	route("GET "+ui.MetricAlertsPath, s.signedIn(s.metricAlertList))
	route("GET "+ui.MetricAlertsPath+"/{id}", s.signedIn(s.metricAlertDocument))
	route("POST "+ui.MetricAlertsPath+"/{id}/"+ui.MetricAcknowledge, s.signedIn(s.csrf(s.metricAcknowledge)))
}

// metricScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var metricScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /metric-watchers":      {opMe, {ID: "listMetricWatchers", HiddenBy: permMetricRead}, opPickList},
		"GET /metric-watchers/new":  opMetricForm,
		"POST /metric-watchers/new": slices.Concat([]Operation{{ID: "createMetricWatcher", HiddenBy: permMetricWrite, HumanOnly: true}}, opMetricForm),
		"GET /metric-watchers/{id}": opMetricDocument,
		"GET /metric-alerts":        {opMe, opMetricAlerts},
		"GET /metric-alerts/{id}":   opMetricAlertDoc,
		"POST /metric-alerts/{id}/acknowledge": slices.Concat([]Operation{{ID: "acknowledgeMetricAlert", HiddenBy: permMetricAlertAck,
			HumanOnly: true}}, opMetricAlertDoc),
	}
	for verb, op := range opMetricActions {
		screens["POST /metric-watchers/{id}/"+verb] = slices.Concat([]Operation{op}, opMetricDocument)
	}
	return screens
}()

// The notices of what was just done, on a watcher's and an alert's page.
var metricDone = map[string]i18n.Key{"created": i18n.MetricDoneCreated, ui.MetricPause: i18n.MetricDonePaused,
	ui.MetricSnooze: i18n.MetricDoneSnoozed, ui.MetricResume: i18n.MetricDoneResumed, ui.MetricRemove: i18n.MetricDoneRemoved,
	ui.MetricAcknowledge: i18n.MetricDoneAcknowledged}

// metricDonePath is a watcher's or an alert's page with the notice of
// what was just done.
func metricDonePath(page, done string) string {
	return page + "?" + url.Values{"done": {done}}.Encode()
}

// metricTabs are a list's status tabs, labelled in order of values (the
// first the default), each a link that keeps the list's other filters
// but its page; it answers the API's filter, "" for every status.
func metricTabs(list func(url.Values) string, q url.Values, labels []i18n.Key, values []string) ([]ui.StatusTab, string) {
	asked := q.Get(ui.FieldStatus)
	if !slices.Contains(values, asked) {
		asked = values[0]
	}
	tabs := make([]ui.StatusTab, len(values))
	for i, v := range values {
		tabs[i] = ui.StatusTab{Label: labels[i], Path: list(with(q, ui.FieldStatus, v)), Current: v == asked}
	}
	if asked == ui.MetricAll {
		return tabs, ""
	}
	return tabs, asked
}

// metricCondition is a condition as the views show it.
func metricCondition(c gen.MetricWatcherCondition) ui.MetricCondition {
	return ui.MetricCondition{Kind: c.Kind, Value: c.Value.Or(""), Currency: c.Currency.Or(""), Percent: c.Percent.Or(""), Periods: c.Periods.Or(0)}
}

// metricAlertRows are a page of alerts as a list shows them.
func metricAlertRows(items []gen.MetricAlert) []ui.MetricAlertRow {
	out := make([]ui.MetricAlertRow, 0, len(items))
	for _, a := range items {
		out = append(out, ui.MetricAlertRow{Path: ui.MetricAlertPath(a.ID.String()), Watcher: a.WatcherName, Metric: a.Metric, Status: a.Status,
			Year: a.FiscalYear, Period: a.FiscalPeriod.Or(0), Companies: a.Companies, Raised: a.RaisedAt})
	}
	return out
}
