package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Fixed assets: the list, an asset's page with its schedule by ledger and
// year and its movements, the new asset's form, an asset's changes and a
// planned asset's cancellation (batch 122, lane fixedassets; ADR-0057,
// ADR-0085; SAP AS01-AS03, AW01N-light). Its names begin with FixedAsset:
// the stem is never assets (assets.go is the static files', a guarded
// file). This file is the lane's: its routes, its inventory and the
// assets' list. An asset's page and its cancellation are in
// fixedassets_page.go, the new asset's form in fixedassets_new.go and the
// change form in fixedassets_change.go. An asset's acquisition,
// impairment, retirement and transfer are the lanes assetpostings' and
// assetretire's forms, which the asset's page links to. routes.go and
// operations.go already call both and need no further change.

// fixedAssetRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) fixedAssetRoutes(route func(string, http.HandlerFunc)) {
	asset := ui.FixedAssetsPath + "/{id}"
	route("GET "+ui.FixedAssetsPath, s.signedIn(s.fixedAssetList))
	route("GET "+ui.NewFixedAssetPath, s.signedIn(s.fixedAssetNew))
	route("POST "+ui.NewFixedAssetPath, s.signedIn(s.csrf(s.fixedAssetCreate)))
	route("GET "+asset, s.signedIn(s.fixedAssetDoc))
	route("POST "+asset+"/"+ui.FixedAssetCancel, s.signedIn(s.csrf(s.fixedAssetCancel)))
	route("GET "+asset+"/"+ui.FixedAssetEdit, s.signedIn(s.fixedAssetEdit))
	route("POST "+asset+"/"+ui.FixedAssetEdit, s.signedIn(s.csrf(s.fixedAssetSave)))
}

// permFixedAssetChange is the x-permission of an asset's creation, change
// and cancellation; the form is refused and the actions hidden without it
// (advisory, ADR-0052 §7; the API decides). The postings' forms the
// asset's page links to need permPostAssets (operations.go).
const permFixedAssetChange = "assets.asset.change"

// fixedAssetScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. An asset's
// page reads the asset, and in its views its schedule or its movements;
// its cancellation draws it again when refused. The new asset's form
// lists the classes and looks the cost and profit centers typed up by
// their codes; the change form reads the asset it changes. The pick
// lists (opPickList) are the company's fiscal years and periods an
// asset's views and its change form choose from, and the lookup that
// finds the centers a new asset picked; the list's and the new asset's
// form's pickers ask the workspace's lookup as the person types. Every
// write is a person's alone (x-agent: false).
var fixedAssetScreens = func() map[string][]Operation {
	write := func(id string) Operation { return Operation{ID: id, HiddenBy: permFixedAssetChange, HumanOnly: true} }
	get := Operation{ID: "getAsset", HiddenBy: permReadAssets}
	classes := Operation{ID: "listAssetClasses", HiddenBy: permReadAssets}
	page := []Operation{opMe, get, {ID: "getAssetSchedule", HiddenBy: permReadAssets}, {ID: "listAssetMovements", HiddenBy: permReadAssets}, opToday,
		opPickList}
	asset := ui.FixedAssetsPath + "/{id}"
	return map[string][]Operation{
		"GET " + ui.FixedAssetsPath: {opMe, {ID: "listAssets", HiddenBy: permReadAssets}, opCompanies, classes,
			{ID: "listCostCenters", HiddenBy: permReadCenters}},
		"GET " + ui.NewFixedAssetPath: {opMe, opCompanies, classes},
		"POST " + ui.NewFixedAssetPath: {write("createAsset"), opMe, opCompanies, classes, {ID: "listCostCenters", Lookup: true},
			{ID: "listProfitCenters", Lookup: true}, opPickList},
		"GET " + asset: page,
		"POST " + asset + "/" + ui.FixedAssetCancel: append([]Operation{write("cancelAsset")}, page...),
		"GET " + asset + "/" + ui.FixedAssetEdit:    {opMe, get, opPickList},
		"POST " + asset + "/" + ui.FixedAssetEdit:   {write("updateAsset"), opMe, get, opPickList},
	}
}()

// fixedAssetPageSize is how many assets a list page shows.
const fixedAssetPageSize = 25

// fixedAssetStatuses are an asset's statuses the API names (an open
// enumeration), in the pages' words.
var fixedAssetStatuses = map[string]i18n.Key{"planned": i18n.FixedAssetStatusPlanned, "active": i18n.FixedAssetStatusActive,
	"retired": i18n.FixedAssetStatusRetired, "cancelled": i18n.FixedAssetStatusCancelled}

// fixedAssetTabs are the list's views, in order: the active assets (the
// list's own, without a status in the address), those planned and not
// capitalised yet, the retired and the cancelled ones, and every asset.
var fixedAssetTabs = []struct {
	status string
	label  i18n.Key
}{{"", i18n.FixedAssetStatusActive}, {"planned", i18n.FixedAssetStatusPlanned}, {"retired", i18n.FixedAssetStatusRetired},
	{"cancelled", i18n.FixedAssetStatusCancelled}, {ui.FixedAssetStatusAll, i18n.FixedAssetTabAll}}

// fixedAssetPath is an asset's page.
func fixedAssetPath(id uuid.UUID) string { return ui.FixedAssetPath(id.String()) }

