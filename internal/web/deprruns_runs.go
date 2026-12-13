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

// The depreciation runs (ADR-0057 §7, T57f): their list and a run's page.
// A run is a long-running operation whose resource is the run; the run's
// own statuses say all an asset accountant waits for, so while it is
// queued or running its page asks for its status again (part=status,
// htmx every two seconds): an answer while it still runs is 204, which
// htmx leaves in place and a screen reader does not read out again; once
// it has ended, the browser loads the page again (HX-Redirect), which
// shows what the run posted. Without script the page has a link to
// itself. The Operation is not read (no platform.operation.read, one
// read less a poll), as the settlement runs' page does.

// deprRunStatusTabs are the list's statuses, each keeping the filters and
// starting at the first page.
func deprRunStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(deprRunTabs))
	for _, st := range deprRunTabs {
		k := deprRunStatuses[st]
		if st == "" {
			k = i18n.DeprRunAll
		}
		v := with(q, ui.FieldStatus, st)
		v.Del(ui.FieldPage)
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.DepreciationRunsFor(v), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// deprRunListParams are the list's query to the API from the address;
// ok is false when a filter is not one, said on the filters.
func deprRunListParams(q url.Values, f *ui.DeprRunFilters) (gen.ListDepreciationRunsParams, bool) {
	params := gen.ListDepreciationRunsParams{PageSize: gen.NewOptInt32(deprRunPageSize), OrderBy: gen.NewOptString("created_at desc")}
	setString(&params.Status, f.Status)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	company, okCompany := idParam(f.Company)
	ledger, okLedger := idParam(f.Ledger)
	params.LegalEntityID, params.LedgerID = company, ledger
	if f.Year != "" {
		var year int32
		year, f.YearError = numberIn(f.Year, 1900, 2999, i18n.DeprRunYearInvalid)
		params.FiscalYear = gen.NewOptInt32(year)
	}
	if !okCompany || !okLedger {
		f.YearError = i18n.FilterInvalid
	}
	return params, f.YearError == ""
}

// deprRunList is the depreciation runs' list: the runs of the companies
// the person may act in, or a company's, a ledger's or a year's, the
// latest first, by status.
func (s *Server) deprRunList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	f := ui.DeprRunFilters{Company: q.Get(ui.FieldCompany), Ledger: q.Get(ui.FieldLedger), Year: strings.TrimSpace(q.Get(ui.FieldYear)),
		Status: q.Get(ui.FieldStatus)}
	f.Companies = companyOptions(s.companies(ctx, m), f.Company)
	f.Ledgers = ledgerOptions(s.ledgers(ctx, m), f.Ledger)
	l := ui.DeprRunList{Tabs: deprRunStatusTabs(q)}
	if m.may(permDeprRunStart) {
		l.New = ui.NewDepreciationRunFor(url.Values{ui.FieldCompany: {f.Company}, ui.FieldLedger: {f.Ledger}})
	}
	status := http.StatusOK
	params, valid := deprRunListParams(q, &f)
	if !valid {
		status = http.StatusBadRequest
	} else {
		res, err := s.API.ListDepreciationRuns(ctx, params)
		page, isPage := res.(*gen.DepreciationRunPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listDepreciationRuns", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.DeprRunProblems, i18n.DeprRunsRefused, prob, m), int(prob.Status)
		} else {
			l.Rows = s.deprRunRows(ctx, p, page.Items)
			l.More = nextList(ui.DepreciationRunsFor, q, page.NextPageToken)
		}
	}
	l.Filters = f
	s.render(w, r, status, ui.DeprRuns(s.page(i18n.DeprRunNav, ui.DepreciationRunsPath, p, m), l))
}

// deprRunRows are runs in a list, each with who started it by name.
func (s *Server) deprRunRows(ctx context.Context, p *person, items []gen.DepreciationRun) []ui.DeprRunRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.CreatedBy)
	}
	names := s.names(ctx, p, ids)
	out := make([]ui.DeprRunRow, 0, len(items))
	for _, it := range items {
		out = append(out, ui.DeprRunRow{Path: ui.DepreciationRunPath(it.ID.String()), Company: it.CompanyCode, Ledger: it.LedgerCode, Year: it.FiscalYear,
			Period: it.Period, Status: labelOf(deprRunStatuses, it.Status), Posted: optionalInt32(it.AssetsPosted), Skipped: optionalInt32(it.AssetsSkipped),
			Amount: settleAmount(it.Amount), Started: it.CreatedAt, By: names[it.CreatedBy]})
	}
	return out
}

