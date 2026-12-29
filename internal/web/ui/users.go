package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// People, agents and services, their role assignments and company access
// (batch 123, lane users; ADR-0010, ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with User. A role assignment's and a
// company access's end are top level (/role-assignments/{id}/end,
// /company-access/{id}/end), not under /users/: the mux rule (no second
// list of a resource beside /users/{id}/<word>).

// UsersPath is the principals' list, NewUserPath the form of a new one.
const (
	UsersPath   = "/users"
	NewUserPath = UsersPath + "/new"
)

// UserPath is a principal's page with its roles and companies.
func UserPath(id string) string { return UsersPath + "/" + id }

// UserRolesNewPath is the form that assigns a role to a principal.
func UserRolesNewPath(id string) string { return UserPath(id) + "/roles/new" }

// UserCompaniesNewPath is the form that gives a principal access to a
// company.
func UserCompaniesNewPath(id string) string { return UserPath(id) + "/companies/new" }

// RoleAssignmentEndPath ends a role assignment.
func RoleAssignmentEndPath(id string) string { return "/role-assignments/" + id + "/end" }

// CompanyAccessEndPath ends a principal's access to a company.
func CompanyAccessEndPath(id string) string { return "/company-access/" + id + "/end" }

// UserEditPath is the form that changes a principal, UserBlockPath the
// action that blocks one.
func UserEditPath(id string) string { return UserPath(id) + "/edit" }

func UserBlockPath(id string) string { return UserPath(id) + "/block" }

// UsersFor is the principals' list as the query filters it.
func UsersFor(q url.Values) string { return listPath(UsersPath, q) }

// The lane's fields, by the names its forms and filters send them under;
// the list's kind tab is FieldUserKind, its status FieldStatus, a grant's
// company FieldCompany. UserAll is the status filter's every status.
const (
	FieldUserKind      = "kind"
	FieldUserName      = "display_name"
	FieldUserEmail     = "email"
	FieldUserSubject   = "external_subject"
	FieldUserAll       = "all_companies"
	FieldUserAutonomy  = "autonomy_level"
	FieldUserAgentType = "agent_type"
	FieldUserModel     = "model"
	FieldUserAbout     = "description"
	FieldUserBudget    = "budget"
	FieldUserCurrency  = "budget_currency"
	FieldUserReason    = "reason"
	FieldUserRole      = "role_id"
	FieldUserFrom      = "valid_from"
	FieldUserTo        = "valid_to"
	UserAll            = "all"
)

// UserKinds are the principals' kinds in the list's order, people first;
// UserAgentTypes the agent types the contract names.
var (
	UserKinds      = []string{"human", "agent", "service"}
	UserAgentTypes = []string{"ap_exceptions", "configuration", "migration", "test", "analytics", "reconciliation", "close",
		"cash_forecast", "tax", "credit_scoring", "access", "bid_comparison", "regulatory", "support", "collections", "integration",
		"savings", "control_monitoring", "risk", "planning", "enablement", "replenishment", "count_planning", "demand_forecast",
		"controlling", "receipt_matching"}
)

// UserRow is a principal as the list shows it: its name, kind, e-mail,
// status, whether it acts in every company, and when it was created.
type UserRow struct {
	Path, Name, Kind, Email, Status string
	AllCompanies                    bool
	Created                         time.Time
}

// UserList is the principals' list: its kind tabs and the kind and
// status shown, whether the address's filter is not valid, a page of
// principals and the next page's address, the way to a new one ("" for a
// person who may not create one) and the API's refusal in the table's
// place.
type UserList struct {
	Tabs         []StatusTab
	Kind, Status string
	Invalid      bool
	Rows         []UserRow
	More, New    string
	Refusal      *Refusal
}

// UserAgent is an agent's profile as the API wrote it.
type UserAgent struct {
	Autonomy                 int32
	Type, Model, Description string
	Budget                   *Money
}

// UserGrant is a role or a company granted to a principal: its name and
// code, its period (To nil while open), whether it holds today, has ended
// or starts later, and the way to end it ("" where it cannot be ended or
// the person may not).
type UserGrant struct {
	Name, Code, State string
	From              time.Time
	To                *time.Time
	End               string
}

// The states of a grant on the UTC day (PO 2026-11-16: access on the UTC
// day).
const (
	UserGrantHolds = "holds"
	UserGrantEnded = "ended"
	UserGrantLater = "later"
)

// UserBlockForm is the block's form: where it posts, the person's CSRF
// token, the principal's ETag, the form's key, the reason typed and what
// is wrong with it.
type UserBlockForm struct {
	Action, CSRF, ETag, Key, Reason string
	ReasonError                     i18n.Key
}

// UserPage is a principal's page: who it is, its status, its agent
// profile (nil for a person or a service), when it was created and
// changed, what was just done or refused, whether its block's or its
// binding's removal came back filled in after a step-up sign-in (Kept),
// the ways to change it and to grant it a role or a company ("" for a
// person who may not), the block's form (nil where there is none), how a
// person signs in (nil for an agent or a service), its roles and
// companies (each refused in its place) and its audit history's address.
type UserPage struct {
	ID, Name, Kind, Email, Subject, Issuer, Status string
	AllCompanies, Kept                             bool
	Agent                                          *UserAgent
	Created, Updated                               time.Time
	Done                                           i18n.Key
	Refusal                                        *Refusal
	Edit, AddRole, AddCompany                      string
	Block                                          *UserBlockForm
	SignIn                                         *UserSignIn
	Roles, Companies                               []UserGrant
	RolesRefusal, CompaniesRefusal                 *Refusal
	Audit                                          string
}

// UserForm is the form of a new principal or of a principal's change
// (Edit): a person who may not manage access is Barred; otherwise where it posts
// and the way back, the CSRF token, the principal's ETag (a change's) and
// the form's key, the principal's name and kind (a change's: the kind is
// not changed), what was typed and what is wrong with it, and the API's
// refusal.
type UserForm struct {
	Barred, Edit    bool
	Action, Back    string
	CSRF, ETag, Key string
	Name, Kind      string
	Values          map[string]string
	Errors          map[string]FormSaid
	Currencies      Lookup // the currencies an agent's budget is chosen in
	Models          Lookup // the model aliases an agent may run on
	Refusal         *Refusal
}

// UserGrantForm is the form that grants a principal a role (Role) or a
// company: a person who may not manage access is Barred; otherwise the
// principal's name and page, where it posts, the CSRF token and the
// form's key, the roles or companies to choose from (nil when they could
// not be read), what was typed and what is wrong with it, whether it came
// back filled in after a step-up sign-in (Kept), and the API's refusal.
type UserGrantForm struct {
	Barred            bool
	Role, Kept        bool
	Person, Back      string
	Action, CSRF, Key string
	Options           []Option
	Values            map[string]string
	Errors            map[string]FormSaid
	Refusal           *Refusal
}

// UserEndForm is the form that ends a principal's role (Role) or company
// grant: a person who may not manage access is Barred; otherwise the
// grant (Ended when it has ended already: no form), the principal's name
// and page, where it posts, the CSRF token, the grant's ETag, the form's
// key, the day typed and what is wrong with it, whether it came back
// filled in after a step-up sign-in (Kept), and the API's refusal.
type UserEndForm struct {
	Barred, Role, Ended     bool
	Kept                    bool
	Grant                   UserGrant
	Person, Back            string
	Action, CSRF, ETag, Key string
	Until                   string
	UntilError              FormSaid
	Refusal                 *Refusal
}
