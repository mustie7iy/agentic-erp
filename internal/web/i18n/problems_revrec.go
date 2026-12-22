package i18n

// RevRecProblems are the codes the revenue screens (batch 122, lane
// revrec) explain in their own words, looked up before Problems: what
// createRevenueContract, updateRevenueContract, activateRevenueContract,
// getRevenueSchedule and createRevenueRecognitionRun answer. The ledger's
// codes a run's entries meet where the journal's words fit them are the
// journal's, never copied.
var RevRecProblems = map[string]Key{
	"revenue.contract_exists":              RevRecProblemExists,
	"revenue.order_not_confirmed":          RevRecProblemNotConfirmed,
	"revenue.foreign_currency":             RevRecProblemForeign,
	"revenue.invalid_status":               RevRecProblemStatus,
	"revenue.contract_ended":               RevRecProblemEnded,
	"revenue.obligation_ended":             RevRecProblemObligationEnded,
	"revenue.currency_mismatch":            RevRecProblemCurrency,
	"revenue.invalid_service_period":       RevRecProblemPeriodOrder,
	"revenue.obligation_repeated":          RevRecProblemRepeated,
	"revenue.price_not_positive":           RevRecProblemPriceZero,
	"revenue.satisfied_on_not_allowed":     RevRecProblemOnNotAllowed,
	"revenue.service_period_not_allowed":   RevRecProblemPeriodNotAllowed,
	"revenue.service_period_required":      RevRecProblemPeriodRequired,
	"revenue.unknown_obligation":           RevRecProblemUnknownObligation,
	"revenue.unknown_timing":               RevRecProblemUnknownTiming,
	"revenue.no_contract_accounts":         RevRecProblemNoAccounts,
	"revenue.no_fiscal_period":             RevRecProblemNoFiscalPeriod,
	"revenue.period_not_regular":           RevRecProblemNotRegular,
	"revenue.recognition_period_not_later": RevRecProblemNotLater,
	"revenue.recognition_run_exists":       RevRecProblemRunExists,
	"revenue.recognition_run_too_large":    RevRecProblemTooLarge,
	"revenue.recognition_run_not_latest":   RevRecProblemNotLatest,
	"revenue.recognition_run_reversed":     RevRecProblemReversed,
	"revenue.amount_too_large":             RevRecProblemAmount,
	"request.version_mismatch":             RevRecProblemVersion,
	"ledger.period_not_open":               RevRecProblemPeriodNotOpen,
	"ledger.no_fiscal_period":              RevRecProblemNoPeriod,
	"ledger.account_not_postable":          ProblemAccountNotPostable,
	"ledger.amount_too_large":              ProblemAmountTooLarge,
	"config.no_number_range":               ProblemNoNumberRange,
}
