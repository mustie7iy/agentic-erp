package i18n

// RequisitionProblems are the codes the requisitions' screens (batch 118,
// lane requisitions) explain in their own words, looked up before
// Problems: what createRequisition and updateRequisition answer about
// what was typed, and what submitRequisition and cancelRequisition answer
// about the requisition.
var RequisitionProblems = map[string]Key{
	"procurement.not_requester":              RequisitionProblemNotRequester,
	"procurement.invalid_status":             RequisitionProblemStatus,
	"request.version_mismatch":               RequisitionProblemVersion,
	"workflow.no_policy":                     RequisitionProblemNoPolicy,
	"workflow.unknown_role":                  RequisitionProblemRole,
	"ledger.cost_center_required":            RequisitionProblemCostCenterRequired,
	"ledger.cost_center_invalid":             RequisitionProblemCostCenterInvalid,
	"ledger.no_exchange_rate":                RequisitionProblemRate,
	"procurement.unknown_currency":           RequisitionProblemCurrency,
	"procurement.unknown_unit":               RequisitionProblemUnit,
	"procurement.account_not_postable":       RequisitionProblemAccount,
	"procurement.supplier_not_usable":        RequisitionProblemSupplier,
	"procurement.invalid_quantity":           RequisitionProblemQuantity,
	"procurement.invalid_amount":             RequisitionProblemAmount,
	"request.invalid_amount":                 RequisitionProblemAmount,
	"procurement.amount_too_large":           RequisitionProblemTooLarge,
	"procurement.catalog_item_override":      RequisitionProblemCatalogOverride,
	"procurement.catalog_item_supplier":      RequisitionProblemCatalogSupplier,
	"procurement.invalid_catalog_item":       RequisitionProblemCatalogItem,
	"procurement.material_not_usable":        RequisitionProblemMaterial,
	"procurement.invalid_material_quantity":  RequisitionProblemMaterial,
	"procurement.invalid_account_assignment": RequisitionProblemAssignment,
	"procurement.legal_entity_not_active":    RequisitionProblemCompany,
}
