package i18n

// CostPlanProblems are the codes the plan screens (batch 121, lane
// costplans) explain in their own words, looked up before Problems: what
// createPlanCategory, lockPlanCategory, unlockPlanCategory,
// copyPlanCategory, applyPlanBatch and uploadPlanLines refuse a version,
// its lock, a copy, a batch or a file for.
var CostPlanProblems = map[string]Key{
	"controlling.plan_category_exists":     CostPlanProblemExists,
	"controlling.plan_category_locked":     CostPlanProblemLocked,
	"controlling.plan_category_open":       CostPlanProblemOpen,
	"controlling.plan_batch_invalid":       CostPlanProblemBatchInvalid,
	"controlling.plan_batch_reused":        CostPlanProblemReused,
	"controlling.cost_center_plan_locked":  CostPlanProblemCenterLocked,
	"controlling.plan_copy_invalid":        CostPlanProblemCopyInvalid,
	"controlling.plan_copy_target_planned": CostPlanProblemTargetPlanned,
	"controlling.plan_upload_invalid":      CostPlanProblemUploadInvalid,
	"request.version_mismatch":             CostPlanProblemVersion,
}
