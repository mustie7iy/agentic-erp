package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The revenue recognition runs (ADR-0068 §9, T81d): their list, a run's
// page with the contracts it posted for, and the form that runs a
// company's period. A run posts in the request's transaction, one
// balanced entry per contract whose figures moved, dated the period's
// last day, in every ledger the company keeps; one run per company and
// period, each for a later period than the last. A run in force is
// reversed from its page (V047), and a reversed one is shown reversed,
// with when, by whom and why. Its idempotency key is the form's own, so a
// resubmit answers the run already posted and never posts twice.

// revRecRunList is the runs' list: a company's or every one the person
// may read, the latest posting date first.
func (s *Server) revRecRunList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.RevRecRunList{Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	if m.may(permRevRecRun) {
		l.New = ui.NewRevenueRunPath
		if c := q.Get(ui.FieldCompany); c != "" {
			l.New += "?" + url.Values{ui.FieldCompany: {c}}.Encode()
		}
	}
	params := gen.ListRevenueRecognitionRunsParams{PageSize: gen.NewOptInt32(revRecPageSize), OrderBy: gen.NewOptString("posting_date desc")}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	status, valid := http.StatusOK, false
	if params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany)); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListRevenueRecognitionRuns(ctx, params)
		page, isPage := res.(*gen.RevenueRecognitionRunPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listRevenueRecognitionRuns", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.RevRecProblems, i18n.RevRecRunsRefused, prob, m), int(prob.Status)
		} else {
			ids := make([]uuid.UUID, 0, len(page.Items))
			for _, it := range page.Items {
				ids = append(ids, it.CreatedBy)
			}
			names := s.names(ctx, p, ids)
			for _, it := range page.Items {
				l.Rows = append(l.Rows, ui.RevRecRunRow{Path: ui.RevenueRunPath(it.ID.String()), Company: it.CompanyCode, Year: it.FiscalYear,
					Period: it.FiscalPeriod, Posted: it.PostingDate, At: it.CreatedAt, Contracts: it.ContractCount, Entries: it.PostingCount,
					Revenue: moneyOf(it.RevenueAmount), Assets: moneyOf(it.ContractAssetAmount), Liabilities: moneyOf(it.ContractLiabilityAmount),
					By: names[it.CreatedBy], Reversed: it.ReversedAt.Set})
			}
			l.More = nextList(ui.RevenueRunsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.RevRecRuns(s.page(i18n.RevRecNavRuns, ui.RevenueRunsPath, p, m), l))
}

// revRecRunDoc is a run's page: its totals and a page of the contracts it
// posted for, from the one the address names.
func (s *Server) revRecRunDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRevRecRun(w, r, p, m, id, http.StatusOK, ui.RevRecRunDoc{})
}

