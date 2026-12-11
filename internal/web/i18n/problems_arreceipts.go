package i18n

// ArReceiptProblems are the codes the incoming payments' screens (batch
// 119, lane receipts) explain in their own words, looked up before the
// clearings' and Problems: what createIncomingPayment,
// applyIncomingPaymentOnAccount and resetIncomingPayment answer about the
// receipt, the items chosen and the payment.
var ArReceiptProblems = map[string]Key{
	"receivables.receipt_not_open":        ArReceiptProblemNotOpen,
	"receivables.receipt_already_applied": ArReceiptProblemApplied,
	"receivables.nothing_left_on_account": ArReceiptProblemNothingLeft,
	"receivables.customer_not_usable":     ArReceiptProblemCustomer,
	"ledger.no_items":                     ArReceiptProblemNoItems,
	"ledger.not_the_customers_item":       ArReceiptProblemNotCustomers,
	"ledger.clearing_not_balanced":        ArReceiptProblemNotBalanced,
	"ledger.clearing_before_item":         ArReceiptProblemBeforeItem,
	"receivables.no_credit_on_account":    ArReceiptProblemNoCredit,
	"receivables.already_reset":           ArReceiptProblemAlreadyReset,
	"receivables.applications_in_force":   ArReceiptProblemApplications,
	"ledger.clearing_lines_cleared":       ArReceiptProblemLinesCleared,
	"request.version_mismatch":            ArReceiptProblemVersion,
}
