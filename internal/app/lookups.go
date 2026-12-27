package app

import (
	"maps"

	"github.com/mustie7iy/agentic-erp/internal/agents"
	"github.com/mustie7iy/agentic-erp/internal/assets"
	"github.com/mustie7iy/agentic-erp/internal/configuration"
	"github.com/mustie7iy/agentic-erp/internal/controlling"
	"github.com/mustie7iy/agentic-erp/internal/einvoicing"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/lookups"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/payments"
	"github.com/mustie7iy/agentic-erp/internal/taxfiling"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// LookupKinds are the pick lists the API serves (ADR-0087 §4), each read
// by the provider its own context publishes: the code lists of the
// tenant's active configuration, the fixed list of a UAE credit note's
// reason codes, the permission catalog, the currencies and the master
// data (masterDataKinds, partyKinds). A context that publishes a
// provider of another kind adds it here with its flags: Party for
// entries naming persons or trading partners, NeedsCompany for a list
// kept per company.
func LookupKinds() map[string]lookups.Kind {
	kinds := map[string]lookups.Kind{
		"credit_note_reason": {Provider: einvoicing.CreditNoteReasons},
		"currency":           {Provider: ledger.LookupCurrencies},
		"permission":         {Provider: identity.Catalog{}.PermissionList},
	}
	for kind, list := range (configuration.CodeLists{CompanyCode: companyCodes{}.CompanyCode}).Kinds() {
		kinds[kind] = lookups.Kind{Provider: list.Provider, NeedsCompany: list.NeedsCompany}
	}
	maps.Copy(kinds, masterDataKinds())
	maps.Copy(kinds, partyKinds())
	return kinds
}

// masterDataKinds are the pick lists of master data that names no person
// and no trading partner, read under lookup.code.read alone. A kind is
// NeedsCompany exactly where its provider refuses a query without a
// company (lookup.CompanyRequired): its codes are a company's.
func masterDataKinds() map[string]lookups.Kind {
	return map[string]lookups.Kind{
		"account":          {Provider: ledger.LookupAccounts, NeedsCompany: true},
		"asset":            {Provider: assets.LookupAssets, NeedsCompany: true},
		"batch":            {Provider: inventory.LookupBatches},
		"cost_center":      {Provider: ledger.LookupCostCenters, NeedsCompany: true},
		"fiscal_period":    {Provider: ledger.LookupFiscalPeriods, NeedsCompany: true},
		"fiscal_year":      {Provider: ledger.LookupFiscalYears, NeedsCompany: true},
		"house_bank":       {Provider: payments.LookupHouseBanks, NeedsCompany: true},
		"internal_order":   {Provider: controlling.LookupInternalOrders, NeedsCompany: true},
		"legal_entity":     {Provider: tenancy.LookupLegalEntities},
		"material":         {Provider: materials.LookupMaterials},
		"plan_category":    {Provider: controlling.LookupPlanCategories},
		"plant":            {Provider: tenancy.LookupOrgUnits("plant"), NeedsCompany: true},
		"profit_center":    {Provider: ledger.LookupProfitCenters},
		"purchasing_org":   {Provider: tenancy.LookupOrgUnits("purchasing_org"), NeedsCompany: true},
		"role":             {Provider: identity.LookupRoles},
		"sales_org":        {Provider: tenancy.LookupOrgUnits("sales_org"), NeedsCompany: true},
		"segment":          {Provider: ledger.LookupSegments},
		"serial_number":    {Provider: inventory.LookupSerialNumbers},
		"storage_location": {Provider: tenancy.LookupOrgUnits("storage_location"), NeedsCompany: true},
		"tax_authority":    {Provider: taxfiling.LookupTaxAuthorities},
		"unit_of_measure":  {Provider: materials.LookupUnits},
	}
}

// partyKinds are the pick lists whose entries name persons or trading
// partners, read under lookup.party.read besides (lookups.PartyKinds).
// An employee is a business partner in the supplier role, the one an
// expense report names and pays (payables' expense employees), so its
// list is the suppliers'; with a company, those set up in it.
func partyKinds() map[string]lookups.Kind {
	return map[string]lookups.Kind{
		"business_partner": {Provider: partner.LookupPartners(""), Party: true},
		"customer":         {Provider: partner.LookupPartners("customer"), Party: true},
		"employee":         {Provider: partner.LookupPartners("supplier"), Party: true},
		"supplier":         {Provider: partner.LookupPartners("supplier"), Party: true},
		"user":             {Provider: identity.LookupUsers, Party: true},
	}
}

// lookupKinds is LookupKinds; tests replace it.
var lookupKinds = LookupKinds

// lookupEndpoints is the pick list operation with every kind registered;
// a kind the registry refuses (a party kind registered without its flag)
// stops the API's construction.
func lookupEndpoints(cfg Config) (*lookups.Endpoints, error) {
	kinds := lookups.NewRegistry()
	if err := kinds.RegisterAll(lookupKinds()); err != nil {
		return nil, err
	}
	return &lookups.Endpoints{Pages: cfg.Pages, Kinds: kinds, CompanyCode: companyCodes{}.CompanyCode}, nil
}

// checkedEndpoints are the endpoint sets whose construction can refuse
// the start: the agents', whose allow-list is built from the agents'
// declarations (ADR-0086), and the pick lists', whose registry refuses a
// kind (ADR-0087).
func checkedEndpoints(cfg Config) (*agents.Endpoints, *lookups.Endpoints, error) {
	asking, err := agentsEndpoints(cfg)
	if err != nil {
		return nil, nil, err
	}
	picking, err := lookupEndpoints(cfg)
	return asking, picking, err
}
