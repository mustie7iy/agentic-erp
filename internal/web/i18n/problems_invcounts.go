package i18n

// InvCountProblems are the codes the physical inventory's screens (batch
// 120, lane invcounts) explain in their own words, looked up before
// Problems: what createPhysicalInventoryDocument answers about the
// storage location and its materials, what enterPhysicalInventoryCount
// and the recounts answer about the items and their reasons, what
// postPhysicalInventoryDifferences answers about valuing and posting the
// differences, and listCycleCountsDue's plant.
var InvCountProblems = map[string]Key{
	"inventory.count_open":                    InvCountProblemCountOpen,
	"inventory.count_invalid_status":          InvCountProblemStatus,
	"inventory.item_counted":                  InvCountProblemItemCounted,
	"inventory.item_under_recount":            InvCountProblemUnderRecount,
	"inventory.item_not_counted":              InvCountProblemNotCounted,
	"inventory.recount_limit":                 InvCountProblemRecountLimit,
	"inventory.movement_reason_required":      InvCountProblemReasonRequired,
	"inventory.unknown_movement_reason":       InvCountProblemReasonUnknown,
	"inventory.reason_without_difference":     InvCountProblemReasonNoDifference,
	"inventory.invalid_quantity":              InvCountProblemQuantity,
	"inventory.inexact_quantity":              InvCountProblemInexact,
	"inventory.material_not_stocked":          InvCountProblemNotStocked,
	"inventory.material_not_usable":           InvCountProblemNotUsable,
	"inventory.material_invalid":              InvCountProblemMaterialInvalid,
	"inventory.plant_not_extended":            InvCountProblemNotExtended,
	"inventory.storage_location_not_extended": InvCountProblemNotAtLocation,
	"inventory.no_valuation":                  InvCountProblemNoValuation,
	"inventory.duplicate_material":            InvCountProblemDuplicate,
	"inventory.duplicate_item":                InvCountProblemDuplicate,
	"inventory.too_many_items":                InvCountProblemTooMany,
	"inventory.plant_invalid":                 InvCountProblemPlant,
	"inventory.storage_location_invalid":      InvCountProblemLocation,
	"inventory.no_batch_stock":                InvCountProblemNoBatchStock,
	"inventory.serial_not_supported":          InvCountProblemSerialNotSupported,
	"inventory.serial_required":               InvCountProblemSerialRequired,
	"inventory.batches_together":              InvCountProblemBatches,
	"inventory.no_price":                      InvCountProblemNoPrice,
	"inventory.no_inventory_account":          InvCountProblemNoAccount,
	"inventory.posting_blocked":               InvCountProblemPostingBlocked,
	"inventory.insufficient_stock":            InvCountProblemInsufficient,
	"inventory.unknown_item":                  InvCountProblemUnknownItem,
	"ledger.period_not_open":                  InvCountProblemPeriod,
	"ledger.no_fiscal_period":                 InvCountProblemNoPeriod,
	"config.no_number_range":                  InvCountProblemNumberRange,
	"workflow.no_policy":                      InvCountProblemNoPolicy,
	"workflow.request_pending":                InvCountProblemRequestPending,
	"request.version_mismatch":                InvCountProblemVersion,
}
