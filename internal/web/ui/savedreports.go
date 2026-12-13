package ui

import (
	"net/url"
	"time"
)

// Saved reports and their runs (batch 122, lane savedreports; ADR-0044,
// ADR-0076, ADR-0085): the lane's views, each a Go function that fills a
// ds page template inside Screen (README.md). The texts are the i18n keys
// that begin with SavedRep, its names too: Report… are Finance's reports
// (reports.go). The explorer links to a new report with its query
// (NewSavedReportFor).

// SavedReportsPath is the saved reports' list, NewSavedReportPath the form
// of a new one, ReportRunsPath the report runs'.
const (
	SavedReportsPath   = "/saved-reports"
	NewSavedReportPath = SavedReportsPath + "/new"
	ReportRunsPath     = "/report-runs"
)

// SavedReportPath is a saved report's page with its runs and shares.
func SavedReportPath(id string) string { return SavedReportsPath + "/" + id }

// NewSavedReportFor is the form of a new report holding the explorer's
// query, its fields as the explorer's form sent them ("" values left out).
func NewSavedReportFor(query url.Values) string { return listPath(NewSavedReportPath, query) }

// ReportRunPath is a report run's page.
func ReportRunPath(id string) string { return ReportRunsPath + "/" + id }

// The segments after a report's id in the routes' patterns: its run on
// current data, its removal, its schedule's form and end, and its shares
// (the form of a new one, and a share's end after the share's id).
const (
	SavedRepRun        = "run"
	SavedRepRemove     = "remove"
	SavedRepSchedule   = "schedule"
	SavedRepUnschedule = "unschedule"
	SavedRepShares     = "shares"
	SavedRepShareEnd   = "end"
)

// SavedRepPart is the report's page of the segment.
func SavedRepPart(id, segment string) string { return SavedReportPath(id) + "/" + segment }

// NewSavedRepSharePath is the form that shares the report.
func NewSavedRepSharePath(id string) string { return SavedRepPart(id, SavedRepShares) + "/new" }

// SavedRepShareEndPath ends one of the report's shares.
func SavedRepShareEndPath(id, share string) string {
	return SavedRepPart(id, SavedRepShares) + "/" + share + "/" + SavedRepShareEnd
}

// SavedReportsFor is the saved reports' list with the query.
func SavedReportsFor(q url.Values) string { return listPath(SavedReportsPath, q) }

// ReportRunsFor is the report runs' list with the query.
func ReportRunsFor(q url.Values) string { return listPath(ReportRunsPath, q) }

// ReportRunsOf is the kept runs of one report.
func ReportRunsOf(report string) string {
	return ReportRunsFor(url.Values{FieldSavedRepReport: {report}})
}

// ReportRunCSVPath is one result of a kept run as the API's CSV.
func ReportRunCSVPath(id, query string) string {
	return ReportRunPath(id) + "?" + url.Values{FieldSavedRepFormat: {SavedRepCSV}, FieldSavedRepQuery: {query}}.Encode()
}

// The lane's query and form fields besides the shared ones (FieldStatus,
// FieldPage): the list's view; a new report's title, question, metrics
// and dimensions (each repeated), the measure or dimension its rows are
// ordered by, the descending order and the rows it keeps, which the
// explorer's form sends under the same names (NewSavedReportFor); a
// schedule's frequency, company (by code), weekday and day of the month;
// a share's person and role; a run list's report; a kept run's format and
// result; and the pages of a report's runs and shares.
const (
	FieldSavedRepView      = "view"
	FieldSavedRepTitle     = "title"
	FieldSavedRepQuestion  = "question"
	FieldSavedRepMetric    = "metric"
	FieldSavedRepDimension = "dimension"
	FieldSavedRepOrderBy   = "order_by"
	FieldSavedRepDesc      = "desc"
	FieldSavedRepLimit     = "limit"
	FieldSavedRepFrequency = "frequency"
	FieldSavedRepCompany   = "company"
	FieldSavedRepWeekday   = "weekday"
	FieldSavedRepDay       = "day_of_month"
	FieldSavedRepPerson    = "principal_id"
	FieldSavedRepRole      = "role_id"
	FieldSavedRepReport    = "report_id"
	FieldSavedRepFormat    = "format"
	FieldSavedRepQuery     = "query_id"
	FieldSavedRepRunsPage  = "runs_page"
	FieldSavedRepShares    = "shares_page"
)

// The list's views besides the person's own reports (""): those shared
// with them, and the removed; a kept run's format of its CSV.
const (
	SavedRepViewShared  = "shared"
	SavedRepViewRemoved = "removed"
	SavedRepCSV         = "csv"
)

// SavedRepList is the saved reports' list: its views as tabs, the way to
// a new report for a person who may save one, a page of reports and the
// next page's address, or what takes the table's place: a filter that is
// not valid, or the API's refusal.
type SavedRepList struct {
	Tabs    []StatusTab
	New     string
	Rows    []SavedRepRow
	More    string
	Invalid bool
	Refusal *Refusal
}

// SavedRepRow is one report of the list: its page, title and question,
// its owner, the person's access to it, its schedule and status.
type SavedRepRow struct {
	Path, Title, Question, Owner string
	Access, Status               Label
	AccessState, State           string
	Schedule                     *SavedRepPlan
}

// SavedRepPlan is a report's schedule: how often it runs (its
// weekday or day of the month), the company whose date dates its runs,
// and since when.
type SavedRepPlan struct {
	Frequency  Label
	State      string
	Weekday    int32
	DayOfMonth int32
	Company    string
	From       time.Time
}

