package i18n

// SopProblems are the codes the S&OP screens (batch 120, lane sop)
// explain in their own words, looked up before Problems: what
// createSopPlan, updateSopPlan, fixSopPlan and submitSopPlan refuse a
// review, a consensus, fixing or a submission for.
var SopProblems = map[string]Key{
	"mrp.company_invalid":       SopProblemCompany,
	"mrp.invalid_horizon":       SopProblemHorizon,
	"mrp.sop_plan_concurrent":   SopProblemConcurrent,
	"mrp.sop_plan_empty":        SopProblemEmpty,
	"mrp.unit_not_convertible":  SopProblemUnit,
	"config.not_bootstrapped":   SopProblemConfigured,
	"mrp.invalid_quantity":      SopProblemQuantity,
	"mrp.nothing_to_change":     SopProblemNothing,
	"mrp.sop_line_unknown":      SopProblemLine,
	"mrp.sop_plan_fixed":        SopProblemFixed,
	"mrp.sop_plan_submitted":    SopProblemSubmitted,
	"request.version_mismatch":  SopProblemVersion,
	"mrp.sop_approval_required": SopProblemApproval,
	"workflow.unknown_role":     SopProblemRole,
	"workflow.request_pending":  SopProblemPending,
}
