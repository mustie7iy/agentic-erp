package ui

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
