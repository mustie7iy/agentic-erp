package web

import (
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Tax: the registrations with their periods, a return's draft and the returns (batch 117, lane tax; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.
//
// Tax is a legal area (ADR-0049 §10, §11): every box, label and amount a
// page shows is the API's, as it gives it; the workspace computes none
// and decides nothing about a period (whether it has ended, whether a
// return may be prepared, filed or amended): the API answers, and its
// refusal is explained by its code. The draft and its preparation are in
// tax_draft.go, a prepared return and the decisions on it in
// tax_return.go.

// The permissions the tax screens hide by, each the x-permission of the
// operation it stands for.
const (
	permReadRegistrations = "tax.registration.read"
	permReadReturns       = "tax.return.read"
	permPrepareReturns    = "tax.return.prepare"
	permFileReturns       = "tax.return.file"
)

// A tax page lists taxPageSize registrations, periods, returns or items;
// maxAuthority is the longest authority code the API's filter takes.
const (
	taxPageSize  = 25
	maxAuthority = 20
)

// The values of the tax screens' open enumerations the catalog names.
var (
	taxFrequencies = map[string]i18n.Key{"monthly": i18n.TaxFrequencyMonthly, "quarterly": i18n.TaxFrequencyQuarterly, "annual": i18n.TaxFrequencyAnnual}
	taxStatuses    = map[string]i18n.Key{"active": i18n.TaxStatusActive, "inactive": i18n.TaxStatusInactive}
	returnKinds    = map[string]i18n.Key{"original": i18n.TaxKindOriginal, "amendment": i18n.TaxKindAmendment}
	returnStatuses = map[string]i18n.Key{"prepared": i18n.TaxReturnPrepared, "approved": i18n.TaxReturnApproved, "filed": i18n.TaxReturnFiled,
		"withdrawn": i18n.TaxReturnWithdrawn, "rejected": i18n.TaxReturnRejected}
)

// taxRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) taxRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.TaxPath, s.signedIn(s.taxRegistrations))
	route("GET "+ui.TaxRegistrationsPath+"/{id}", s.signedIn(s.taxRegistration))
	route("GET "+ui.TaxRegistrationsPath+"/{id}/draft", s.signedIn(s.taxDraft))
	route("POST "+ui.TaxRegistrationsPath+"/{id}/"+ui.TaxPrepare, s.signedIn(s.csrf(s.prepareTaxReturn)))
	route("GET "+ui.TaxReturnsPath+"/{id}", s.signedIn(s.taxReturn))
	for verb := range taxOps {
		route("POST "+ui.TaxReturnsPath+"/{id}/"+verb, s.signedIn(s.csrf(s.decideTaxReturn(verb))))
	}
	s.auditRoutes(route)
}

// The reads of the tax pages: opTaxDraft those of a draft return (its
// items when a box is asked for), opTaxReturn those of a prepared return.
var (
	opTaxDraft  = []Operation{opMe, {ID: "getTaxReturnDraft", HiddenBy: permReadReturns}, {ID: "listTaxReturnDraftItems", HiddenBy: permReadReturns}}
	opTaxReturn = []Operation{opMe, {ID: "getTaxReturn", HiddenBy: permReadReturns}, opNames}
)

// taxOps are the operations of the decisions on a prepared return, by
// verb, each hidden by its x-permission; both are people's alone.
var taxOps = map[string]Operation{
	ui.TaxFile:     {ID: "fileTaxReturn", HiddenBy: permFileReturns, HumanOnly: true},
	ui.TaxWithdraw: {ID: "withdrawTaxReturn", HiddenBy: permPrepareReturns, HumanOnly: true},
}

// taxScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var taxScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /tax": {opMe, {ID: "listTaxRegistrations", HiddenBy: permReadRegistrations}, opCompanies, opPickList},
		"GET /tax/registrations/{id}": {opMe, {ID: "listTaxPeriods", HiddenBy: permReadRegistrations},
			{ID: "listTaxReturns", HiddenBy: permReadReturns}, opNames, {ID: "listTaxRegistrations", HiddenBy: permReadRegistrations}},
		"GET /tax/registrations/{id}/draft": opTaxDraft,
		"POST /tax/registrations/{id}/prepare": append([]Operation{{ID: "prepareTaxReturn", HiddenBy: permPrepareReturns, HumanOnly: true}},
			opTaxDraft...),
		"GET /tax/returns/{id}": opTaxReturn,
	}
	for verb, op := range taxOps {
		screens["POST /tax/returns/{id}/"+verb] = append([]Operation{op}, opTaxReturn...)
	}
	auditScreens(screens)
	return screens
}()

