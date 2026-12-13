package i18n

// The codes the explorer's, the documents', the forecast's and the
// process maps' screens (batch 122, lane explore) explain in their own
// words, looked up before Problems. The analytics' shared refusals (busy,
// not set up, an unknown configuration version) reuse the metric
// watchers' texts, which say the same.

// exploreShared are the refusals every analytics read of the lane may
// answer.
var exploreShared = map[string]Key{
	"analytics.busy":              MetricProblemBusy,
	"cash.amount_too_large":       ExploreProblemTooLarge,
	"config.not_bootstrapped":     MetricProblemNotSetUp,
	"config.unknown_version":      MetricProblemUnknownVersion,
	"identity.permission_missing": ExploreProblemPermission,
}

// exploreWith is the shared refusals and the screen's own.
func exploreWith(own map[string]Key) map[string]Key {
	out := make(map[string]Key, len(exploreShared)+len(own))
	for code, k := range exploreShared {
		out[code] = k
	}
	for code, k := range own {
		out[code] = k
	}
	return out
}

// ExploreProblems are what runAnalyticsQuery refuses, as the explorer
// explains it.
var ExploreProblems = exploreWith(map[string]Key{"analytics.invalid_query": ExploreProblemInvalidQuery})

// ExploreDrillProblems are what drillAnalyticsQuery refuses: a derived or
// a cash metric's documents are not listed.
var ExploreDrillProblems = exploreWith(map[string]Key{"analytics.invalid_query": ExploreProblemDrill})

// ExploreForecastProblems are what runAnalyticsForecast refuses.
var ExploreForecastProblems = exploreWith(map[string]Key{
	"analytics.invalid_query":          ExploreProblemInvalidQuery,
	"analytics.forecast_history_short": ExploreProblemHistoryShort,
	"analytics.forecast_ratio":         ExploreProblemRatio,
	"analytics.forecast_plan":          ExploreProblemPlan,
	"request.validation_failed":        ExploreProblemForecastInvalid,
})

// ExploreProcessProblems are what getProcessMap and getProcessEventLog
// refuse: a period the API does not take.
var ExploreProcessProblems = map[string]Key{"request.validation_failed": ExploreProblemPeriod}
