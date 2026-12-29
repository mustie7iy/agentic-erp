package web

import (
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The archiving runs (ADR-0079 §6-§8, T99b): their list
// (listArchivingRuns, newest first, by company, year and status), a
// run's page (getArchivingRun) and its file (getArchivingRunFile). While
// a run is queued its page asks for its status again (view=status, htmx
// every two seconds): an answer while it still waits is 204, which htmx
// leaves in place and a screen reader does not read out again; once it
// has ended, the browser loads the page again (HX-Redirect). Without
// script the page has a link to itself. The file holds every journal
// entry of the year, so its download is offered to a person who may
// also read the journal's entries (x-also-permissions) and is
// human-only; it is streamed byte for byte as the API answers it (the
// API checks its SHA-256 first), never cached, under the name the
// contract gives it.

// recordsRunTabs are the list's statuses: every run first.
var recordsRunTabs = []accessRoleTab{{"", i18n.RecordsTabAll}, {"queued", i18n.RecordsRunQueued}, {"completed", i18n.RecordsRunCompleted},
	{"failed", i18n.RecordsRunFailed}}

// recordsFailures are the problems that fail a run, in the person's
// words. They are not the API's answers to a call, so they are no
// problem map of the catalog: a code they do not name is shown as the
// API wrote it.
var recordsFailures = map[string]i18n.Key{"identity.principal_blocked": i18n.RecordsFailBlocked,
	"records.year_not_closed": i18n.RecordsFailNotClosed, "records.archive_changed": i18n.RecordsFailChanged,
	"records.amount_too_large": i18n.RecordsFailTooLarge, "records.legal_hold": i18n.RecordsFailHeld}

// recordsRunKinds are the runs' kinds of document in the pages' words.
var recordsRunKinds = enumKeys(ui.RecordsRunKinds)

// recordsRunList is the runs' list.
func (s *Server) recordsRunList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := ui.ArchivingRunFilters{Company: q.Get(ui.FieldCompany), Year: q.Get(ui.FieldYear), Status: q.Get(ui.FieldStatus)}
	l := ui.ArchivingRunList{Filters: f, Companies: companyOptions(s.companies(r.Context(), m), f.Company),
		Tabs: recordsTabs(ui.ArchivingRunsFor, q, recordsRunTabs)}
	l.Years = s.fiscalYears(r.Context(), m, f.Company, l.Companies)
	if m.may(permRecordsArchive) {
		l.New = ui.NewArchivingRunPath
	}
	company, validCompany := idParam(f.Company)
	year, wrongYear := fiscalYear(f.Year)
	shell := s.page(i18n.RecordsRunsTitle, ui.ArchivingRunsPath, p, m)
	if l.Invalid = !validCompany || wrongYear != ""; l.Invalid {
		s.render(w, r, http.StatusBadRequest, ui.ArchivingRuns(shell, l))
		return
	}
	params := gen.ListArchivingRunsParams{LegalEntityID: company, Status: optional(f.Status), PageSize: gen.NewOptInt32(recordsPageSize),
		PageToken: optional(q.Get(ui.FieldPage))}
	if year != 0 {
		params.FiscalYear = gen.NewOptInt32(year)
	}
	res, err := s.API.ListArchivingRuns(r.Context(), params)
	page, ok := res.(*gen.ArchivingRunPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listArchivingRuns", res, err)
		if show {
			l.Refusal = explainIn(i18n.RecordsProblems, i18n.RecordsRunsRefused, prob, m)
			s.render(w, r, int(prob.Status), ui.ArchivingRuns(shell, l))
		}
		return
	}
	for _, run := range page.Items {
		row := ui.ArchivingRunRow{Path: ui.ArchivingRunPath(run.ID.String()), Company: run.CompanyCode, Kind: labelOf(recordsRunKinds, run.DocumentKind),
			Status: run.Status, Year: run.FiscalYear, Requested: run.CreatedAt, By: run.RequestedByName}
		if file, ok := run.File.Get(); ok {
			row.Entries = &file.EntryCount
		}
		l.Rows = append(l.Rows, row)
	}
	l.More = nextList(ui.ArchivingRunsFor, q, page.NextPageToken)
	s.render(w, r, http.StatusOK, ui.ArchivingRuns(shell, l))
}

