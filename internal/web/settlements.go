package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Internal orders' settlement: an order's settlements and their reversal,
// settling one order, and settlement runs (preview, start, page, reverse)
// (batch 121, lane settlements; ADR-0064 §3 and As built, ADR-0085). It
// posts to the ledger. This file is the lane's: its routes, its
// permissions and its inventory. The order's settlements and the form
// that settles it are in settlements_order.go, the runs in
// settlements_runs.go, the new run in settlements_new.go. routes.go and
// operations.go already call both and need no further change.
//
// Every post sends the form's own idempotency key, so a resubmit or a
// double click replays the first answer and never posts twice; a
// settlement and its reversal send the order's ETag as If-Match, a run's
// reversal the run's. A form the screen's own checks refuse keeps its
// key; one the API refuses is drawn with a fresh key, since the API
// replays its refusal under the key it was sent. A run, and a run's
// reversal, run in the background: the run's page asks for its status
// every two seconds until both have ended.

// settlementRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) settlementRoutes(route func(string, http.HandlerFunc)) {
	order := ui.InternalOrdersPath + "/{id}"
	route("GET "+order+"/settlements", s.signedIn(s.settleOrderList))
	route("POST "+order+"/settlements/{settlement}/"+ui.SettleReverse, s.signedIn(s.csrf(s.settleReverse)))
	route("GET "+order+"/settle", s.signedIn(s.settleNew))
	route("POST "+order+"/settle", s.signedIn(s.csrf(s.settleOrder)))
	route("GET "+ui.SettlementRunsPath, s.signedIn(s.settleRunList))
	route("GET "+ui.NewSettlementRunPath, s.signedIn(s.settleRunNew))
	route("POST "+ui.NewSettlementRunPath, s.signedIn(s.csrf(s.settleRunStart)))
	route("GET "+ui.SettlementRunsPath+"/{id}", s.signedIn(s.settleRunDoc))
	route("POST "+ui.SettlementRunsPath+"/{id}/"+ui.SettleReverse, s.signedIn(s.csrf(s.settleRunReverse)))
}

// permSettlePost is the x-permission of every write of the lane: a
// settlement, a run and their reversals (each also needs
// ledger.entry.read, which the API checks); closing an internal order
// needs it too (intorders.go): one constant for the one permission.
const permSettlePost = "controlling.order.settle"

// The lane's reads, a page's at most six (ADR-0052 §10): an order's
// settlements read the order (its header and ETag), a page of its
// settlements and who settled them; the settlement's form
// reads the order and its company's year; the runs' list names the
// companies and who started each run; the new run's form lists the
// companies, its company's year and, asked for a period, the preview (a
// POST used as a read); a run's page reads the run, a page of its orders
// and who started and reversed it.
var (
	opSettleOrder     = Operation{ID: "getInternalOrder", HiddenBy: permReadIntOrders}
	opSettleRun       = Operation{ID: "getInternalOrderSettlementRun", HiddenBy: permReadIntOrders}
	opSettleOrderPage = []Operation{opMe, opSettleOrder, {ID: "listInternalOrderSettlements", HiddenBy: permReadIntOrders}, opNames}
	opSettleFormPage  = []Operation{opMe, opSettleOrder, opToday}
	opSettleRunList   = []Operation{opMe, {ID: "listInternalOrderSettlementRuns", HiddenBy: permReadIntOrders}, opCompanies, opNames}
	opSettleRunNew    = []Operation{opMe, opCompanies, opToday, {ID: "previewInternalOrderSettlementRun", HiddenBy: permReadIntOrders}}
	opSettleRunPage   = []Operation{opMe, opSettleRun, {ID: "listInternalOrderSettlementRunOrders", HiddenBy: permReadIntOrders}, opNames}
)

// settleWrite is one of the lane's writes: x-agent false, each.
func settleWrite(id string) Operation {
	return Operation{ID: id, HiddenBy: permSettlePost, HumanOnly: true}
}

// settleScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var settleScreens = map[string][]Operation{
	"GET /internal-orders/{id}/settlements": opSettleOrderPage,
	"POST /internal-orders/{id}/settlements/{settlement}/reverse": append([]Operation{settleWrite("reverseInternalOrderSettlement")},
		opSettleOrderPage...),
	"GET /internal-orders/{id}/settle":  opSettleFormPage,
	"POST /internal-orders/{id}/settle": append([]Operation{settleWrite("settleInternalOrder")}, opSettleFormPage...),
	"GET /settlement-runs":              opSettleRunList,
	"GET /settlement-runs/new":          opSettleRunNew,
	"POST /settlement-runs/new":         append([]Operation{settleWrite("startInternalOrderSettlementRun")}, opSettleRunNew...),
	"GET /settlement-runs/{id}":         opSettleRunPage,
	"POST /settlement-runs/{id}/reverse": append([]Operation{settleWrite("reverseInternalOrderSettlementRun")},
		opSettleRunPage...),
}

