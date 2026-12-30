package web

import (
	"net/http"
	"net/url"
	"regexp"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Number ranges (list, page), configuration versions (list, page, the
// document by section, read only), custom fields' schemas and country packs
// (list, page, read only: applyCountryPack is not offered) (batch 123, lane
// numbering; ADR-0004, ADR-0046, ADR-0048, ADR-0085). Every operation is a
// read. This file is the lane's: its routes, its inventory and the number
// ranges; the versions and the custom fields are in numbering_versions.go,
// the packs in numbering_packs.go. routes.go and operations.go already
// call both and need no further change.

// The number ranges and the configuration versions are read by
// permReadConfigVersions, the country packs by permReadConfig (both in
// operations.go).

// numberingPageSize is how many ranges, versions, packs or settings a
// page shows.
const numberingPageSize = 25

// numberingRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) numberingRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.NumberRangesPath, s.signedIn(s.numberingRanges))
	route("GET "+ui.NumberRangesPath+"/{id}", s.signedIn(s.numberingRange))
	route("GET "+ui.ConfigVersionsPath, s.signedIn(s.numberingVersions))
	route("GET "+ui.ConfigVersionsPath+"/{id}", s.signedIn(s.numberingVersion))
	route("GET "+ui.CustomFieldsPath+"/{entity}", s.signedIn(s.numberingCustom))
	route("GET "+ui.CountryPacksPath, s.signedIn(s.numberingPacks))
	route("GET "+ui.CountryPacksPath+"/{country}/{version}", s.signedIn(s.numberingPack))
}

// The lane's reads, each hidden by its operation's x-permission; getSchema
// has none of its own (the entity's read decides, x-entity-permissions).
var (
	opNumberingPacks = Operation{ID: "listCountryPacks", HiddenBy: permReadConfig}
)

// numberingScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var numberingScreens = map[string][]Operation{
	"GET /number-ranges":                     {opMe, {ID: "listNumberRanges", HiddenBy: permReadConfigVersions}, opCompanies, opPickList},
	"GET /number-ranges/{id}":                {opMe, {ID: "getNumberRange", HiddenBy: permReadConfigVersions}, opCompanies, opNames},
	"GET /config-versions":                   {opMe, {ID: "listConfigVersions", HiddenBy: permReadConfigVersions}, opNames},
	"GET /config-versions/{id}":              {opMe, {ID: "getConfigVersion", HiddenBy: permReadConfigVersions}, opNames},
	"GET /custom-fields/{entity}":            {opMe, {ID: "getSchema"}},
	"GET /country-packs":                     {opMe, opNumberingPacks},
	"GET /country-packs/{country}/{version}": {opMe, opNumberingPacks},
}

// numberingDocType is a document type as the API takes one.
var numberingDocType = regexp.MustCompile(`^[a-z_]+$`)

// numberingRanges is the number ranges' list (listNumberRanges), by
// document type, of the company, document type and fiscal year the query
// names.
func (s *Server) numberingRanges(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	entities := s.entities(ctx, m)
	l := ui.NumberingRangeList{Companies: companyOptions(companyNames(entities), q.Get(ui.FieldCompany)), DocType: q.Get(ui.FieldNumberingDocType),
		Year: q.Get(ui.FieldYear)}
	l.Years = s.fiscalYears(ctx, m, q.Get(ui.FieldCompany), l.Companies)
	l.Types = listedOrTyped(s.lookupList(ctx, m, ui.LookupNumberRangeType, uuidOr(q.Get(ui.FieldCompany))))
	params := numberingRangeParams(q, &l)
	status := http.StatusOK
	if l.Invalid {
		status = http.StatusBadRequest
	} else {
		res, err := s.API.ListNumberRanges(ctx, params)
		page, isPage := res.(*gen.NumberRangePage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listNumberRanges", res, err)
			if !show {
				return
			}
			l.Refusal, status = explain(i18n.NumberingRangesRefused, prob, m), int(prob.Status)
		} else {
			for _, n := range page.Items {
				l.Rows = append(l.Rows, numberingRangeRow(n, entities))
			}
			l.More = nextList(ui.NumberRangesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.NumberRanges(s.page(i18n.NumberingRangesTitle, ui.NumberRangesPath, p, m), l))
}

// numberingRangeParams are the API's filters the query names; what is
// wrong with one is said on l, which is then Invalid.
func numberingRangeParams(q url.Values, l *ui.NumberingRangeList) gen.ListNumberRangesParams {
	params := gen.ListNumberRangesParams{PageSize: gen.NewOptInt32(numberingPageSize)}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	if v := q.Get(ui.FieldCompany); v != "" {
		id, err := uuid.Parse(v)
		l.Invalid = err != nil
		params.LegalEntityID = gen.NewOptUUID(id)
	}
	if l.DocType != "" {
		if !numberingDocType.MatchString(l.DocType) {
			l.DocTypeError = i18n.NumberingDocTypeInvalid
		}
		params.DocumentType = gen.NewOptString(l.DocType)
	}
	year, wrong := fiscalYear(l.Year)
	setNumber(&params.FiscalYear, year)
	l.YearError = wrong
	l.Invalid = l.Invalid || l.DocTypeError != "" || l.YearError != ""
	return params
}

// numberingRangeRow is a range as the list and its page show it: its
// company by code where the companies could be read, and its state as its
// numbers tell it.
func numberingRangeRow(n gen.NumberRange, entities map[uuid.UUID]gen.LegalEntity) ui.NumberingRangeRow {
	state := ui.NumberingInUse
	switch {
	case n.NextValue > n.LastValue:
		state = ui.NumberingExhausted
	case n.NextValue == n.FirstValue:
		state = ui.NumberingUnused
	}
	return ui.NumberingRangeRow{Path: ui.NumberRangePath(n.ID.String()), Company: entities[n.LegalEntityID].Code, DocType: n.DocumentType,
		Prefix: n.Prefix, Year: n.FiscalYear, First: n.FirstValue, Last: n.LastValue, Next: n.NextValue, Gapless: n.IsGapless, State: state}
}

// numberingRange is one number range (getNumberRange) with its company
// and who set it up.
func (s *Server) numberingRange(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	res, err := s.API.GetNumberRange(ctx, gen.GetNumberRangeParams{ID: id})
	got, ok := res.(*gen.NumberRangeHeaders)
	if !ok {
		s.masterRefused(w, r, p, m, "getNumberRange", res, err, i18n.NumberingRangeTitle, i18n.NumberingRangeRefused, ui.NumberRangesPath, i18n.NumberingNav)
		return
	}
	n := got.Response
	entities := s.entities(ctx, m)
	rp := ui.NumberingRangePage{Row: numberingRangeRow(n, entities), Version: n.Version, Created: n.CreatedAt, Updated: n.UpdatedAt,
		CreatedBy: s.names(ctx, p, []uuid.UUID{n.CreatedBy})[n.CreatedBy]}
	if e, known := entities[n.LegalEntityID]; known {
		rp.CompanyName, rp.CompanyLink = e.Name, ui.CompanyPath(e.ID.String())
	}
	if m.may(permReadConfig) {
		rp.Changes = ui.ChangeRequestsPath
	}
	s.render(w, r, http.StatusOK, ui.NumberRange(s.page(i18n.NumberingRangeTitle, ui.NumberRangesPath, p, m), rp))
}
