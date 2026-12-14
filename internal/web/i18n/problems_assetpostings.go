package i18n

// AssetPostProblems are the codes the asset postings' screens (batch
// 122, lane assetpostings) explain in their own words, looked up before
// Problems: what createAssetAcquisition, reverseAssetAcquisition and
// impairAsset answer. The ledger's codes their entries meet where the
// journal's words fit them are the journal's, never copied.
var AssetPostProblems = map[string]Key{
	"assets.amount_exceeds_line":                  AssetPostProblemAmountExceedsLine,
	"assets.asset_cancelled":                      AssetPostProblemCancelled,
	"assets.asset_retired":                        AssetPostProblemRetired,
	"assets.class_not_in_company":                 AssetPostProblemClass,
	"assets.class_unknown":                        AssetPostProblemClass,
	"assets.cost_negative":                        AssetPostProblemCostNegative,
	"assets.not_clearing_line":                    AssetPostProblemNotClearingLine,
	"assets.offset_account_invalid":               AssetPostProblemOffsetInvalid,
	"assets.posting_before_center_transfer":       AssetPostProblemCenterTransfer,
	"assets.source_not_in_every_ledger":           AssetPostProblemNotEveryLedger,
	"assets.source_reversed":                      AssetPostProblemSourceReversed,
	"assets.value_date_in_future":                 AssetPostProblemValueDateFuture,
	"assets.acquisition_not_posted":               AssetPostProblemNotPosted,
	"assets.later_movements":                      AssetPostProblemLaterMovements,
	"assets.reversal_before_original":             AssetPostProblemBeforeOriginal,
	"assets.reversal_line_capitalised":            AssetPostProblemReversalLine,
	"assets.asset_not_capitalised":                AssetPostProblemNotCapitalised,
	"assets.impairment_account_missing":           AssetPostProblemImpairmentAccount,
	"assets.impairment_exceeds_carrying_amount":   AssetPostProblemExceedsCarrying,
	"assets.impairment_reversal_after_retirement": AssetPostProblemReversalAfterRetirement,
	"assets.later_value_date":                     AssetPostProblemLaterValueDate,
	"assets.ledger_terms_missing":                 AssetPostProblemTermsMissing,
	"assets.reversal_exceeds_impairment":          AssetPostProblemReversalExceeds,
	"assets.value_date_before_capitalisation":     AssetPostProblemBeforeCapitalisation,
	"assets.value_date_outside_period":            AssetPostProblemOutsidePeriod,
	"request.version_mismatch":                    AssetPostProblemVersion,
	"request.invalid_amount":                      ProblemInvalidAmount,
	"ledger.period_not_open":                      ProblemEntryPeriod,
	"ledger.no_fiscal_period":                     ProblemEntryFiscalPeriod,
	"ledger.no_exchange_rate":                     ProblemEntryRate,
	"ledger.ledger_not_kept":                      ProblemLedgerNotKept,
	"ledger.unknown_currency":                     ProblemUnknownCurrency,
	"ledger.amount_too_large":                     ProblemAmountTooLarge,
	"ledger.account_not_postable":                 ProblemAccountNotPostable,
	"ledger.already_reversed":                     ProblemAlreadyReversed,
	"ledger.legal_entity_not_active":              ProblemEntryCompany,
	"config.no_number_range":                      ProblemNoNumberRange,
}
