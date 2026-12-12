package i18n

// MaterialProblems are the codes the materials' screens (batch 120, lane
// materials) explain in their own words, looked up before Problems: the
// confirmation that a new material is no duplicate
// (confirmMaterialChangeNotDuplicate) and the reads' configuration that
// is not applied (listMaterials, getMaterial).
var MaterialProblems = map[string]Key{
	"request.version_mismatch":           MaterialProblemVersion,
	"materials.confirmation_not_allowed": MaterialProblemNotAllowed,
	"materials.invalid_status":           MaterialProblemStatus,
	"materials.nothing_to_confirm":       MaterialProblemNothing,
	"materials.change_pending":           MaterialProblemChangePending,
	"config.not_bootstrapped":            MaterialProblemNotSetUp,
}
