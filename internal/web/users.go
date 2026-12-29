package web

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// People, agents and services (list by kind and status, new, a principal's
// page with its roles and companies, edit, block), their role assignments
// and company access (new, end) (batch 123, lane users; ADR-0010, ADR-0031,
// ADR-0085). Every write is x-agent:false, so every write route is
// human-only, and identity.access.manage hides it; the API decides every
// permission and the page shows its refusal's code. Its names begin with
// User: principalsOf (invoice.go) and roleHolder exist. This file is the
// lane's: its routes, its inventory and what its pages share; the list is
// in users_list.go, a principal's page and its block in users_page.go,
// the new and edit forms in users_form.go and the grants' forms in
// users_grants.go. routes.go and operations.go already call both and
// need no further change.
//
// A person's page says how they sign in; their binding to one of the
// tenant's identity providers is changed in users_binding.go, under its
// own permission (ADR-0031 As built (idpbind)).

// userPageSize is how many principals a page of the list shows,
// userGrantsSize the most grants of each kind a principal's page reads.
const (
	userPageSize   = 25
	userGrantsSize = 100
)

// The lane's operations: the principal's read, the grants' reads, and
// the reads of each page and form.
var (
	opUser          = Operation{ID: "getPrincipal", HiddenBy: permReadAccess}
	opUserAccess    = Operation{ID: "listCompanyAccess", HiddenBy: permReadAccess}
	opUserRoleGrant = Operation{ID: "getRoleAssignment", HiddenBy: permReadAccess}
	opUserCoGrant   = Operation{ID: "getCompanyAccess", HiddenBy: permReadAccess}
	opUserRole      = Operation{ID: "getRole", HiddenBy: permReadAccess}
	opUserDocument  = []Operation{opMe, opUser, opHolders, opUserAccess, opRoles, opCompanies}
	opUserRoleForm  = []Operation{opMe, opUser, opRoles}
	opUserCoForm    = []Operation{opMe, opUser, opCompanies}
	opUserRoleEnd   = []Operation{opMe, opUserRoleGrant, opUser, opUserRole}
	opUserCoEnd     = []Operation{opMe, opUserCoGrant, opUser, opCompanies}
)

// userWrite is one of the lane's writes: every one is a person's alone
// (x-agent: false) and needs identity.access.manage.
func userWrite(id string) Operation {
	return Operation{ID: id, HiddenBy: permManageAccess, HumanOnly: true}
}

// userRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) userRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.UsersPath, s.signedIn(s.userList))
	route("GET "+ui.NewUserPath, s.signedIn(s.userNew))
	route("POST "+ui.NewUserPath, s.signedIn(s.csrf(s.userCreate)))
	route("GET "+ui.UserPath("{id}"), s.signedIn(s.userDocument))
	route("GET "+ui.UserEditPath("{id}"), s.signedIn(s.userEdit))
	route("POST "+ui.UserEditPath("{id}"), s.signedIn(s.csrf(s.userUpdate)))
	route("POST "+ui.UserBlockPath("{id}"), s.signedIn(s.csrf(s.userBlock)))
	route("GET "+ui.UserBindingPath("{id}"), s.signedIn(s.userBindingForm))
	route("POST "+ui.UserBindingPath("{id}"), s.signedIn(s.csrf(s.userBind)))
	route("POST "+ui.UserUnbindPath("{id}"), s.signedIn(s.csrf(s.userUnbind)))
	for _, g := range []userGrantKind{userRoleGrant, userCompanyGrant} {
		route("GET "+g.newPath("{id}"), s.signedIn(s.userGrantNew(g)))
		route("POST "+g.newPath("{id}"), s.signedIn(s.csrf(s.userGrantCreate(g))))
		route("GET "+g.endPath("{id}"), s.signedIn(s.userEndForm(g)))
		route("POST "+g.endPath("{id}"), s.signedIn(s.csrf(s.userEnd(g))))
	}
}

// userScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var userScreens = map[string][]Operation{
	"GET /users":                      {opMe, {ID: "listPrincipals", HiddenBy: permReadAccess}},
	"GET /users/new":                  {opMe, opPickList},
	"POST /users/new":                 {userWrite("createPrincipal"), opMe, opPickList},
	"GET /users/{id}":                 opUserDocument,
	"GET /users/{id}/edit":            {opMe, opUser, opPickList},
	"POST /users/{id}/edit":           {userWrite("updatePrincipal"), opMe, opUser, opPickList},
	"POST /users/{id}/block":          slices.Concat([]Operation{userWrite("blockPrincipal")}, opUserDocument),
	"GET /users/{id}/binding":         opUserBindForm,
	"POST /users/{id}/binding":        slices.Concat([]Operation{userBindWrite("bindPrincipal")}, opUserBindForm),
	"POST /users/{id}/unbind":         slices.Concat([]Operation{userBindWrite("unbindPrincipal")}, opUserDocument),
	"GET /users/{id}/roles/new":       opUserRoleForm,
	"POST /users/{id}/roles/new":      slices.Concat([]Operation{userWrite("createRoleAssignment")}, opUserRoleForm),
	"GET /users/{id}/companies/new":   opUserCoForm,
	"POST /users/{id}/companies/new":  slices.Concat([]Operation{userWrite("createCompanyAccess")}, opUserCoForm),
	"GET /role-assignments/{id}/end":  opUserRoleEnd,
	"POST /role-assignments/{id}/end": slices.Concat([]Operation{userWrite("endRoleAssignment")}, opUserRoleEnd),
	"GET /company-access/{id}/end":    opUserCoEnd,
	"POST /company-access/{id}/end":   slices.Concat([]Operation{userWrite("endCompanyAccess")}, opUserCoEnd),
}

// The notices of what was just done, on a principal's page, by the done
// the address names.
var userDone = map[string]i18n.Key{"created": i18n.UserDoneCreated, "updated": i18n.UserDoneUpdated, "blocked": i18n.UserDoneBlocked,
	"role": i18n.UserDoneRole, "company": i18n.UserDoneCompany, "role_ended": i18n.UserDoneRoleEnded,
	"company_ended": i18n.UserDoneCompanyEnded, "bound": i18n.UserDoneBound, "unbound": i18n.UserDoneUnbound}

// userDonePath is a principal's page with the notice of what was just
// done.
func userDonePath(id, done string) string {
	return ui.UserPath(id) + "?" + url.Values{"done": {done}}.Encode()
}

// userUnread answers a principal or a grant the API did not give: not
// found, or its refusal on a page of its own leading back to the list
// (the API down is already answered).
func (s *Server) userUnread(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error) {
	s.unreadIn(w, r, p, m, i18n.UserProblems, docRead{op: op, list: ui.UsersPath, title: i18n.UserOne, heading: i18n.UserOneRefused,
		back: i18n.UserBack}, res, err)
}
