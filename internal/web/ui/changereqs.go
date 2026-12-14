package ui

import (
	"net/url"
	"time"
)

// Configuration change requests and regression suites (batch 123, lane
// changereqs; ADR-0009, ADR-0048, ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with ChangeReq, its names too (never
// Config…: internal/web's config*.go are guarded files, Change… are other
// views').

// ChangeRequestsPath is the change requests' list, NewChangeRequestPath
// the form of a new one, RegressionSuitesPath the regression suites' list.
const (
	ChangeRequestsPath   = "/change-requests"
	NewChangeRequestPath = ChangeRequestsPath + "/new"
	RegressionSuitesPath = "/regression-suites"
)

// ChangeRequestPath is a change request's page.
func ChangeRequestPath(id string) string { return ChangeRequestsPath + "/" + id }

// NewRegressionSuitePath is the form that captures a regression suite.
const NewRegressionSuitePath = RegressionSuitesPath + "/new"

// RegressionSuitePath is a regression suite's page.
func RegressionSuitePath(id string) string { return RegressionSuitesPath + "/" + id }

// The segments after a change request's id in the routes' patterns: its
// edit form, its simulation, submission, withdrawal and activation, and a
// simulation's progress (followed by its operation's id).
const (
	ChangeReqEdit        = "edit"
	ChangeReqSimulate    = "simulate"
	ChangeReqSubmit      = "submit"
	ChangeReqWithdraw    = "withdraw"
	ChangeReqActivate    = "activate"
	ChangeReqSimulations = "simulations"
)

// ChangeReqPart is the change request's page of the segment.
func ChangeReqPart(id, segment string) string { return ChangeRequestPath(id) + "/" + segment }

// ChangeReqSimulationPath is the progress of one of the change request's
// simulations, by its operation.
func ChangeReqSimulationPath(id, operation string) string {
	return ChangeReqPart(id, ChangeReqSimulations) + "/" + operation
}

// FieldChangeReqPart names the part of a simulation's page asked for;
// ChangeReqPartStatus is a running simulation's status alone.
const (
	FieldChangeReqPart  = "part"
	ChangeReqPartStatus = "status"
)

// ChangeReqSimulationStatusPath is what a running simulation's page asks
// for its status alone.
func ChangeReqSimulationStatusPath(id, operation string) string {
	return ChangeReqSimulationPath(id, operation) + "?" + url.Values{FieldChangeReqPart: {ChangeReqPartStatus}}.Encode()
}

// ChangeRequestsFor is the change requests' list with the query.
func ChangeRequestsFor(q url.Values) string { return listPath(ChangeRequestsPath, q) }

// RegressionSuitesFor is the regression suites' list with the query.
func RegressionSuitesFor(q url.Values) string { return listPath(RegressionSuitesPath, q) }

// The lane's form and query fields besides the shared ones (FieldStatus,
// FieldPage): a change request's title, rationale, base version and
// proposed document, a withdrawal's reason; a suite's name, its most
// cases, its window and whether an empty suite is recorded, and the
// suites' list's configuration version.
const (
	FieldChangeReqTitle     = "title"
	FieldChangeReqRationale = "rationale"
	FieldChangeReqBase      = "base_version"
	FieldChangeReqProposed  = "proposed"
	FieldChangeReqReason    = "reason"
	FieldChangeReqName      = "name"
	FieldChangeReqMaxCases  = "max_cases"
	FieldChangeReqWindow    = "window_days"
	FieldChangeReqEmpty     = "allow_empty"
	FieldChangeReqVersion   = "config_version"
)

// ChangeReqList is the change requests' list: its statuses as tabs, the
// way to a new request for a person who may propose one, a page of
// requests and the next page's address, or what takes the table's place.
type ChangeReqList struct {
	Tabs    []StatusTab
	New     string
	Rows    []ChangeReqRow
	More    string
	Invalid bool
	Refusal *Refusal
}

// ChangeReqRow is one change request of the list: its page, number and
// title, its author, base version, tier (0 before submission), status and
// when it was made.
type ChangeReqRow struct {
	Path, Number, Title string
	Author              Name
	Base, Tier          int32
	Status              Label
	State               string
	Created             time.Time
}

// ChangeReqAction is one of a change request's actions: the address it
// posts to, the CSRF token, the request's ETag as If-Match and the form's
// own idempotency key.
type ChangeReqAction struct {
	Action, CSRF, ETag, Key string
}

