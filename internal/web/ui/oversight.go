package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Oversight (batch 135, lane oversight; ADR-0012, ADR-0011 As built
// T101a, ADR-0085): the background jobs (the tenant's long-running
// operations) with a job's page and its cancellation, and the audit
// evidence exports with the form that requests one, an export's page, its
// files' downloads and the check of the audit chain. The views are in
// oversight_jobs.go, oversight_evidence.go and oversight_form.go; their
// texts are the i18n keys that begin with Oversight.

// The jobs' pages: the list, a job's page and its cancellation's verb.
const (
	OversightJobsPath = "/operations"
	OversightCancel   = "cancel"
)

// The audit evidence's pages: the exports' list, the form that requests
// one and the check of the audit chain.
const (
	OversightExportsPath   = "/audit-exports"
	NewOversightExportPath = OversightExportsPath + "/new"
	OversightVerifyPath    = OversightExportsPath + "/verify"
)

// OversightJobPath is a job's page, OversightJobCancelPath where its
// cancellation is sent.
func OversightJobPath(id string) string { return OversightJobsPath + "/" + id }

func OversightJobCancelPath(id string) string { return OversightJobPath(id) + "/" + OversightCancel }

// OversightExportPath is an export's page, OversightExportFilePath one of
// its files' download (the manifest's among them).
func OversightExportPath(id string) string { return OversightExportsPath + "/" + id }

func OversightExportFilePath(id, name string) string {
	return OversightExportPath(id) + "/files/" + url.PathEscape(name)
}

// OversightJobsFor and OversightExportsFor are the lists as the query
// filters them.
func OversightJobsFor(q url.Values) string { return listPath(OversightJobsPath, q) }

func OversightExportsFor(q url.Values) string { return listPath(OversightExportsPath, q) }

// OversightPart names, in a job's or an export's address, the part of its
// page asked for alone: OversightPartStatus, its status while it is still
// to finish, which the page asks for every OversightPollSeconds.
const (
	OversightPart       = "part"
	OversightPartStatus = "status"
)

// OversightJobStatusPath and OversightExportStatusPath are the addresses
// a waiting page asks its status at.
func OversightJobStatusPath(id string) string {
	return OversightJobPath(id) + "?" + url.Values{OversightPart: {OversightPartStatus}}.Encode()
}

func OversightExportStatusPath(id string) string {
	return OversightExportPath(id) + "?" + url.Values{OversightPart: {OversightPartStatus}}.Encode()
}

// The lane's fields: the jobs' kind filter, an export's companies (the
// API's legal_entity_ids; its period is FieldFrom and FieldTo), and the
// range of the audit chain to check.
const (
	FieldOversightKind      = "kind"
	FieldOversightCompanies = "legal_entity_ids"
	FieldOversightFromSeq   = "from_seq"
	FieldOversightToSeq     = "to_seq"
)

// OversightJobRow is a job as the list shows it: its kind (Raw the API's
// <context>.<action>; Key its words where the workspace knows it), its
// status, its progress, who started it and when.
type OversightJobRow struct {
	Path    string
	Kind    Label
	Status  Label
	Done    int64
	Total   *int64
	By      Name
	Started time.Time
}

// OversightJobList is the jobs' list: its status tabs, the filters as
// chosen, whether the address's status is not one, a page of jobs and the
// next page's address, and the API's refusal in the table's place.
type OversightJobList struct {
	Tabs         []StatusTab
	Status, Kind string
	Invalid      bool
	Rows         []OversightJobRow
	More         string
	Refusal      *Refusal
}

// OversightChain is a check of the audit chain as the API reported it:
// whether every event and anchor verified, the last sequence number
// checked, the events and anchors checked, and the first that did not
// verify (nil when all did).
type OversightChain struct {
	Verified    bool
	LastSeq     int64
	Checked     int64
	Anchors     int64
	FirstBroken *int64
}

// OversightResult is one member of a job's result as the API wrote it:
// its name and its JSON value, shown as data.
type OversightResult struct {
	Name, Value string
}

// OversightAction is a job's cancellation: where it is sent, the CSRF
// token and the form's own key. The version it is sent at is read when it
// is sent, since a job's version moves with its progress.
type OversightAction struct {
	Action, CSRF, Key string
}

// OversightJobPage is a job's page: its kind, status (State the API's
// value; Running while it is still to finish), progress, who started it
// and when, who changed it last and when, the API resource it works on;
// once it has ended, the check of the audit chain it made (an
// audit.verify's), any other result as the API wrote it, or the problem
// that failed it; what was just done, the API's refusal of it, the
// cancellation for a person who may, and the audit evidence's list for a
// person who may read it.
type OversightJobPage struct {
	ID, Resource     string
	Kind, Status     Label
	State            string
	Running          bool
	Done             int64
	Total            *int64
	By, UpdatedBy    Name
	Started, Updated time.Time
	Chain            *OversightChain
	Result           []OversightResult
	Error            *Refusal
	Notice           i18n.Key
	Refusal          *Refusal
	Cancel           *OversightAction
	Exports          string
}

// OversightExportRow is an export as the list shows it: the companies it
// covers by code, its period, its status, who asked for it and when.
type OversightExportRow struct {
	Path      string
	Companies string
	From, To  time.Time
	Status    Label
	By        string
	Requested time.Time
}

// OversightExportList is the exports' list: its status tabs, the
// filters as chosen (the companies offered, nil when they could not be
// read), whether the address's status is not one, a page of exports and
// the next page's address, the API's refusal in the table's place, and
// the ways to request an export and to check the audit chain ("" for a
// person who may not).
type OversightExportList struct {
	Tabs        []StatusTab
	Status      string
	Companies   []Option
	Invalid     bool
	Rows        []OversightExportRow
	More        string
	Refusal     *Refusal
	New, Verify string
}

// OversightFile is a file of a completed export as its page lists it: its
// name, its download, its part (0 for a file within one part), its
// records (nil for the manifest), its size (nil for the manifest, whose
// size the API does not give) and its SHA-256.
type OversightFile struct {
	Name, Path, SHA256 string
	Part               int32
	Records            *int32
	Size               *int64
}

// OversightCounts are what a completed export holds: its audit events,
// journal entries and approval decisions.
type OversightCounts struct {
	Events, Entries, Decisions int32
}

// OversightExportPage is an export's page: the companies it covers by
// code, its period, its status (Queued until the exporter writes it), who
// asked for it and when, whether its audit events carry client addresses;
// completed, when, what it holds, the check of the audit chain and its
// files with the manifest first; failed, why; what was just done.
type OversightExportPage struct {
	ID, Companies, By string
	From, To          time.Time
	Status            Label
	Queued            bool
	Requested         time.Time
	Completed         *time.Time
	WithAddresses     bool
	Counts            *OversightCounts
	Chain             *OversightChain
	Files             []OversightFile
	Failure           *Refusal
	Notice            i18n.Key
}

// OversightChoice is a company the export's form offers by its id and
// name, and whether it is chosen.
type OversightChoice struct {
	Value, Text string
	Chosen      bool
}

// OversightExportForm is the form that requests an export. A person who
// may not request one is Barred. Otherwise the companies to choose from,
// what was typed and what is wrong with each field, the CSRF token and
// the form's key, and the API's refusal.
type OversightExportForm struct {
	Barred    bool
	Companies []OversightChoice
	Values    map[string]string
	Errors    map[string]FormSaid
	CSRF, Key string
	Refusal   *Refusal
}

// OversightVerifyForm is the form that checks the audit chain over a
// range of its sequence numbers, both optional. A person who may not check
// it is Barred.
type OversightVerifyForm struct {
	Barred    bool
	Values    map[string]string
	Errors    map[string]FormSaid
	CSRF, Key string
	Refusal   *Refusal
}