// registrationPath is a registration's page, taxReturnPath a return's.
func registrationPath(id uuid.UUID) string { return ui.TaxRegistrationsPath + "/" + id.String() }

func taxReturnPath(id uuid.UUID) string { return ui.TaxReturnsPath + "/" + id.String() }

// draftPath is the draft return of the registration's period starting on
// the day, with the query's other values (a box, its items' page).
func draftPath(id uuid.UUID, start time.Time, more url.Values) string {
	q := url.Values{ui.FieldPeriodStart: {start.Format(time.DateOnly)}}
	for k, v := range more {
		q[k] = v
	}
	return registrationPath(id) + "/draft?" + q.Encode()
}

// taxRegistrations is the registrations' list (listTaxRegistrations), by
// code, filtered by a company it covers and by authority.
func (s *Server) taxRegistrations(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	companies := s.companies(r.Context(), m)
	l := ui.TaxRegistrationList{Filters: ui.TaxFilters{Companies: companyOptions(companies, q.Get(ui.FieldCompany)), Authority: strings.TrimSpace(q.Get("authority")),
		Authorities: s.lookupList(r.Context(), m, ui.LookupTaxAuthority, uuid.Nil)}}
	status := http.StatusOK
	params, valid := registrationParams(q, l.Filters.Authority)
	if !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListTaxRegistrations(r.Context(), params)
		page, listed := res.(*gen.TaxRegistrationPage)
		if !listed {
			prob, show := s.refusal(w, r, p, "listTaxRegistrations", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.TaxProblems, i18n.TaxRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows = registrationRows(page.Items, companies)
			if next := page.NextPageToken.Or(""); next != "" {
				l.More = ui.TaxListPath(with(q, "page", next))
			}
		}
	}
	s.render(w, r, status, ui.TaxRegistrations(s.page(i18n.TaxTitle, ui.TaxPath, p, m), l))
}

// registrationParams are the API's filters the query asks for, and
// whether its company is an id and its authority a code the API takes.
func registrationParams(q url.Values, authority string) (gen.ListTaxRegistrationsParams, bool) {
	params := gen.ListTaxRegistrationsParams{PageSize: gen.NewOptInt32(taxPageSize), OrderBy: gen.NewOptString("code")}
	valid := utf8.RuneCountInString(authority) <= maxAuthority
	if v := q.Get(ui.FieldCompany); v != "" {
		id, err := uuid.Parse(v)
		valid = valid && err == nil
		params.LegalEntityID = gen.NewOptUUID(id)
	}
	if authority != "" {
		params.Authority = gen.NewOptString(authority)
	}
	if v := q.Get("page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, valid
}

// registrationRows are a page of registrations as the API gives them,
// each company named besides its code when the companies could be read.
func registrationRows(items []gen.TaxRegistration, companies map[uuid.UUID]string) []ui.TaxRegistrationRow {
	out := make([]ui.TaxRegistrationRow, 0, len(items))
	for _, reg := range items {
		row := ui.TaxRegistrationRow{Path: registrationPath(reg.ID), Code: reg.Code, CompanyCode: reg.CompanyCode, Company: companies[reg.LegalEntityID],
			Authority: reg.Authority, NumberLast4: reg.NumberLast4, ReturnType: reg.ReturnType, Frequency: labelOf(taxFrequencies, reg.Frequency),
			First: reg.FirstPeriodStart, Status: labelOf(taxStatuses, reg.Status)}
		for _, member := range reg.GroupMembers {
			row.Members = append(row.Members, member.CompanyCode)
		}
		if last, ok := reg.LastPeriodEnd.Get(); ok {
			row.Last = &last
		}
		out = append(out, row)
	}
	return out
}

// taxRefused answers a tax page's first read that the API refused: not
// found, or the refusal on a page of its own with the way back.
func (s *Server) taxRefused(w http.ResponseWriter, r *http.Request, p *person, m me, operation string, res any, err error, title, heading i18n.Key) {
	prob, show := s.refusal(w, r, p, operation, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(title, ui.TaxPath, p, m), heading, ui.TaxPath, i18n.TaxBack,
			*explainIn(i18n.TaxProblems, heading, prob, m)))
	}
}

