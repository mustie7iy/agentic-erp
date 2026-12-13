package i18n

// DeprRunProblems are the codes the depreciation run and asset history
// sheet screens (batch 122, lane deprruns) explain in their own words,
// looked up before Problems: what previewDepreciationRun,
// startDepreciationRun, getAssetHistorySheet and getAssetOrderExpenses
// answer, and the problems a start meets that also fail a run. A ledger
// the company does not keep is said in the revaluation's words
// (ProblemLedgerNotKept), never copied.
var DeprRunProblems = map[string]Key{
	"assets.run_in_progress":      DeprRunProblemInProgress,
	"assets.run_out_of_order":     DeprRunProblemOutOfOrder,
	"assets.special_period":       DeprRunProblemSpecialPeriod,
	"assets.class_unknown":        DeprRunProblemClassUnknown,
	"assets.class_not_in_company": DeprRunProblemClassNotInCompany,
	"ledger.no_fiscal_period":     DeprRunProblemNoFiscalPeriod,
	"ledger.period_not_open":      DeprRunProblemPeriodNotOpen,
	"ledger.ledger_not_kept":      ProblemLedgerNotKept,
	"config.not_bootstrapped":     DeprRunProblemNotSetUp,
}
