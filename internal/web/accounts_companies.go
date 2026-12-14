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

// The companies (batch 117, lane masterdata), read only: the legal
// entities the person has access to (listLegalEntities) and one of them
// (getLegalEntity) with its date today in its time zone
// (getLegalEntityToday) and the ledgers it keeps (listLedgers). The page
// shows what the API returns of a company: it returns no tax
// registration or identity number, so none is shown.

// companyList is a page of companies by code, of the status the query
// names.
func (s *Server) companyList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.CompanyList{Status: q.Get(ui.FieldStatus)}
	params := gen.ListLegalEntitiesParams{PageSize: gen.NewOptInt32(masterPageSize), OrderBy: gen.NewOptString("code")}
	if l.Status != "" {
		params.Status = gen.NewOptString(l.Status)
	}
	if v := q.Get("page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	status := http.StatusOK
	res, err := s.API.ListLegalEntities(r.Context(), params)
	page, isPage := res.(*gen.LegalEntityPage)
	if !isPage {
		prob, show := s.refusal(w, r, p, "listLegalEntities", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.MasterProblems, i18n.MasterCompaniesRefused, prob, m), int(prob.Status)
	} else {
		for _, e := range page.Items {
			l.Rows = append(l.Rows, ui.CompanyRow{Path: ui.CompanyPath(e.ID.String()), Code: e.Code, Name: e.Name, Country: e.CountryCode, Currency: e.LocalCurrency,
				Status: labelOf(lifecycleStatuses, e.Status)})
		}
		if next := page.NextPageToken.Or(""); next != "" {
			l.More = ui.CompaniesFor(with(q, "page", next))
		}
	}
	var ma ui.CompanyFormManage
	if m.may(permManageOrg) {
		ma.New = ui.NewCompanyPath
	}
	s.render(w, r, status, ui.CompaniesManaged(s.page(i18n.MasterCompaniesTitle, ui.CompaniesPath, p, m), l, ma))
}

// companyPage is one company.
func (s *Server) companyPage(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showCompany(w, r, p, m, id, http.StatusOK, orgUnitTyped{}, nil)
}

// showCompany reads the company and renders its page with status: for a
// person who may manage companies, its change form and the decision its
// status allows (batch 123, lane orgunits: orgunits_companies.go), fresh
// at the company's current ETag and holding what was typed in it, and
// the API's refusal of a decision.
func (s *Server) showCompany(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t orgUnitTyped, refused *ui.Refusal) {
	ctx := r.Context()
	res, err := s.API.GetLegalEntity(ctx, gen.GetLegalEntityParams{ID: id})
	got, ok := res.(*gen.GetLegalEntityOKHeaders)
	if !ok {
		s.masterRefused(w, r, p, m, "getLegalEntity", res, err, i18n.MasterCompanyTitle, i18n.MasterCompanyRefused, ui.CompaniesPath, i18n.MasterNavCompanies)
		return
	}
	e := got.Response
	cp := ui.CompanyPage{Code: e.Code, Name: e.Name, Country: e.CountryCode, Currency: e.LocalCurrency, Status: labelOf(lifecycleStatuses, e.Status),
		UpdatedAt: e.UpdatedAt, Today: s.companyToday(ctx, id), Ledgers: companyLedgers(s.ledgers(ctx, m), id)}
	if m.may(permReadAccounts) {
		cp.Accounts = ui.AccountsFor(url.Values{ui.FieldCompany: {id.String()}})
	}
	ma := companyFormManage(e, m, p, companyFormTag(got), r.URL.Query(), t)
	ma.Refusal = refused
	s.render(w, r, status, ui.CompanyManaged(s.page(i18n.MasterCompanyTitle, ui.CompaniesPath, p, m), cp, ma))
}

// companyToday is the company's date today and its time zone, as the API
// tells them (getLegalEntityToday); nil when it does not (logged): a
// tenant without an active configuration has no zone to tell, and that is
// no reason to refuse the company's page.
func (s *Server) companyToday(ctx context.Context, id uuid.UUID) *ui.CompanyDay {
	res, err := s.API.GetLegalEntityToday(ctx, gen.GetLegalEntityTodayParams{ID: id})
	day, ok := res.(*gen.LegalEntityToday)
	if !ok {
		s.Log.WarnContext(ctx, "web: the company's date could not be read", unanswered("getLegalEntityToday", res, err)...)
		return nil
	}
	return &ui.CompanyDay{Date: day.Date, Zone: day.TimeZone}
}

// companyLedgers are the ledgers the company keeps, the leading one
// first; nil when the ledgers could not be listed.
func companyLedgers(ledgers []gen.Ledger, company uuid.UUID) []ui.CompanyLedger {
	if ledgers == nil {
		return nil
	}
	out := []ui.CompanyLedger{}
	for _, l := range keptBy(ledgers, company.String()) {
		out = append(out, ui.CompanyLedger{Code: l.Code, Name: l.Name, Principle: l.AccountingPrinciple, Leading: l.IsLeading})
	}
	return out
}
