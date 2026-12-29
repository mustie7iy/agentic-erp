package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Revenue contracts (list, a confirmed sales order's new contract, page
// with schedule, obligations of a draft, activation) and revenue
// recognition runs (batch 122, lane revrec; ADR-0068, ADR-0085). A run
// posts to the ledger. This file is the lane's: its routes, its
// permissions and its inventory. The contracts' list and page are in
// revrec_contracts.go, the new contract in revrec_new.go, the
// obligations' form in revrec_edit.go, the runs in revrec_runs.go.
// routes.go and operations.go already call both and need no further
// change.
//
// Every write sends the form's own idempotency key, so a resubmit or a
// double click replays the first answer and never creates, activates or
// posts twice; a change and an activation send the contract's ETag as
// If-Match. A form the screen's own checks refuse keeps its key; one the
// API refuses is drawn with a fresh key (keptOrNew), since the API
// replays its refusal under the key it was sent. Amounts are the API's
// decimal strings, shown as written: the workspace allocates, sums and
// rounds nothing (ADR-0005).

// revRecRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) revRecRoutes(route func(string, http.HandlerFunc)) {
	contract := ui.RevenueContractsPath + "/{id}"
	route("GET "+ui.RevenueContractsPath, s.signedIn(s.revRecList))
	route("GET "+ui.NewRevenueContractPath, s.signedIn(s.revRecNew))
	route("POST "+ui.NewRevenueContractPath, s.signedIn(s.csrf(s.revRecCreate)))
	route("GET "+contract, s.signedIn(s.revRecDoc))
	route("GET "+contract+"/"+ui.RevRecEdit, s.signedIn(s.revRecEditForm))
	route("POST "+contract+"/"+ui.RevRecEdit, s.signedIn(s.csrf(s.revRecSave)))
	route("POST "+contract+"/"+ui.RevRecActivate, s.signedIn(s.csrf(s.revRecActivate)))
	route("GET "+ui.RevenueRunsPath, s.signedIn(s.revRecRunList))
	route("GET "+ui.NewRevenueRunPath, s.signedIn(s.revRecRunNew))
	route("POST "+ui.NewRevenueRunPath, s.signedIn(s.csrf(s.revRecRunPost)))
	route("GET "+ui.RevenueRunsPath+"/{id}", s.signedIn(s.revRecRunDoc))
	route("POST "+ui.RevenueRunsPath+"/{id}/"+ui.RevRecRunReverseVerb, s.signedIn(s.csrf(s.revRecRunReverse)))
}

// The lane's permissions besides permWriteRevenue (operations.go): the
// contracts' and runs' read, a contract's activation, and a recognition
// run, which posts.
const (
	permRevRecRead     = "revenue.contract.read"
	permRevRecActivate = "revenue.contract.activate"
	permRevRecRun      = "revenue.recognition.run"
)

// The lane's reads, a page's at most six (ADR-0052 §10): the contracts'
// list names the companies; a sales order's new contract looks the
// order's contract up and reads the order; a contract's page reads the
// contract, an active one's schedule on its tab, and who created it; its
// form reads the contract; the runs' list names the companies and who
// ran each; the new run's form lists the companies and its company's year
// today; a run's page reads the run and who ran it.
var (
	opRevRecContract     = Operation{ID: "getRevenueContract", HiddenBy: permRevRecRead}
	opRevRecContracts    = Operation{ID: "listRevenueContracts", HiddenBy: permRevRecRead}
	opRevRecListPage     = []Operation{opMe, opRevRecContracts, opCompanies}
	opRevRecNewPage      = []Operation{opMe, opRevRecContracts, {ID: "getSalesOrder", HiddenBy: permReadSalesOrders}}
	opRevRecDocPage      = []Operation{opMe, opRevRecContract, {ID: "getRevenueSchedule", HiddenBy: permRevRecRead}, opNames}
	opRevRecEditPage     = []Operation{opMe, opRevRecContract}
	opRevRecRunListPage  = []Operation{opMe, {ID: "listRevenueRecognitionRuns", HiddenBy: permRevRecRead}, opCompanies, opNames}
	opRevRecRunFormPage  = []Operation{opMe, opCompanies, opToday, opPickList}
	opRevRecRunPage      = []Operation{opMe, {ID: "getRevenueRecognitionRun", HiddenBy: permRevRecRead}, opNames}
	opRevRecCreate       = Operation{ID: "createRevenueContract", HiddenBy: permWriteRevenue, HumanOnly: true}
	opRevRecUpdate       = Operation{ID: "updateRevenueContract", HiddenBy: permWriteRevenue, HumanOnly: true}
	opRevRecActivateCall = Operation{ID: "activateRevenueContract", HiddenBy: permRevRecActivate, HumanOnly: true}
	opRevRecRunCall      = Operation{ID: "createRevenueRecognitionRun", HiddenBy: permRevRecRun, HumanOnly: true}
)

// revRecScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var revRecScreens = map[string][]Operation{
	"GET /revenue-contracts":                opRevRecListPage,
	"GET /revenue-contracts/new":            opRevRecNewPage,
	"POST /revenue-contracts/new":           append([]Operation{opRevRecCreate}, opRevRecNewPage...),
	"GET /revenue-contracts/{id}":           opRevRecDocPage,
	"GET /revenue-contracts/{id}/edit":      opRevRecEditPage,
	"POST /revenue-contracts/{id}/edit":     append([]Operation{opRevRecUpdate}, opRevRecEditPage...),
	"POST /revenue-contracts/{id}/activate": append([]Operation{opRevRecActivateCall}, opRevRecDocPage...),
	"GET /revenue-runs":                     opRevRecRunListPage,
	"GET /revenue-runs/new":                 opRevRecRunFormPage,
	"POST /revenue-runs/new":                append([]Operation{opRevRecRunCall}, opRevRecRunFormPage...),
	"GET /revenue-runs/{id}":                opRevRecRunPage,
	"POST /revenue-runs/{id}/reverse": append([]Operation{{ID: "reverseRevenueRecognitionRun", HiddenBy: permRevRecRun, HumanOnly: true}},
		opRevRecRunPage...),
}

// revRecPageSize is how many contracts, runs or a run's postings a page
// shows.
const revRecPageSize = 25

// The open enumerations the catalog names: the contracts' statuses (the
// list's tabs, drafts first, then every one), the obligations' timings,
// and the notices of what was just done.
var (
	revRecStatuses = map[string]i18n.Key{"draft": i18n.RevRecStatusDraft, "active": i18n.RevRecStatusActive}
	revRecTimings  = map[string]i18n.Key{ui.RevRecPointInTime: i18n.RevRecTimingPoint, ui.RevRecOverTime: i18n.RevRecTimingOver}
	revRecTabs     = []struct {
		status string
		label  i18n.Key
	}{{"", i18n.RevRecStatusDraft}, {"active", i18n.RevRecStatusActive}, {revRecAll, i18n.RevRecStatusAll}}
	revRecDone = map[string]i18n.Key{"created": i18n.RevRecDoneCreated, "exists": i18n.RevRecDoneExists, "changed": i18n.RevRecDoneChanged,
		"activated": i18n.RevRecDoneActivated, "posted": i18n.RevRecDonePosted,
		"reversed": i18n.RevRecDoneReversed}
)

// revRecAll is the list's tab of every status.
const revRecAll = "all"
