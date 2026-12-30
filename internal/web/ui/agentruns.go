package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// The agent runs a person asks for (ADR-0086; product owner 2026-12-16
// and 2026-12-17; batch 129, lane askscreen): their list, the form that
// asks for one, and a run's page with its cancellation. The views are in
// agentruns_views.go and agentruns_form.go; their texts are the i18n keys
// that begin with AgentRun.

// AgentRunsPath is the runs' list, NewAgentRunPath the form that asks for
// one.
const (
	AgentRunsPath   = "/agent-runs"
	NewAgentRunPath = AgentRunsPath + "/new"
	// AgentRunCancel is the verb of a run's cancellation.
	AgentRunCancel = "cancel"
)

// AgentRunPath is a run's page.
func AgentRunPath(id string) string { return AgentRunsPath + "/" + id }

// AgentRunCancelPath is where a run's cancellation is sent.
func AgentRunCancelPath(id string) string { return AgentRunPath(id) + "/" + AgentRunCancel }

// AgentRunsFor is the runs' list as the query filters it, NewAgentRunFor
// the form with the agent (and any parameter) the query names.
func AgentRunsFor(q url.Values) string { return listPath(AgentRunsPath, q) }

func NewAgentRunFor(q url.Values) string { return listPath(NewAgentRunPath, q) }

// The lane's fields: the agent (the list's filter and the form's
// choice), who asked (the list's filter, AgentRunMine for the person),
// and the prefix of a parameter's field, which is the API's name of its
// field errors (parameters.<name>). A period is two days, its field's
// name with AgentRunFrom and AgentRunTo.
const (
	FieldAgentRunAgent = "agent"
	FieldAgentRunBy    = "requested_by"
	AgentRunMine       = "me"
	FieldAgentRunParam = "parameters."
	AgentRunFrom       = ".from"
	AgentRunTo         = ".to"
)

// The kinds of a parameter's field.
const (
	AgentRunText   = "text"   // a line of text
	AgentRunCode   = "code"   // a code or an id, monospaced
	AgentRunCodes  = "codes"  // several codes, a wide field
	AgentRunDate   = "date"   // a day
	AgentRunNumber = "number" // a whole number
)

// AgentRunRow is a run as the list shows it: the agent (Raw its command's
// name; Key its words where the workspace knows it), its parameters as
// "name value" pairs, its status, who asked and when, the agent that
// picked it up (nil while none has) and whether it still waits for one.
type AgentRunRow struct {
	Path       string
	Agent      Label
	Parameters string
	Status     Label
	By         Name
	Asked      time.Time
	Runner     *Name
	Waiting    bool
}

// AgentRunList is the runs' list: its status tabs, the filters as chosen
// (the agent, whether the person's own runs alone), whether the address's
// filter is not one, a page of runs and the next page's address, the
// API's refusal in the table's place, and the way to ask for a run ("" for
// a person who may not).
type AgentRunList struct {
	Tabs    []StatusTab
	Status  string
	Agents  []LabelOption
	Mine    bool
	Invalid bool
	Rows    []AgentRunRow
	More    string
	Refusal *Refusal
	New     string
}

// AgentRunParam is one of a run's parameters as its page shows it: its
// words where the workspace knows it (else its name) and its value.
type AgentRunParam struct {
	Label Label
	Value string
	// Invoice is the page of the supplier invoice the value names, shown
	// in its place; "" for any other value.
	Invoice string
}

// AgentRunAction is the run's cancellation: where it is sent, the CSRF
// token, the run's ETag and the form's own key.
type AgentRunAction struct {
	Action, CSRF, ETag, Key string
}

// AgentRunLease is a picked-up run's hold by its runner: until when, and
// whether that has passed by the API's clock.
type AgentRunLease struct {
	Until  time.Time
	Passed bool
}

// AgentRunReason is why a run failed or was refused: the words of its
// code where the workspace has them (Key), the API's code and its own
// text, and whether it was refused rather than failed.
type AgentRunReason struct {
	Key        i18n.Key
	Code, Text string
	Refused    bool
}

// AgentRunPage is a run's page: the agent and what it does, the status
// (Queued while it waits for the runner), its parameters, who asked and
// when, who cancelled and when (nil while not), its last change and its
// Operation's id; what was just done, the API's refusal of it, the way to
// cancel or why there is none, the agent's other runs and the audit
// history's address. Once picked up: the agent that did (Runner) and when,
// its hold (nil while it holds none), the session's id and page, when the
// run ended and why it failed or was refused (nil otherwise); with a
// session, its recommendations and the way to all of them, or the API's
// refusal in their place.
type AgentRunPage struct {
	Runner               *Name
	Claimed, Ended       *time.Time
	Lease                *AgentRunLease
	Session, SessionPath string
	Reason               *AgentRunReason
	Recs                 []AgentAdminRecRow
	RecsRefusal          *Refusal
	RecsAll              string

	ID, Operation, AgentRuns, Audit string
	Agent                           Label
	Lead                            i18n.Key
	Status                          Label
	Queued                          bool
	Params                          []AgentRunParam
	By, CancelledBy                 Name
	Asked, Updated                  time.Time
	Cancelled                       *time.Time
	Done                            i18n.Key
	Refusal                         *Refusal
	Cancel                          *AgentRunAction
	Why                             i18n.Key
}

// AgentRunChoice is an agent the form offers: its words, what it does,
// the words of the parameters it takes, and the form with it chosen.
type AgentRunChoice struct {
	Label, Lead i18n.Key
	Takes       []i18n.Key
	Path        string
}

// AgentRunField is one field of an agent's parameters: its name (the
// form's, FieldAgentRunParam and the parameter's), its kind, its words,
// its help and whether the agent needs it; and, for a parameter picked
// from a list (ADR-0087), the list as the person may read it, a
// drop-down's entries read (Choose) or a long list searched.
type AgentRunField struct {
	Name, Kind  string
	Label, Help i18n.Key
	Required    bool
	List        Lookup
	Choose      bool
}

// AgentRunForm is the form that asks for a run. A person who may not ask
// is Barred. Without an agent chosen (Agent's Raw ""), the agents to
// choose from, Unknown when the address named one that may not be asked
// for. With one, its words and what it does, its fields, what was typed
// and what is wrong with each; the CSRF token and the form's key; the
// API's refusal, with what it adds: the API's own detail (the permissions
// it names, as data), the run already queued, when the person may ask
// again, and the AI policy's page for a person who may read it.
type AgentRunForm struct {
	Barred, Unknown bool
	Choices         []AgentRunChoice
	Agent           Label
	Lead            i18n.Key
	Fields          []AgentRunField
	Values          map[string]string
	Errors          map[string]FormSaid
	CSRF, Key       string
	Refusal         *Refusal
	Detail          string
	Queued          string
	RetryAt         *time.Time
	Policy          string
	Invoice         string // the page of the invoice the agent was refused for
}
