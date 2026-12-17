package i18n

// AgentRunProblems are the codes the agent runs' screens (batch 129,
// lane askscreen) explain in their own words, looked up before Problems:
// what requestAgentRun, cancelAgentRun and the runs' reads refuse.
var AgentRunProblems = map[string]Key{
	"agents.agent_not_askable":    AgentRunProblemNotAskable,
	"agents.invalid_parameters":   AgentRunProblemInvalid,
	"agents.run_in_progress":      AgentRunProblemInProgress,
	"agents.run_limit_reached":    AgentRunProblemLimit,
	"agents.ai_disabled":          AgentRunProblemAIOff,
	"identity.permission_missing": AgentRunProblemMissing,
	"agents.not_your_run":         AgentRunProblemNotYours,
	"agents.run_not_cancellable":  AgentRunProblemNotCancellable,
	"request.version_mismatch":    AgentRunProblemVersion,
}
