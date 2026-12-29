package web

import (
	"context"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Org units (list by company, kind and status, new, a unit's page with its
// children, edit, activate, block, unblock) and the companies' writes on
// Finance's built pages (new, edit, activate, block, unblock) (batch 123,
// lane orgunits; ADR-0003, ADR-0085; SAP OX10/OX09/OX01/OVX5-light). This
// lane alone also changes accounts_companies.go and
// ui/accounts_companies.go. Its names begin with OrgUnit (orgUnits,
// orgUnitsBy and orgUnitJSON exist) and companyForm for the companies'
// writes. This file is the lane's routes, its inventory and the units'
// list; a unit's page and its decisions are in orgunits_page.go, its
// forms in orgunits_form.go, the companies' writes in
// orgunits_companies.go. Every write needs tenancy.org.manage
// (permManageOrg) and is offered to it alone (advisory, ADR-0052 §7: the
// API decides each call and its refusal is shown with its code); none is
// x-agent: false, so none is HumanOnly, though only people sign in to
// the web. Tenancy is the API's: a person sees and changes the units of
// the companies they have access to (ADR-0003 RLS, company access), and
// the web sends no tenant or company the person did not choose from
// what the API listed to them.

// orgUnitVerbs are the decisions on a unit and on a company, each a
// POST of its own.
var orgUnitVerbs = []string{ui.OrgUnitActivate, ui.OrgUnitBlock, ui.OrgUnitUnblock}

// orgUnitRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) orgUnitRoutes(route func(string, http.HandlerFunc)) {
	unit, company := ui.OrgUnitsPath+"/{id}", ui.CompaniesPath+"/{id}"
	route("GET "+ui.OrgUnitsPath, s.signedIn(s.orgUnitList))
	route("GET "+ui.NewOrgUnitPath, s.signedIn(s.orgUnitNew))
	route("POST "+ui.NewOrgUnitPath, s.signedIn(s.csrf(s.orgUnitCreate)))
	route("GET "+unit, s.signedIn(s.orgUnitDoc))
	route("GET "+unit+"/"+ui.OrgUnitEdit, s.signedIn(s.orgUnitEdit))
	route("POST "+unit+"/"+ui.OrgUnitEdit, s.signedIn(s.csrf(s.orgUnitSave)))
	route("GET "+ui.NewCompanyPath, s.signedIn(s.companyFormNew))
	route("POST "+ui.NewCompanyPath, s.signedIn(s.csrf(s.companyFormCreate)))
	route("GET "+company+"/"+ui.OrgUnitEdit, s.signedIn(s.companyFormEdit))
	route("POST "+company+"/"+ui.OrgUnitEdit, s.signedIn(s.csrf(s.companyFormSave)))
	for _, verb := range orgUnitVerbs {
		route("POST "+unit+"/"+verb, s.signedIn(s.csrf(s.orgUnitDecide(verb))))
		route("POST "+company+"/"+verb, s.signedIn(s.csrf(s.companyFormDecide(verb))))
	}
}

// The operations of the decisions by their verbs, on a unit and on a
// company.
var (
	orgUnitVerbOps     = map[string]string{ui.OrgUnitActivate: "activateOrgUnit", ui.OrgUnitBlock: "blockOrgUnit", ui.OrgUnitUnblock: "unblockOrgUnit"}
	companyFormVerbOps = map[string]string{ui.OrgUnitActivate: "activateLegalEntity", ui.OrgUnitBlock: "blockLegalEntity",
		ui.OrgUnitUnblock: "unblockLegalEntity"}
)

// orgUnitScreens are the operations each of the lane's routes calls, by
// its pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A unit's page
// reads the unit, the companies' names and its company's units (its
// parent and children); a decision draws it again when refused. A
// company's decision draws Finance's company page again (its reads:
// masterdataScreens').
var orgUnitScreens = func() map[string][]Operation {
	write := func(id string) Operation { return Operation{ID: id, HiddenBy: permManageOrg} }
	units := Operation{ID: "listOrgUnits", HiddenBy: permReadCompanies}
	get := Operation{ID: "getOrgUnit", HiddenBy: permReadCompanies}
	entity := Operation{ID: "getLegalEntity", HiddenBy: permReadCompanies}
	page := []Operation{opMe, get, opCompanies, units}
	unit, company := ui.OrgUnitsPath+"/{id}", ui.CompaniesPath+"/{id}"
	out := map[string][]Operation{
		"GET " + ui.OrgUnitsPath:                 {opMe, units, opCompanies},
		"GET " + ui.NewOrgUnitPath:               {opMe, opCompanies, units, opPickList},
		"POST " + ui.NewOrgUnitPath:              {write("createOrgUnit"), opMe, opCompanies, units, opPickList},
		"GET " + unit:                            page,
		"GET " + unit + "/" + ui.OrgUnitEdit:     {opMe, get, units, opPickList},
		"POST " + unit + "/" + ui.OrgUnitEdit:    {write("updateOrgUnit"), opMe, get, units, opPickList},
		"GET " + ui.NewCompanyPath:               {opMe, opCompanies, opPickList},
		"POST " + ui.NewCompanyPath:              {write("createLegalEntity"), opMe, opCompanies, opPickList},
		"GET " + company + "/" + ui.OrgUnitEdit:  {opMe, entity},
		"POST " + company + "/" + ui.OrgUnitEdit: {write("updateLegalEntity"), opMe, entity},
	}
	for _, verb := range orgUnitVerbs {
		out["POST "+unit+"/"+verb] = append([]Operation{write(orgUnitVerbOps[verb])}, page...)
		out["POST "+company+"/"+verb] = []Operation{write(companyFormVerbOps[verb]), opMe, entity, opToday, opLedgers}
	}
	return out
}()

// orgUnitPageSize is how many units a list page shows.
const orgUnitPageSize = 25

// orgUnitKinds are a unit's kinds the API names (an open enumeration), in
// the pages' words.
var orgUnitKinds = enumKeys(ui.OrgUnitKinds)

// orgUnitPath is a unit's page.
func orgUnitPath(id uuid.UUID) string { return ui.OrgUnitPath(id.String()) }

// orgUnitList is the org units' list: those of a company, a kind and a
// status the address names (every one by default), by code.
func (s *Server) orgUnitList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	f := ui.OrgUnitFilters{Company: q.Get(ui.FieldCompany), Kind: q.Get(ui.FieldOrgUnitKind), Status: q.Get(ui.FieldStatus)}
	companies := s.companies(ctx, m)
	l := ui.OrgUnitList{Filters: f, Companies: companyOptions(companies, f.Company)}
	if m.may(permManageOrg) {
		l.New = ui.NewOrgUnitPath
	}
	company, valid := idParam(f.Company)
	status := http.StatusBadRequest
	if l.Invalid = !valid; valid {
		params := gen.ListOrgUnitsParams{LegalEntityID: company, Kind: optional(f.Kind), Status: optional(f.Status),
			PageSize: gen.NewOptInt32(orgUnitPageSize), OrderBy: gen.NewOptString("code"), PageToken: optional(q.Get(ui.FieldPage))}
		status = s.orgUnitRows(w, r, p, m, q, params, companies, &l)
	}
	if status != 0 {
		s.render(w, r, status, ui.OrgUnits(s.page(i18n.OrgUnitTitle, ui.OrgUnitsPath, p, m), l))
	}
}