// fixedAssetStatusParam is the status the API is asked for by the list's
// tab: active for the list's own, none for every asset.
func fixedAssetStatusParam(tab string) gen.OptString {
	switch tab {
	case "":
		return gen.NewOptString("active")
	case ui.FixedAssetStatusAll:
		return gen.OptString{}
	}
	return gen.NewOptString(tab)
}

// fixedAssetParams are the API's filters the address asks for; valid is
// false when the company or the cost center is no id.
func fixedAssetParams(q url.Values, f ui.FixedAssetFilters) (params gen.ListAssetsParams, valid bool) {
	params = gen.ListAssetsParams{PageSize: gen.NewOptInt32(fixedAssetPageSize), Status: fixedAssetStatusParam(f.Status), ClassCode: optional(f.Class),
		AssetNumber: optional(f.Number), PageToken: optional(q.Get(ui.FieldPage))}
	var company, center bool
	params.LegalEntityID, company = idParam(f.Company)
	params.CostCenterID, center = idParam(f.Center)
	return params, company && center
}

// fixedAssetList is the fixed assets' list: those of a status, a company,
// a class, a cost center or a number, the active ones when the address
// names no status, by number.
func (s *Server) fixedAssetList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	f := ui.FixedAssetFilters{Company: q.Get(ui.FieldCompany), Center: q.Get(ui.FieldCostCenter), Status: q.Get(ui.FieldStatus),
		Class: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldFixedAssetClass))), Number: strings.TrimSpace(q.Get(ui.FieldFixedAssetNumber))}
	companies := s.companies(ctx, m)
	l := ui.FixedAssetList{Filters: f, Companies: companyOptions(companies, f.Company), Tabs: fixedAssetTabsOf(q, f.Status),
		Classes: s.fixedAssetClasses(ctx, gen.OptUUID{}, f.Class), Assets: s.lookupOf(m, ui.LookupFixedAsset)}
	if m.may(permFixedAssetChange) {
		l.New = ui.NewFixedAssetPath
	}
	params, valid := fixedAssetParams(q, f)
	status := http.StatusBadRequest
	if l.Invalid = !valid; valid {
		l.Centers = s.intOrderCenters(ctx, m, params.LegalEntityID, f.Center)
		status = s.fixedAssetRows(w, r, p, m, q, params, companies, &l)
	}
	if status != 0 {
		s.render(w, r, status, ui.FixedAssets(s.page(i18n.FixedAssetTitle, ui.FixedAssetsPath, p, m), l))
	}
}

// fixedAssetTabsOf are the list's status tabs, each keeping the other
// filters and leaving the page.
func fixedAssetTabsOf(q url.Values, current string) []ui.StatusTab {
	out := make([]ui.StatusTab, 0, len(fixedAssetTabs))
	for _, t := range fixedAssetTabs {
		out = append(out, ui.StatusTab{Label: t.label, Path: ui.FixedAssetsFor(with(q, ui.FieldStatus, t.status)), Current: t.status == current})
	}
	return out
}

// fixedAssetClassLimit is how many asset classes the forms and the
// filter offer: the configuration's classes, a short list.
const fixedAssetClassLimit = 100

// fixedAssetClasses are the asset classes to choose, by code: a
// company's (those it uses) or every one; none when they could not be
// read (logged: the list still shows, the form says the class is
// needed).
func (s *Server) fixedAssetClasses(ctx context.Context, company gen.OptUUID, chosen string) []ui.Option {
	res, err := s.API.ListAssetClasses(ctx, gen.ListAssetClassesParams{LegalEntityID: company, PageSize: gen.NewOptInt32(fixedAssetClassLimit)})
	page, ok := res.(*gen.AssetClassPage)
	if !ok {
		s.Log.WarnContext(ctx, "web: the asset classes could not be read", unanswered("listAssetClasses", res, err)...)
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, c := range page.Items {
		out = append(out, ui.Option{Value: c.Code, Text: c.Code + " " + c.Name, Selected: c.Code == chosen})
	}
	return out
}

// fixedAssetRows reads a page of assets into the list, and is the page's
// status: 0 when the answer was written instead.
func (s *Server) fixedAssetRows(w http.ResponseWriter, r *http.Request, p *person, m me, q url.Values, params gen.ListAssetsParams,
	companies map[uuid.UUID]string, l *ui.FixedAssetList) int {
	res, err := s.API.ListAssets(r.Context(), params)
	page, ok := res.(*gen.AssetPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listAssets", res, err)
		if !show {
			return 0
		}
		l.Refusal = explainIn(i18n.FixedAssetProblems, i18n.FixedAssetRefused, prob, m)
		return int(prob.Status)
	}
	for _, a := range page.Items {
		row := ui.FixedAssetRow{Path: fixedAssetPath(a.ID), Number: a.AssetNumber, Description: a.Description, Company: companies[a.LegalEntityID],
			Class: a.ClassName, Center: a.CostCenterCode.Or(""), Capitalised: a.CapitalisedOn.Or(time.Time{}), Status: labelOf(fixedAssetStatuses, a.Status),
			State: a.Status}
		if row.Company == "" {
			row.Company = a.CompanyCode
		}
		if len(a.Values) > 0 {
			v := moneyOf(a.Values[0].NetBookValue)
			row.Value = &v
		}
		l.Rows = append(l.Rows, row)
	}
	l.More = nextList(ui.FixedAssetsFor, q, page.NextPageToken)
	return http.StatusOK
}
