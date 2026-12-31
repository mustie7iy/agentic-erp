package i18n

// CountProposalProblems are what decideRecommendation refuses on a count
// proposal's page, looked up before Problems. A recommendation changes
// only by being decided, so a version read before is one decided since.
var CountProposalProblems = map[string]Key{
	"agents.already_decided":   ProblemAlreadyDecided,
	"request.version_mismatch": ProblemAlreadyDecided,
}
