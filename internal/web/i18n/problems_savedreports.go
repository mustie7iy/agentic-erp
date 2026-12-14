package i18n

// SavedRepProblems are the codes the saved reports' screens (batch 122,
// lane savedreports) explain in their own words, looked up before
// Problems: what createReport and runReport refuse a report or a run
// for, what removeReport, scheduleReport and unscheduleReport refuse its
// owner, what createReportShare and endReportShare refuse a share for,
// and why getReportRun keeps a kept run from its reader (ADR-0076 §7).
// The analytics query's own refusals are said as the spend analysis says
// them.
var SavedRepProblems = map[string]Key{
	"analytics.busy":                    SpendProblemBusy,
	"analytics.invalid_query":           SpendProblemInvalidQuery,
	"analytics.invalid_report":          SavedRepProblemInvalidReport,
	"analytics.report_metric_removed":   SavedRepProblemMetricRemoved,
	"analytics.report_removed":          SavedRepProblemRemoved,
	"analytics.report_not_owner":        SavedRepProblemNotOwner,
	"analytics.report_not_scheduled":    SavedRepProblemNotScheduled,
	"analytics.unknown_company":         SavedRepProblemUnknownCompany,
	"analytics.report_share_exists":     SavedRepProblemShareExists,
	"analytics.report_share_not_person": SavedRepProblemNotPerson,
	"analytics.report_share_owner":      SavedRepProblemShareOwner,
	"analytics.report_share_ended":      SavedRepProblemShareEnded,
	"analytics.report_run_access":       SavedRepProblemRunAccess,
	"analytics.report_run_changed":      SavedRepProblemRunChanged,
	"analytics.report_run_failed":       SavedRepProblemRunFailed,
	"analytics.unknown_query":           SavedRepProblemUnknownQuery,
	"request.reference_not_found":       SavedRepProblemReference,
}
