package ui

// Org units and the companies' writes (batch 123, lane orgunits; ADR-0003,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with OrgUnit. The companies' list and page stay Finance's
// (accounts_companies.go, CompaniesPath, CompanyPath); this lane adds the
// forms that create and edit a company there.

// OrgUnitsPath is the org units' list, NewOrgUnitPath the form of a new
// one, NewCompanyPath the form of a new company.
const (
	OrgUnitsPath   = "/org-units"
	NewOrgUnitPath = OrgUnitsPath + "/new"
	NewCompanyPath = CompaniesPath + "/new"
)

// OrgUnitPath is an org unit's page with its children.
func OrgUnitPath(id string) string { return OrgUnitsPath + "/" + id }

// CompanyEditPath is the form that changes a company.
func CompanyEditPath(id string) string { return CompanyPath(id) + "/edit" }
