package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The retention status (getRetentionStatus; ADR-0079 §2-§4): one
// company's documents of one kind, the company the address names, else
// the one the page before named, else the first by name
// (defaultCompany); journal entries unless the address names another
// kind. With who the person is and the companies' names, three reads.
// From a year the page links what the person may do next: archive a
// closed year of journal entries past retention that is neither archived
// nor held (records.archive.run), hold a year not held
// (records.legal_hold.manage), and the year's runs or active holds. The
// API decides each: a year offered may still be refused, with its code.

// recordsRetention is the retention status page.
func (s *Server) recordsRetention(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	v := ui.RetentionView{Kind: q.Get(ui.FieldRecordsKind), Companies: companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany))}
	if v.Kind == "" {
		v.Kind = "journal_entry"
	}
	v.Company = defaultCompany(q.Get(ui.FieldCompany), recentCompany(r), v.Companies)
	status := http.StatusOK
	company, err := uuid.Parse(v.Company)
	switch {
	case v.Company == "":
		v.NoCompany = true
	case err != nil:
		v.Invalid, status = true, http.StatusBadRequest
	default:
		status = s.recordsStatusRead(w, r, p, m, company, &v)
	}
	if status != 0 {
		s.render(w, r, status, ui.Retention(s.page(i18n.RecordsRetentionTitle, ui.RetentionPath, p, m), v))
	}
}

// recordsStatusRead reads the company's status into the page, and is
// the page's status: 0 when the answer was written instead.
func (s *Server) recordsStatusRead(w http.ResponseWriter, r *http.Request, p *person, m me, company uuid.UUID, v *ui.RetentionView) int {
	res, err := s.API.GetRetentionStatus(r.Context(), gen.GetRetentionStatusParams{LegalEntityID: company, DocumentKind: v.Kind})
	st, ok := res.(*gen.RetentionStatus)
	if !ok {
		prob, show := s.refusal(w, r, p, "getRetentionStatus", res, err)
		if !show {
			return 0
		}
		v.Refusal = explainIn(i18n.RecordsProblems, i18n.RecordsRetentionRefused, prob, m)
		return int(prob.Status)
	}
	v.Read, v.CompanyCode, v.CompanyName, v.HasRule, v.Source = true, st.CompanyCode, st.CompanyName, st.HasRule, st.Source.Or("")
	v.RuleYears, v.Version, v.AsOf, v.Count, v.PastCnt = st.RetentionYears.Or(0), st.ConfigurationVersion, st.AsOf, st.YearCount, st.PastRetentionCount
	for _, y := range st.Years {
		v.Rows = append(v.Rows, recordsYearRow(m, company.String(), st.DocumentKind, y))
	}
	return http.StatusOK
}

// recordsYearRow is a year of the status with the ways from it the
// person may take: archive (journal entries alone, past retention,
// neither archived nor held), hold (not held already), its runs (once
// archived) and its active holds (while held).
func recordsYearRow(m me, company, kind string, y gen.RetentionYear) ui.RetentionYear {
	row := ui.RetentionYear{Year: y.FiscalYear, Start: y.StartDate, End: y.EndDate, Ends: optionalDay(y.RetentionEnds), Past: y.PastRetention,
		Archived: y.Archived, Held: y.LegalHold}
	at := recordsYearQuery(company, y.FiscalYear)
	if m.may(permRecordsArchive) && kind == "journal_entry" && y.PastRetention && !y.Archived && !y.LegalHold {
		row.Archive = ui.NewArchivingRunFor(with(at, ui.FieldRecordsKind, kind))
	}
	if m.may(permRecordsArchive) && y.Archived {
		row.Runs = ui.ArchivingRunsFor(at)
	}
	if m.may(permRecordsHold) && !y.LegalHold {
		row.Hold = ui.NewLegalHoldFor(with(at, ui.FieldRecordsScope, "fiscal_year"))
	}
	if y.LegalHold {
		row.Holds = ui.LegalHoldsFor(at)
	}
	return row
}
