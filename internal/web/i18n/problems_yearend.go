package i18n

// YearEndProblems are the codes the year-end screens (batch 117, lane
// yearend) explain in their own words, looked up before Problems: the
// closing codes of a year close's start, its tasks and its sign-off
// (ADR-0060 §8), the ledger codes of a balance carry-forward's run
// (ADR-0060 §5), and the version mismatch in a year close's words.
var YearEndProblems = map[string]Key{
	"request.version_mismatch":          YearEndProblemVersion,
	"closing.no_template":               YearEndProblemNoTemplate,
	"closing.period_unknown":            YearEndProblemPeriodUnknown,
	"closing.year_close_exists":         YearEndProblemExists,
	"ledger.ledger_not_kept":            YearEndProblemLedgerNotKept,
	"closing.close_signed_off":          YearEndProblemSignedOff,
	"closing.task_already_done":         YearEndProblemTaskDone,
	"closing.task_blocked":              YearEndProblemTaskBlocked,
	"closing.task_is_check":             YearEndProblemTaskIsCheck,
	"closing.task_not_done":             YearEndProblemTaskNotDone,
	"closing.task_not_check":            YearEndProblemTaskNotCheck,
	"closing.checks_failing":            YearEndProblemChecksFailing,
	"closing.signer_is_preparer":        YearEndProblemSignerIsPreparer,
	"closing.tasks_open":                YearEndProblemTasksOpen,
	"closing.year_periods_not_locked":   YearEndProblemPeriodsNotLocked,
	"closing.period_not_closed":         YearEndProblemPeriodNotClosed,
	"ledger.carry_forward_periods_open": YearEndProblemCarryPeriodsOpen,
	"ledger.carry_forward_stale":        YearEndProblemCarryStale,
	"ledger.next_year_not_set_up":       YearEndProblemNextYear,
	"ledger.no_fiscal_period":           YearEndProblemNoPeriod,
	"ledger.retained_earnings_missing":  YearEndProblemRetained,
	"closing.assignee_invalid":          ClosingProblemAssignee,
}
