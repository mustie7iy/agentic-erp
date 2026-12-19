package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Oversight (batch 135, lane oversight; ADR-0012, ADR-0011 As built
// T101a, ADR-0085): the tenant's background jobs (its long-running
// operations: their list, a job's page with what it left, and its
// cancellation) and the audit evidence for external auditors (the
// exports' list, the form that requests one, an export's page with its
// files' downloads, and the check of the audit chain, which runs as a
// job). This file is the lane's routes, inventory and the words it shares;
// the jobs are in oversight_jobs.go, the exports in oversight_evidence.go
// and the two forms in oversight_form.go. routes.go and operations.go call
// them.
//
// What a person may see or do is the API's to decide (ADR-0052 §7): the
// pages hide an action by its operation's x-permission and show the
// API's refusal by its code. The evidence exports are human-only (x-agent:
// false). An export's audit events may carry people's client addresses,
// which the API hands only to a person who also reads audit events
// (audit.client_addresses_withheld otherwise): every file is downloaded
// as the API answers it, streamed and never cached, and its refusal is
// shown on a page of its own.

// The lane's permissions: requesting and reading the evidence exports,
// and checking the audit chain. The jobs' are operations.go's
// permReadOperations and permCancelOperations.
const (
	permOversightExport = "audit.evidence.export"
	permOversightVerify = "audit.chain.verify"
)

// oversightPageSize is how many jobs or exports a page shows.
const oversightPageSize = 25

// The lane's operations.
var (
	opOversightJobs    = Operation{ID: "listOperations", HiddenBy: permReadOperations}
	opOversightCancel  = Operation{ID: "cancelOperation", HiddenBy: permCancelOperations}
	opOversightExports = Operation{ID: "listAuditEvidenceExports", HiddenBy: permOversightExport, HumanOnly: true}
	opOversightExport  = Operation{ID: "getAuditEvidenceExport", HiddenBy: permOversightExport, HumanOnly: true}
	opOversightFile    = Operation{ID: "getAuditEvidenceExportFile", HiddenBy: permOversightExport, HumanOnly: true}
	opOversightCreate  = Operation{ID: "createAuditEvidenceExport", HiddenBy: permOversightExport, HumanOnly: true}
	opOversightVerify  = Operation{ID: "verifyAuditChain", HiddenBy: permOversightVerify}
	opOversightJob     = []Operation{opMe, opOperation, opNames}
)

// oversightRoutes routes the lane's pages; routes.go's screenRoutes calls
// it.
func (s *Server) oversightRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.OversightJobsPath, s.signedIn(s.oversightJobList))
	route("GET "+ui.OversightJobsPath+"/{id}", s.signedIn(s.oversightJobDocument))
	route("POST "+ui.OversightJobsPath+"/{id}/"+ui.OversightCancel, s.signedIn(s.csrf(s.oversightJobCancel)))
	route("GET "+ui.OversightExportsPath, s.signedIn(s.oversightExportList))
	route("GET "+ui.NewOversightExportPath, s.signedIn(s.oversightExportNew))
	route("POST "+ui.NewOversightExportPath, s.signedIn(s.csrf(s.oversightExportCreate)))
	route("GET "+ui.OversightVerifyPath, s.signedIn(s.oversightVerifyNew))
	route("POST "+ui.OversightVerifyPath, s.signedIn(s.csrf(s.oversightVerify)))
	route("GET "+ui.OversightExportsPath+"/{id}", s.signedIn(s.oversightExportDocument))
	route("GET "+ui.OversightExportsPath+"/{id}/files/{name}", s.signedIn(s.oversightExportFile))
}

// oversightScreens are the operations each of the lane's routes calls,
// by its pattern; operations.go's Screens takes them in. A cancellation
// reads the job first, for the version it is sent at, and a refused one
// draws the job's page again; a refused export's form reads the companies
// again.
var oversightScreens = map[string][]Operation{
	"GET /operations":                      {opMe, opOversightJobs, opNames},
	"GET /operations/{id}":                 opOversightJob,
	"POST /operations/{id}/cancel":         append([]Operation{opOversightCancel}, opOversightJob...),
	"GET /audit-exports":                   {opMe, opCompanies, opOversightExports},
	"GET /audit-exports/new":               {opMe, opCompanies, opToday},
	"POST /audit-exports/new":              {opOversightCreate, opMe, opCompanies},
	"GET /audit-exports/verify":            {opMe},
	"POST /audit-exports/verify":           {opOversightVerify, opMe},
	"GET /audit-exports/{id}":              {opMe, opOversightExport},
	"GET /audit-exports/{id}/files/{name}": {opMe, opOversightFile},
}

// The jobs' status tabs in order, every status first (the list's
// default); their words are the payment run progress's
// (operationStatuses).
var oversightJobViews = []string{"", "queued", "running", "succeeded", "failed", "cancelled"}

// oversightKinds are the words of the jobs' kinds the workspace knows; a
// kind without words here is shown by its code.
var oversightKinds = map[string]i18n.Key{
	"audit.verify":                   i18n.OversightKindVerify,
	"payments.propose":               i18n.OversightKindPropose,
	"payments.release":               i18n.OversightKindRelease,
	"payments.transmit":              i18n.OversightKindTransmit,
	"payables.capture":               i18n.OversightKindPayablesCapture,
	"sales.capture":                  i18n.OversightKindSalesCapture,
	"config.simulate":                i18n.OversightKindSimulate,
	"mrp.run":                        i18n.OversightKindMrp,
	"controlling.settle":             i18n.OversightKindSettle,
	"controlling.reverse_settlement": i18n.OversightKindReverseSettlement,
	"assets.depreciate":              i18n.OversightKindDepreciate,
	"consolidation.run":              i18n.OversightKindConsolidate,
	"einvoicing.send":                i18n.OversightKindEInvoiceSend,
	"einvoicing.fetch":               i18n.OversightKindEInvoiceFetch,
	"einvoicing.tax_data":            i18n.OversightKindEInvoiceTaxData,
	"tax.audit_file":                 i18n.OversightKindTaxAuditFile,
	"integration.migrate":            i18n.OversightKindMigrate,
	"integration.reconcile":          i18n.OversightKindReconcile,
	"agents.run":                     i18n.OversightKindAgentRun,
}

// The exports' status tabs in order, every status first, and their
// words.
var (
	oversightExportViews    = []string{"", "queued", "completed", "failed"}
	oversightExportStatuses = map[string]i18n.Key{"queued": i18n.OversightExportQueued, "completed": i18n.OversightExportCompletedStatus,
		"failed": i18n.OversightExportFailed}
)

// oversightFailures are the words of the problems that fail an export
// (its failure_code): not an answer to a call, so no problem map of the
// catalog; a code without words here is said by its code.
var oversightFailures = map[string]i18n.Key{
	"identity.principal_blocked": i18n.OversightFailureBlocked,
	"audit.evidence_changed":     i18n.OversightFailureChanged,
	"audit.evidence_too_large":   i18n.OversightFailureTooLarge,
}

// The notices of what was just done, on a job's and an export's page, by
// the address's done.
var oversightDone = map[string]i18n.Key{"cancelled": i18n.OversightDoneCancelled, "verified": i18n.OversightDoneVerified,
	"requested": i18n.OversightDoneRequested}
