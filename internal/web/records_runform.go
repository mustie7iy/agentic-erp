package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A new archiving run (createArchivingRun; ADR-0079 §6): a company's
// fiscal year of journal entries, which the API requires closed and past
// retention under the company's rule and under no legal hold. Human-only,
// for a person who may run archiving; the submit is the dangerous kind,
// as the year's entries leave the system for object storage (nothing is
// deleted). The API answers a new run (201) or the run of the year
// already queued or completed (200): either way the person lands on that
// run's page, told which.

// recordsRunFields are the API's names of the form's fields, by the
// form's, which a refusal naming the API's field marks.
var recordsRunFields = map[string]string{"legal_entity_id": ui.FieldCompany, "document_kind": ui.FieldRecordsKind, "fiscal_year": ui.FieldYear}

// recordsRunMay is who the person is, and whether they may start a run:
// a person who may not gets the page saying so (403).
func (s *Server) recordsRunMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permRecordsArchive) {
		s.render(w, r, http.StatusForbidden, ui.ArchivingRunFormPage(s.page(i18n.RecordsBarredTitle, ui.ArchivingRunsPath, p, m),
			ui.RecordsForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// recordsRunNew is a new run's form, of the company and year the address
// names (a year of the retention status), a year of the company the
// person last looked at otherwise.
func (s *Server) recordsRunNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.recordsRunMay(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	companies := companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany))
	t := recordsTyped{values: map[string]string{ui.FieldRecordsKind: "journal_entry", ui.FieldYear: q.Get(ui.FieldYear),
		ui.FieldCompany: defaultCompany(q.Get(ui.FieldCompany), recentCompany(r), companies)}}
	s.render(w, r, http.StatusOK, ui.ArchivingRunFormPage(s.page(i18n.RecordsRunNewTitle, ui.ArchivingRunsPath, p, m),
		s.recordsForm(r.Context(), m, p, t, uuid.NewString(), companies)))
}

// recordsRunCreate starts the run: queued or found, the person goes to
// its page; not valid or refused, the form says why and keeps what was
// typed (its key too when the screen refused it, a new one after the
// API's).
func (s *Server) recordsRunCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewArchivingRunPath, i18n.RecordsRunBack)
	if !ok {
		return
	}
	m, ok := s.recordsRunMay(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	t := readRecordsForm(r, ui.FieldCompany, ui.FieldRecordsKind, ui.FieldYear)
	companies := companyOptions(s.companies(ctx, m), t.values[ui.FieldCompany])
	shell := s.page(i18n.RecordsRunNewTitle, ui.ArchivingRunsPath, p, m)
	company, year := t.checkCompanyYear()
	if t.values[ui.FieldRecordsKind] == "" {
		t.errs[ui.FieldRecordsKind] = i18n.RecordsKindNeeded
	}
	if len(t.errs) > 0 {
		s.render(w, r, http.StatusUnprocessableEntity, ui.ArchivingRunFormPage(shell, s.recordsForm(ctx, m, p, t, key, companies)))
		return
	}
	res, err := s.API.CreateArchivingRun(ctx, &gen.ArchivingRunCreate{LegalEntityID: company, DocumentKind: t.values[ui.FieldRecordsKind],
		FiscalYear: year}, gen.CreateArchivingRunParams{IdempotencyKey: key})
	switch got := res.(type) {
	case *gen.ArchivingRunHeaders:
		http.Redirect(w, r, ui.ArchivingRunPath(got.Response.ID.String())+"?done=queued", http.StatusSeeOther)
		return
	case *gen.ArchivingRun:
		http.Redirect(w, r, ui.ArchivingRunPath(got.ID.String())+"?done=existing", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createArchivingRun", res, err); show {
		t.refused(prob, recordsRunFields)
		if field, ok := recordsYearProblems[prob.Code]; ok {
			t.errs[ui.FieldYear] = field
		}
		t.refusal = explainIn(i18n.RecordsProblems, i18n.RecordsRunNewRefused, prob, m)
		s.render(w, r, int(prob.Status), ui.ArchivingRunFormPage(shell, s.recordsForm(ctx, m, p, t, keptOrNew(""), companies)))
	}
}

// recordsYearProblems are the refusals about the year typed, said at its
// field besides the page's refusal.
var recordsYearProblems = map[string]i18n.Key{"records.year_not_past_retention": i18n.RecordsYearNotPast,
	"records.year_not_closed": i18n.RecordsYearNotClosed, "records.legal_hold": i18n.RecordsYearHeld}
