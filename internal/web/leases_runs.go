package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The lease runs (ADR-0073 §9; SAP RE-FX periodic posting): their list,
// the form that runs a company's fiscal period, and a run's page with
// what it posted for each contract. A run posts in the request: each
// active contract's schedule lines whose interval ended by the period's
// last day, interest against the lease liability and depreciation against
// accumulated depreciation, one journal entry a contract; one run a
// company and period, never reversed in this version of the API. The
// form's button is therefore the danger kind and says so, and it sends
// its own idempotency key, so a resubmit answers the run already posted.

// leaseRunList is the runs' list, the latest posting date first.
func (s *Server) leaseRunList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.LeaseRunList{Company: q.Get(ui.FieldCompany), Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	if m.may(permLeaseRunPost) {
		l.New = ui.NewLeaseRunFor(url.Values{ui.FieldCompany: {l.Company}})
	}
	params := gen.ListLeaseRunsParams{PageSize: gen.NewOptInt32(leasePageSize), PageToken: optional(q.Get(ui.FieldPage)),
		OrderBy: gen.NewOptString("posting_date desc")}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, valid = idParam(l.Company); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListLeaseRuns(ctx, params)
		page, isPage := res.(*gen.LeaseRunPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listLeaseRuns", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.LeaseProblems, i18n.LeaseRunsRefused, prob, m), int(prob.Status)
		} else {
			l.Rows = s.leaseRunRows(ctx, p, page.Items)
			l.More = nextList(ui.LeaseRunsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.LeaseRuns(s.page(i18n.LeaseNavRuns, ui.LeaseRunsPath, p, m), l))
}

// leaseRunRows are runs in the list, each with who ran it by name.
func (s *Server) leaseRunRows(ctx context.Context, p *person, items []gen.LeaseRun) []ui.LeaseRunRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.CreatedBy)
	}
	names := s.names(ctx, p, ids)
	out := make([]ui.LeaseRunRow, 0, len(items))
	for _, it := range items {
		out = append(out, ui.LeaseRunRow{Path: ui.LeaseRunPath(it.ID.String()), Company: it.CompanyCode, Year: it.FiscalYear, Period: it.FiscalPeriod,
			Posted: it.PostingDate, Contracts: it.ContractCount, Postings: it.PostingCount, Interest: moneyOf(it.InterestAmount),
			Depreciation: moneyOf(it.DepreciationAmount), By: names[it.CreatedBy], At: it.CreatedAt})
	}
	return out
}

// leaseRunBarred answers a person who may not run periods with the
// form's page that says so (403), reading nothing more; false when they
// may.
func (s *Server) leaseRunBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permLeaseRunPost) {
		return false
	}
	s.renderLeaseRunForm(w, r, p, m, http.StatusForbidden, ui.LeaseRunForm{Barred: true})
	return true
}

// renderLeaseRunForm renders the new run's page with status.
func (s *Server) renderLeaseRunForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.LeaseRunForm) {
	f.CSRF = p.CSRF
	s.render(w, r, status, ui.LeaseRunFormPage(s.page(i18n.LeaseRunNew, ui.LeaseRunsPath, p, m), f))
}

// leaseRunNew is the form that runs a period: its company the one the
// address names, else the only one; the year the company's today's.
func (s *Server) leaseRunNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.leaseRunBarred(w, r, p, m) {
		return
	}
	ctx := r.Context()
	companies := s.companies(ctx, m)
	f := ui.LeaseRunForm{Key: uuid.NewString(), Company: datedCompany(r.URL.Query().Get(ui.FieldCompany), companyOptions(companies, ""))}
	f.Companies = companyOptions(companies, f.Company)
	if f.Company != "" {
		f.Year = s.year(ctx, m, f.Company)
	}
	s.renderLeaseRunForm(w, r, p, m, http.StatusOK, f)
}

