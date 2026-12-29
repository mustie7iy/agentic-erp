package web

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Records (batch 135, lane records; ADR-0079, ADR-0085): the retention
// status of a company's documents (getRetentionStatus), the legal holds
// (list, place, a hold's page, release) and the archiving runs (list,
// start, a run's page polled while it is queued, its file downloaded as
// the API answers). The compliance officer's screens: what is kept, what
// must not be changed while an audit, a dispute or litigation runs, and
// which closed year past retention was written to an archive. A
// security lane: the holds' reads and writes and the archiving runs'
// start and file are x-agent: false, so human-only; each write is hidden
// from a person without its x-permission and refused only by the API,
// whose code is shown; the file is streamed as the API answers it and
// never cached. The personal data operations (inventory, deletion runs)
// are not built here: a slice of their own, reviewed by the product
// owner (January). This file is the lane's routes, inventory and what
// its pages share; the retention status is in records_retention.go, the
// holds in records_holds.go and records_holdform.go, the runs in
// records_runs.go and records_runform.go.

// The lane's permissions, each an operation's x-permission
// (TestRecordsPermissions holds them to the contract).
const (
	permRecordsRead    = "records.retention.read"
	permRecordsHold    = "records.legal_hold.manage"
	permRecordsArchive = "records.archive.run"
)

// recordsPageSize is how many holds or runs a page shows.
const recordsPageSize = 25

// The lane's operations: the holds' and the runs' reads and writes.
var (
	opRecordsStatus  = Operation{ID: "getRetentionStatus", HiddenBy: permRecordsRead}
	opRecordsHolds   = Operation{ID: "listLegalHolds", HiddenBy: permRecordsRead, HumanOnly: true}
	opRecordsHold    = Operation{ID: "getLegalHold", HiddenBy: permRecordsRead, HumanOnly: true}
	opRecordsPlace   = Operation{ID: "createLegalHold", HiddenBy: permRecordsHold, HumanOnly: true}
	opRecordsRelease = Operation{ID: "releaseLegalHold", HiddenBy: permRecordsHold, HumanOnly: true}
	opRecordsRuns    = Operation{ID: "listArchivingRuns", HiddenBy: permRecordsArchive}
	opRecordsRun     = Operation{ID: "getArchivingRun", HiddenBy: permRecordsArchive}
	opRecordsStart   = Operation{ID: "createArchivingRun", HiddenBy: permRecordsArchive, HumanOnly: true}
	opRecordsFile    = Operation{ID: "getArchivingRunFile", HiddenBy: permRecordsArchive, HumanOnly: true}
	// A hold of a business partner names it by its number, which the
	// form looks up (the contract's partner_id).
	opRecordsPartner = Operation{ID: "listBusinessPartners", Lookup: true}
)

// recordRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) recordRoutes(route func(string, http.HandlerFunc)) {
	hold, run := ui.LegalHoldsPath+"/{id}", ui.ArchivingRunsPath+"/{id}"
	route("GET "+ui.RetentionPath, s.signedIn(s.recordsRetention))
	route("GET "+ui.LegalHoldsPath, s.signedIn(s.recordsHoldList))
	route("GET "+ui.NewLegalHoldPath, s.signedIn(s.recordsHoldNew))
	route("POST "+ui.NewLegalHoldPath, s.signedIn(s.csrf(s.recordsHoldCreate)))
	route("GET "+hold, s.signedIn(s.recordsHoldDoc))
	route("POST "+hold+"/"+ui.RecordsRelease, s.signedIn(s.csrf(s.recordsHoldRelease)))
	route("GET "+ui.ArchivingRunsPath, s.signedIn(s.recordsRunList))
	route("GET "+ui.NewArchivingRunPath, s.signedIn(s.recordsRunNew))
	route("POST "+ui.NewArchivingRunPath, s.signedIn(s.csrf(s.recordsRunCreate)))
	route("GET "+run, s.signedIn(s.recordsRunDoc))
	route("GET "+run+"/"+ui.RecordsFile, s.signedIn(s.recordsRunFile))
}

// recordsScreens are the operations each of the lane's routes calls, by
// its pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A refused
// write draws its form or the hold's page again, so it lists their
// reads after its write.
var recordsScreens = map[string][]Operation{
	"GET /retention":                 {opMe, opCompanies, opRecordsStatus},
	"GET /legal-holds":               {opMe, opRecordsHolds, opCompanies, opPickList},
	"GET /legal-holds/new":           {opMe, opCompanies, opPickList},
	"POST /legal-holds/new":          {opRecordsPlace, opMe, opCompanies, opRecordsPartner, opPickList},
	"GET /legal-holds/{id}":          {opMe, opRecordsHold},
	"POST /legal-holds/{id}/release": {opRecordsRelease, opMe, opRecordsHold},
	"GET /archiving-runs":            {opMe, opRecordsRuns, opCompanies, opPickList},
	"GET /archiving-runs/new":        {opMe, opCompanies, opPickList},
	"POST /archiving-runs/new":       {opRecordsStart, opMe, opCompanies, opPickList},
	"GET /archiving-runs/{id}":       {opMe, opRecordsRun},
	"GET /archiving-runs/{id}/file":  {opMe, opRecordsFile},
}

// recordsDone are the notices of what was just done, by the address's
// done.
var recordsDone = map[string]i18n.Key{"placed": i18n.RecordsDonePlaced, "released": i18n.RecordsDoneReleased,
	"queued": i18n.RecordsDoneQueued, "existing": i18n.RecordsDoneExisting}

// recordsScopes are the holds' scopes in the pages' words.
var recordsScopes = enumKeys(ui.RecordsScopes)

// recordsTabs are a list's status tabs, the first the list's default,
// each keeping the other filters and starting at the first page.
func recordsTabs(list func(url.Values) string, q url.Values, tabs []accessRoleTab) []ui.StatusTab {
	return accessRoleStatusTabs(list, q, tabs)
}

// recordsCompanyPath is a company's page for a reader of companies, ""
// otherwise.
func recordsCompanyPath(m me, id uuid.UUID) string {
	if !m.may(permReadCompanies) {
		return ""
	}
	return ui.CompanyPath(id.String())
}

// recordsRetentionOf is a company's retention status of journal entries,
// where a year of it is looked at from a hold or a run.
func recordsRetentionOf(m me, company uuid.UUID) string {
	if !m.may(permRecordsRead) {
		return ""
	}
	return ui.RetentionFor(url.Values{ui.FieldCompany: {company.String()}, ui.FieldRecordsKind: {"journal_entry"}})
}

// recordsYearQuery is the query of a company's fiscal year.
func recordsYearQuery(company string, year int32) url.Values {
	return url.Values{ui.FieldCompany: {company}, ui.FieldYear: {strconv.FormatInt(int64(year), 10)}}
}
