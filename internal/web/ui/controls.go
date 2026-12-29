package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// The control library, its tests, its owners' sign-offs and the control
// matrix (batch 135, lane controls; ADR-0078, ADR-0085): the lane's views,
// each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with GrcControl,
// and so are the lane's names: Control is the materials' field.

// GrcControlsPath is the control library, NewGrcControlPath the form of
// a new control and GrcControlMatrixPath the control matrix.
const (
	GrcControlsPath      = "/controls"
	NewGrcControlPath    = GrcControlsPath + "/new"
	GrcControlMatrixPath = "/control-matrix"
)

// The query and form names of the lane's pages: the list's view (in
// FieldStatus: the active controls, those not signed off for their
// period, those whose last test failed, the retired, all), the next
// pages of a control's tests and sign-offs, what was just done, the
// matrix's filters, and the forms' fields.
const (
	GrcControlUnsigned       = "unsigned"
	GrcControlFailed         = "failed"
	GrcControlRetired        = "retired"
	GrcControlAll            = "all"
	FieldGrcControlDone      = "done"
	FieldGrcControlTPage     = "tests_page"
	FieldGrcControlSPage     = "sign_offs_page"
	FieldGrcControlLinkState = "link_state"
	FieldGrcControlProcess   = "process"
	FieldGrcControlFramework = "framework_reference"
	FieldGrcControlCode      = "code"
	FieldGrcControlObjective = "objective"
	FieldGrcControlOwner     = "owner_id"
	FieldGrcControlFrequency = "frequency"
	FieldGrcControlNature    = "nature"
	FieldGrcControlRefs      = "framework_references"
	FieldGrcControlTestedOn  = "tested_on"
	FieldGrcControlResult    = "result"
	FieldGrcControlNote      = "note"
	FieldGrcControlPeriod    = "period"
	FieldGrcControlConclude  = "conclusion"
	FieldGrcControlComment   = "comment"
	FieldGrcControlReason    = "reason"
	FieldGrcControlKind      = "kind"
	FieldGrcControlPerm      = "permission_code"
	FieldGrcControlRule      = "sod_rule_id"
	FieldGrcControlPath      = "configuration_path"
	GrcControlPermSuggests   = "grccontrol-permissions"
)

// GrcControlsFor is the control library with the query, "" values left
// out.
func GrcControlsFor(q url.Values) string { return listPath(GrcControlsPath, q) }

// GrcControlMatrixFor is the control matrix with the query, "" values
// left out.
func GrcControlMatrixFor(q url.Values) string { return listPath(GrcControlMatrixPath, q) }

// GrcControlPath is a control's page with its tests and sign-offs.
func GrcControlPath(id string) string { return GrcControlsPath + "/" + id }

// GrcControlEditPath is the form that changes a control.
func GrcControlEditPath(id string) string { return GrcControlPath(id) + "/edit" }

// GrcControlRetirePath is where a control's page posts its retirement.
func GrcControlRetirePath(id string) string { return GrcControlPath(id) + "/retire" }

// GrcControlTestPath is the form that records a test of the control.
func GrcControlTestPath(id string) string { return GrcControlPath(id) + "/tests/new" }

// GrcControlSignOffPath is the form that signs the control off for a
// period.
func GrcControlSignOffPath(id string) string { return GrcControlPath(id) + "/sign-offs/new" }

// GrcControlWithdrawPath is where a control's page posts the withdrawal
// of one of its sign-offs.
func GrcControlWithdrawPath(id, signOff string) string {
	return GrcControlPath(id) + "/sign-offs/" + signOff + "/withdraw"
}

// GrcControlLinkPath is the form that links the control to what enforces
// it.
func GrcControlLinkPath(id string) string { return GrcControlPath(id) + "/links/new" }

// GrcControlUnlinkPath is where the matrix posts the removal of one of a
// control's links.
func GrcControlUnlinkPath(id, link string) string {
	return GrcControlPath(id) + "/links/" + link + "/remove"
}

// GrcControlUnlinkFor is GrcControlUnlinkPath with the matrix's filters,
// "" values left out, so the removal answers on the matrix it was sent
// from.
func GrcControlUnlinkFor(id, link string, q url.Values) string {
	return listPath(GrcControlUnlinkPath(id, link), q)
}

// GrcControlList is the control library: its views, a page of controls
// by code, the next page, the ways to a new control (for a person who
// may write the library) and to the matrix, and what takes the table's
// place.
type GrcControlList struct {
	Tabs              []StatusTab
	Rows              []GrcControlRow
	More, New, Matrix string
	Invalid           bool
	Refusal           *Refusal
}

// GrcControlRow is one control of the library: its page, code, objective
// and process, its owner, how often it is performed, its last test (none:
// never tested), its current sign-off period and whether its owner
// signed it off, and its status.
type GrcControlRow struct {
	Path, Code, Objective, Process string
	Owner                          Name
	Frequency                      Label
	Last                           *GrcControlTestRow
	Period                         string
	SignedOff                      bool
	Status                         Label
	State                          string
}

// GrcControlTestRow is one test of a control: its date, result, the
// evidence noted and who tested.
type GrcControlTestRow struct {
	On     time.Time
	Result Label
	State  string
	Note   string
	By     Name
}

