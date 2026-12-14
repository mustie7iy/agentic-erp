package i18n

// ChangeReqProblems are the codes the change requests' and regression
// suites' screens (batch 123, lane changereqs) explain in their own
// words, looked up before Problems: what createChangeRequest,
// updateChangeRequest, submitChangeRequest, simulateChangeRequest,
// withdrawChangeRequest and activateChangeRequest refuse a request for,
// and what createRegressionSuite refuses a capture for. A code not here
// is said in the API's own title with its code (ADR-0052 §8); the fields
// a refusal names are listed under it in the API's words.
var ChangeReqProblems = map[string]Key{
	"config.base_version_stale":            ChangeReqProblemBaseStale,
	"config.invalid_status":                ChangeReqProblemStatus,
	"config.not_bootstrapped":              ChangeReqProblemNotBootstrapped,
	"config.replica_lacks_key":             ChangeReqProblemReplica,
	"config.reverse_charge_not_signed_off": ChangeReqProblemReverseCharge,
	"config.rules_not_simulated":           ChangeReqProblemRulesNotSimulated,
	"config.unknown_base_version":          ChangeReqProblemUnknownBase,
	"config.unknown_keys":                  ChangeReqProblemUnknownKeys,
	"config.validation_failed":             ChangeReqProblemValidation,
	"config.no_changes":                    ChangeReqProblemNoChanges,
	"config.not_author":                    ChangeReqProblemNotAuthor,
	"config.no_cases":                      ChangeReqProblemNoCases,
	"ledger.controlling_invalid":           ChangeReqProblemControlling,
	"tax.registration_fixed":               ChangeReqProblemRegistration,
	"workflow.no_policy":                   ChangeReqProblemNoPolicy,
	"workflow.request_pending":             ChangeReqProblemPending,
	"workflow.unknown_role":                ChangeReqProblemUnknownRole,
	"request.version_mismatch":             ChangeReqProblemVersion,
	"request.validation_failed":            ChangeReqProblemRequestValidation,
}
