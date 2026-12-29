package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The allocation runs' list, a run's page and its reversal
// (reverseAllocationRun; ADR-0064 As built T60k, SAP's cycle reversal). A
// run's amount is the API's, in the company's currency; its journal entry
// and its reversal's are linked for a person who may open them. The
// reversal posts the run's entry back on the run's own posting date, so it
// is a danger form with the cycle's ETag as If-Match (a reversal does not
// move it) and its own idempotency key; the API takes no reason.

// allocRunDone are the notices of what was just done to a run.
var allocRunDoneOf = map[string]i18n.Key{"posted": i18n.AllocDonePosted, "reversed": i18n.AllocDoneReversed}

// The runs' views: every run, those in force, those reversed.
var allocRunViews = []struct {
	value string
	label i18n.Key
}{{"", i18n.AllocRunsAll}, {"false", i18n.AllocRunsInForce}, {"true", i18n.AllocRunsReversed}}

// allocRunList is the runs' list, the latest first: a company's, a cycle's,
// a year's or a period's, every one or those in force or reversed.
func (s *Server) allocRunList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.AllocRunList{Year: q.Get(ui.FieldYear), Period: q.Get(ui.FieldPeriod), Cycle: q.Get(ui.FieldAllocCycle),
		Reversed: q.Get(ui.FieldAllocReversed)}
	_, l.Companies = s.allocCompanies(r, m, q.Get(ui.FieldCompany))
	l.Picks = s.periodPicks(r.Context(), m, q.Get(ui.FieldCompany), l.Year, l.Companies)
	for _, v := range allocRunViews {
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: v.label, Path: ui.AllocationRunsFor(with(without(q, ui.FieldPage), ui.FieldAllocReversed, v.value)),
			Current: q.Get(ui.FieldAllocReversed) == v.value})
	}
	params, valid := allocRunParams(q)
	if !valid {
		l.Invalid = true
		s.render(w, r, http.StatusBadRequest, ui.AllocRuns(s.page(i18n.AllocRunsTitle, ui.AllocationRunsPath, p, m), l))
		return
	}
	status := http.StatusOK
	res, err := s.API.ListAllocationRuns(r.Context(), params)
	if page, ok := res.(*gen.AllocationRunPage); ok {
		l.Rows, l.More = allocRunRows(page.Items, m), nextList(ui.AllocationRunsFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listAllocationRuns", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.AllocProblems, i18n.AllocRunsRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.AllocRuns(s.page(i18n.AllocRunsTitle, ui.AllocationRunsPath, p, m), l))
}

// allocRunParams are the API's filters the query asks for; ok is false
// when one is not valid.
func allocRunParams(q url.Values) (gen.ListAllocationRunsParams, bool) {
	params := gen.ListAllocationRunsParams{PageSize: gen.NewOptInt32(allocPageSize)}
	company, okCompany := idParam(q.Get(ui.FieldCompany))
	cycle, okCycle := idParam(q.Get(ui.FieldAllocCycle))
	year, okYear := allocOptNumber(q.Get(ui.FieldYear), 1900, 2999)
	period, okPeriod := allocOptNumber(q.Get(ui.FieldPeriod), 1, 16)
	params.LegalEntityID, params.AllocationCycleID, params.FiscalYear, params.FiscalPeriod = company, cycle, year, period
	okReversed := true
	switch q.Get(ui.FieldAllocReversed) {
	case "":
	case "true", "false":
		params.Reversed = gen.NewOptBool(q.Get(ui.FieldAllocReversed) == "true")
	default:
		okReversed = false
	}
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, okCompany && okCycle && okYear && okPeriod && okReversed
}

// allocRunDocument is a run's page.
func (s *Server) allocRunDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showAllocRun(w, r, p, m, id, http.StatusOK, nil)
}