// orgUnitRows reads a page of units into the list, and is the page's
// status: 0 when the answer was written instead.
func (s *Server) orgUnitRows(w http.ResponseWriter, r *http.Request, p *person, m me, q url.Values, params gen.ListOrgUnitsParams,
	companies map[uuid.UUID]string, l *ui.OrgUnitList) int {
	res, err := s.API.ListOrgUnits(r.Context(), params)
	page, ok := res.(*gen.OrgUnitPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listOrgUnits", res, err)
		if !show {
			return 0
		}
		l.Refusal = explainIn(i18n.OrgUnitProblems, i18n.OrgUnitRefused, prob, m)
		return int(prob.Status)
	}
	l.Rows = orgUnitRowsOf(page.Items, companies)
	l.More = nextList(ui.OrgUnitsFor, q, page.NextPageToken)
	return http.StatusOK
}

// orgUnitRowsOf are units as a list shows them, each with its company's
// name ("" when the person may not read it).
func orgUnitRowsOf(units []gen.OrgUnit, companies map[uuid.UUID]string) []ui.OrgUnitRow {
	out := make([]ui.OrgUnitRow, 0, len(units))
	for _, u := range units {
		out = append(out, ui.OrgUnitRow{Path: orgUnitPath(u.ID), Code: u.Code, Name: u.Name, Company: companies[u.LegalEntityID],
			Kind: labelOf(orgUnitKinds, u.Kind), Status: labelOf(lifecycleStatuses, u.Status)})
	}
	return out
}

// orgUnitsOf are the units of a company (of every kind and status, by
// code, one page of maxOrgUnits): a unit's parent and children, a form's
// parents. ok is false when they could not be read (logged).
func (s *Server) orgUnitsOf(ctx context.Context, company uuid.UUID) ([]gen.OrgUnit, bool) {
	res, err := s.API.ListOrgUnits(ctx, gen.ListOrgUnitsParams{LegalEntityID: gen.NewOptUUID(company), PageSize: gen.NewOptInt32(maxOrgUnits),
		OrderBy: gen.NewOptString("code")})
	page, ok := res.(*gen.OrgUnitPage)
	if !ok {
		s.warnUnread(ctx, "web: a company's org units could not be read", "listOrgUnits", res, err)
		return nil, false
	}
	return page.Items, true
}
