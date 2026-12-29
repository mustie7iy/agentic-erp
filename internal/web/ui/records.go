package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Records (batch 135, lane records; ADR-0079, ADR-0085): the retention
// status of a company's documents, the legal holds that keep a business
// partner or a fiscal year as it is, and the archiving runs that write a
// closed year past retention to a file. The texts are the i18n keys that
// begin with Records, its names too. The legal holds and the archiving
// runs' writes and file are human-only (x-agent: false); the personal
// data operations are not screens here (January, a slice of their own).

// RetentionPath is the retention status of a company's documents.
const RetentionPath = "/retention"

// RetentionFor is the retention status as the query chooses it.
func RetentionFor(q url.Values) string { return listPath(RetentionPath, q) }

// LegalHoldsPath is the legal holds' list.
const LegalHoldsPath = "/legal-holds"

// NewLegalHoldPath is the form that places a legal hold.
const NewLegalHoldPath = LegalHoldsPath + "/new"

// LegalHoldPath is a legal hold's page.
func LegalHoldPath(id string) string { return LegalHoldsPath + "/" + id }

// LegalHoldReleasePath is a legal hold's release.
func LegalHoldReleasePath(id string) string { return LegalHoldPath(id) + "/" + RecordsRelease }

// LegalHoldsFor is the legal holds' list as the query filters it.
func LegalHoldsFor(q url.Values) string { return listPath(LegalHoldsPath, q) }

// NewLegalHoldFor is the new hold's form filled in as the query says (a
// year of the retention status).
func NewLegalHoldFor(q url.Values) string { return listPath(NewLegalHoldPath, q) }

// ArchivingRunsPath is the archiving runs' list.
const ArchivingRunsPath = "/archiving-runs"

// NewArchivingRunPath is the form that starts an archiving run.
const NewArchivingRunPath = ArchivingRunsPath + "/new"

// ArchivingRunPath is an archiving run's page.
func ArchivingRunPath(id string) string { return ArchivingRunsPath + "/" + id }

// ArchivingRunStatusPath is what a queued run's page asks for while it
// waits: the run's status alone.
func ArchivingRunStatusPath(id string) string {
	return ArchivingRunPath(id) + "?" + RecordsView + "=" + RecordsViewStatus
}

// ArchivingRunFilePath is a completed run's file, or its part (from 1)
// when the file is written in parts; part 0 is the whole file.
func ArchivingRunFilePath(id string, part int32) string {
	p := ArchivingRunPath(id) + "/" + RecordsFile
	if part > 0 {
		p += "?" + FieldRecordsPart + "=" + strconv.FormatInt(int64(part), 10)
	}
	return p
}

// ArchivingRunsFor is the runs' list as the query filters it.
func ArchivingRunsFor(q url.Values) string { return listPath(ArchivingRunsPath, q) }

// NewArchivingRunFor is the new run's form filled in as the query says
// (a year of the retention status).
func NewArchivingRunFor(q url.Values) string { return listPath(NewArchivingRunPath, q) }

// The segments after a hold's and a run's paths, and the run page's view
// of its status alone.
const (
	RecordsRelease    = "release"
	RecordsFile       = "file"
	RecordsView       = "view"
	RecordsViewStatus = "status"
)

// The lane's fields, by the names its forms and filters send them under;
// the company is FieldCompany, the year FieldYear, the status FieldStatus.
const (
	FieldRecordsKind    = "document_kind"
	FieldRecordsScope   = "scope"
	FieldRecordsPartner = "partner_number"
	FieldRecordsReason  = "reason"
	FieldRecordsPart    = "part"
)

// The values of the API's open enumerations the screens name, in the
// order the filters and forms offer them; another is shown as written.
var (
	RecordsKinds       = []EnumValue{{"journal_entry", i18n.RecordsKindJournal}, {"personal_data", i18n.RecordsKindPersonal}}
	RecordsRunKinds    = []EnumValue{{"journal_entry", i18n.RecordsKindJournal}}
	RecordsScopes      = []EnumValue{{"fiscal_year", i18n.RecordsScopeYear}, {"business_partner", i18n.RecordsScopePartner}}
	RecordsHoldStatus  = []EnumValue{{"active", i18n.RecordsHoldActive}, {"released", i18n.RecordsHoldReleased}}
	RecordsRunStatuses = []EnumValue{{"queued", i18n.RecordsRunQueued}, {"completed", i18n.RecordsRunCompleted},
		{"failed", i18n.RecordsRunFailed}}
)

// RetentionYear is a fiscal year of the retention status: its days, the
// last day its documents are kept (nil without a rule), whether it is
// past retention, archived and held, and the ways from it the person may
// take: archive it, hold it, its runs, its holds ("" for none).
type RetentionYear struct {
	Year                       int32
	Start, End                 time.Time
	Ends                       *time.Time
	Past, Archived, Held       bool
	Archive, Hold, Runs, Holds string
}

