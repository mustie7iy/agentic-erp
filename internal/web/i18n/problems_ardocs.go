package i18n

// ArDocProblems are the codes the receivables documents' screens (lane
// scrcoll: customer down payments, refunds, bad debt reliefs) explain in
// their own words, looked up before Problems.
var ArDocProblems = map[string]Key{
	"request.version_mismatch":                 CollRecProblemVersion,
	"receivables.invalid_status":               ArDocProblemStatus,
	"receivables.receipt_amount_mismatch":      ArDocProblemReceiptMismatch,
	"receivables.no_clearing":                  ArDocProblemNoClearing,
	"receivables.nothing_to_refund":            ArDocProblemNothingToRefund,
	"receivables.refund_in_payment_run":        ArDocProblemRefundInRun,
	"ledger.item_reserved":                     ArDocProblemItemReserved,
	"receivables.down_payment_tax_required":    ArDocProblemTaxRequired,
	"receivables.down_payment_tax_not_charged": ArDocProblemTaxNotCharged,
	"receivables.refund_item_not_credit":       ArDocProblemNotCredit,
}