// leaseRunCreate runs the period (createLeaseRun): posted, the person
// goes to the run's page, which says so; a company, year or period that
// is not one is said with the key kept; refused, the form says why with
// a fresh key.
func (s *Server) leaseRunCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewLeaseRunPath, i18n.LeaseRunsBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.leaseRunBarred(w, r, p, m) {
		return
	}
	ctx := r.Context()
	f := ui.LeaseRunForm{Key: key, Company: r.PostForm.Get(ui.FieldCompany), Year: strings.TrimSpace(r.PostForm.Get(ui.FieldYear)),
		Period: strings.TrimSpace(r.PostForm.Get(ui.FieldPeriod))}
	f.Companies = companyOptions(s.companies(ctx, m), f.Company)
	body, valid := leaseRunBody(&f)
	if !valid {
		s.renderLeaseRunForm(w, r, p, m, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.CreateLeaseRun(ctx, &body, gen.CreateLeaseRunParams{IdempotencyKey: key})
	if got, ok := res.(*gen.LeaseRunHeaders); ok {
		http.Redirect(w, r, ui.LeaseRunPath(got.Response.ID.String())+"?done=posted", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createLeaseRun", res, err); show {
		f.Refusal, f.Key = explainIn(i18n.LeaseProblems, i18n.LeaseRunRefused, prob, m), keptOrNew("")
		s.renderLeaseRunForm(w, r, p, m, int(prob.Status), f)
	}
}

// leaseRunBody is the run the form asks for, with what is wrong with its
// company, year and period said on f; valid when none is. A period above
// twelve may be a special one, which the API refuses in its words
// (ledger.period_not_regular).
func leaseRunBody(f *ui.LeaseRunForm) (gen.LeaseRunCreate, bool) {
	var body gen.LeaseRunCreate
	company, err := uuid.Parse(f.Company)
	if err != nil {
		f.CompanyError = i18n.LeaseCompanyNeeded
	}
	body.LegalEntityID = company
	body.FiscalYear, f.YearError = leaseNumber(f.Year, 1900, 9999, i18n.LeaseYearNeeded, i18n.LeaseYearInvalid)
	body.FiscalPeriod, f.PeriodError = leaseNumber(f.Period, 1, 999, i18n.LeasePeriodNeeded, i18n.LeasePeriodInvalid)
	return body, f.CompanyError == "" && f.YearError == "" && f.PeriodError == ""
}

// leaseNumber is a year or a period typed, and what is wrong with it:
// needed when it is empty.
func leaseNumber(v string, lowest, highest int64, needed, invalid i18n.Key) (int32, i18n.Key) {
	if v == "" {
		return 0, needed
	}
	return numberIn(v, lowest, highest, invalid)
}

// leaseRunDoc is a run's page: what it posted, and a page of its
// postings, a contract each, by contract number.
func (s *Server) leaseRunDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.leaseID(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	res, err := s.API.GetLeaseRun(ctx, gen.GetLeaseRunParams{ID: id})
	run, _, ok := readTagged(s, w, r, p, m, docRead{op: "getLeaseRun", list: ui.LeaseRunsPath, title: i18n.LeaseRunTitle, heading: i18n.LeaseRunDocRefused,
		back: i18n.LeaseRunsBack}, res, err, func(got *gen.LeaseRun) (gen.LeaseRun, string) { return *got, "" })
	if !ok {
		return
	}
	d := ui.LeaseRunPage{ID: id.String(), Company: run.CompanyCode + " " + run.CompanyName, Year: run.FiscalYear, Period: run.FiscalPeriod,
		Posted: run.PostingDate, Contracts: run.ContractCount, Postings: run.PostingCount, Interest: moneyOf(run.InterestAmount),
		Depreciation: moneyOf(run.DepreciationAmount), At: run.CreatedAt, Done: leaseDone[q.Get("done")]}
	d.By = s.names(ctx, p, []uuid.UUID{run.CreatedBy})[run.CreatedBy]
	start, end, prev, next := leaseWindow(len(run.Postings), q, func(v url.Values) string { return ui.LeaseRunFor(d.ID, v) })
	d.Prev, d.More = prev, next
	for _, pt := range run.Postings[start:end] {
		d.Lines = append(d.Lines, ui.LeasePosting{Number: pt.DocumentNumber, Path: ui.LeasePath(pt.LeaseContractID.String()),
			Lessor: ui.PartyName{Number: pt.LessorNumber, Name: pt.LessorName}, Center: pt.CostCenterCode, First: pt.FirstLineNo, Last: pt.LastLineNo,
			Interest: moneyOf(pt.InterestAmount), Depreciation: moneyOf(pt.DepreciationAmount),
			Entry: leaseEntryOf(m, pt.JournalEntryID, pt.JournalEntryYear, pt.JournalEntryNumber)})
	}
	s.render(w, r, http.StatusOK, ui.LeaseRun(s.page(i18n.LeaseRunTitle, ui.LeaseRunsPath, p, m), d))
}
