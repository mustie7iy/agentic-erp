package i18n

// ConsolProblems are the codes the consolidation screens (batch 117, lane
// consolidation) explain in their own words, looked up before Problems:
// the consolidation codes of a run's start, finalization and discarding,
// of a difference's acceptance and of a statement, and a version that
// moved in a run's words.
var ConsolProblems = map[string]Key{
	"request.version_mismatch":            ConsolProblemVersion,
	"consolidation.group_unknown":         ConsolProblemGroupUnknown,
	"consolidation.special_period":        ConsolProblemSpecialPeriod,
	"consolidation.period_unknown":        ConsolProblemPeriodUnknown,
	"consolidation.calendar_mismatch":     ConsolProblemCalendarMismatch,
	"consolidation.parent_currency":       ConsolProblemParentCurrency,
	"consolidation.rate_missing":          ConsolProblemRateMissing,
	"consolidation.rate_stale":            ConsolProblemRateStale,
	"consolidation.structure_unsupported": ConsolProblemStructure,
	"consolidation.run_in_progress":       ConsolProblemInProgress,
	"consolidation.run_not_discardable":   ConsolProblemNotDiscardable,
	"consolidation.run_not_computed":      ConsolProblemNotComputed,
	"consolidation.differences_open":      ConsolProblemDifferencesOpen,
	"consolidation.period_not_locked":     ConsolProblemPeriodNotLocked,
	"consolidation.run_stale":             ConsolProblemRunStale,
	"consolidation.acquisition_changed":   ConsolProblemAcquisitionChanged,
	"consolidation.difference_not_open":   ConsolProblemDifferenceNotOpen,
	"consolidation.final_exists":          ConsolProblemFinalExists,
}
