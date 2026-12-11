package i18n

// POChangeProblems are the codes the screens of a purchase order's
// changes (batch 118, lane orderchanges) explain in their own words,
// looked up before Problems: what createPurchaseOrderChange,
// updatePurchaseOrderChange, submitPurchaseOrderChange and
// cancelPurchaseOrderChange answer about the change and its order.
var POChangeProblems = map[string]Key{
	"procurement.change_open":          POChangeProblemOpen,
	"procurement.invalid_change":       POChangeProblemInvalid,
	"procurement.invalid_status":       POChangeProblemStatus,
	"request.version_mismatch":         POChangeProblemVersion,
	"workflow.no_policy":               POChangeProblemNoPolicy,
	"workflow.request_pending":         POChangeProblemPending,
	"procurement.contract_exceeded":    POChangeProblemContract,
	"procurement.unknown_payment_term": POChangeProblemTerm,
	"procurement.unknown_tax_code":     POChangeProblemTaxCode,
	"procurement.unknown_unit":         POChangeProblemUnit,
	"procurement.account_not_postable": POChangeProblemAccount,
}
