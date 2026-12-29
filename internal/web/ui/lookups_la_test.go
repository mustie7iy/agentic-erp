package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The Administration forms' pick lists as a person who reads every list
// is given them (lookup roll-out, wave 3, lane la): the samples
// components() draws with them are what TestFixedFieldsArePickLists
// finds picked.
var (
	laYears      = listedOf(LookupFiscalYear, ds.Entry{Code: "2025", Name: "2025-01-01/2025-12-31"}, ds.Entry{Code: "2026", Name: "2026-01-01/2026-12-31"})
	laCurrencies = listedOf(LookupCurrency, ds.Entry{Code: "AED", Name: "UAE Dirham"}, ds.Entry{Code: "EUR", Name: "Euro"})
	laCountries  = listedOf(LookupCountry, ds.Entry{Code: "AE", Name: "United Arab Emirates"}, ds.Entry{Code: "DE", Name: "Germany"})
	laRegions    = listedOf(LookupTaxJurisdiction, ds.Entry{Code: "AE-AZ", Name: "AE-AZ"}, ds.Entry{Code: "AE-DU", Name: "AE-DU"})
)

// laGrantPicked is a grant's form whose permission is searched in the
// catalog as the person may read it.
func laGrantPicked(permissions Lookup) AccessRoleGrantForm {
	f := accessRoleGrantOf()
	f.Permissions = permissions
	return f
}

// laSodRulePicked is a new rule's form whose permissions are searched.
func laSodRulePicked() SodRuleForm {
	f := sodRuleFormOf()
	f.Permissions = listedOf(LookupPermission)
	return f
}

// laControlLinkPicked is a link's form whose permission is searched.
func laControlLinkPicked() GrcControlLinkForm {
	f := grcControlLinkOf(true)
	f.Permissions = listedOf(LookupPermission)
	return f
}

// laOrgUnitPicked is an org unit's form with its company's regions, one
// of them the unit's.
func laOrgUnitPicked(f OrgUnitForm) OrgUnitForm {
	f.Regions = laRegions
	f.Values[FieldOrgUnitRegion] = "AE-DU"
	return f
}

// laCompanyPicked is the new company's form with its lists, a country
// chosen.
func laCompanyPicked() CompanyFormNew {
	f := companyFormNewOf(true)
	f.Countries, f.Currencies = laCountries, laCurrencies
	f.Values[FieldCompanyFormCountry] = "AE"
	return f
}

// laUserPicked is a new agent's form with the currencies of its budget.
func laUserPicked() UserForm {
	f := userFormOf(false, true)
	f.Currencies = laCurrencies
	f.Values[FieldUserCurrency] = "EUR"
	return f
}

// laRecordsPicked is a records form with the company's years and the
// partners' search.
func laRecordsPicked(f RecordsForm) RecordsForm {
	f.Years, f.Partners = laYears, listedOf(LookupPartner)
	return f
}

// laHoldsPicked, laRunsPicked and laRangesPicked are the lists whose
// filter offers the fiscal years.
func laHoldsPicked() LegalHoldList {
	l := legalHoldsFixture()
	l.Years = laYears
	return l
}

func laRunsPicked() ArchivingRunList {
	l := archivingRunsFixture()
	l.Years = laYears
	return l
}

func laRangesPicked() NumberingRangeList {
	l := numberingRangeList()
	l.Years = laYears
	return l
}

// laAgentRunPicked is an agent's form whose company is chosen from the
// companies and whose customer is searched.
func laAgentRunPicked() AgentRunForm {
	f := agentRunFormOf(false)
	f.Fields[0].List, f.Fields[0].Choose = listedOf(LookupCompanyCode, ds.Entry{Code: "1000", Name: "Acme GmbH"}, ds.Entry{Code: "2000", Name: "Acme LLC"}), true
	f.Fields = append(f.Fields, AgentRunField{Name: "parameters.customer", Kind: AgentRunCode, Label: i18n.AgentRunParamCustomer,
		Help: i18n.AgentRunHelpCustomer, Required: true, List: listedOf(LookupCustomer)})
	return f
}

