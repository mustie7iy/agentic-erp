package i18n

// AccessRoleProblems are the codes the roles' and segregation-of-duties
// rules' screens (batch 123, lane roles) explain in their own words,
// looked up before Problems: what createRole, updateRole,
// grantRolePermission, endRolePermission, createSodRule and endSodRule
// refuse.
var AccessRoleProblems = map[string]Key{
	"identity.agent_approval_permission": AccessRoleProblemAgentApproval,
	"identity.backdated_grant":           AccessRoleProblemBackdated,
	"identity.grant_overlaps":            AccessRoleProblemOverlaps,
	"identity.invalid_end":               AccessRoleProblemEnd,
	"identity.invalid_sod_rule":          AccessRoleProblemSodRule,
	"identity.invalid_validity":          AccessRoleProblemValidity,
	"identity.role_code_taken":           AccessRoleProblemCodeTaken,
	"identity.unknown_permission":        AccessRoleProblemUnknown,
	"request.version_mismatch":           AccessRoleProblemVersion,
}
