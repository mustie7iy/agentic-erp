package i18n

// ProfitCtrProblems are the codes the profit centers' and segments' screens
// (batch 121, lane profitcenters) explain in their own words, looked up
// before Problems: what createProfitCenter, updateProfitCenter,
// redateProfitCenter, lockProfitCenter, moveProfitCenter,
// assignProfitCenter, createSegment and updateSegment refuse a request
// for (ADR-0050 §3, §11).
var ProfitCtrProblems = map[string]Key{
	"config.not_bootstrapped":            ProfitCtrProblemNotSetUp,
	"ledger.center_change_pending":       ProfitCtrProblemPending,
	"ledger.hierarchy_change_invalid":    ProfitCtrProblemHierarchy,
	"ledger.invalid_validity":            ProfitCtrProblemValidity,
	"ledger.legal_entity_not_active":     ProfitCtrProblemCompany,
	"ledger.no_exchange_rate":            ProfitCtrProblemRate,
	"ledger.nothing_to_change":           ProfitCtrProblemNothing,
	"ledger.profit_center_exists":        ProfitCtrProblemExists,
	"workflow.no_policy":                 ProfitCtrProblemNoPolicy,
	"workflow.request_pending":           ProfitCtrProblemRequestPending,
	"workflow.unknown_role":              ProfitCtrProblemRole,
	"ledger.default_center_in_use":       ProfitCtrProblemDefault,
	"ledger.invalid_center_status":       ProfitCtrProblemStatus,
	"ledger.profit_center_in_use":        ProfitCtrProblemInUse,
	"ledger.profit_center_period_in_use": ProfitCtrProblemPeriodInUse,
	"ledger.profit_center_posted_after":  ProfitCtrProblemPostedAfter,
	"ledger.segment_in_use":              ProfitCtrProblemSegmentInUse,
	"request.version_mismatch":           ProfitCtrProblemVersion,
	"ledger.segment_exists":              ProfitCtrProblemSegmentExists,
}
