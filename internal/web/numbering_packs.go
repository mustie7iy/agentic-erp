package web

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The released country packs (lane numbering, ADR-0048): the same for
// every tenant, read only. applyCountryPack is not offered (the product
// owner: tax packs read only); a pack's page shows what the list gives of
// it, since the API has no read of one pack.

// numberingCountry and numberingPackVersion are a pack's country and
// version as the API writes them.
var (
	numberingCountry     = regexp.MustCompile(`^[A-Z]{2}$`)
	numberingPackVersion = regexp.MustCompile(`^[0-9]{4}\.[1-9][0-9]*$`)
)

// numberingPackPage is how many of a country's packs its pack's page
// reads: the API's largest page, far more versions than a country has.
const numberingPackPage = 500

// numberingPacks is the country packs' list (listCountryPacks), by
// country and version, of the country the query names (in either case).
func (s *Server) numberingPacks(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.NumberingPackList{Country: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldNumberingCountry))),
		Countries: s.lookupList(r.Context(), m, ui.LookupCountry, uuid.Nil)}
	params := gen.ListCountryPacksParams{PageSize: gen.NewOptInt32(numberingPageSize)}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	setString(&params.Country, l.Country)
	status := http.StatusOK
	if l.Country != "" && !numberingCountry.MatchString(l.Country) {
		l.CountryError, l.Invalid, status = i18n.NumberingCountryInvalid, true, http.StatusBadRequest
	} else {
		res, err := s.API.ListCountryPacks(r.Context(), params)
		page, isPage := res.(*gen.CountryPackPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listCountryPacks", res, err)
			if !show {
				return
			}
			l.Refusal, status = explain(i18n.NumberingPacksRefused, prob, m), int(prob.Status)
		} else {
			for _, pk := range page.Items {
				l.Rows = append(l.Rows, numberingPackRow(pk))
			}
			l.More = nextList(ui.CountryPacksFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.CountryPacks(s.page(i18n.NumberingPacksTitle, ui.CountryPacksPath, p, m), l))
}

// numberingPackRow is a pack as the list and its page show it.
func numberingPackRow(pk gen.CountryPack) ui.NumberingPackRow {
	return ui.NumberingPackRow{Path: ui.CountryPackPath(pk.Country, pk.Version), Country: pk.Country, Version: pk.Version, Name: pk.Name,
		ValidFrom: pk.ValidFrom, SignedOff: pk.SignedOff}
}

// numberingPack is one released pack: its country's packs read
// (listCountryPacks) and the version the address names found among them;
// a country or version of no valid form, or one not released, is not
// found.
func (s *Server) numberingPack(w http.ResponseWriter, r *http.Request, p *person) {
	country, version := r.PathValue("country"), r.PathValue("version")
	if !numberingCountry.MatchString(country) || !numberingPackVersion.MatchString(version) {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.ListCountryPacks(r.Context(), gen.ListCountryPacksParams{Country: gen.NewOptString(country),
		PageSize: gen.NewOptInt32(numberingPackPage)})
	page, ok := res.(*gen.CountryPackPage)
	if !ok {
		s.masterRefused(w, r, p, m, "listCountryPacks", res, err, i18n.NumberingPacksTitle, i18n.NumberingPackRefused, ui.CountryPacksPath,
			i18n.NumberingNavPacks)
		return
	}
	for _, pk := range page.Items {
		if pk.Version == version {
			s.render(w, r, http.StatusOK, ui.CountryPack(s.page(i18n.NumberingPacksTitle, ui.CountryPacksPath, p, m), numberingPackOf(pk)))
			return
		}
	}
	s.notFound(w, r)
}

// numberingPackOf is a pack's page: its sign-off, contents, sources and
// retention periods as the API gives them.
func numberingPackOf(pk gen.CountryPack) ui.NumberingPackPage {
	c := pk.Contents
	pp := ui.NumberingPackPage{Row: numberingPackRow(pk), Hash: pk.Hash, Contents: ui.NumberingContents{Accounts: c.Accounts, TaxCodes: c.TaxCodes,
		Holidays: c.Holidays, NumberRanges: c.NumberRanges, PaymentTerms: c.PaymentTerms, RetentionRules: c.RetentionRules}}
	if so, ok := pk.SignOff.Get(); ok {
		pp.Specialist, pp.Signed = so.TaxSpecialist, so.Date
	}
	for _, src := range pk.Sources {
		pp.Sources = append(pp.Sources, ui.NumberingSource{Title: src.Title, URL: src.URL, Retrieved: src.Retrieved})
	}
	for _, rt := range pk.Retention {
		pp.Retention = append(pp.Retention, ui.NumberingRetention{Kind: rt.Kind, Years: rt.Years, Source: rt.Source})
	}
	return pp
}
