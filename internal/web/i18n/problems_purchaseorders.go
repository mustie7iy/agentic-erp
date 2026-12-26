package i18n

// POProblems are the codes the purchase orders' screens (batch 118, lane
// orders) explain in their own words, looked up before Problems: the
// codes the decisions on an order answer (releasePurchaseOrder,
// closePurchaseOrder, cancelPurchaseOrder) and its document's
// (getPurchaseOrderDocument), each said as the API says it, and the
// general ones whose Problems message speaks of another screen.
var POProblems = map[string]Key{
	"request.version_mismatch":                    POProblemVersion,
	"workflow.no_policy":                          POProblemNoPolicy,
	"procurement.invalid_status":                  POProblemStatus,
	"procurement.supplier_not_usable":             POProblemSupplier,
	"procurement.contract_exceeded":               POProblemContractExceeded,
	"procurement.invalid_contract":                POProblemContract,
	"procurement.requisition_ordered":             POProblemRequisition,
	"procurement.change_open":                     POProblemChangeOpen,
	"procurement.order_in_transit":                POProblemInTransit,
	"procurement.order_invoiced":                  POProblemInvoiced,
	"procurement.order_received":                  POProblemReceived,
	"ledger.cost_center_required":                 POProblemCostCenterRequired,
	"ledger.cost_center_invalid":                  POProblemCostCenterInvalid,
	"procurement.delivery_completed_unchanged":    POProblemDeliveryUnchanged,
	"procurement.intercompany_delivery_completed": POProblemDeliveryIntercompany,
	"procurement.nothing_to_clear":                POProblemNothingToClear,
	"procurement.gr_ir_clearing_pending":          POProblemClearingPending,
	"procurement.invalid_item_no":                 POProblemClearingItem,
	"ledger.no_price_difference_account":          POProblemNoDifferenceAccount,
	"workflow.request_pending":                    POProblemClearingPending,
}
