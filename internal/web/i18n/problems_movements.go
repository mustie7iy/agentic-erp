package i18n

// MovementProblems are the codes the stock movements' screens (batch 120,
// lane movements) explain in their own words, looked up before Problems:
// what createMaterialDocument answers about a movement's items, its
// valuation and its posting, and what reverseMaterialDocument answers
// about a document it does not reverse.
var MovementProblems = map[string]Key{
	"inventory.no_valuation":                  MovementProblemNoValuation,
	"inventory.no_price":                      MovementProblemNoPrice,
	"inventory.insufficient_stock":            MovementProblemInsufficientStock,
	"inventory.material_blocked_at_plant":     MovementProblemMaterialBlocked,
	"inventory.inexact_quantity":              MovementProblemInexactQuantity,
	"inventory.unknown_unit":                  MovementProblemUnknownUnit,
	"inventory.invalid_quantity":              MovementProblemInvalidQuantity,
	"inventory.material_not_stocked":          MovementProblemMaterialNotStocked,
	"inventory.material_not_usable":           MovementProblemMaterialNotUsable,
	"inventory.plant_not_extended":            MovementProblemPlantNotExtended,
	"inventory.storage_location_not_extended": MovementProblemLocationNotExtended,
	"inventory.mixed_companies":               MovementProblemMixedCompanies,
	"inventory.same_location":                 MovementProblemSameLocation,
	"inventory.cost_center_invalid":           MovementProblemCostCenterInvalid,
	"inventory.batch_required":                MovementProblemBatchRequired,
	"inventory.serial_required":               MovementProblemSerialRequired,
	"inventory.movement_reason_required":      MovementProblemReasonRequired,
	"inventory.unknown_movement_reason":       MovementProblemUnknownReason,
	"inventory.no_inventory_account":          MovementProblemNoInventoryAccount,
	"inventory.posting_blocked":               MovementProblemPostingBlocked,
	"inventory.already_reversed":              MovementProblemAlreadyReversed,
	"inventory.cannot_reverse_reversal":       MovementProblemCannotReverseReversal,
	"inventory.reverse_goods_receipt":         MovementProblemReverseGoodsReceipt,
	"inventory.reverse_goods_issue":           MovementProblemReverseGoodsIssue,
	"inventory.reverse_count":                 MovementProblemReverseCount,
	"inventory.reverse_stock_transport":       MovementProblemReverseStockTransport,
	"inventory.reverse_customer_return":       MovementProblemReverseCustomerReturn,
	"ledger.period_not_open":                  MovementProblemPeriodNotOpen,
	"ledger.no_fiscal_period":                 MovementProblemNoFiscalPeriod,
	"request.version_mismatch":                MovementProblemVersion,
}
