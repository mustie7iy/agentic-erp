package i18n

// AgentAdminProblems are the codes the agent sessions', recommendations'
// and AI policy's screens (batch 123, lane agents) explain in their own
// words, looked up before Problems: what updateAiPolicy refuses.
var AgentAdminProblems = map[string]Key{
	"agents.invalid_policy":    AgentAdminProblemInvalidPolicy,
	"agents.uncertified_route": AgentAdminProblemUncertifiedRoute,
	"request.version_mismatch": AgentAdminProblemVersion,
}
