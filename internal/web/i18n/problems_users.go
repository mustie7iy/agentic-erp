package i18n

// UserProblems are the codes the users' screens (batch 123, lane users)
// explain in their own words, looked up before Problems: what
// createPrincipal, updatePrincipal, blockPrincipal, createRoleAssignment,
// endRoleAssignment, createCompanyAccess, endCompanyAccess, bindPrincipal
// and unbindPrincipal refuse. A
// grant's period is refused by the same rules as a role's permission
// grant, said in the roles' words (AccessRoleProblems).
var UserProblems = map[string]Key{
	"identity.agent_profile":             UserProblemAgentProfile,
	"identity.autonomy_uncertified":      UserProblemAutonomy,
	"identity.creator_without_issuer":    UserProblemNoIssuer,
	"identity.subject_required":          UserProblemSubjectRequired,
	"identity.subject_taken":             UserProblemSubjectTaken,
	"identity.unknown_agent_type":        UserProblemAgentType,
	"identity.unknown_currency":          UserProblemCurrency,
	"identity.unknown_model_alias":       UserProblemModel,
	"identity.unknown_principal_kind":    UserProblemKind,
	"request.invalid_amount":             UserProblemAmount,
	"request.version_mismatch":           UserProblemVersion,
	"identity.cannot_block_self":         UserProblemBlockSelf,
	"identity.invalid_status":            UserProblemStatus,
	"identity.agent_approval_permission": UserProblemAgentApproval,
	"identity.backdated_grant":           AccessRoleProblemBackdated,
	"identity.grant_overlaps":            UserProblemOverlaps,
	"identity.invalid_validity":          AccessRoleProblemValidity,
	"identity.role_inactive":             UserProblemRoleInactive,
	"identity.invalid_end":               AccessRoleProblemEnd,
	"identity.bind_exceeds_access":       UserProblemBindExceeds,
	"identity.bind_approver":             UserProblemBindApprover,
	"identity.cannot_bind_self":          UserProblemBindSelf,
	"identity.not_a_person":              UserProblemNotPerson,
	"identity.not_bound":                 UserProblemNotBound,
	"identity.invalid_subject":           UserProblemInvalidSubject,
	"identity.provider_retired":          UserProblemProviderRetired,
}
