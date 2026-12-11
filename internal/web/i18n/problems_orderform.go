package i18n

// POFormProblems are the codes the purchase order's form (batch 118, lane
// orderform) explains in its own words, looked up before Problems: what
// createPurchaseOrder and updatePurchaseOrder answer about the codes the
// person typed and the order's state. A code the API ties to a field is
// said beside that field too.
var POFormProblems = map[string]Key{
	"procurement.unknown_currency":           POFormProblemCurrency,
	"procurement.unknown_payment_term":       POFormProblemTerm,
	"procurement.unknown_tax_code":           POFormProblemTaxCode,
	"procurement.unknown_unit":               POFormProblemUnit,
	"procurement.supplier_not_usable":        POFormProblemSupplier,
	"procurement.invalid_org_unit":           POFormProblemOrgUnit,
	"procurement.account_not_postable":       POFormProblemAccount,
	"procurement.invalid_account_assignment": POFormProblemAssignment,
	"procurement.invalid_stock_item":         POFormProblemStockItem,
	"procurement.material_blocked_at_plant":  POFormProblemBlocked,
	"procurement.invalid_contract":           POFormProblemContract,
	"procurement.invalid_contract_item":      POFormProblemContractItem,
	"procurement.invalid_quantity":           POFormProblemQuantity,
	"procurement.invalid_amount":             POFormProblemAmount,
	"procurement.requisition_mismatch":       POFormProblemRequisitionMismatch,
	"procurement.requisition_ordered":        POFormProblemRequisitionOrdered,
	"procurement.invalid_status":             POFormProblemStatus,
	"request.version_mismatch":               POFormProblemVersion,
	"config.no_number_range":                 POFormProblemNumberRange,
}