// showAllocRun reads the run and its cycle and renders the run's page with
// status, its reversal's form fresh (the cycle's current ETag, a new key),
// and the API's refusal of what was asked.
func (s *Server) showAllocRun(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	ctx := r.Context()
	res, err := s.API.GetAllocationRun(ctx, gen.GetAllocationRunParams{ID: id})
	run, ok := res.(*gen.AllocationRun)
	if !ok {
		s.allocUnread(w, r, p, m, "getAllocationRun", res, err, i18n.AllocRunOne, ui.AllocationRunsPath, i18n.AllocBackRuns)
		return
	}
	rp := allocRunPage(*run, m)
	rp.Done, rp.Refusal = allocRunDoneOf[r.URL.Query().Get("done")], refused
	cres, cerr := s.API.GetAllocationCycle(ctx, gen.GetAllocationCycleParams{ID: run.AllocationCycleID})
	cycle, read := cres.(*gen.GetAllocationCycleOKHeaders)
	switch {
	case !read:
		s.Log.WarnContext(ctx, "web: a run's cycle could not be read", unanswered("getAllocationCycle", cres, cerr)...)
		rp.Why = i18n.AllocRunCycleUnread
	case !m.may(permAllocRun):
		rp.Why = i18n.AllocRunNotYours
	case !run.ReversalJournalEntryID.Set:
		rp.Reverse = &ui.AllocAction{Action: ui.AllocationRunPath(id.String()) + "/" + ui.AllocRunReverse, CSRF: p.CSRF,
			ETag: cycle.ETag.Or(etag.Format(cycle.Response.Version)), Key: uuid.NewString()}
	}
	if read {
		rp.Receivers = allocReceivers(m, cycle.Response.Receivers)
	}
	by := []uuid.UUID{run.CreatedBy}
	if who, ok := run.ReversedBy.Get(); ok {
		by = append(by, who)
	}
	names := s.names(ctx, p, by)
	rp.By = names[run.CreatedBy]
	if who, ok := run.ReversedBy.Get(); ok {
		rp.ReversedBy = names[who]
	}
	s.render(w, r, status, ui.AllocRunDocument(s.page(i18n.AllocRunOne, ui.AllocationRunsPath, p, m), rp))
}

// allocRunPage is a run as its page shows it, its entries linked for a
// person who may open them.
func allocRunPage(run gen.AllocationRun, m me) ui.AllocRunPage {
	rp := ui.AllocRunPage{Cycle: run.AllocationCycleCode, CycleName: run.AllocationCycleName, CyclePath: ui.AllocationCyclePath(run.AllocationCycleID.String()),
		Kind: labelOf(allocKinds, run.Kind), Year: run.FiscalYear, Period: run.FiscalPeriod, Posting: run.PostingDate, Sender: run.SenderCostCenterCode,
		Amount: moneyOf(run.Amount), Accounts: run.AccountCount, Entry: run.JournalEntryNumber, At: run.CreatedAt,
		Reversal: run.ReversalJournalEntryNumber.Or(""), SenderPath: centerLink(m, run.SenderCostCenterID)}
	if at, ok := run.ReversedAt.Get(); ok {
		rp.ReversedAt = &at
	}
	if m.may(permReadEntries) {
		rp.EntryPath = entryPath(run.JournalEntryID)
		if rev, ok := run.ReversalJournalEntryID.Get(); ok {
			rp.ReversalPath = entryPath(rev)
		}
	}
	return rp
}

// allocRunReverse reverses the run: done, its page says so; refused, it is
// rendered again with the refusal.
func (s *Server) allocRunReverse(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.AllocationRunPath(id.String()), i18n.AllocBackRuns)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.ReverseAllocationRun(r.Context(), gen.ReverseAllocationRunParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.AllocationRunHeaders); ok {
		http.Redirect(w, r, ui.AllocationRunPath(id.String())+"?done=reversed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "reverseAllocationRun", res, err); show {
		s.showAllocRun(w, r, p, m, id, int(prob.Status), explainIn(i18n.AllocProblems, i18n.AllocReverseRefused, prob, m))
	}
}
