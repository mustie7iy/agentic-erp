package web

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Roles (list, new, a role's page with its permissions valid today and its
// holders, edit), their permission grants (new, end) and
// segregation-of-duties rules (list, new, page, end) (batch 123, lane
// roles; ADR-0010, ADR-0085). Every write is x-agent:false: human-only.
// There is no permission catalog in the API: a grant's code is typed and
// the API refuses an unknown one (identity.unknown_permission). Its names
// begin with AccessRole or SodRule: Role… are the consolidation's fields
// and roleHolder the approvals'. This file is the lane's routes, its
// inventory and the roles' list; a role's page is in roles_page.go, its
// forms in roles_form.go, its grants' in roles_grant.go and the rules' in
// roles_sod.go. routes.go and operations.go already call both and need no
// further change.
//
// Access administration is the API's to decide (ADR-0010): the pages hide
// a write from a person without identity.access.manage and draw its form
// for them as a page that says so (403, nothing read), but never refuse
// what the API would allow; whatever it refuses (a grant that would give
// an agent an approval permission, a code it does not hold, a backdated
// grant, an end in the past) is shown in its own words and code. Dates of
// validity are the API's days, which it counts in UTC: a page's "today" is
// the UTC day, as approval_roles.go reads holders.

// accessRolePageSize is how many roles or rules a list shows, and how
// many grants and holders a role's page shows at a time.
const accessRolePageSize = 25

// The lane's reads, each hidden by its operation's x-permission, and its
// writes, each x-agent:false (human-only) and hidden by
// identity.access.manage.
var (
	opAccessRole      = Operation{ID: "getRole", HiddenBy: permReadAccess}
	opAccessRoleGrant = Operation{ID: "getRolePermission", HiddenBy: permReadAccess}
	opSodRule         = Operation{ID: "getSodRule", HiddenBy: permReadAccess}
	opAccessRoleForm  = []Operation{opMe, opAccessRole}
	opAccessRoleEnd   = []Operation{opMe, opAccessRole, opAccessRoleGrant}
	opSodRulePage     = []Operation{opMe, opSodRule, opNames}
	accessRoleWrite   = func(id string) Operation { return Operation{ID: id, HiddenBy: permManageAccess, HumanOnly: true} }
)

// roleRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// A literal segment (new) wins over an id.
func (s *Server) roleRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.RolesPath, s.signedIn(s.accessRoleList))
	route("GET "+ui.NewRolePath, s.signedIn(s.accessRoleNew))
	route("POST "+ui.NewRolePath, s.signedIn(s.csrf(s.accessRoleCreate)))
	route("GET "+ui.RolesPath+"/{id}", s.signedIn(s.accessRoleDocument))
	route("GET "+ui.RolesPath+"/{id}/"+ui.AccessRoleEdit, s.signedIn(s.accessRoleEdit))
	route("POST "+ui.RolesPath+"/{id}/"+ui.AccessRoleEdit, s.signedIn(s.csrf(s.accessRoleUpdate)))
	route("GET "+ui.RolesPath+"/{id}/permissions/new", s.signedIn(s.accessRoleGrantNew))
	route("POST "+ui.RolesPath+"/{id}/permissions/new", s.signedIn(s.csrf(s.accessRoleGrantSend)))
	route("GET "+ui.RolesPath+"/{id}/permissions/{grant}/"+ui.AccessRoleEnd, s.signedIn(s.accessRoleEndForm))
	route("POST "+ui.RolesPath+"/{id}/permissions/{grant}/"+ui.AccessRoleEnd, s.signedIn(s.csrf(s.accessRoleEndSend)))
	route("GET "+ui.SodRulesPath, s.signedIn(s.sodRuleList))
	route("GET "+ui.NewSodRulePath, s.signedIn(s.sodRuleNew))
	route("POST "+ui.NewSodRulePath, s.signedIn(s.csrf(s.sodRuleCreate)))
	route("GET "+ui.SodRulesPath+"/{id}", s.signedIn(s.sodRuleDocument))
	route("POST "+ui.SodRulesPath+"/{id}/"+ui.AccessRoleEnd, s.signedIn(s.csrf(s.sodRuleEndSend)))
}

// accessRoleScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var accessRoleScreens = map[string][]Operation{
	"GET /roles":                               {opMe, {ID: "listRoles", HiddenBy: permReadAccess}},
	"GET /roles/new":                           {opMe},
	"POST /roles/new":                          {accessRoleWrite("createRole"), opMe},
	"GET /roles/{id}":                          {opMe, opAccessRole, {ID: "listRolePermissions", HiddenBy: permReadAccess}, opHolders, opNames},
	"GET /roles/{id}/edit":                     opAccessRoleForm,
	"POST /roles/{id}/edit":                    slices.Concat([]Operation{accessRoleWrite("updateRole")}, opAccessRoleForm),
	"GET /roles/{id}/permissions/new":          opAccessRoleForm,
	"POST /roles/{id}/permissions/new":         slices.Concat([]Operation{accessRoleWrite("grantRolePermission"), opPickList}, opAccessRoleForm),
	"GET /roles/{id}/permissions/{grant}/end":  opAccessRoleEnd,
	"POST /roles/{id}/permissions/{grant}/end": slices.Concat([]Operation{accessRoleWrite("endRolePermission")}, opAccessRoleEnd),
	"GET /sod-rules":                           {opMe, {ID: "listSodRules", HiddenBy: permReadAccess}},
	"GET /sod-rules/new":                       {opMe},
	"POST /sod-rules/new":                      {accessRoleWrite("createSodRule"), opMe, opPickList},
	"GET /sod-rules/{id}":                      opSodRulePage,
	"POST /sod-rules/{id}/end":                 slices.Concat([]Operation{accessRoleWrite("endSodRule")}, opSodRulePage),
}

