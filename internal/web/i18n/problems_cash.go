package i18n

// CashProblems are the codes the cash position, the liquidity forecast
// and its flows (batch 117, lane cash) explain in their own words, looked
// up before Problems: the cash codes, and a filter the API refuses in a
// filter's words.
var CashProblems = map[string]Key{
	"cash.unknown_currency":     CashProblemCurrency,
	"cash.amount_too_large":     CashProblemTooLarge,
	"request.validation_failed": CashProblemValidation,
}
