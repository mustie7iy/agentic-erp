package i18n

// CoReportProblems are the codes the management reports (batch 121, lane
// coreports) explain in their own words, looked up before Problems: two
// versions that are one, periods that are no regular ones, a year without
// periods and a tenant not configured yet.
var CoReportProblems = map[string]Key{
	"controlling.plan_comparison_same_version": CoReportProblemSameVersion,
	"controlling.period_not_regular":           CoReportProblemNotRegular,
	"ledger.no_fiscal_period":                  CoReportProblemNoPeriod,
	"config.not_bootstrapped":                  CoReportProblemNotSetUp,
}
