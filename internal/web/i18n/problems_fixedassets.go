package i18n

// FixedAssetProblems are the codes the fixed assets' screens (batch 122,
// lane fixedassets) explain in their own words, looked up before
// Problems: what createAsset answers about the class, the company's
// asset number range and the centers, what updateAsset answers about
// terms fixed by booked depreciation and a change in estimate's period,
// what cancelAsset answers about an asset that is not planned, what the
// schedule answers about a ledger without terms, and a form sent at
// another version.
var FixedAssetProblems = map[string]Key{
	"assets.asset_cancelled":        FixedAssetProblemCancelled,
	"assets.asset_not_planned":      FixedAssetProblemNotPlanned,
	"assets.change_not_prospective": FixedAssetProblemNotProspective,
	"assets.class_not_in_company":   FixedAssetProblemClassNotInCompany,
	"assets.class_unknown":          FixedAssetProblemClassUnknown,
	"assets.cost_center_required":   FixedAssetProblemCenterRequired,
	"assets.ledger_terms_missing":   FixedAssetProblemLedgerTerms,
	"assets.special_period":         FixedAssetProblemSpecialPeriod,
	"assets.terms_in_use":           FixedAssetProblemTermsInUse,
	"config.no_number_range":        FixedAssetProblemNumberRange,
	"config.not_bootstrapped":       FixedAssetProblemNotSetUp,
	"config.number_range_exhausted": FixedAssetProblemRangeExhausted,
	"ledger.internal_order_invalid": FixedAssetProblemOrder,
	"request.version_mismatch":      FixedAssetProblemVersion,
}
