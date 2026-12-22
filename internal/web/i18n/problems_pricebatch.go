package i18n

// PriceBatchProblems are the codes the mass price change and the price
// upload (lane scr141) explain in their own words, looked up before
// Problems: what previewSalesPriceChange, changeSalesPrices,
// previewSalesPriceUpload and uploadSalesPrices answer.
var PriceBatchProblems = map[string]Key{
	"sales.price_change_empty":     PriceBatchProblemEmpty,
	"sales.price_change_rate":      PriceBatchProblemRate,
	"sales.price_change_kind":      PriceBatchProblemKind,
	"sales.price_batch_too_large":  PriceBatchProblemTooLarge,
	"sales.price_change_invalid":   PriceBatchProblemInvalid,
	"sales.price_upload_invalid":   PriceBatchProblemUpload,
	"sales.currency_mismatch":      PriceBatchProblemCurrency,
	"sales.invalid_percent":        PriceBatchProblemPercent,
	"sales.unknown_condition_type": PriceBatchProblemCondition,
	"sales.unknown_price_group":    PriceBatchProblemGroup,
	"sales.invalid_validity":       OrderEntryProblemValidity,
	"sales.customer_not_usable":    OrderEntryProblemCustomer,
	"sales.unknown_currency":       OrderEntryProblemCurrency,
	"sales.unknown_unit":           OrderEntryProblemUnit,
	"sales.amount_not_positive":    OrderEntryProblemPositive,
}
