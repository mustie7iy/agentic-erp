package i18n

// AllocProblems are the codes the allocation screens (batch 121, lane
// allocations) explain in their own words, looked up before Problems: what
// createAllocationCycle, runAllocationCycle, reverseAllocationRun,
// createStatisticalKeyFigure and createStatisticalKeyFigurePosting refuse
// for. The ledger's codes of a run or a reversal (a period not open, a
// center locked) keep the journal's texts in Problems.
var AllocProblems = map[string]Key{
	"controlling.allocation_cycle_exists":                AllocProblemCycleExists,
	"controlling.allocation_cycle_invalid":               AllocProblemCycleInvalid,
	"controlling.allocation_actual_base_negative":        AllocProblemBaseNegative,
	"controlling.allocation_actual_base_zero":            AllocProblemBaseZero,
	"controlling.allocation_center_not_valid":            AllocProblemCenterNotValid,
	"controlling.allocation_key_figure_missing":          AllocProblemKeyMissing,
	"controlling.allocation_key_figure_negative":         AllocProblemKeyNegative,
	"controlling.allocation_run_exists":                  AllocProblemRunExists,
	"controlling.allocation_sender_assessed":             AllocProblemSenderAssessed,
	"controlling.period_not_regular":                     AllocProblemPeriodNotRegular,
	"controlling.allocation_run_reversed":                AllocProblemRunReversed,
	"controlling.statistical_key_figure_exists":          AllocProblemKeyExists,
	"controlling.statistical_key_figure_invalid":         AllocProblemKeyInvalid,
	"controlling.statistical_key_figure_posting_invalid": AllocProblemPostingInvalid,
}
