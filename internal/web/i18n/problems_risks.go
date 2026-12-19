package i18n

// RiskProblems are the codes the risk register's writes (batch 135, lane
// risks) explain in their own words, looked up before Problems: what
// createRisk, updateRisk, createRiskRating and closeRisk answer about a
// control, an owner, a text, a change that changes nothing, a residual
// rating above the inherent one, a closed risk, and a form sent at
// another version.
var RiskProblems = map[string]Key{
	"grc.invalid_control":         RiskProblemControl,
	"grc.invalid_owner":           RiskProblemOwner,
	"grc.invalid_text":            RiskProblemText,
	"grc.nothing_to_change":       RiskProblemNothing,
	"grc.residual_above_inherent": RiskProblemResidual,
	"grc.risk_closed":             RiskProblemClosed,
	"request.version_mismatch":    RiskProblemVersion,
}
