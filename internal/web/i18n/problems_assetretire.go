package i18n

// AssetRetProblems are the codes the asset retirement and transfer screens
// (batch 122, lane assetretire) explain in their own words, looked up
// before Problems: the assets context's codes createAssetRetirement,
// reverseAssetRetirement, createAssetTransfer and reverseAssetTransfer
// answer. The ledger's codes their entries meet are Problems', never
// copied.
var AssetRetProblems = map[string]Key{
	"assets.asset_cancelled":                  AssetRetProblemCancelled,
	"assets.asset_not_capitalised":            AssetRetProblemNotCapitalised,
	"assets.asset_retired":                    AssetRetProblemRetired,
	"assets.class_not_in_company":             AssetRetProblemClassCompany,
	"assets.class_unknown":                    AssetRetProblemClassUnknown,
	"assets.later_value_date":                 AssetRetProblemLaterValue,
	"assets.ledger_terms_missing":             AssetRetProblemTerms,
	"assets.share_exceeds":                    AssetRetProblemShareExceeds,
	"assets.share_of_zero_cost":               AssetRetProblemZeroCost,
	"assets.value_date_before_capitalisation": AssetRetProblemBeforeCapitalised,
	"assets.value_date_outside_period":        AssetRetProblemValueOutside,
	"assets.cost_center_required":             AssetRetProblemCenterRequired,
	"assets.posting_before_center_transfer":   AssetRetProblemBeforeCenters,
	"assets.transfer_mid_period":              AssetRetProblemMidPeriod,
	"assets.transfer_other_company":           AssetRetProblemOtherCompany,
	"assets.transfer_same_asset":              AssetRetProblemSameAsset,
	"assets.later_movements":                  AssetRetProblemLaterMovements,
	"assets.retirement_not_posted":            AssetRetProblemRetirementReversed,
	"assets.transfer_not_posted":              AssetRetProblemTransferReversed,
	"assets.reversal_before_original":         AssetRetProblemReversalBefore,
}
