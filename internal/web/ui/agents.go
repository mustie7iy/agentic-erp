package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Agent sessions, recommendations and the AI policy (batch 123, lane
// agents; ADR-0036, ADR-0072, ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with AgentAdmin, its names too (Agent
// and AgentMade are fields of other views). The sessions' list and page
// are in agents_sessions.go, the recommendations' in agents_recs.go, the
// policy's page in agents_policy.go and its form in agents_policyform.go.

// AgentSessionsPath is the agent sessions' list, RecommendationsPath the
// recommendations', AIPolicyPath the tenant's AI policy with its usage.
const (
	AgentSessionsPath   = "/agent-sessions"
	RecommendationsPath = "/recommendations"
	AIPolicyPath        = "/ai-policy"
)

// AgentSessionPath is an agent session's page with its tool calls.
func AgentSessionPath(id string) string { return AgentSessionsPath + "/" + id }

// RecommendationPath is a recommendation's page.
func RecommendationPath(id string) string { return RecommendationsPath + "/" + id }

// AIPolicyEditPath is the form that changes the AI policy.
const AIPolicyEditPath = AIPolicyPath + "/edit"

// AgentSessionsFor is the sessions' list as the query filters it,
// RecommendationsFor the recommendations', AIPolicyFor the policy's page
// with the month of usage the query names.
func AgentSessionsFor(q url.Values) string { return listPath(AgentSessionsPath, q) }

func RecommendationsFor(q url.Values) string { return listPath(RecommendationsPath, q) }

func AIPolicyFor(q url.Values) string { return listPath(AIPolicyPath, q) }

// The lane's fields, by the names its filters and its form send them
// under; the status tab is FieldStatus, a list's page FieldPage.
// AgentAdminAll is the tab of every status or outcome.
const (
	FieldAgentAdminAgent      = "agent_id"
	FieldAgentAdminSession    = "session_id"
	FieldAgentAdminOutcome    = "outcome"
	FieldAgentAdminObjectType = "object_type"
	FieldAgentAdminMonth      = "month"
	FieldAgentAdminCalls      = "calls"
	FieldAgentAdminEnabled    = "enabled"
	FieldAgentAdminDocuments  = "documents_to_models"
	FieldAgentAdminCap        = "monthly_cap"
	FieldAgentAdminRoutes     = "routes"
	FieldAgentAdminModels     = "allowed_models"
	FieldAgentAdminConfirm    = "confirm_widening"
	AgentAdminAll             = "all"
)

// AgentAdminUSD is the currency of the AI policy's cap and of model
// costs: the prices' (ADR-0036).
const AgentAdminUSD = "USD"

// AgentAdminSessionRow is a session as the list shows it: its agent, what
// it was for, the model, its status, the tokens it used, its cost once
// ended (nil before) and when it started and ended (nil while running).
type AgentAdminSessionRow struct {
	Path, Purpose, Model, Status string
	Agent                        Name
	InputTokens, OutputTokens    int64
	Cost                         *Money
	Started                      time.Time
	Ended                        *time.Time
}

// AgentAdminSessionList is the sessions' list: its status tabs and the
// status shown, the agent it is filtered to (its id and name, "" for
// every agent), whether the address's filter is not one, a page of
// sessions and the next page's address, and the API's refusal in the
// table's place.
type AgentAdminSessionList struct {
	Tabs          []StatusTab
	Status, Agent string
	AgentName     Name
	Invalid       bool
	Rows          []AgentAdminSessionRow
	More          string
	Refusal       *Refusal
}

// AgentAdminToolCall is one tool call of a session: its place, the
// operation called, the page that shows what it read (nil where there is
// none), its input as the API recorded it (minimized by the gateway; cut
// short when long), the result's summary, whether it failed and when it
// was recorded.
type AgentAdminToolCall struct {
	Seq                 int32
	Tool, Input, Result string
	Source              *AgentAdminSource
	Failed              bool
	At                  time.Time
}

// AgentAdminSource is the workspace's page of what a call read, by its words
// and address.
type AgentAdminSource struct {
	Label i18n.Key
	Path  string
}

// AgentAdminRecRow is a recommendation as a list shows it: what kind of
// object it is about, what it recommends and why, the agent, what was
// decided (Outcome's Raw "" while open) and when it was made.
type AgentAdminRecRow struct {
	Path                      string
	ObjectType, Kind, Outcome Label
	Content                   string
	Agent                     Name
	Created                   time.Time
}

// AgentAdminSessionPage is a session's page: what it was for, its agent
// and the way to the agent's other sessions, the model, its status, the
// tokens and cost, when it started, ended and changed; a page of its tool
// calls with the way to the next (the API's refusal in their place), its
// recommendations with the way to all of them (or the refusal), and its
// audit history's address.
type AgentAdminSessionPage struct {
	ID, Purpose, Model, Status string
	Agent                      Name
	AgentSessions              string
	InputTokens, OutputTokens  int64
	Cost                       *Money
	Started, Updated           time.Time
	Ended                      *time.Time
	Calls                      []AgentAdminToolCall
	CallsMore                  string
	CallsRefusal               *Refusal
	Recs                       []AgentAdminRecRow
	RecsAll                    string
	RecsRefusal                *Refusal
	Audit                      string
}

// AgentAdminRecList is the recommendations' list: its outcome tabs and the
// outcome shown, the kind of object filtered by, whether that filter is
// not one, a page of recommendations and the next page's address, and the
// API's refusal in the table's place.
type AgentAdminRecList struct {
	Tabs                []StatusTab
	Outcome, ObjectType string
	Invalid             bool
	Rows                []AgentAdminRecRow
	More                string
	Refusal             *Refusal
}

// AgentAdminRecPage is a recommendation's page: what it is about (the
// object's kind, its id and its page in the workspace, "" where there is
// none or the person may not open it), what it recommends and why, the
// agent and its session's page, what was decided and by whom (Decided
// false while open), where it is decided ("" where the workspace has no
// such page or the person may not decide), when it was made and changed,
// and its audit history's address.
type AgentAdminRecPage struct {
	ID, ObjectID, Object, Session, Decide, Content string
	ObjectType, Kind, Outcome                      Label
	Agent, DecidedBy                               Name
	Decided                                        bool
	Created, Updated                               time.Time
	Audit                                          string
	Count                                          *CountProposal // nil: not a count proposal
}

// AgentAdminRoute is where one of the platform's model aliases routes
// under the policy, and whether the tenant's own route sets it (Own) or
// the platform's does.
type AgentAdminRoute struct {
	Alias, Model string
	Own          bool
}

// AgentAdminUsageRow is one principal's model usage in the month: who
// called, the calls, the tokens (input, output, written to and read from
// the provider's cache), the gateway's redactions and what they cost.
type AgentAdminUsageRow struct {
	Who                                         Name
	Calls, Input, Output, CacheWrite, CacheRead int64
	Redactions                                  int64
	Cost                                        Money
}

// AgentAdminUsage is the tenant's model usage in a month: the month, its
// calls and cost, the cap as it is now (nil for none), the principals
// that called, the most costly first, and how many more there are than
// the page shows.
type AgentAdminUsage struct {
	Month string
	Calls int64
	Cost  Money
	Cap   *Money
	Rows  []AgentAdminUsageRow
	More  int
}

// AgentAdminPolicyPage is the AI policy's page: whether AI runs, the
// tenant's switch and the operators' suspension with its reason, the cap
// (nil for none), whether documents may go to models, where each alias
// routes, the models allowed (none: any priced model), its version and
// last change (nil and no one while it has the defaults), the way to
// change it ("" for a person who may not), what was just done; and the
// month of usage asked (typed, MonthInvalid when it is not one) with the
// usage, or the API's refusal in its place.
type AgentAdminPolicyPage struct {
	Active, Enabled, Suspended, Documents bool
	SuspendedReason                       string
	Cap                                   *Money
	Routes                                []AgentAdminRoute
	Models                                []string
	Version                               int32
	Updated                               *time.Time
	UpdatedBy                             Name
	Edit                                  string
	Done                                  i18n.Key
	Month                                 string
	MonthInvalid                          bool
	Usage                                 *AgentAdminUsage
	UsageRefusal                          *Refusal
}

// AgentAdminPolicyForm is the form that changes the AI policy: a person
// who may not change it is Barred; otherwise the CSRF token, the form's
// key and the policy's ETag, what was typed (the policy as it is, at
// first) and what is wrong with it, the platform's aliases a route may
// name, what the change widens (asked to be confirmed, the submit then the
// dangerous kind), whether it changes nothing, whether it came back
// filled in after a step-up sign-in (Kept), and the API's refusal.
type AgentAdminPolicyForm struct {
	Barred, Kept    bool
	CSRF, Key, ETag string
	Values          map[string]string
	Errors          map[string]FormSaid
	Aliases         []string
	Widens          []i18n.Key
	Unchanged       bool
	Refusal         *Refusal
}
