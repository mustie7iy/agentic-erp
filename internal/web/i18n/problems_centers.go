package i18n

// CenterProblems are the codes the cost center screens (batch 121, lane
// centers) explain in their own words, looked up before Problems: what
// createCostCenter, updateCostCenter, redateCostCenter, lockCostCenter and
// moveCostCenter refuse a request for, and the center change's approval
// (workflow.*) refuses to open.
var CenterProblems = map[string]Key{
	"config.not_bootstrapped":             CenterProblemNotBootstrapped,
	"ledger.center_change_pending":        CenterProblemChangePending,
	"ledger.cost_center_category_invalid": CenterProblemCategory,
	"ledger.cost_center_exists":           CenterProblemExists,
	"ledger.cost_center_period_in_use":    CenterProblemPeriodInUse,
	"ledger.cost_center_posted_after":     CenterProblemPostedAfter,
	"ledger.default_center_in_use":        CenterProblemDefault,
	"ledger.hierarchy_change_invalid":     CenterProblemNode,
	"ledger.invalid_validity":             CenterProblemValidity,
	"ledger.legal_entity_not_active":      CenterProblemCompany,
	"ledger.no_exchange_rate":             CenterProblemRate,
	"ledger.nothing_to_change":            CenterProblemNothing,
	"ledger.profit_center_invalid":        CenterProblemProfit,
	"ledger.invalid_center_status":        CenterProblemStatus,
	"request.version_mismatch":            CenterProblemVersion,
	"workflow.no_policy":                  CenterProblemNoPolicy,
	"workflow.request_pending":            CenterProblemRequestPending,
	"workflow.unknown_role":               CenterProblemRole,
}
