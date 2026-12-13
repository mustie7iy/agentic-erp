package ui

// Metric watchers and their alerts (batch 122, lane metrics; ADR-0077,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with Metric.

// MetricWatchersPath is the metric watchers' list, MetricAlertsPath the
// alerts'.
const (
	MetricWatchersPath = "/metric-watchers"
	MetricAlertsPath   = "/metric-alerts"
)

// MetricWatcherPath is a metric watcher's page with its alerts.
func MetricWatcherPath(id string) string { return MetricWatchersPath + "/" + id }

// MetricAlertPath is an alert's page.
func MetricAlertPath(id string) string { return MetricAlertsPath + "/" + id }
