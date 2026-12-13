package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Profit centers and segments (batch 121, lane profitcenters; ADR-0050,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with ProfitCtr, its names too: ProfitCenter… are the journal's and
// the invoices' fields. Every request but a change of the texts is a
// center change that waits in Approvals (CenterChangePath).

// ProfitCentersPath is the profit centers' list, NewProfitCenterPath the
// form of a new one, SegmentsPath the segments' list and NewSegmentPath
// the form of a new segment.
const (
	ProfitCentersPath   = "/profit-centers"
	NewProfitCenterPath = ProfitCentersPath + "/new"
	SegmentsPath        = "/segments"
	NewSegmentPath      = SegmentsPath + "/new"
)

// ProfitCenterPath is a profit center's page.
func ProfitCenterPath(id string) string { return ProfitCentersPath + "/" + id }

// SegmentPath is a segment's page with its profit centers.
func SegmentPath(id string) string { return SegmentsPath + "/" + id }

// The forms of a profit center, each a segment after its path: its texts
// (updateProfitCenter, at once) and the requests that wait for approval:
// its validity (redateProfitCenter), its lock (lockProfitCenter), its
// segment (moveProfitCenter) and its companies (assignProfitCenter).
// ProfitCtrEdit is a segment's form of its texts too.
const (
	ProfitCtrEdit   = "edit"
	ProfitCtrRedate = "redate"
	ProfitCtrLock   = "lock"
	ProfitCtrMove   = "move"
	ProfitCtrAssign = "assign"
)

// ProfitCenterFormPath is the form verb of a profit center.
func ProfitCenterFormPath(id, verb string) string { return ProfitCenterPath(id) + "/" + verb }

// SegmentEditPath is the form of a segment's texts.
func SegmentEditPath(id string) string { return SegmentPath(id) + "/" + ProfitCtrEdit }

// ProfitCentersFor is the profit centers' list as the query filters it.
func ProfitCentersFor(q url.Values) string { return listPath(ProfitCentersPath, q) }

// SegmentsFor is the segments' list as the query filters it.
func SegmentsFor(q url.Values) string { return listPath(SegmentsPath, q) }

// The fields of the lane's filters and forms, by the names they are sent
// under; the company of the list's filter is FieldCompany and its status
// FieldStatus. A profit center's companies are boxes under one name.
const (
	FieldProfitCtrSegment     = "segment_id"
	FieldProfitCtrCode        = "code"
	FieldProfitCtrName        = "name"
	FieldProfitCtrDescription = "description"
	FieldProfitCtrResponsible = "responsible"
	FieldProfitCtrCompanies   = "legal_entity_ids"
	FieldProfitCtrFrom        = "valid_from"
	FieldProfitCtrTo          = "valid_to"
	FieldProfitCtrLocked      = "locked"
	FieldProfitCtrReason      = "reason"
)

// ProfitCtrStatusAll is the list's status filter for every status; the
// list without one shows the active profit centers.
const ProfitCtrStatusAll = "all"

// The lock form's choices: lock, or lift the lock.
const (
	ProfitCtrLockOn  = "true"
	ProfitCtrLockOff = "false"
)

// ProfitCtrRow is a profit center as a list shows it: its code and name,
// its segment by code ("" for none), its companies by name, its validity
// and its status, and whether a change of it waits for approval.
type ProfitCtrRow struct {
	Path, Code, Name, Segment string
	Companies                 []string
	From, To                  *time.Time
	Status                    Label
	Pending                   bool
}

// ProfitCtrList is the profit centers' list: its status tabs, the
// companies and segments to filter by (nil: not offered), the code typed
// and what is wrong with it, a page of rows and the next page's address,
// the way to a new one ("" for a person who may not request one), the
// status the filters keep, and what takes the table's place: a filter
// in the address that is not valid, or the API's refusal.
type ProfitCtrList struct {
	Tabs                []StatusTab
	Companies, Segments []Option
	Code, Status        string
	CodeError           i18n.Key
	Rows                []ProfitCtrRow
	More, New           string
	Invalid             bool
	Refusal             *Refusal
}

// ProfitCtrPeriod is one of a profit center's periods: from, to (nil:
// open-ended; else the day after its last) and whether postings to it
// are locked.
type ProfitCtrPeriod struct {
	From   time.Time
	To     *time.Time
	Locked bool
}

// ProfitCtrPathRow is where the profit center sits in a hierarchy: the
// hierarchy by code and its page, whether it is the standard one, and
// the nodes from the root to the center's.
type ProfitCtrPathRow struct {
	Hierarchy, Path string
	Standard        bool
	Nodes           []string
}

// ProfitCtrChange is one of the profit center's center changes: its page
// on the center changes', what it changes, its status, its reason, when
// it was asked for and when it was applied (nil: not yet).
type ProfitCtrChange struct {
	Path         string
	Kind, Status Label
	Reason       string
	Created      time.Time
	Applied      *time.Time
}

// ProfitCtrLink is a way from a profit center's page to one of its
// forms.
type ProfitCtrLink struct {
	Label i18n.Key
	Path  string
}

// ProfitCtrPage is a profit center's page: what the API says of it (its
// segment by code and name with its page, its companies by name), its
// pending change's page ("" for none) and the approvals', its periods,
// its hierarchy paths and its center changes a page at a time (each with
// the API's refusal in its place), the form of its texts and the
// requests the person may make ("" and none for a person who may not),
// its audit history and what was just done.
type ProfitCtrPage struct {
	Code, Name, Description, Responsible string
	Status                               Label
	Segment, SegmentPath                 string
	Companies                            []string
	From, To                             *time.Time
	Pending, Approvals                   string
	Periods                              []ProfitCtrPeriod
	Paths                                []ProfitCtrPathRow
	PathsMore                            string
	PathsError                           *Refusal
	Changes                              []ProfitCtrChange
	ChangesMore                          string
	ChangesError                         *Refusal
	Edit, Audit                          string
	Requests                             []ProfitCtrLink
	Done                                 i18n.Key
}

// ProfitCtrChoice is a company a form offers by its id and name, and
// whether it is chosen.
type ProfitCtrChoice struct {
	Value, Text string
	Chosen      bool
}

// ProfitCtrForm is the form of a new profit center: what was typed by
// field and what is wrong with each, the segments (nil: they could not be
// read, so none is offered) and the companies to choose from, and the
// API's refusal. Barred: the person may not request profit centers, and
// the page says so in place of the form.
type ProfitCtrForm struct {
	CSRF, Key string
	Values    map[string]string
	Errors    map[string]FormSaid
	Segments  []Option
	Companies []ProfitCtrChoice
	Refusal   *Refusal
	Barred    bool
}

// ProfitCtrRequest is one of a profit center's forms (Verb): its texts,
// or a request that waits for approval. It is a real form with the
// center's ETag as If-Match and its own idempotency key; it names the
// center (code and name) and its page, holds what was typed and what is
// wrong with it, the segments of a move and the companies of an
// assignment (those it has left out, named in Assigned), and the API's
// refusal. Barred: the person may not change profit centers, and the
// page says so in place of the form.
type ProfitCtrRequest struct {
	Verb, Action, CSRF, ETag, Key string
	Code, Name, Back              string
	Values                        map[string]string
	Errors                        map[string]FormSaid
	Segments                      []Option
	Companies                     []ProfitCtrChoice
	Assigned                      []string
	Refusal                       *Refusal
	Barred                        bool
}

// ProfitCtrSegmentRow is a segment as its list shows it.
type ProfitCtrSegmentRow struct {
	Path, Code, Name, Description string
}

// ProfitCtrSegmentList is the segments' list: the code typed and what is
// wrong with it, a page of rows and the next page's address, the way to
// a new one ("" for a person who may not create one), and the API's
// refusal in the table's place.
type ProfitCtrSegmentList struct {
	Code      string
	CodeError i18n.Key
	Rows      []ProfitCtrSegmentRow
	More, New string
	Refusal   *Refusal
}

// ProfitCtrSegmentPage is a segment's page: its code, name and
// description, the form of its texts ("" for a person who may not
// change it), its profit centers a page at a time with the API's refusal
// in their place, the way to the list of them, its audit history and
// what was just done.
type ProfitCtrSegmentPage struct {
	Code, Name, Description string
	Edit, Centers, Audit    string
	Rows                    []ProfitCtrRow
	More                    string
	RowsError               *Refusal
	Done                    i18n.Key
}

// ProfitCtrSegmentForm is the form of a new segment, or of a segment's
// texts (Edit: the segment's code, its page and its ETag): what was
// typed by field and what is wrong with each, and the API's refusal.
// Barred: the person may not change segments, and the page says so in
// place of the form.
type ProfitCtrSegmentForm struct {
	Edit                          bool
	Action, CSRF, Key, ETag, Back string
	Code                          string
	Values                        map[string]string
	Errors                        map[string]FormSaid
	Refusal                       *Refusal
	Barred                        bool
}