// accessRoleTab is one tab of a list by status: its status ("" the
// list's default) and its words.
type accessRoleTab struct {
	status string
	label  i18n.Key
}

// The words for a role's status, and the list's tabs: the active roles
// first, then the inactive and all.
var (
	accessRoleStatuses = map[string]i18n.Key{"active": i18n.AccessRoleActive, "inactive": i18n.AccessRoleInactive}
	accessRoleTabs     = []accessRoleTab{{"", i18n.AccessRoleActive}, {"inactive", i18n.AccessRoleInactive}, {ui.AccessRoleAll, i18n.AccessRoleAllTab}}
)

// accessRoleToday is the API's day today: the UTC day, by which it dates
// every grant and assignment.
func (s *Server) accessRoleToday() time.Time {
	y, mo, d := s.now().UTC().Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)
}

// accessRoleList is the roles' list (listRoles), by code: the active ones
// unless another status, or all, is asked for.
func (s *Server) accessRoleList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.AccessRoleList{Tabs: accessRoleStatusTabs(ui.RolesFor, q, accessRoleTabs)}
	if m.may(permManageAccess) {
		l.New = ui.NewRolePath
	}
	status := http.StatusOK
	params, valid := accessRoleParams(q)
	if !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListRoles(r.Context(), params)
		page, ok := res.(*gen.RolePage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listRoles", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.AccessRoleProblems, i18n.AccessRoleRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = accessRoleRows(page.Items), nextList(ui.RolesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.AccessRoles(s.page(i18n.AccessRoleTitle, ui.RolesPath, p, m), l))
}

// accessRoleStatusTabs are a list's tabs by status, each keeping the
// other filters but the page.
func accessRoleStatusTabs(list func(url.Values) string, q url.Values, tabs []accessRoleTab) []ui.StatusTab {
	out := make([]ui.StatusTab, 0, len(tabs))
	for _, t := range tabs {
		out = append(out, ui.StatusTab{Label: t.label, Path: list(with(without(q, ui.FieldPage), ui.FieldStatus, t.status)),
			Current: q.Get(ui.FieldStatus) == t.status})
	}
	return out
}

// accessRoleParams are the API's filters the query asks for, by code, and
// whether the status is of a length the contract takes.
func accessRoleParams(q url.Values) (gen.ListRolesParams, bool) {
	params := gen.ListRolesParams{PageSize: gen.NewOptInt32(accessRolePageSize), OrderBy: gen.NewOptString("code")}
	valid := true
	switch st := q.Get(ui.FieldStatus); st {
	case "":
		params.Status = gen.NewOptString("active")
	case ui.AccessRoleAll:
	default:
		params.Status, valid = gen.NewOptString(st), len(st) <= 20
	}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	return params, valid
}

// accessRoleRows are a page of roles as the list shows them.
func accessRoleRows(items []gen.Role) []ui.AccessRoleRow {
	out := make([]ui.AccessRoleRow, 0, len(items))
	for _, ro := range items {
		out = append(out, ui.AccessRoleRow{Path: ui.RolePath(ro.ID.String()), Code: ro.Code, Name: ro.Name, Permissions: len(ro.PermissionCodes),
			Status: labelOf(accessRoleStatuses, ro.Status), State: ro.Status})
	}
	return out
}

// accessRoleCatalog are the permission codes the workspace's screens hide
// their operations by, and those that decide an approval of each kind of
// object, sorted: a grant's or a rule's suggestions. It is not the API's
// catalog, which no operation lists; the form says so.
var accessRoleCatalog = sync.OnceValue(func() []string {
	seen := map[string]bool{}
	for _, ops := range Screens {
		for _, op := range ops {
			if op.HiddenBy != "" {
				seen[op.HiddenBy] = true
			}
		}
	}
	for _, perm := range objectApprovers {
		seen[perm] = true
	}
	return slices.Sorted(maps.Keys(seen))
})

// accessRoleSuggested are the codes a code's field suggests: the role's
// own first, then the workspace's others.
func accessRoleSuggested(held []string) []string {
	out := slices.Clone(held)
	for _, c := range accessRoleCatalog() {
		if !slices.Contains(held, c) {
			out = append(out, c)
		}
	}
	return out
}
