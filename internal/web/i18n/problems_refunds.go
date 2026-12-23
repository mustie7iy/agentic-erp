package i18n

// RefundProblems are the codes the customer refunds' screens (batch 142's
// screens, lane scr142) explain in their own words, looked up before the
// clearings' and Problems: what createCustomerRefund,
// refundCustomerCreditMemo and cancelCustomerRefund refuse.
var RefundProblems = map[string]Key{
	"receivables.nothing_to_refund":        RefundProblemNothing,
	"receivables.refund_in_payment_run":    RefundProblemInRun,
	"receivables.refund_reason_required":   RefundProblemReason,
	"receivables.unknown_payment_method":   RefundProblemMethod,
	"receivables.not_a_credit_memo":        RefundProblemNotMemo,
	"receivables.refund_item_not_credit":   RefundProblemNotCredit,
	"receivables.refund_item_not_open":     RefundProblemNotOpen,
	"receivables.refund_item_special":      RefundProblemSpecial,
	"receivables.refund_currency_mismatch": RefundProblemCurrency,
	"receivables.invalid_status":           RefundProblemStatus,
	"receivables.customer_not_usable":      RefundProblemCustomer,
	"request.version_mismatch":             RefundProblemVersion,
}
