package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Roles, their permission grants and segregation-of-duties rules (batch
// 123, lane roles; ADR-0010, ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with AccessRole, its names too (Role…
// are the consolidation's fields), or SodRule.

// RolesPath is the roles' list, NewRolePath the form of a new one,
// SodRulesPath the segregation-of-duties rules' list and NewSodRulePath
// the form of a new rule.
const (
	RolesPath      = "/roles"
	NewRolePath    = RolesPath + "/new"
	SodRulesPath   = "/sod-rules"
	NewSodRulePath = SodRulesPath + "/new"
)

// The segments of a role's and a rule's pages: a role's texts' form, a
// grant's or a rule's end.
const (
	AccessRoleEdit = "edit"
	AccessRoleEnd  = "end"
)

// The query and form names of the lane's pages: a list of every role or
// rule, ended ones too (AccessRoleAll in FieldStatus); on a role's page
// which grants it shows (FieldAccessRoleGrants: those valid today, or
// all), the next pages of its grants and its holders and what was just
// done; the forms' fields; the id of the permission codes suggested.
const (
	AccessRoleAll          = "all"
	FieldAccessRoleGrants  = "grants"
	FieldAccessRoleGPage   = "grants_page"
	FieldAccessRoleHPage   = "holders_page"
	FieldAccessRoleDone    = "done"
	FieldAccessRoleCode    = "code"
	FieldAccessRoleName    = "name"
	FieldAccessRoleText    = "description"
	FieldAccessRolePerm    = "permission_code"
	FieldSodRuleA          = "permission_a"
	FieldSodRuleB          = "permission_b"
	AccessRolePermSuggests = "accessrole-permissions"
)

// RolesFor is the roles' list with the query, "" values left out.
func RolesFor(q url.Values) string { return listPath(RolesPath, q) }

// SodRulesFor is the rules' list with the query, "" values left out.
func SodRulesFor(q url.Values) string { return listPath(SodRulesPath, q) }

// RolePath is a role's page with its permissions and holders.
func RolePath(id string) string { return RolesPath + "/" + id }

// RoleEditPath is the form of a role's name and description.
func RoleEditPath(id string) string { return RolePath(id) + "/" + AccessRoleEdit }

// RoleGrantPath is the form that grants a role a permission.
func RoleGrantPath(id string) string { return RolePath(id) + "/permissions/new" }

// RoleGrantEndPath is the form that ends one of a role's grants.
func RoleGrantEndPath(id, grant string) string {
	return RolePath(id) + "/permissions/" + grant + "/" + AccessRoleEnd
}

// SodRulePath is a segregation-of-duties rule's page.
func SodRulePath(id string) string { return SodRulesPath + "/" + id }

// SodRuleEndPath is where a rule's page posts the rule's end.
func SodRuleEndPath(id string) string { return SodRulePath(id) + "/" + AccessRoleEnd }

// AccessRoleList is the roles' list: its status tabs, a page of roles by
// code, the next page, the way to a new role for a person who may manage
// access, and what takes the table's place.
type AccessRoleList struct {
	Tabs      []StatusTab
	Rows      []AccessRoleRow
	More, New string
	Invalid   bool
	Refusal   *Refusal
}

// AccessRoleRow is one role of the list: its page, code, name, how many
// permissions it grants today (the API's own list of them) and status.
type AccessRoleRow struct {
	Path, Code, Name string
	Permissions      int
	Status           Label
	State            string
}

// AccessRolePage is a role's page: what the API says of it, what was just
// done, the ways to its forms for a person who may manage access, its
// grants (those valid today, or all) and its holders today, each a page at
// a time, each list's refusal in its place.
type AccessRolePage struct {
	ID, Code, Name, Description string
	Status                      Label
	State                       string
	Done                        i18n.Key
	Edit, Grant, Audit          string
	GrantTabs                   []StatusTab
	Grants                      []AccessRoleGrant
	GrantsMore, HoldersMore     string
	GrantsError, HoldersError   *Refusal
	Holders                     []AccessRoleHolder
}

// AccessRoleGrant is one of a role's permission grants: its code, its
// validity (To zero: open-ended) and the way to its end ("" for none).
type AccessRoleGrant struct {
	Code     string
	From, To time.Time
	End      string
}

// AccessRoleHolder is a principal holding the role today, by name, with
// the way to their page and the validity of their assignment.
type AccessRoleHolder struct {
	Who      Name
	Path     string
	From, To time.Time
}

// AccessRoleForm is a role's form: a new role's (code, name, description)
// or, Edit, an existing one's texts at its ETag; what was typed, what is
// wrong with it and the API's refusal. Barred: the person may not manage
// access, and no form is drawn.
type AccessRoleForm struct {
	Barred, Edit    bool
	ID, Code        string
	CSRF, ETag, Key string
	Values          map[string]string
	Errors          map[string]i18n.Key
	Refusal         *Refusal
}

// AccessRoleGrantForm grants a role a permission: the role by code and
// name, the API's catalog of permissions as the person may read it
// (Permissions), the codes suggested to a person who may not (the role's
// own and those the workspace's screens name: not the catalog), what
// was typed, what is wrong with it, whether it came back filled in after a
// step-up sign-in (Kept), and the API's refusal.
type AccessRoleGrantForm struct {
	Barred, Kept   bool
	ID, Code, Name string
	CSRF, Key      string
	Permissions    Lookup
	Suggested      []string
	Values         map[string]string
	Errors         map[string]i18n.Key
	Refusal        *Refusal
}

// AccessRoleEndForm ends one of a role's grants at the grant's ETag: the
// role, the grant's code and validity, and the day typed that it ends on
// (exclusive), whether it came back filled in after a step-up sign-in
// (Kept), and the API's refusal.
type AccessRoleEndForm struct {
	Barred, Kept      bool
	ID, Code, Name    string
	Grant, Permission string
	From, To          time.Time
	CSRF, ETag, Key   string
	Values            map[string]string
	Errors            map[string]i18n.Key
	Refusal           *Refusal
}

// SodRuleList is the segregation-of-duties rules' list: its tabs (those
// in force today, or all), a page of rules, the next page, the way to a
// new rule, and the API's refusal in the table's place.
type SodRuleList struct {
	Tabs      []StatusTab
	Rows      []SodRuleRow
	More, New string
	Refusal   *Refusal
}

// SodRuleRow is one rule: its page, its two permissions, why they
// conflict, and its validity.
type SodRuleRow struct {
	Path, A, B, Description string
	From, To                time.Time
}

// SodRulePage is a rule's page: what the API says of it, who made it and
// who ended it, what was just done or the API's refusal, and its end's
// form for a person who may manage access while it is not ended, which
// came back filled in after a step-up sign-in when Kept.
type SodRulePage struct {
	Kept                  bool
	ID, A, B, Description string
	From, To              time.Time
	Created, Ended        time.Time
	CreatedBy, EndedBy    Name
	Done                  i18n.Key
	Refusal               *Refusal
	End                   *SodRuleEnd
	Audit                 string
}

// SodRuleEnd is a rule's end: where it posts, the rule's ETag, its key,
// the day typed and what is wrong with it.
type SodRuleEnd struct {
	Action, CSRF, ETag, Key, To string
	Error                       i18n.Key
}

// SodRuleForm is a new rule's form: the catalog of permissions as the
// person may read it, the codes suggested to one who may not, what was typed,
// what is wrong with it, whether it came back filled in after a step-up
// sign-in (Kept), and the API's refusal; Barred: no form.
type SodRuleForm struct {
	Barred      bool
	Kept        bool
	CSRF, Key   string
	Permissions Lookup
	Suggested   []string
	Values      map[string]string
	Errors      map[string]i18n.Key
	Refusal     *Refusal
}