// settlePageSize is how many settlements, runs or orders a page shows.
const settlePageSize = 25

// The open enumerations the catalog names: the orders' statuses, the
// runs' and their reversals' statuses, what became of an order in a run
// or would in a preview, the reversals' outcomes and an order's in a
// reversal; the runs' list's tabs and a run's orders' (every one first);
// the notices of what was just done.
var (
	settleOrderStatuses = map[string]i18n.Key{"created": i18n.SettleOrderCreated, "released": i18n.SettleOrderReleased, "closed": i18n.SettleOrderClosed}
	settleRunStatuses   = map[string]i18n.Key{"queued": i18n.SettleStatusQueued, "running": i18n.SettleStatusRunning,
		"completed": i18n.SettleStatusCompleted, "failed": i18n.SettleStatusFailed}
	settleOutcomes = map[string]i18n.Key{"pending": i18n.SettleOutcomePending, "settled": i18n.SettleOutcomeSettled, "settle": i18n.SettleOutcomeSettle,
		"nothing_to_settle": i18n.SettleOutcomeNothing, "refused": i18n.SettleOutcomeRefused}
	settleReversalOutcomes = map[string]i18n.Key{"reversed": i18n.SettleOutcomeReversed, "partly_reversed": i18n.SettleOutcomePartly,
		"not_reversed": i18n.SettleOutcomeNotReversed, "pending": i18n.SettleOutcomePending, "refused": i18n.SettleOutcomeRefused}
	settleRunTabs     = []string{"", "queued", "running", "completed", "failed"}
	settleOutcomeTabs = []string{"", "settled", "nothing_to_settle", "refused", "pending"}
	settleDone        = map[string]i18n.Key{"settled": i18n.SettleDoneSettled, "nothing": i18n.SettleDoneNothing, "reversed": i18n.SettleDoneReversed,
		"started": i18n.SettleDoneStarted, "reversing": i18n.SettleDoneReversing}
)

// settleReason is why an order's settlement, or its reversal, was or
// would be refused: the code in the person's words where the catalog
// holds it (the lane's words first), else the API's detail.
func settleReason(r gen.InternalOrderSettlementRunRefusal) *ui.SettleReason {
	k, ok := i18n.SettleProblems[r.Code]
	if !ok {
		k = i18n.Problems[r.Code]
	}
	return &ui.SettleReason{Message: k, Detail: r.Detail, Code: r.Code}
}

// settleEntryOf is a journal entry by its number, linked to its page for
// a person who may read entries.
func settleEntryOf(m me, id uuid.UUID, number string) *ui.SettleEntry {
	e := &ui.SettleEntry{Number: number}
	if m.may(permReadEntries) {
		e.Path = entryPath(id)
	}
	return e
}

// settleOrderOf is an internal order as the settlement pages head it.
func settleOrderOf(o gen.InternalOrder) ui.SettleOrder {
	return ui.SettleOrder{ID: o.ID.String(), Code: o.Code, Name: o.Name, Center: o.ResponsibleCostCenterCode, Path: ui.InternalOrderPath(o.ID.String()),
		Status: labelOf(settleOrderStatuses, o.Status)}
}

// settleNumber is a fiscal year or a period typed, and what is wrong
// with it: needed when it is empty.
func settleNumber(v string, lowest, highest int64, needed, invalid i18n.Key) (int32, i18n.Key) {
	if v == "" {
		return 0, needed
	}
	return numberIn(v, lowest, highest, invalid)
}

// settlePeriodOf is the fiscal year and period a form typed, with what is
// wrong with each. A period above twelve is a special one, which the API
// refuses in its words (controlling.period_not_regular).
func settlePeriodOf(year, period string) (y, p int32, yearErr, periodErr i18n.Key) {
	y, yearErr = settleNumber(year, 1900, 2999, i18n.SettleYearNeeded, i18n.SettleYearInvalid)
	p, periodErr = settleNumber(period, 1, 16, i18n.SettlePeriodNeeded, i18n.SettlePeriodInvalid)
	return y, p, yearErr, periodErr
}