// ChangeReqItem is one computed difference: its number, the setting's
// path, its old and new values as JSON text ("" when absent) and its
// tier.
type ChangeReqItem struct {
	No       int32
	Path     string
	Old, New string
	Tier     int32
}

// ChangeReqEvidence is one recorded piece of evidence: its kind, whether
// it passed, its summary, when and by whom it was recorded.
type ChangeReqEvidence struct {
	Kind     Label
	Passed   bool
	Summary  string
	Recorded time.Time
	By       Name
}

// ChangeReqNote is what reviewers should look at in a generated
// proposal: the setting's path and the note.
type ChangeReqNote struct {
	Path, Message string
}

// ChangeReqFinding is a field the API refused the proposal for: its path,
// its code and the API's words.
type ChangeReqFinding struct {
	Path, Code, Message string
}

// ChangeReqPage is a change request's page: what was just done or the
// API's refusal with the fields it names; its facts, items, evidence and
// notes; the proposed document as the API holds it; the actions the
// person may take, each offered in the statuses that allow it; and its
// approval request.
type ChangeReqPage struct {
	ID, Number, Title, Rationale string
	Status                       Label
	State                        string
	Author                       Name
	Base, Tier, Activated        int32
	Created, Updated             time.Time
	Items                        []ChangeReqItem
	Evidence                     []ChangeReqEvidence
	Notes                        []ChangeReqNote
	Document                     string
	Approval                     string
	Done                         string
	Refusal                      *Refusal
	Findings                     []ChangeReqFinding
	Edit                         string
	Simulate, Submit             *ChangeReqAction
	Withdraw, Activate           *ChangeReqAction
	Reason                       string
	ReasonError                  bool
}

// ChangeReqForm is a new change request's form, or a draft's edit form:
// the request it edits (ID "" for a new one; its number and ETag), what
// was typed (the proposed document as JSON text), what is wrong with each
// field, the API's refusal with the fields it names, and the refusal to
// read the active version (its document is typed then). A person who may
// not propose changes gets the page saying so (Barred).
type ChangeReqForm struct {
	ID, Number, ETag string
	CSRF, Key        string
	Values           map[string]string
	Errors           map[string]FormSaid
	Refusal          *Refusal
	Findings         []ChangeReqFinding
	VersionError     *Refusal
	Barred           bool
}

// ChangeReqSimulation is a simulation's progress: its change request, its
// status, whether it still runs, its outcome once it has one (a draft's
// preview: passed or not and its summary; otherwise the evidence it
// recorded is on the request's page), the problem that failed it, or the
// API's refusal to read it.
type ChangeReqSimulation struct {
	ID, Number, Operation string
	Status                Label
	State                 string
	Running               bool
	Preview               bool
	Passed                bool
	Summary               string
	Error                 *Refusal
	Refusal               *Refusal
}

// ChangeReqSuiteList is the regression suites' list: the configuration
// version it is filtered by, the way to capture one for a person who may,
// a page of suites and the next page's address, or what takes the
// table's place.
type ChangeReqSuiteList struct {
	Version string
	New     string
	Rows    []ChangeReqSuiteRow
	More    string
	Invalid bool
	Refusal *Refusal
}

// ChangeReqSuiteRow is one suite of the list: its page, number and name,
// the version it was captured under, its window in days, its cases and
// when it was captured.
type ChangeReqSuiteRow struct {
	Path, Number, Name string
	Version, Window    int32
	Cases              int32
	Captured           time.Time
}

// ChangeReqCase is one case of a suite: its number, its invoice (linked
// for a person who may read invoices), the company's code, why it was
// chosen, the decision it got and its match issues.
type ChangeReqCase struct {
	No            int32
	Invoice, Path string
	Company, Why  string
	Decision      Label
	Issues        []string
}

// ChangeReqSuitePage is a regression suite's page: what was just done,
// its facts and who captured it, the strata its cases were chosen by,
// and the cases the person may see.
type ChangeReqSuitePage struct {
	Row    ChangeReqSuiteRow
	By     Name
	Strata []string
	Cases  []ChangeReqCase
	Done   bool
}

// ChangeReqSuiteForm is the form that captures a suite: what was typed,
// what is wrong and the API's refusal; Barred for a person who may not.
type ChangeReqSuiteForm struct {
	CSRF, Key string
	Values    map[string]string
	Errors    map[string]FormSaid
	Refusal   *Refusal
	Barred    bool
}