// deprRunRunning reports whether a run's status is one it has still to
// leave.
func deprRunRunning(status string) bool { return status == "queued" || status == "running" }

// deprRunDoc is a depreciation run's page; asked for its status alone by
// the waiting page, the answer htmx takes.
func (s *Server) deprRunDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	w.Header().Add("Vary", "HX-Request")
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetDepreciationRun(r.Context(), gen.GetDepreciationRunParams{ID: id})
	got, ok := res.(*gen.DepreciationRunHeaders)
	if !ok {
		s.settleReadRefused(w, r, p, m, "getDepreciationRun", res, err, settleBack{i18n.DeprRunTitle, i18n.DeprRunRefusedTitle,
			ui.DepreciationRunsPath, i18n.DeprRunNav})
		return
	}
	d := deprRunOf(m, got.Response)
	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get(ui.SettlePart) == ui.SettlePartStatus {
		s.deprRunPollAnswer(w, r, d)
		return
	}
	d.Notice = deprRunDone[r.URL.Query().Get("done")]
	d.By = s.names(r.Context(), p, []uuid.UUID{got.Response.CreatedBy})[got.Response.CreatedBy]
	s.render(w, r, http.StatusOK, ui.DeprRun(s.page(i18n.DeprRunTitle, ui.DepreciationRunsPath, p, m), d))
}

// deprRunPollAnswer answers the waiting page's ask for the run's status:
// 204 while it still runs, so nothing is put in place or read out again;
// once it has ended, its page is loaded again.
func (s *Server) deprRunPollAnswer(w http.ResponseWriter, r *http.Request, d ui.DeprRunDoc) {
	if d.Waiting {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("HX-Redirect", ui.DepreciationRunPath(d.ID))
	s.render(w, r, http.StatusOK, ui.DeprRunStatus(d))
}

// deprRunOf is the run as its page shows it, before its starter's name
// is read: its counts and amount once planned, the problem that failed it
// in the person's words, its batches with their entries, and whether it
// still runs.
func deprRunOf(m me, run gen.DepreciationRun) ui.DeprRunDoc {
	d := ui.DeprRunDoc{ID: run.ID.String(), Company: run.CompanyCode, Ledger: deprRunLedgerText(run.LedgerCode, run.LedgerName), Year: run.FiscalYear,
		Period: run.Period, Posting: run.PostingDate, Started: run.CreatedAt, Status: labelOf(deprRunStatuses, run.Status),
		Waiting: deprRunRunning(run.Status), Planned: optionalInt32(run.AssetsPlanned), Done: optionalInt32(run.AssetsPosted),
		Skipped: optionalInt32(run.AssetsSkipped), Amount: settleAmount(run.Amount)}
	if e, ok := run.Error.Get(); ok {
		d.Error = &ui.Refusal{ID: "deprrun-error", Title: i18n.DeprRunErrorTitle, Message: deprRunErrorText(e.Code), Fallback: e.Detail, Code: e.Code}
	}
	for _, b := range run.Batches {
		d.Batches = append(d.Batches, ui.DeprRunBatch{No: b.BatchNo, Assets: b.Assets, Status: labelOf(deprRunStatuses, b.Status),
			Posted: optionalInt32(b.AssetsPosted), Skipped: optionalInt32(b.AssetsSkipped), Amount: settleAmount(b.Amount), Entry: deprRunEntryOf(m, b)})
	}
	return d
}

// deprRunErrorText is the problem that failed a run in the person's
// words: the run's own failures first, then the codes a start is refused
// by (the period closed meanwhile, a class no longer the company's);
// "" for one the catalog does not hold, shown by the API's detail.
func deprRunErrorText(code string) i18n.Key {
	if k, ok := deprRunErrors[code]; ok {
		return k
	}
	return i18n.DeprRunProblems[code]
}