// TestAdministrationPickLists: each converted field of the
// Administration screens is the drop-down or the search picker of its
// list for a person who reads it (tag: its control's opening tag), with
// the value it holds chosen (page) and without what says how a code is
// typed; a person who may not read a form's list keeps the field typed,
// with its suggestions, and a filter bar's field as it was.
func TestAdministrationPickLists(t *testing.T) {
	t.Parallel()
	unreadHolds := laHoldsPicked()
	unreadHolds.Years = unreadOf(LookupFiscalYear)
	bare := func() RecordsForm { return RecordsForm{Key: "k", Values: map[string]string{FieldYear: "2025"}} }
	for name, tc := range map[string]struct {
		c                  templ.Component
		id                 string
		tag, without, page []string
	}{
		"grant": {accessRoleGrantPage(laGrantPicked(listedOf(LookupPermission))), "accessrole-permission",
			[]string{`data-erp-pick="search"`, `hx-get="/lookups/permission"`, `list="accessrole-permission-list"`}, nil, nil},
		"grant, unread": {accessRoleGrantPage(laGrantPicked(unreadOf(LookupPermission))), "accessrole-permission",
			[]string{`data-erp-pick="typed"`, `list="accessrole-permissions"`}, nil, nil},
		"sod rule": {sodRuleFormPage(laSodRulePicked()), "sodrule-b", []string{`data-erp-pick="search"`, `hx-get="/lookups/permission"`}, nil, nil},
		"control link": {grcControlLinkPage(laControlLinkPicked()), "grccontrol-permission",
			[]string{`data-erp-pick="search"`, `hx-get="/lookups/permission"`, `list="grccontrol-permission-list"`}, nil, nil},
		"new unit's region": {newOrgUnitPage(laOrgUnitPicked(orgUnitFormOf(true))), "orgunit-new-region",
			[]string{`<select`, `data-erp-pick="list"`, `hx-include="#orgunit-new-company"`}, []string{"maxlength"}, []string{`<option selected value="AE-DU">`}},
		"unit's region": {changeOrgUnitPage(laOrgUnitPicked(orgUnitChangeFormOf(true))), "orgunit-region",
			[]string{`<select`, `data-erp-pick="list"`}, []string{"hx-include"}, []string{`<option selected value="AE-DU">`}},
		"region, typed": {changeOrgUnitPage(orgUnitChangeFormOf(true)), "orgunit-region", []string{`<input`, `maxlength="6"`}, []string{"data-erp-pick"}, nil},
		"company's country": {companyFormNewPage(laCompanyPicked()), "company-new-country", []string{`<select`}, []string{"maxlength"},
			[]string{`<option selected value="AE">AE United Arab Emirates</option>`}},
		"company's currency": {companyFormNewPage(laCompanyPicked()), "company-new-currency", []string{`<select`}, nil, []string{`<option value="EUR">EUR Euro</option>`}},
		"agent's currency":   {userFormPage(laUserPicked()), "user-currency", []string{`<select`}, nil, []string{`<option selected value="EUR">EUR Euro</option>`}},
		"hold's year": {legalHoldFormPage(laRecordsPicked(bare())), "records-hold-year", []string{`<select`, `hx-include="#records-hold-company"`},
			[]string{"inputmode"}, []string{`<option selected value="2025">`}},
		"hold's partner": {legalHoldFormPage(laRecordsPicked(bare())), "records-hold-partner",
			[]string{`data-erp-pick="search"`, `hx-get="/lookups/partner"`}, nil, []string{"Type the start of its number or of its name"}},
		"run's year": {archivingRunFormPage(laRecordsPicked(bare())), "records-run-year", []string{`<select`, `hx-include="#records-run-company"`}, nil,
			[]string{`<option selected value="2025">`}},
		"holds' filter": {legalHoldsPage(laHoldsPicked()), "holds-year", []string{`<select`}, nil,
			[]string{`<option value="">All</option>`, `<option selected value="2025">`}},
		"holds' filter, unread": {legalHoldsPage(unreadHolds), "holds-year", []string{`<input`, `value="2025"`}, []string{"data-erp-pick"}, nil},
		"runs' filter":          {archivingRunsPage(laRunsPicked()), "runs-year", []string{`<select`}, nil, []string{`<option value="">All</option>`}},
		"ranges' filter":        {NumberRanges(signedIn(), laRangesPicked()), "ranges-year", []string{`<select`}, nil, []string{`<option selected value="2026">`}},
		"agent's company": {agentRunFormPage(laAgentRunPicked()), "agentrun-parameters-company", []string{`<select`, `data-erp-pick="list"`}, []string{"maxlength"},
			[]string{`<option selected value="1000">1000 Acme GmbH</option>`}},
		"agent's customer": {agentRunFormPage(laAgentRunPicked()), "agentrun-parameters-customer",
			[]string{`data-erp-pick="search"`, `hx-get="/lookups/customer"`}, nil, []string{"Type the start of its number or of its name"}},
		"packs' filter": {CountryPacks(signedIn(), NumberingPackList{Country: "AE", Countries: laCountries}), "packs-country", []string{`<select`}, nil,
			[]string{`<option value="">All</option>`, `<option selected value="AE">AE United Arab Emirates</option>`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page := markup(t, tc.c)
			got := field(t, page, tc.id)
			for _, want := range tc.tag {
				if !strings.Contains(got, want) {
					t.Errorf("%s: got %s, want %s in it", tc.id, got, want)
				}
			}
			for _, not := range tc.without {
				if strings.Contains(got, not) {
					t.Errorf("%s: got %s, want no %s in it", tc.id, got, not)
				}
			}
			for _, want := range tc.page {
				if !strings.Contains(page, want) {
					t.Errorf("%s: got no %s in the page %s", tc.id, want, page)
				}
			}
		})
	}
}

// TestAdministrationPickHints: a field that became a search says to
// choose from the list, and a form whose permissions are searched draws
// no suggestions of its own; the typed fallback keeps both.
func TestAdministrationPickHints(t *testing.T) {
	t.Parallel()
	picked, unread := markup(t, accessRoleGrantPage(laGrantPicked(listedOf(LookupPermission)))), markup(t, accessRoleGrantPage(laGrantPicked(unreadOf(LookupPermission))))
	if want := "choose it from the list"; !strings.Contains(picked, want) {
		t.Errorf("picked: got no %q in %s", want, picked)
	}
	if not := `id="accessrole-permissions"`; strings.Contains(picked, not) {
		t.Errorf("picked: got the suggestions %s, want none: the catalog is searched", not)
	}
	for _, want := range []string{`id="accessrole-permissions"`, "not every code the ERP knows", "You may not see this list"} {
		if !strings.Contains(unread, want) {
			t.Errorf("unread: got no %q in %s", want, unread)
		}
	}
	region := markup(t, newOrgUnitPage(laOrgUnitPicked(orgUnitFormOf(true))))
	if want := "among those the company&#39;s tax codes name"; !strings.Contains(region, want) {
		t.Errorf("region: got no %q in %s", want, region)
	}
}
