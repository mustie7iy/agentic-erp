package i18n

// CashProblems are the codes the cash position, the liquidity forecast
// and its flows (batch 117, lane cash) explain in their own words, looked
// up before Problems: the cash codes, and a filter the API refuses in a
// filter's words.
var CashProblems = map[string]Key{
	"cash.unknown_currency":     CashProblemCurrency,
	"cash.amount_too_large":     CashProblemTooLarge,
	"cash.snapshot_not_taken":   CashProblemNoSnapshot,
	"request.validation_failed": CashProblemValidation,
}

// CashWriteProblems are the codes the cash screens' forms of lane scrcash
// (snapshots, exports, variance comments, memo records; PO 2026-12-22)
// explain in their own words, looked up before Problems.
var CashWriteProblems = map[string]Key{
	"cash.export_channel_invalid":        CashProblemChannel,
	"cash.snapshot_not_taken":            CashProblemNoSnapshot,
	"cash.variance_comment_not_proposed": CashProblemDecided,
	"cash.memo_record_closed":            CashProblemMemoClosed,
	"cash.memo_record_proposed":          CashProblemMemoProposed,
	"cash.memo_record_not_proposed":      CashProblemMemoNotProposed,
	"cash.occurrence_invalid":            CashProblemOccurrence,
	"cash.occurrence_overridden":         CashProblemOccurrence,
	"cash.statement_line_invalid":        CashProblemStatementLine,
	"cash.series_has_overrides":          CashProblemSeriesOverrides,
	"cash.memo_upload_invalid":           CashProblemUpload,
	"cash.liquidity_item_invalid":        CashProblemItem,
	"cash.house_bank_invalid":            CashProblemBank,
	"cash.unknown_currency":              CashProblemCurrency,
	"cash.amount_too_large":              CashProblemTooLarge,
	"request.validation_failed":          CashProblemFormInvalid,
}