// RetentionView is the retention status page: the company and kind
// chosen with their choices, and the API's answer, or why there is none
// (no company to choose, a filter not valid, the API's refusal).
type RetentionView struct {
	Company, Kind  string
	Companies      []Option
	NoCompany      bool
	Invalid        bool
	Refusal        *Refusal
	Read           bool
	CompanyCode    string
	CompanyName    string
	HasRule        bool
	RuleYears      int32
	Source         string
	Version        int32
	AsOf           time.Time
	Count, PastCnt int32
	Rows           []RetentionYear
}

// LegalHoldCover is what a hold covers: a business partner by its number
// and name, or a company's fiscal year.
type LegalHoldCover struct {
	Scope                      Label
	PartnerNumber, PartnerName string
	CompanyCode, CompanyName   string
	Year                       int32
}

// LegalHoldRow is a hold as the list shows it.
type LegalHoldRow struct {
	Path     string
	Cover    LegalHoldCover
	Reason   string
	Status   string
	Placed   time.Time
	PlacedBy string
}

// LegalHoldFilters are the holds' filters as chosen, and the status tab
// they keep.
type LegalHoldFilters struct{ Scope, Company, Year, Status string }

// LegalHoldList is the holds' list: its status tabs, filters, a page of
// holds and the next page's address, the way to a new one ("" for a
// person who may not place one), and why there are none to show.
type LegalHoldList struct {
	Tabs      []StatusTab
	Filters   LegalHoldFilters
	Companies []Option
	Years     Lookup // the fiscal years the filter offers
	Rows      []LegalHoldRow
	More, New string
	Invalid   bool
	Refusal   *Refusal
}

// LegalHoldRelease is a hold's release, the dangerous kind: the reason
// typed and what is wrong with it, sent at the hold's ETag with its key.
type LegalHoldRelease struct {
	Action, CSRF, ETag, Key, Text string
	TextError                     i18n.Key
}

// LegalHoldPage is one legal hold: what it covers (its company linked
// for a reader of companies, its year to the retention status), why, its
// status, who placed it and who released it when and why, what was just
// done or the API's refusal, and its release for a person who may
// manage holds while it is active.
type LegalHoldPage struct {
	ID             string
	Cover          LegalHoldCover
	CompanyPath    string
	RetentionPath  string
	Reason, Status string
	Placed         time.Time
	PlacedBy       string
	Released       *time.Time
	ReleasedBy     string
	ReleaseReason  string
	Audit          string
	Done           i18n.Key
	Refusal        *Refusal
	Release        *LegalHoldRelease
}

// RecordsForm is the form of a new legal hold or a new archiving run:
// the companies to choose from, what was typed and what is wrong with
// it, the key it is sent with and the API's refusal; Barred for a person
// who may not send it.
type RecordsForm struct {
	Barred    bool
	CSRF, Key string
	Companies []Option
	// Years are the fiscal years of the company chosen, Partners the
	// business partners a hold's partner is searched in.
	Years, Partners Lookup
	Values          map[string]string
	Errors          map[string]i18n.Key
	Refusal         *Refusal
}

// ArchivingRunRow is a run as the list shows it.
type ArchivingRunRow struct {
	Path, Company, Status string
	Kind                  Label
	Year                  int32
	Requested             time.Time
	By                    string
	Entries               *int32
}

// ArchivingRunFilters are the runs' filters as chosen, and the status
// tab they keep.
type ArchivingRunFilters struct{ Company, Year, Status string }

// ArchivingRunList is the runs' list: its status tabs, filters, a page
// of runs and the next page's address, the way to a new one, and why
// there are none to show.
type ArchivingRunList struct {
	Tabs      []StatusTab
	Filters   ArchivingRunFilters
	Companies []Option
	Years     Lookup // the fiscal years the filter offers
	Rows      []ArchivingRunRow
	More, New string
	Invalid   bool
	Refusal   *Refusal
}

// ArchivePart is a part of a file written in parts, with its download
// ("" for a person who may not read the journal's entries).
type ArchivePart struct {
	Part     int32
	Name     string
	SHA256   string
	Size     int64
	Entries  int32
	Download string
}

// ArchiveFile is a completed run's file and its manifest's figures: the
// sum of its debits in the company's currency, as the API gave it.
type ArchiveFile struct {
	Name, SHA256, Manifest string
	Size                   int64
	Entries, Lines         int32
	Debits                 Money
	Download               string
	Parts                  []ArchivePart
}

// ArchivingRunPage is one archiving run: what it archives, by which rule,
// who asked when, its status (Queued while the archiver has not written
// it: the page asks again), why it failed or its file, and what was just
// done.
type ArchivingRunPage struct {
	ID, Company, CompanyPath string
	Kind                     Label
	Year                     int32
	Status                   string
	Queued                   bool
	RetentionYears, Version  int32
	Requested                time.Time
	By                       string
	Completed                *time.Time
	Failure                  *Refusal
	File                     *ArchiveFile
	NoDownload               bool
	RetentionPath            string
	Done                     i18n.Key
}
