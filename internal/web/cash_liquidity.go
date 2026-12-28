package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The cash screens of lane scrcash (PO 2026-12-22: a screen for every
// operation without one; ADR-0051, ADR-0052 §2, ADR-0085): the actuals
// and their statement lines (cash_actuals.go), the group's forecast
// (cash_group.go), the snapshots, their lines and exports
// (cash_snapshots.go). This file holds their
// routes, their inventory and the permissions their tabs and actions
// are hidden by, each the x-permission of the operation it calls.

// The permissions of the lane's tabs, links and forms.
const (
	permTakeSnapshot    = "cash.snapshot.take"
	permReadCashExports = "cash.export.read"
	permSendExport      = "cash.export.send"
	permCommentVariance = "cash.variance.comment"
	permReadMemos       = "cash.memo.read"
	permWriteMemos      = "cash.memo.write"
)

// liquidityRoutes routes the lane's pages; routes.go's screenRoutes calls
// it.
func (s *Server) liquidityRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.CashActualsPath, s.signedIn(s.cashActuals))
	route("GET "+ui.CashActualLinesPath, s.signedIn(s.cashActualLines))
	route("GET "+ui.CashGroupPath, s.signedIn(s.cashGroup))
	route("GET "+ui.CashSnapshotsPath, s.signedIn(s.cashSnapshots))
	route("GET "+ui.NewCashSnapshotPath, s.signedIn(s.newCashSnapshot))
	route("POST "+ui.NewCashSnapshotPath, s.signedIn(s.csrf(s.takeCashSnapshot)))
	route("GET "+ui.CashSnapshotsPath+"/{id}", s.signedIn(s.cashSnapshot))
	route("POST "+ui.CashSnapshotsPath+"/{id}/export", s.signedIn(s.csrf(s.exportCashSnapshot)))
	route("GET "+ui.CashSnapshotsPath+"/{id}/flows", s.signedIn(s.cashSnapshotFlows))
	route("GET "+ui.CashExportsPath, s.signedIn(s.cashExports))
	route("GET "+ui.CashExportsPath+"/{id}", s.signedIn(s.cashExport))
	route("GET "+ui.CashVariancePath, s.signedIn(s.cashVariance))
	route("GET "+ui.CashVarianceDocumentsPath, s.signedIn(s.cashVarianceDocuments))
	route("GET "+ui.CashCommentsPath, s.signedIn(s.cashComments))
	route("GET "+ui.NewCashCommentPath, s.signedIn(s.newCashComment))
	route("POST "+ui.NewCashCommentPath, s.signedIn(s.csrf(s.createCashComment)))
	route("GET "+ui.CashCommentsPath+"/{id}", s.signedIn(s.cashComment))
	route("POST "+ui.CashCommentsPath+"/{id}/{verb}", s.signedIn(s.csrf(s.decideComment)))
	route("GET "+ui.CashMemosPath, s.signedIn(s.cashMemos))
	route("GET "+ui.NewCashMemoPath, s.signedIn(s.newCashMemo))
	route("POST "+ui.NewCashMemoPath, s.signedIn(s.csrf(s.createCashMemo)))
	route("GET "+ui.CashMemoUploadPath, s.signedIn(s.memoUpload))
	route("POST "+ui.CashMemoUploadPath, s.signedIn(s.csrfUpload(s.uploadMemos)))
	route("GET "+ui.CashMemosPath+"/{id}", s.signedIn(s.cashMemo))
	route("GET "+ui.CashMemosPath+"/{id}/edit", s.signedIn(s.editCashMemo))
	route("POST "+ui.CashMemosPath+"/{id}/edit", s.signedIn(s.csrf(s.updateCashMemo)))
	route("POST "+ui.CashMemosPath+"/{id}/{verb}", s.signedIn(s.csrf(s.decideMemo)))
}

