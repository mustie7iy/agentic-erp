package i18n

// MrpProblems are the codes the planning screens (batch 120, lane mrp)
// explain in their own words, looked up before Problems: what
// createMaterialPlan and updateMaterialPlan answer about the plan's
// form, and what startMrpRun answers about the run's.
var MrpProblems = map[string]Key{
	"mrp.account_not_postable":       MrpProblemAccount,
	"mrp.invalid_lead_time":          MrpProblemLeadTime,
	"mrp.invalid_lot_size":           MrpProblemLotSize,
	"mrp.invalid_push_out_tolerance": MrpProblemPushOut,
	"mrp.invalid_mrp_type":           MrpProblemType,
	"mrp.invalid_quantity":           MrpProblemQuantity,
	"mrp.material_invalid":           MrpProblemMaterial,
	"mrp.material_plan_exists":       MrpProblemExists,
	"mrp.plant_invalid":              MrpProblemPlant,
	"mrp.nothing_to_change":          MrpProblemNothing,
	"request.version_mismatch":       MrpProblemVersion,
	"mrp.run_in_progress":            MrpProblemRunning,
	"mrp.sop_plan_not_split":         MrpProblemSopSplit,
}