// SavedRepQuery is one of a report's queries as saved: its id, its
// metrics and dimensions by name, its filters' count and its order.
type SavedRepQuery struct {
	ID           string
	Measures, By []string
	Filters      int
	OrderBy      string
	Desc         bool
	Limit        int
}

// SavedRepAction is one of the page's actions: the address it posts to,
// the CSRF token, the report's (or the share's) ETag as If-Match and the
// form's own idempotency key.
type SavedRepAction struct {
	Action, CSRF, ETag, Key string
}

// SavedRepShare is one share of the report: with a person (by name) or a
// role (its code and name), since when, its status, and the form that
// ends it while it is active, for its owner.
type SavedRepShare struct {
	Person, RoleCode, RoleName string
	Since                      time.Time
	Status                     Label
	State                      string
	End                        *SavedRepAction
}

// SavedRepRunRow is one kept run: its page, its report's title and the
// way to the report, the day it is for, its outcome, whom it ran as, the
// companies it covered and the latest date in its data.
type SavedRepRunRow struct {
	Path, Report, ReportPath string
	Day                      time.Time
	Status                   Label
	State                    string
	RunAs                    string
	Companies                []string
	Through                  string
}

// SavedRepPage is a saved report's page: what was just done or the API's
// refusal; its facts, schedule and queries; the actions the person may
// take (run, schedule, unschedule, share, remove), or why some are not
// theirs; its kept runs (latest first) and, for its owner, whom it is
// shared with.
type SavedRepPage struct {
	ID, Title, Question, Owner string
	Access, Status             Label
	AccessState, State         string
	Created                    time.Time
	Schedule                   *SavedRepPlan
	Queries                    []SavedRepQuery
	Commentary                 string
	Done                       string
	Refusal                    *Refusal
	Run, Remove, Unschedule    *SavedRepAction
	ScheduleForm, ShareForm    string
	Runs                       []SavedRepRunRow
	RunsMore, RunsAll          string
	RunsError                  *Refusal
	Owned                      bool // the person owns it: its shares are shown
	Shares                     []SavedRepShare
	SharesMore                 string
	SharesError                *Refusal
}

// SavedRepColumn is a result's column: its label, and whether it is a
// measure (right-aligned).
type SavedRepColumn struct {
	Label   string
	Measure bool
}

// SavedRepCell is a result's cell: a dimension's value, or a measure as
// the API wrote it with its currency or unit; Null where it cannot be
// computed.
type SavedRepCell struct {
	Value, Currency, Unit string
	Measure, Null         bool
}

// SavedRepResult is one query's result as a table: its title (the
// specification's, else the query's id), its columns and its first rows,
// how many rows it has, whether the API cut it, and (a kept run's) its
// CSV with every row.
type SavedRepResult struct {
	Title, QueryID string
	Columns        []SavedRepColumn
	Rows           [][]SavedRepCell
	Total          int
	Truncated      bool
	CSV            string
}

// SavedRepAnswer is a report run on current data (runReport): its title
// and the way back to it, its question, the specification's assumptions
// and commentary as answered, the latest date in its data, its results,
// and the form that runs it again.
type SavedRepAnswer struct {
	ID, Title, Question, Through string
	Assumptions                  []string
	Commentary                   string
	Results                      []SavedRepResult
	Again                        *SavedRepAction
}

// SavedRepRunList is the report runs' list: its outcomes as tabs, a page
// of runs and the next page's address, or what takes the table's place.
type SavedRepRunList struct {
	Tabs    []StatusTab
	Rows    []SavedRepRunRow
	More    string
	Invalid bool
	Refusal *Refusal
}

// SavedRepRunPage is a kept run's page: its facts, the problem that
// failed it, its specification's assumptions and commentary, and its
// results, each with its CSV.
type SavedRepRunPage struct {
	Row                  SavedRepRunRow
	Kept                 time.Time
	SHA256               string
	FailCode, FailDetail string
	Commentary           string
	Assumptions          []string
	Results              []SavedRepResult
}

// SavedRepMetric is a metric or a dimension of the semantic model a new
// report may name: its name, its label and whether it is chosen.
type SavedRepMetric struct {
	Name, Label string
	Chosen      bool
}

// SavedRepForm is the new report's form: what was typed, the model's
// metrics and dimensions (none when the model could not be read: the
// form says why), what is wrong with each field and the API's refusal. A
// person who may not save reports gets the page saying so (Barred).
type SavedRepForm struct {
	CSRF, Key           string
	Values              map[string]string
	Metrics, Dimensions []SavedRepMetric
	ModelError          *Refusal
	Errors              map[string]FormSaid
	Refusal             *Refusal
	Barred              bool
}

// SavedRepScheduleForm is a report's schedule's form: posted with the
// report's ETag and the form's own key; the companies by code to date
// its runs by; what was typed, what is wrong and the API's refusal.
type SavedRepScheduleForm struct {
	ID, Title, CSRF, ETag, Key string
	Companies                  []Option
	Values                     map[string]string
	Errors                     map[string]FormSaid
	Refusal                    *Refusal
	Barred                     bool
}

// SavedRepShareForm is the form that shares a report with a person or a
// role: the people and roles to choose from (nil when the person may not
// list them: their ids are typed), what was typed, what is wrong and the
// API's refusal.
type SavedRepShareForm struct {
	ID, Title, CSRF, Key string
	People, Roles        []Option
	Values               map[string]string
	Errors               map[string]FormSaid
	Refusal              *Refusal
	Barred               bool
}
