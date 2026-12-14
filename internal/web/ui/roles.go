package ui

// Roles, their permission grants and segregation-of-duties rules (batch
// 123, lane roles; ADR-0010, ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with AccessRole, its names too (Role…
// are the consolidation's fields), or SodRule.

// RolesPath is the roles' list, NewRolePath the form of a new one,
// SodRulesPath the segregation-of-duties rules' list.
const (
	RolesPath    = "/roles"
	NewRolePath  = RolesPath + "/new"
	SodRulesPath = "/sod-rules"
)

// RolePath is a role's page with its permissions and holders.
func RolePath(id string) string { return RolesPath + "/" + id }

// RoleGrantPath is the form that grants a role a permission.
func RoleGrantPath(id string) string { return RolePath(id) + "/permissions/new" }

// SodRulePath is a segregation-of-duties rule's page.
func SodRulePath(id string) string { return SodRulesPath + "/" + id }
