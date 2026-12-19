package i18n

// GrcControlProblems are the codes the control library's and the control
// matrix's screens (batch 135, lane controls) explain in their own words,
// looked up before Problems: what createControl, updateControl,
// retireControl, createControlLink, removeControlLink, createControlTest,
// createControlSignOff and withdrawControlSignOff refuse, and the
// matrix's configuration not yet there.
var GrcControlProblems = map[string]Key{
	"config.not_bootstrapped":              GrcControlProblemNotBootstrapped,
	"grc.configuration_path_without_value": GrcControlProblemPathWithoutValue,
	"grc.control_code_taken":               GrcControlProblemCodeTaken,
	"grc.control_link_exists":              GrcControlProblemLinkExists,
	"grc.control_link_removed":             GrcControlProblemLinkRemoved,
	"grc.control_retired":                  GrcControlProblemRetired,
	"grc.control_signed_off":               GrcControlProblemSignedOff,
	"grc.invalid_framework_reference":      GrcControlProblemReference,
	"grc.invalid_link":                     GrcControlProblemInvalidLink,
	"grc.invalid_owner":                    GrcControlProblemOwner,
	"grc.invalid_process":                  GrcControlProblemProcess,
	"grc.not_control_owner":                GrcControlProblemNotOwner,
	"grc.nothing_to_change":                GrcControlProblemNothing,
	"grc.sign_off_period_in_future":        GrcControlProblemPeriodInFuture,
	"grc.sign_off_period_mismatch":         GrcControlProblemPeriodMismatch,
	"grc.sign_off_withdrawn":               GrcControlProblemWithdrawn,
	"grc.test_in_future":                   GrcControlProblemTestInFuture,
	"grc.unknown_permission":               GrcControlProblemUnknownPermission,
	"request.version_mismatch":             GrcControlProblemVersion,
}
