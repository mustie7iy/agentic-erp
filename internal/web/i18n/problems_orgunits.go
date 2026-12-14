package i18n

// OrgUnitProblems are the codes the org units' and the companies' writes
// (batch 123, lane orgunits) explain in their own words, looked up before
// Problems: what createOrgUnit and updateOrgUnit answer about a parent,
// a region, a code and a kind, what the companies' writes answer about a
// code, a country and a currency, a decision the status no longer
// allows, and a form sent at another version.
var OrgUnitProblems = map[string]Key{
	"request.version_mismatch":        OrgUnitProblemVersion,
	"tenancy.invalid_parent":          OrgUnitProblemInvalidParent,
	"tenancy.invalid_region":          OrgUnitProblemInvalidRegion,
	"tenancy.invalid_status":          OrgUnitProblemInvalidStatus,
	"tenancy.legal_entity_code_taken": OrgUnitProblemCompanyTaken,
	"tenancy.org_unit_code_taken":     OrgUnitProblemCodeTaken,
	"tenancy.unknown_country":         OrgUnitProblemUnknownCountry,
	"tenancy.unknown_currency":        OrgUnitProblemUnknownCurrency,
	"tenancy.unknown_org_unit_kind":   OrgUnitProblemUnknownKind,
}
