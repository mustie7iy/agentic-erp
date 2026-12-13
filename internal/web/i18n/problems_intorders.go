package i18n

// IntOrderProblems are the codes the internal orders' screens (batch 121,
// lane intorders) explain in their own words, looked up before Problems:
// what createInternalOrder answers about the order's code, type and
// responsible cost center and the type's number range, what the release
// and the close answer about the order's status and its unsettled costs,
// what the budget's writes answer about the amounts, the years and what
// may be returned or transferred, what the settlement rule's write
// answers about its receiver, and a form sent at another version.
var IntOrderProblems = map[string]Key{
	"controlling.internal_order_exists":              IntOrderProblemExists,
	"controlling.internal_order_cost_center_invalid": IntOrderProblemCenter,
	"controlling.internal_order_type_unknown":        IntOrderProblemType,
	"controlling.internal_order_code_invalid":        IntOrderProblemCode,
	"controlling.internal_order_released":            IntOrderProblemReleased,
	"controlling.internal_order_not_released":        IntOrderProblemNotReleased,
	"controlling.internal_order_closed":              IntOrderProblemClosed,
	"controlling.internal_order_not_settled":         IntOrderProblemNotSettled,
	"controlling.order_budget_invalid":               IntOrderProblemBudgetInvalid,
	"controlling.order_budget_missing":               IntOrderProblemBudgetMissing,
	"controlling.order_budget_annual_missing":        IntOrderProblemAnnualMissing,
	"controlling.order_budget_return_too_large":      IntOrderProblemReturnTooLarge,
	"controlling.settlement_rule_receiver_invalid":   IntOrderProblemReceiver,
	"config.no_number_range":                         IntOrderProblemNumberRange,
	"config.number_range_exhausted":                  IntOrderProblemRangeExhausted,
	"config.not_bootstrapped":                        IntOrderProblemNotSetUp,
	"ledger.no_fiscal_period":                        IntOrderProblemNoPeriod,
	"request.version_mismatch":                       IntOrderProblemVersion,
}
