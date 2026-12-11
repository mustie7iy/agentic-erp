package i18n

// SpendProblems are the codes the spend's dashboard (batch 118, lane
// spend) explains in its own words, looked up before Problems: the
// analytics' own, and a missing permission, which here is one of the
// reads the metrics are answered through rather than the page's own.
var SpendProblems = map[string]Key{
	"analytics.busy":              SpendProblemBusy,
	"analytics.invalid_query":     SpendProblemInvalidQuery,
	"identity.permission_missing": SpendProblemPermission,
}

// SpendDeliveryProblems are the codes the suppliers' delivery performance
// explains in its own words: a window the API refuses and a plant it does
// not find.
var SpendDeliveryProblems = map[string]Key{
	"request.invalid_parameter":   SpendProblemWindow,
	"request.reference_not_found": SpendProblemReference,
}
