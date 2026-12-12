package i18n

// ReceivableProblems are the codes the receivables aging and a customer's
// account statement (batch 119, lane receivables) explain in their own
// words, looked up before Problems: the receivables codes, and a period the
// API refuses in a filter's words.
var ReceivableProblems = map[string]Key{
	"receivables.amount_too_large":      ReceivableProblemTooLarge,
	"receivables.key_date_out_of_range": ReceivableProblemKeyDate,
	"request.validation_failed":         ReceivableProblemValidation,
}
