package ui

// Agent sessions, recommendations and the AI policy (batch 123, lane
// agents; ADR-0036, ADR-0072, ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with AgentAdmin, its names too (Agent
// and AgentMade are fields of other views).

// AgentSessionsPath is the agent sessions' list, RecommendationsPath the
// recommendations', AIPolicyPath the tenant's AI policy with its usage.
const (
	AgentSessionsPath   = "/agent-sessions"
	RecommendationsPath = "/recommendations"
	AIPolicyPath        = "/ai-policy"
)

// AgentSessionPath is an agent session's page with its tool calls.
func AgentSessionPath(id string) string { return AgentSessionsPath + "/" + id }

// RecommendationPath is a recommendation's page.
func RecommendationPath(id string) string { return RecommendationsPath + "/" + id }