// liquidityScreens are the operations each of the lane's routes calls, by
// its pattern; operations.go's Screens takes them in. The actuals read
// the company's date today for their default range.
var liquidityScreens = map[string][]Operation{
	"GET " + ui.CashActualsPath:        {opMe, opCompanies, opToday, {ID: "getCashActuals", HiddenBy: permReadCashForecast}},
	"GET " + ui.CashActualLinesPath:    {opMe, opCompanies, opToday, {ID: "listCashActualLines", HiddenBy: permReadCashForecast}, opPickList},
	"GET " + ui.CashGroupPath:          {opMe, {ID: "getGroupLiquidityForecast", HiddenBy: permReadCashForecast}},
	"GET " + ui.CashSnapshotsPath:      {opMe, opCompanies, {ID: "listCashSnapshots", HiddenBy: permReadCashForecast}},
	"GET " + ui.NewCashSnapshotPath:    {opMe, opCompanies},
	"POST " + ui.NewCashSnapshotPath:   {opMe, opCompanies, {ID: "takeCashSnapshot", HiddenBy: permTakeSnapshot, HumanOnly: true}},
	"GET /cash/snapshots/{id}":         opSnapshot,
	"POST /cash/snapshots/{id}/export": append([]Operation{{ID: "createCashExport", HiddenBy: permSendExport, HumanOnly: true}}, opSnapshot...),
	"GET /cash/snapshots/{id}/flows":   {opMe, {ID: "listCashSnapshotFlows", HiddenBy: permReadCashForecast}, opPickList},
	"GET " + ui.CashExportsPath:        {opMe, opCompanies, {ID: "listCashExports", HiddenBy: permReadCashExports}},
	"GET /cash/exports/{id}":           {opMe, {ID: "getCashExport", HiddenBy: permReadCashExports}},
	// The variance reads the company's date today for its default days.
	"GET " + ui.CashVariancePath:          {opMe, opCompanies, opToday, opVariance},
	"GET " + ui.CashVarianceDocumentsPath: {opMe, opCompanies, {ID: "listForecastVarianceDocuments", HiddenBy: permReadCashForecast}, opPickList},
	"GET " + ui.CashCommentsPath:          {opMe, opCompanies, {ID: "listForecastVarianceComments", HiddenBy: permReadCashForecast}},
	"GET " + ui.NewCashCommentPath:        {opMe, opCompanies},
	"POST " + ui.NewCashCommentPath: {opMe, opCompanies,
		{ID: "createForecastVarianceComment", HiddenBy: permCommentVariance, HumanOnly: true}},
	"GET /cash/variance/comments/{id}": {opMe, opCompanies, opComment},
	"POST /cash/variance/comments/{id}/{verb}": {opMe, opCompanies, opComment,
		{ID: "acceptForecastVarianceCommentProposal", HiddenBy: permCommentVariance, HumanOnly: true},
		{ID: "rejectForecastVarianceCommentProposal", HiddenBy: permCommentVariance, HumanOnly: true}},
	"GET " + ui.CashMemosPath:      {opMe, opCompanies, {ID: "listMemoRecords", HiddenBy: permReadMemos}},
	"GET " + ui.NewCashMemoPath:    {opMe, opCompanies, opBanks, opPickList},
	"POST " + ui.NewCashMemoPath:   {opMe, opCompanies, opBanks, opPickList, {ID: "createMemoRecord", HiddenBy: permWriteMemos, HumanOnly: true}},
	"GET " + ui.CashMemoUploadPath: {opMe, opCompanies},
	"POST " + ui.CashMemoUploadPath: {opMe, opCompanies,
		{ID: "uploadMemoRecords", HiddenBy: permWriteMemos, HumanOnly: true}},
	"GET /cash/memo-records/{id}":      {opMe, opCompanies, opMemo},
	"GET /cash/memo-records/{id}/edit": {opMe, opBanks, opMemo, opPickList},
	"POST /cash/memo-records/{id}/edit": {opMe, opBanks, opMemo, opPickList,
		{ID: "updateMemoRecord", HiddenBy: permWriteMemos, HumanOnly: true}},
	"POST /cash/memo-records/{id}/{verb}": {opMe, opCompanies, opMemo,
		{ID: "acceptMemoRecordProposal", HiddenBy: permWriteMemos, HumanOnly: true},
		{ID: "rejectMemoRecordProposal", HiddenBy: permWriteMemos, HumanOnly: true},
		{ID: "realiseMemoRecord", HiddenBy: permWriteMemos, HumanOnly: true},
		{ID: "cancelMemoRecord", HiddenBy: permWriteMemos, HumanOnly: true}},
}

// The variance's, its comments' and the memo records' calls.
var (
	opVariance = Operation{ID: "getLiquidityForecastVariance", HiddenBy: permReadCashForecast}
	opComment  = Operation{ID: "getForecastVarianceComment", HiddenBy: permReadCashForecast}
	opMemo     = Operation{ID: "getMemoRecord", HiddenBy: permReadMemos}
	opBanks    = Operation{ID: "listHouseBanks", HiddenBy: permReadStatements, Lookup: true}
)

// opSnapshot are the calls of a snapshot's page: the snapshot, and the
// treasury channels its export offers.
var opSnapshot = []Operation{opMe, {ID: "getCashSnapshot", HiddenBy: permReadCashForecast},
	{ID: "listConnectors", HiddenBy: permReadConnectors, Lookup: true}}
