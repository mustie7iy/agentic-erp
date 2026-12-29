package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Depreciation runs (preview, start, the run's page), the asset history
// sheet and the assets' order expenses (batch 122, lane deprruns;
// ADR-0057 §6, §7, §9, ADR-0085). A run posts depreciation for a period
// of a company in one ledger. This file is the lane's: its routes, its
// permission and its inventory. The runs' list and a run's page are in
// deprruns_runs.go, the new run in deprruns_new.go, the sheet and the
// order expenses in deprruns_sheet.go. routes.go and operations.go
// already call both and need no further change.
//
// The start sends the form's own idempotency key, so a resubmit or a
// double click replays the first answer and never starts two runs; a
// form the screen's own checks refuse keeps its key, one the API refuses
// is drawn with a fresh key, since the API replays its refusal under the
// key it was sent (keptOrNew). A run runs in the background: its page
// asks for its status every two seconds until it has ended.

// deprRunRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) deprRunRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.DepreciationRunsPath, s.signedIn(s.deprRunList))
	route("GET "+ui.NewDepreciationRunPath, s.signedIn(s.deprRunNew))
	route("POST "+ui.NewDepreciationRunPath, s.signedIn(s.csrf(s.deprRunStart)))
	route("GET "+ui.DepreciationRunsPath+"/{id}", s.signedIn(s.deprRunDoc))
	route("GET "+ui.AssetHistorySheetPath, s.signedIn(s.deprRunSheet))
	route("GET "+ui.AssetHistorySheetCSV, s.signedIn(s.deprRunSheetCSV))
	route("GET "+ui.AssetOrderExpensesPath, s.signedIn(s.deprRunExpenses))
}

// permDeprRunStart is the x-permission of startDepreciationRun.
const permDeprRunStart = "assets.depreciation.run"

// The lane's reads, a page's at most six (ADR-0052 §10): the runs' list
// names the companies, the ledgers and who started each run; the new
// run's form lists the companies, the ledgers, its company's year and,
// asked for a period, the preview (a POST used as a read); a run's page
// reads the run and who started it; the sheet and the order expenses
// list the companies (the sheet the ledgers too) and the company's year.
// The fiscal years and periods a page chooses from are opPickList.
var (
	opDeprRunSheet    = Operation{ID: "getAssetHistorySheet", HiddenBy: permReadAssets}
	opDeprRunList     = []Operation{opMe, {ID: "listDepreciationRuns", HiddenBy: permReadAssets}, opCompanies, opLedgers, opNames, opPickList}
	opDeprRunNew      = []Operation{opMe, opCompanies, opLedgers, opToday, {ID: "previewDepreciationRun", HiddenBy: permReadAssets}, opPickList}
	opDeprRunPage     = []Operation{opMe, {ID: "getDepreciationRun", HiddenBy: permReadAssets}, opNames}
	opDeprRunSheetFor = []Operation{opMe, opCompanies, opLedgers, opToday, opDeprRunSheet, opPickList}
)

// deprRunScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var deprRunScreens = map[string][]Operation{
	"GET /depreciation-runs":       opDeprRunList,
	"GET /depreciation-runs/new":   opDeprRunNew,
	"POST /depreciation-runs/new":  append([]Operation{{ID: "startDepreciationRun", HiddenBy: permDeprRunStart, HumanOnly: true}}, opDeprRunNew...),
	"GET /depreciation-runs/{id}":  opDeprRunPage,
	"GET /asset-history-sheet":     opDeprRunSheetFor,
	"GET /asset-history-sheet.csv": {opMe, opToday, paged(opDeprRunSheet)},
	"GET /asset-order-expenses":    {opMe, opCompanies, opToday, {ID: "getAssetOrderExpenses", HiddenBy: permReadAssets}, opPickList},
}

// deprRunPageSize is how many runs, assets or sheet rows a page shows.
const deprRunPageSize = 25

// The open enumerations the catalog names: the runs' and their batches'
// statuses, the list's tabs (every one first), the problems that fail a
// run in the person's words (not the API's answers to a call, so no
// problem map: a code they do not name is shown by the API's detail),
// and the notices of what was just done.
var (
	deprRunStatuses = map[string]i18n.Key{"queued": i18n.DeprRunStatusQueued, "running": i18n.DeprRunStatusRunning, "posted": i18n.DeprRunStatusPosted,
		"failed": i18n.DeprRunStatusFailed}
	deprRunTabs   = []string{"", "queued", "running", "posted", "failed"}
	deprRunErrors = map[string]i18n.Key{"assets.run_cancelled": i18n.DeprRunErrorCancelled, "platform.internal": i18n.DeprRunErrorInternal}
	deprRunDone   = map[string]i18n.Key{"started": i18n.DeprRunDoneStarted}
)

// deprRunEntryOf is a batch's journal entry by its document number,
// linked to its page for a person who may read entries; nil before the
// batch posted.
func deprRunEntryOf(m me, b gen.DepreciationRunBatch) *ui.SettleEntry {
	id, ok := b.JournalEntryID.Get()
	if !ok {
		return nil
	}
	return settleEntryOf(m, id, b.DocumentNumber.Or(""))
}

// deprRunLedgerText is a ledger by its code and name, as the API names it
// on a run, a preview or a sheet.
func deprRunLedgerText(code, name string) string { return code + " " + name }

// deprRunCompany is the company chosen in the address, parsed; ok is
// false when it is not one.
func deprRunCompany(v string) (uuid.UUID, bool) {
	id, err := uuid.Parse(v)
	return id, err == nil
}
