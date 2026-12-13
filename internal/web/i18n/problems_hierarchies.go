package i18n

// HierProblems are the codes the hierarchies' screens (batch 121, lane
// hierarchies) explain in their own words, looked up before Problems: what
// createHierarchy refuses a new hierarchy for, and what addHierarchyNode,
// renameHierarchyNode, moveHierarchyNode, removeHierarchyNode and
// placeInHierarchy refuse a request of a tree for.
var HierProblems = map[string]Key{
	"ledger.hierarchy_exists":          HierProblemExists,
	"ledger.standard_hierarchy_exists": HierProblemStandardExists,
	"ledger.center_change_pending":     HierProblemPending,
	"ledger.hierarchy_change_invalid":  HierProblemInvalid,
	"ledger.hierarchy_node_exists":     HierProblemNodeExists,
	"ledger.invalid_center_status":     HierProblemCenterStatus,
	"ledger.nothing_to_change":         HierProblemNothing,
	"ledger.no_exchange_rate":          HierProblemRate,
	"request.version_mismatch":         HierProblemVersion,
	"workflow.no_policy":               HierProblemNoPolicy,
	"workflow.request_pending":         HierProblemRequestPending,
	"workflow.unknown_role":            HierProblemUnknownRole,
}