// showRevRecRun renders a run's page with status, with what was typed in
// its reversal or the API's refusal (said); a run in force offers its
// reversal to a person who may run recognition, with a fresh key unless
// the form keeps one.
func (s *Server) showRevRecRun(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, said ui.RevRecRunDoc) {
	res, err := s.API.GetRevenueRecognitionRun(r.Context(), gen.GetRevenueRecognitionRunParams{ID: id})
	got, ok := res.(*gen.GetRevenueRecognitionRunOKHeaders)
	if !ok {
		s.revRecUnread(w, r, p, m, "getRevenueRecognitionRun", res, err, i18n.RevRecRunTitle, i18n.RevRecRunRefused, ui.RevenueRunsPath, i18n.RevRecNavRuns)
		return
	}
	run := &got.Response
	q := r.URL.Query()
	ids := []uuid.UUID{run.CreatedBy}
	if by, ok := run.ReversedBy.Get(); ok {
		ids = append(ids, by)
	}
	names := s.names(r.Context(), p, ids)
	d := ui.RevRecRunDoc{Company: run.CompanyCode + " " + run.CompanyName, Year: run.FiscalYear, Period: run.FiscalPeriod, Contracts: run.ContractCount,
		Entries: run.PostingCount, Posted: run.PostingDate, At: run.CreatedAt, Recognized: moneyOf(run.RecognizedAmount), Billed: moneyOf(run.BilledAmount),
		Assets: moneyOf(run.ContractAssetAmount), Liabilities: moneyOf(run.ContractLiabilityAmount), Revenue: moneyOf(run.RevenueAmount),
		By: names[run.CreatedBy], Done: revRecDone[q.Get("done")], Refusal: said.Refusal}
	if at, ok := run.ReversedAt.Get(); ok {
		d.Reversal = &ui.RevRecReversal{At: at, By: names[run.ReversedBy.Value], Reason: run.ReversalReason.Value}
	} else if m.may(permRevRecRun) {
		d.Reverse = &ui.RevRecReverseForm{Action: ui.RevenueRunReversePath(id.String()), CSRF: p.CSRF, ETag: got.ETag.Value, Key: uuid.NewString()}
		if f := said.Reverse; f != nil {
			d.Reverse.Reason, d.Reverse.ReasonErr, d.Reverse.Key = f.Reason, f.ReasonErr, keptOrNew(f.Key)
		}
	}
	from, err := strconv.Atoi(q.Get(ui.FieldRevRecStart))
	if err != nil || from < 0 || from > len(run.Postings) {
		from = 0
	}
	to := min(from+revRecPageSize, len(run.Postings))
	for _, ps := range run.Postings[from:to] {
		d.Postings = append(d.Postings, revRecPostingOf(m, ps))
	}
	if to < len(run.Postings) {
		d.More = ui.RevenueRunFrom(id.String(), to)
	}
	s.render(w, r, status, ui.RevRecRun(s.page(i18n.RevRecRunTitle, ui.RevenueRunsPath, p, m), d))
}

// revRecRunReverse reverses the run (reverseRevenueRecognitionRun, V047)
// at the ETag its page was read at: reversed, its page says so; a reason
// not typed is said beside its field with the key kept; refused (not the
// latest run, a period no longer open, changed meanwhile), the page says
// why with a fresh key and the reason kept.
func (s *Server) revRecRunReverse(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.RevenueRunPath(id.String()), i18n.RevRecNavRuns)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	f := &ui.RevRecReverseForm{Reason: strings.TrimSpace(r.PostForm.Get(ui.FieldRevRecReason)), Key: key}
	if f.Reason == "" {
		f.ReasonErr = i18n.ActionReasonNeeded
		s.showRevRecRun(w, r, p, m, id, http.StatusUnprocessableEntity, ui.RevRecRunDoc{Reverse: f})
		return
	}
	res, err := s.API.ReverseRevenueRecognitionRun(r.Context(), &gen.RevenueRecognitionRunReverse{Reason: f.Reason},
		gen.ReverseRevenueRecognitionRunParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ReverseRevenueRecognitionRunOKHeaders); ok {
		http.Redirect(w, r, ui.RevenueRunPath(id.String())+"?done=reversed", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "reverseRevenueRecognitionRun", res, err)
	if !show {
		return
	}
	f.Key = ""
	s.showRevRecRun(w, r, p, m, id, int(prob.Status), ui.RevRecRunDoc{Reverse: f, Refusal: explainIn(i18n.RevRecProblems, i18n.RevRecRunReverseRefused,
		prob, m)})
}

// revRecPostingOf is a contract the run posted for, its contract linked
// for a person who may read contracts (whoever reads the run does) and
// its entry, and its reversal entry once the run was reversed, for one
// who may read entries.
func revRecPostingOf(m me, ps gen.RevenueRecognitionPosting) ui.RevRecPosting {
	out := ui.RevRecPosting{Order: ps.SalesOrderNumber, Contract: ui.RevenueContractPath(ps.RevenueContractID.String()),
		Customer: ui.PartyName{Number: ps.CustomerNumber, Name: ps.CustomerName}, Recognized: moneyOf(ps.RecognizedAmount), Billed: moneyOf(ps.BilledAmount),
		Assets: moneyOf(ps.ContractAssetAmount), Liabilities: moneyOf(ps.ContractLiabilityAmount), Revenue: moneyOf(ps.RevenueAmount),
		Entry: ps.JournalEntryNumber}
	if m.may(permReadEntries) {
		out.EntryPath = entryPath(ps.JournalEntryID)
	}
	if id, ok := ps.ReversalEntryID.Get(); ok {
		out.Reversal = ps.ReversalEntryNumber.Value
		if m.may(permReadEntries) {
			out.ReversalPath = entryPath(id)
		}
	}
	return out
}

