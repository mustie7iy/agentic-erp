package i18n

// ClosingProblems are the codes the close cockpit's screens (batch 117,
// lane closing) explain in their own words, looked up before Problems:
// the closing codes of a close's start, its tasks, its sign-off, its
// variance report and an accrual proposal's rejection, the ledger's code
// for a parked entry another person took on, and the general version
// mismatch in the cockpit's words. Each is one the lane's operations
// declare (x-problem-codes).
var ClosingProblems = map[string]Key{
	"closing.close_exists":         ClosingProblemCloseExists,
	"closing.no_template":          ClosingProblemNoTemplate,
	"closing.period_unknown":       ClosingProblemPeriodUnknown,
	"closing.special_period":       ClosingProblemSpecialPeriod,
	"closing.tasks_open":           ClosingProblemTasksOpen,
	"closing.signer_is_preparer":   ClosingProblemSignerIsPreparer,
	"closing.checks_failing":       ClosingProblemChecksFailing,
	"closing.period_not_closed":    ClosingProblemPeriodNotClosed,
	"closing.close_signed_off":     ClosingProblemSignedOff,
	"closing.task_blocked":         ClosingProblemTaskBlocked,
	"closing.task_already_done":    ClosingProblemTaskDone,
	"closing.task_is_check":        ClosingProblemTaskIsCheck,
	"closing.task_not_done":        ClosingProblemTaskNotDone,
	"closing.task_not_check":       ClosingProblemTaskNotCheck,
	"closing.basis_not_configured": ClosingProblemBasis,
	"closing.accrual_not_open":     ClosingProblemAccrualNotOpen,
	"ledger.not_entry_owner":       ClosingProblemNotOwner,
	"request.version_mismatch":     ClosingProblemVersion,
	"closing.assignee_invalid":     ClosingProblemAssignee,
	"closing.comment_not_proposed": ClosingProblemNotProposed,
	"closing.variance_row_unknown": ClosingProblemRowUnknown,
}