// recordsRunDoc is a run's page, or, asked by the queued page, its
// status alone.
func (s *Server) recordsRunDoc(w http.ResponseWriter, r *http.Request, p *person) {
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
	res, err := s.API.GetArchivingRun(r.Context(), gen.GetArchivingRunParams{ID: id})
	run, ok := res.(*gen.ArchivingRun)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.RecordsProblems, docRead{op: "getArchivingRun", list: ui.ArchivingRunsPath, title: i18n.RecordsRunOne,
			heading: i18n.RecordsRunRefused, back: i18n.RecordsRunBack}, res, err)
		return
	}
	rp := recordsRunOf(m, *run)
	rp.Done = recordsDone[r.URL.Query().Get("done")]
	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get(ui.RecordsView) == ui.RecordsViewStatus {
		s.recordsPollAnswer(w, r, rp)
		return
	}
	s.render(w, r, http.StatusOK, ui.ArchivingRun(s.page(i18n.RecordsRunOne, ui.ArchivingRunsPath, p, m), rp))
}

// recordsPollAnswer answers the queued page's ask for the run's status:
// 204 while it still waits, so nothing is put in place or read out
// again; once it has ended, its page is loaded again to show what it
// left.
func (s *Server) recordsPollAnswer(w http.ResponseWriter, r *http.Request, rp ui.ArchivingRunPage) {
	if rp.Queued {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("HX-Redirect", ui.ArchivingRunPath(rp.ID))
	s.render(w, r, http.StatusOK, ui.ArchivingRunStatus(rp))
}

// recordsRunOf is the run as its page shows it: its company linked for a
// reader of companies, its year to the retention status, why it failed
// in the person's words, and its file with the download of it or of each
// part for a person who may also read the journal's entries.
func recordsRunOf(m me, run gen.ArchivingRun) ui.ArchivingRunPage {
	id := run.ID.String()
	rp := ui.ArchivingRunPage{ID: id, Company: run.CompanyCode, CompanyPath: recordsCompanyPath(m, run.LegalEntityID),
		Kind: labelOf(recordsRunKinds, run.DocumentKind), Year: run.FiscalYear, Status: run.Status, Queued: run.Status == "queued",
		RetentionYears: run.RetentionYears, Version: run.ConfigurationVersion, Requested: run.CreatedAt, By: run.RequestedByName,
		Completed: instantOf(run.CompletedAt), RetentionPath: recordsRetentionOf(m, run.LegalEntityID), NoDownload: !m.may(permReadEntries)}
	if code, ok := run.FailureCode.Get(); ok {
		rp.Failure = &ui.Refusal{ID: "records-run-failure", Title: i18n.RecordsRunFailedTitle, Message: recordsFailures[code], Fallback: code,
			Code: code}
	}
	file, ok := run.File.Get()
	if !ok {
		return rp
	}
	f := ui.ArchiveFile{Name: file.Name, SHA256: file.SHA256, Manifest: file.ManifestSHA256, Size: file.SizeBytes, Entries: file.EntryCount,
		Lines: file.LineCount, Debits: moneyOf(file.DebitTotal), Download: ui.ArchivingRunFilePath(id, 0)}
	for _, part := range file.Parts {
		f.Parts = append(f.Parts, ui.ArchivePart{Part: part.Part, Name: part.Name, SHA256: part.SHA256, Size: part.SizeBytes, Entries: part.EntryCount,
			Download: ui.ArchivingRunFilePath(id, part.Part)})
	}
	rp.File = &f
	return rp
}

// recordsRunFile downloads a completed run's file, or the part the
// address names, as the API answers it: JSON Lines, never cached, named
// as the contract names it (the run's id, the part's number). The API's
// refusal (a run not completed, a file in parts asked whole, a file
// changed in the store, no store) on a page of its own.
func (s *Server) recordsRunFile(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	params, name := gen.GetArchivingRunFileParams{ID: id}, id.String()+".jsonl"
	if v := r.URL.Query().Get(ui.FieldRecordsPart); v != "" {
		part, err := strconv.ParseInt(v, 10, 32)
		if err != nil || part < 1 || part > 100000 {
			s.notFound(w, r)
			return
		}
		params.Part, name = gen.NewOptInt32(int32(part)), id.String()+".part-"+strconv.FormatInt(part, 10)+".jsonl"
	}
	res, err := s.API.GetArchivingRunFile(r.Context(), params)
	file, ok := res.(*gen.GetArchivingRunFileOK)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.RecordsProblems, docRead{op: "getArchivingRunFile", list: ui.ArchivingRunsPath, to: ui.ArchivingRunPath(id.String()),
			title: i18n.RecordsRunOne, heading: i18n.RecordsFileRefused, back: i18n.RecordsRunBackOne}, res, err)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", documentCSP)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = io.Copy(w, file.Data) // the headers are sent: a failed write is the browser gone, with no one left to tell
}