// revRecRunBarred answers a person who may not run recognition with no
// form, and says so; it reports whether it did.
func (s *Server) revRecRunBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permRevRecRun) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.RevRecRunFormPage(s.page(i18n.RevRecRunNew, ui.RevenueRunsPath, p, m), ui.RevRecRunForm{Barred: true}))
	return true
}

// revRecRunNew is the form that runs recognition: the company the
// address names (the only one offered, else none) and its year today.
func (s *Server) revRecRunNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.revRecRunBarred(w, r, p, m) {
		return
	}
	s.showRevRecRunForm(w, r, p, m, http.StatusOK, ui.RevRecRunForm{Company: r.URL.Query().Get(ui.FieldCompany)})
}

// showRevRecRunForm renders the form with status: the companies (the one
// chosen), the chosen company's year today until one is chosen, the
// years and the regular periods to choose from, and the form's key kept
// when it has one.
func (s *Server) showRevRecRunForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.RevRecRunForm) {
	ctx := r.Context()
	companies := s.companies(ctx, m)
	f.Company = datedCompany(f.Company, companyOptions(companies, ""))
	f.Companies = companyOptions(companies, f.Company)
	if f.Year == "" && f.Company != "" {
		f.Year = s.year(ctx, m, f.Company)
	}
	f.CSRF, f.Key, f.Picks = p.CSRF, keptOrNew(f.Key), s.fiscalPicks(ctx, m, f.Company, f.Companies)
	s.render(w, r, status, ui.RevRecRunFormPage(s.page(i18n.RevRecRunNew, ui.RevenueRunsPath, p, m), f))
}

// revRecRunPost runs and posts recognition for the company and period
// typed (createRevenueRecognitionRun): posted, or sent again under the
// same key, the person goes to the run; a company, year or period that is
// not one is said on its field with the key kept; refused, the form says
// why with what was typed and a fresh key.
func (s *Server) revRecRunPost(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewRevenueRunPath, i18n.RevRecNavRuns)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.revRecRunBarred(w, r, p, m) {
		return
	}
	f := ui.RevRecRunForm{Company: r.PostForm.Get(ui.FieldCompany), Year: strings.TrimSpace(r.PostForm.Get(ui.FieldYear)),
		Period: strings.TrimSpace(r.PostForm.Get(ui.FieldPeriod))}
	req, valid := revRecRunRequest(&f)
	if !valid {
		f.Key = key
		s.showRevRecRunForm(w, r, p, m, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.CreateRevenueRecognitionRun(r.Context(), &req, gen.CreateRevenueRecognitionRunParams{IdempotencyKey: key})
	if got, ok := res.(*gen.RevenueRecognitionRunHeaders); ok {
		http.Redirect(w, r, ui.RevenueRunPath(got.Response.ID.String())+"?done=posted", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "createRevenueRecognitionRun", res, err)
	if !show {
		return
	}
	f.Refusal = explainIn(i18n.RevRecProblems, i18n.RevRecRunPostRefused, prob, m)
	s.showRevRecRunForm(w, r, p, m, int(prob.Status), f)
}

// revRecRunRequest is the run the form asks for, with what is wrong with
// its company, year and period said on f; valid when none is.
func revRecRunRequest(f *ui.RevRecRunForm) (gen.RevenueRecognitionRunCreate, bool) {
	var req gen.RevenueRecognitionRunCreate
	company, err := uuid.Parse(f.Company)
	if err != nil {
		f.CompanyError = i18n.RevRecCompanyNeeded
	}
	req.LegalEntityID = company
	req.FiscalYear, f.YearError = neededNumber(f.Year, 1900, 9999, i18n.RevRecYearNeeded, i18n.RevRecYearInvalid)
	req.FiscalPeriod, f.PeriodError = neededNumber(f.Period, 1, 999, i18n.RevRecPeriodNeeded, i18n.RevRecPeriodInvalid)
	return req, f.CompanyError == "" && f.YearError == "" && f.PeriodError == ""
}
