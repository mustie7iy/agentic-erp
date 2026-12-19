package i18n

// OversightProblems are the codes the background jobs' and the audit
// evidence's screens (batch 135, lane oversight) explain in their own
// words, looked up before Problems: what cancelOperation,
// verifyAuditChain, createAuditEvidenceExport and
// getAuditEvidenceExportFile refuse.
var OversightProblems = map[string]Key{
	"platform.operation_not_cancellable": OversightProblemNotCancellable,
	"request.version_mismatch":           OversightProblemVersion,
	"audit.invalid_range":                OversightProblemRange,
	"audit.client_addresses_withheld":    OversightProblemWithheld,
	"audit.evidence_changed":             OversightProblemChanged,
	"audit.evidence_not_completed":       OversightProblemNotCompleted,
	"request.validation_failed":          OversightProblemInvalid,
}