// taxRegistration is a registration's page: a page of its filing periods
// (listTaxPeriods), the latest first, up to the one under way on its
// company's date, and, for a person who may read returns, a page of its
// returns (listTaxReturns), each list at its own token. With
// getCurrentPrincipal, the preparers' names and, for a person who may
// read audit files, the FTA's registrations (ftaRegistration), five
// calls. The API has no read of one registration, so the page names it
// by the code the periods' answer carries.
func (s *Server) taxRegistration(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	params := gen.ListTaxPeriodsParams{ID: id, PageSize: gen.NewOptInt32(taxPageSize), OrderBy: gen.NewOptString("start_date desc")}
	if v := q.Get("periods_page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	res, err := s.API.ListTaxPeriods(r.Context(), params)
	page, listed := res.(*gen.TaxPeriodPage)
	if !listed {
		s.taxRefused(w, r, p, m, "listTaxPeriods", res, err, i18n.TaxRegistrationTitle, i18n.TaxRegistrationRefusedTitle)
		return
	}
	rp := ui.TaxRegistrationPage{Code: page.RegistrationCode, UpTo: page.StartDateTo, TimeZone: page.TimeZone.Or("")}
	if m.may(permReadAuditFiles) && s.ftaRegistration(r.Context(), id) {
		rp.AuditFiles = auditFilesPath(id)
	}
	for _, period := range page.Items {
		row := ui.TaxPeriodRow{Start: period.StartDate, End: period.EndDate}
		if m.may(permReadReturns) {
			row.Draft = draftPath(id, period.StartDate, nil)
		}
		rp.Periods = append(rp.Periods, row)
	}
	if next := page.NextPageToken.Or(""); next != "" {
		rp.PeriodsMore = registrationPath(id) + "?" + with(q, "periods_page", next).Encode()
	}
	if m.may(permReadReturns) {
		if rp.Returns, ok = s.registrationReturns(w, r, p, m, id, q); !ok {
			return
		}
	}
	s.render(w, r, http.StatusOK, ui.TaxRegistration(s.page(i18n.TaxRegistrationTitle, ui.TaxPath, p, m), rp))
}

// registrationReturns reads a page of the registration's returns, the
// latest period first, with their preparers' names. ok is false when the
// answer is already written; a refusal is shown in the list's place.
func (s *Server) registrationReturns(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, q url.Values) (*ui.TaxReturnList, bool) {
	params := gen.ListTaxReturnsParams{ID: id, PageSize: gen.NewOptInt32(taxPageSize), OrderBy: gen.NewOptString("period_start desc")}
	if v := q.Get("returns_page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	res, err := s.API.ListTaxReturns(r.Context(), params)
	page, listed := res.(*gen.TaxReturnPage)
	if !listed {
		refused, ok := s.inPlace(w, r, p, m, i18n.TaxProblems, "listTaxReturns", res, err, i18n.TaxReturnsRefusedTitle, "returns-refusal")
		return &ui.TaxReturnList{Refusal: refused}, ok
	}
	ids := make([]uuid.UUID, 0, len(page.Items))
	for _, ret := range page.Items {
		ids = append(ids, ret.CreatedBy)
	}
	names := s.names(r.Context(), p, ids)
	l := &ui.TaxReturnList{}
	for _, ret := range page.Items {
		l.Rows = append(l.Rows, ui.TaxReturnRow{Path: taxReturnPath(ret.ID), Start: ret.PeriodStart, End: ret.PeriodEnd, Kind: labelOf(returnKinds, ret.Kind),
			Status: labelOf(returnStatuses, ret.Status), ReturnType: ret.ReturnType, PreparedBy: names[ret.CreatedBy], PreparedAt: ret.CreatedAt})
	}
	if next := page.NextPageToken.Or(""); next != "" {
		l.More = registrationPath(id) + "?" + with(q, "returns_page", next).Encode()
	}
	return l, true
}
