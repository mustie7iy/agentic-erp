package i18n

// MetricProblems are the codes the metric watchers' and alerts' screens
// (batch 122, lane metrics) explain in their own words, looked up before
// Problems: what createMetricWatcher, evaluateMetricWatcher,
// pauseMetricWatcher, snoozeMetricWatcher, resumeMetricWatcher,
// removeMetricWatcher and acknowledgeMetricAlert refuse, and the reason a
// watcher failed.
var MetricProblems = map[string]Key{
	"analytics.invalid_query":           MetricProblemInvalidQuery,
	"analytics.invalid_watcher":         MetricProblemInvalidWatcher,
	"analytics.watcher_inactive":        MetricProblemInactive,
	"analytics.watcher_paused":          MetricProblemPaused,
	"analytics.watcher_not_held":        MetricProblemNotHeld,
	"analytics.watcher_too_many_series": MetricProblemTooManySeries,
	"analytics.busy":                    MetricProblemBusy,
	"analytics.alert_acknowledged":      MetricProblemAcknowledged,
	"analytics.watcher_metric_removed":  MetricProblemMetricRemoved,
	"cash.amount_too_large":             MetricProblemTooLarge,
	"config.not_bootstrapped":           MetricProblemNotSetUp,
	"config.unknown_version":            MetricProblemUnknownVersion,
	"request.version_mismatch":          MetricProblemVersion,
}
