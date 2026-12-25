package i18n

// ReceivableProblems are the codes the receivables aging and a customer's
// account statement (batch 119, lane receivables) and the credit loss
// screens (lane scr147) explain in their own words, looked up before
// Problems: the receivables codes, and a period the API refuses in a
// filter's words.
var ReceivableProblems = map[string]Key{
	"receivables.amount_too_large":      ReceivableProblemTooLarge,
	"receivables.key_date_out_of_range": ReceivableProblemKeyDate,
	"request.validation_failed":         ReceivableProblemValidation,
	// The allowance for expected credit losses (V020, lane scr147).
	"receivables.credit_loss_matrix_exists":    ECLProblemExists,
	"receivables.duplicate_loss_group":         ECLProblemGroup,
	"receivables.invalid_aging_days":           ECLProblemDays,
	"receivables.invalid_loss_rate":            ECLProblemRate,
	"receivables.no_credit_loss_matrix":        ECLProblemNoMatrix,
	"receivables.credit_loss_run_not_computed": ECLProblemNotComputed,
	"receivables.credit_loss_run_out_of_order": ECLProblemOrder,
	"receivables.no_credit_loss_accounts":      ECLProblemAccounts,
	"receivables.credit_loss_run_not_in_force": ECLProblemNotInForce,
	"receivables.invalid_observation":          ECLProblemObservation,
}