// GrcControlSignOffRow is one sign-off of a control: its period, the
// owner's conclusion and comment, its status, who signed it and when,
// and for a withdrawn one why, by whom and when.
type GrcControlSignOffRow struct {
	Period      string
	Conclusion  Label
	Concluded   string
	Comment     string
	Status      Label
	State       string
	By          Name
	At          time.Time
	Reason      string
	WithdrawnBy Name
	WithdrawnAt time.Time
}

// GrcControlAction is a decision on a control's page or the matrix sent
// at its object's ETag under its own key.
type GrcControlAction struct {
	Action, CSRF, ETag, Key string
}

// GrcControlWithdraw is the withdrawal of the control's latest sign-off
// that stands: where it posts, its ETag and key, the period it is for,
// the reason typed and what is wrong with it.
type GrcControlWithdraw struct {
	GrcControlAction
	Period, Reason string
	Error          i18n.Key
}

// GrcControlPage is a control's page: what the API says of it, what was
// just done or the API's refusal of a decision, the ways to its forms
// for a person who may use each, its retirement and the withdrawal of its
// latest sign-off, and its tests and sign-offs a page at a time, each
// list's refusal in its place.
type GrcControlPage struct {
	ID, Code, Objective, Process     string
	Owner                            Name
	Frequency, Nature, Status        Label
	State                            string
	References                       []string
	Period                           string
	SignedOff                        bool
	Done                             i18n.Key
	Refusal                          *Refusal
	Edit, Test, SignOff, Link, Audit string
	Matrix                           string
	Retire                           *GrcControlAction
	Withdraw                         *GrcControlWithdraw
	Tests                            []GrcControlTestRow
	SignOffs                         []GrcControlSignOffRow
	TestsMore, SignOffsMore          string
	TestsError, SignOffsError        *Refusal
}

// GrcControlForm is a control's form: a new control's (its code too) or,
// Edit, an existing one's at its ETag; the people it may be given to,
// what was typed, what is wrong with it and the API's refusal. Barred:
// the person may not write the library, and no form is drawn.
type GrcControlForm struct {
	Barred, Edit    bool
	ID, Code        string
	CSRF, ETag, Key string
	Owners          []Option
	Values          map[string]string
	Errors          map[string]i18n.Key
	Refusal         *Refusal
}

// GrcControlTestForm records a test of a control: the control, what was
// typed, what is wrong with it and the API's refusal; Barred: no form.
type GrcControlTestForm struct {
	Barred              bool
	ID, Code, Objective string
	CSRF, Key           string
	Values              map[string]string
	Errors              map[string]i18n.Key
	Refusal             *Refusal
}

// GrcControlSignOffForm signs a control off: the control, its owner and
// current period, what was typed, what is wrong with it and the API's
// refusal; Barred: no form.
type GrcControlSignOffForm struct {
	Barred                      bool
	ID, Code, Objective, Period string
	Owner                       Name
	CSRF, Key                   string
	Values                      map[string]string
	Errors                      map[string]i18n.Key
	Refusal                     *Refusal
}

// GrcControlLinkForm links a control to what enforces it: the control,
// the API's catalog of permissions as the person may read it, the
// permission codes suggested to one who may not (not the catalog), the tenant's segregation-of-duties rules to choose
// from (nil when they could not be read: the rule's id is typed), what
// was typed, what is wrong with it and the API's refusal; Barred: no
// form.
type GrcControlLinkForm struct {
	Barred              bool
	ID, Code, Objective string
	CSRF, Key           string
	Permissions         Lookup
	Suggested           []string
	Rules               []Option
	Values              map[string]string
	Errors              map[string]i18n.Key
	Refusal             *Refusal
}

// GrcControlMatrix is the control matrix: its views by the state of the
// links, the filters typed, the day the links were judged on, the API's
// totals, a page of controls with their links, the next page, what was
// just done and the API's refusal (of the read, in the table's place, or
// of a removal, beside it).
type GrcControlMatrix struct {
	Tabs               []StatusTab
	Process, Framework string
	AsOf               time.Time
	Totals             GrcControlTotals
	Rows               []GrcControlMatrixRow
	More               string
	Done               i18n.Key
	Invalid            bool
	Refusal, Refused   *Refusal
}

// GrcControlTotals are the matrix's totals as the API counts them over
// every page.
type GrcControlTotals struct {
	Controls, Holding, Broken, Unlinked int32
	Links, LinksHolding, LinksBroken    int32
}

// GrcControlMatrixRow is one control of the matrix: its page, code,
// objective and process, the state of its links, and its links.
type GrcControlMatrixRow struct {
	Path, Code, Objective, Process string
	State                          Label
	Stated                         string
	Links                          []GrcControlLinkRow
}

// GrcControlLinkRow is one link of a control: what it links to, by kind,
// what the API says of it (a permission's description, a rule's pair, a
// path's configuration version), whether it holds or why not, and its
// removal for a person who may write the library.
type GrcControlLinkRow struct {
	Kind   Label
	Target string
	Href   string // the target's own page, where the workspace has one
	Detail string
	Holds  bool
	Broken Label
	Remove *GrcControlAction
}
