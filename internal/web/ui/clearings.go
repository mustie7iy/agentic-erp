package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Clearings and recurring entries: the clearings, a new clearing of open items, and the entry templates (batch 117, lane clearing; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Clearing.

// ClearingsPath is the clearings' list.
const ClearingsPath = "/clearings"

// TemplatesPath is the entry templates' list (recurring entries).
const TemplatesPath = "/templates"

// NewClearingPath is the form that clears open items; a clearing's page
// and a template's are under their lists' paths, a template's two
// decisions under its page's.
const (
	NewClearingPath = ClearingsPath + "/new"
	TemplatePark    = "park"
	TemplateRetire  = "retire"
)

// FieldClearingItem is an open item chosen (its fiscal year, journal
// entry and line, as a down payment's value is written); FieldPartner
// the business partner's number the items are of.
const (
	FieldClearingItem = "item"
	FieldPartner      = "partner"
)

// ClearingsFor is the clearings' list with the query, NewClearingFor the
// new clearing's form and TemplatesFor the templates' list.
func ClearingsFor(q url.Values) string { return listPath(ClearingsPath, q) }

// NewClearingFor is the new clearing's form with the query.
func NewClearingFor(q url.Values) string { return listPath(NewClearingPath, q) }

// TemplatesFor is the templates' list with the query.
func TemplatesFor(q url.Values) string { return listPath(TemplatesPath, q) }

// ClearingRow is a clearing in the list: how many items it cleared, who
// cleared them, and whether it was reset since.
type ClearingRow struct {
	Path    string
	Date    time.Time
	Company string
	Items   int
	By      Name
	Reset   bool
}

// ClearingList is the clearings' list (listClearings): the companies to
// filter by, a page of clearings, the next page's path, the way to a new
// clearing for a person who may clear, and the API's refusal.
type ClearingList struct {
	Companies []Option
	Rows      []ClearingRow
	More      string
	New       string
	OpenItems string // the open items' report, "" for a person it is not offered to
	Refusal   *Refusal
	Invalid   bool
}

// ClearingItem is a line a clearing cleared, as the API names it: its
// entry's fiscal year, the entry (its id, and its page) and the line's
// number.
type ClearingItem struct {
	Year  int32
	ID    string
	Entry string
	Line  int32
}

// ClearingPage is one clearing (getClearing): its company and date, the
// entry it posted, who cleared and when, who reset it and when (ResetAt
// nil while it holds), its items, and what was just done.
type ClearingPage struct {
	Date    time.Time
	Company string
	Entry   string
	By      Name
	At      time.Time
	ResetBy Name
	ResetAt *time.Time
	Items   []ClearingItem
	Done    i18n.Key
}

// ClearingChoice is an open item of the new clearing's form: its value in
// the form, the item as the open items' report shows it, and whether the
// person chose it.
type ClearingChoice struct {
	Value  string
	Item   OpenItemRow
	Chosen bool
}

// ClearingForm is the new clearing's form: the choice of the items listed
// (the company, a reconciliation account or every one, a partner by
// number), a page of open items to choose from (the next page's path),
// the clearing's date, the form's idempotency key, what is wrong with
// what was sent, and the API's refusal to list the items or to clear
// them.
type ClearingForm struct {
	Companies    []Option
	Accounts     []Option
	Company      string
	Account      string
	Partner      string
	PartnerError i18n.Key
	Partners     Lookup // the business partners' pick list, searched by number or name
	Invalid      bool
	Barred       bool // the person may not post clearings: no form
	CSRF         string
	Key          string
	Page         string
	Date         string
	DateError    i18n.Key
	ChooseError  i18n.Key
	Items        []ClearingChoice
	ItemsRefusal *Refusal
	More         string
	Refusal      *Refusal
}

// TemplateRow is an entry template in the list: its schedule's frequency
// (nil without a schedule) and next date, and its owner (nil while no
// person owns an agent's or a service's).
type TemplateRow struct {
	Path      string
	Name      string
	Company   string
	DocType   string
	Currency  string
	Status    Label
	Frequency *Label
	NextDue   *time.Time
	Owner     *Name
}

// TemplateList is the entry templates' list (listEntryTemplates): the
// statuses as tabs, the companies to filter by, a page of templates, the
// next page's path and the API's refusal.
type TemplateList struct {
	Tabs      []StatusTab
	Status    string
	Companies []Option
	Rows      []TemplateRow
	More      string
	Refusal   *Refusal
	Invalid   bool
}

// TemplateSchedule is when a template's entry recurs: how often, on which
// day of the month, from when, until when or for how many dates (nil, 0:
// without end), its next date and the last it parked an entry for.
type TemplateSchedule struct {
	Frequency   Label
	Day         int32
	Starts      time.Time
	Ends        *time.Time
	Occurrences int32
	NextDue     *time.Time
	Last        *time.Time
}

// TemplateRefusal is the last date the schedule could not park an entry
// for: the API's code and its own explanation, shown as data.
type TemplateRefusal struct {
	Date   time.Time
	Code   string
	Detail string
}

// TemplateParkForm parks an entry from the template: the template's ETag
// as If-Match, the form's own idempotency key, and the dates and
// reference as typed with what is wrong with them.
type TemplateParkForm struct {
	Action, CSRF, ETag, Key              string
	Posting, DocDate, Reference          string
	PostingError, DocDateError, RefError i18n.Key
}

// TemplateRetireForm retires the template: its ETag as If-Match and the
// form's own idempotency key.
type TemplateRetireForm struct {
	Action, CSRF, ETag, Key string
}

// TemplatePage is one entry template (getEntryTemplate): its summary, its
// schedule and the schedule's last refusal, its lines, the person's
// decisions on it (nil when not offered; Why says why it is not retired
// by this person), what was just done and the API's refusal.
type TemplatePage struct {
	Name      string
	Status    Label
	Retired   bool
	Company   string
	DocType   string
	Currency  string
	Reference string
	Header    string
	Owner     *Name
	SavedBy   Name
	SavedAt   time.Time
	Schedule  *TemplateSchedule
	Unparked  *TemplateRefusal
	Lines     []JournalLine
	Park      *TemplateParkForm
	Retire    *TemplateRetireForm
	Change    *TemplateChangeForm
	Why       i18n.Key
	Done      i18n.Key
	Refusal   *Refusal
}
