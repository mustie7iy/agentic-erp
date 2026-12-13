package web

import (
	"io"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The kept runs of the scheduled reports the person reads
// (listReportRuns, the latest first) and one run's page (getReportRun):
// its facts, the problem that failed it, and its results as the worker
// kept them, each with the API's own CSV of it (format csv, streamed as
// the API wrote it). The API lists and gives only the runs the person's
// company access and permissions cover today (ADR-0076 §7): a run it
// keeps from them is refused with analytics.report_run_access, said on a
// page of its own. A result is drawn with its first savedRepShownRows
// rows (the page stays light), every measure as the API wrote it; its
// CSV holds every row.

// savedRepShownRows is how many rows of a result a page draws.
const savedRepShownRows = 100

// savedRepRunTabs are the run list's outcomes: every run first, then the
// succeeded and the failed.
var savedRepRunTabs = []struct {
	status string
	label  i18n.Key
}{{"", i18n.SavedRepRunsAllTab}, {"succeeded", i18n.SavedRepStatusSucceeded}, {"failed", i18n.SavedRepStatusFailed}}

// savedRepRunList is the report runs' list, of one report when the
// address names it.
func (s *Server) savedRepRunList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.SavedRepRunList{}
	for _, t := range savedRepRunTabs {
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: t.label, Path: ui.ReportRunsFor(with(without(q, ui.FieldPage), ui.FieldStatus, t.status)),
			Current: q.Get(ui.FieldStatus) == t.status})
	}
	status := http.StatusOK
	if params, valid := savedRepRunParams(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListReportRuns(r.Context(), params)
		page, ok := res.(*gen.ReportRunPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listReportRuns", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.SavedRepProblems, i18n.SavedRepRunsRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = savedRepRunRows(page.Items), nextList(ui.ReportRunsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.ReportRuns(s.page(i18n.SavedRepRunsTitle, ui.ReportRunsPath, p, m), l))
}

// savedRepRunParams are the API's filters the query asks for: a report
// by its id, an outcome; ok is false when either is not of their form.
func savedRepRunParams(q url.Values) (gen.ListReportRunsParams, bool) {
	params := gen.ListReportRunsParams{PageSize: gen.NewOptInt32(savedRepPageSize)}
	var valid bool
	params.ReportID, valid = idParam(q.Get(ui.FieldSavedRepReport))
	setString(&params.PageToken, q.Get(ui.FieldPage))
	switch st := q.Get(ui.FieldStatus); st {
	case "":
	case "succeeded", "failed":
		params.Status = gen.NewOptString(st)
	default:
		valid = false
	}
	return params, valid
}

// savedRepRunRows are kept runs as the lists show them.
func savedRepRunRows(items []gen.ReportRun) []ui.SavedRepRunRow {
	out := make([]ui.SavedRepRunRow, 0, len(items))
	for _, run := range items {
		out = append(out, savedRepRunRow(run))
	}
	return out
}

// savedRepRunRow is a kept run's facts.
func savedRepRunRow(run gen.ReportRun) ui.SavedRepRunRow {
	return ui.SavedRepRunRow{Path: ui.ReportRunPath(run.ID.String()), Report: run.ReportTitle, ReportPath: ui.SavedReportPath(run.ReportID.String()),
		Day: run.RunDate, Status: labelOf(savedRepStatuses, run.Status), State: run.Status, RunAs: run.RunAsName, Companies: run.Companies,
		Through: run.DataThrough.Or("")}
}

// savedRepRunPage is a kept run's page, or, asked for the CSV of one of
// its results, that CSV.
func (s *Server) savedRepRunPage(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.savedRepID(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	if q.Get(ui.FieldSavedRepFormat) == ui.SavedRepCSV {
		s.savedRepRunCSV(w, r, p, m, id, q.Get(ui.FieldSavedRepQuery))
		return
	}
	res, err := s.API.GetReportRun(r.Context(), gen.GetReportRunParams{ID: id})
	got, ok := res.(*gen.ReportRunHeaders)
	if !ok {
		s.savedRepUnread(w, r, p, m, savedRepRunUnread, res, err)
		return
	}
	run := got.Response
	rp := ui.SavedRepRunPage{Row: savedRepRunRow(run), Kept: run.CreatedAt, SHA256: run.SHA256.Or(""), Assumptions: run.Spec.Value.Assumptions,
		Commentary: run.Spec.Value.Commentary.Or(""), Results: savedRepResultsOf(run.Spec.Value, run.Results, func(query string) string {
			return ui.ReportRunCSVPath(id.String(), query)
		})}
	if f, failed := run.Failure.Get(); failed {
		rp.FailCode, rp.FailDetail = f.Code, f.Detail
	}
	s.render(w, r, http.StatusOK, ui.ReportRun(s.page(i18n.SavedRepRunOne, ui.ReportRunsPath, p, m), rp))
}

// savedRepRunCSV is one result of the run as the API's CSV, streamed as
// it wrote it; its refusal (a failed run's, a result the run has not) on
// a page of its own.
func (s *Server) savedRepRunCSV(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, query string) {
	params := gen.GetReportRunParams{ID: id, Format: gen.NewOptString(ui.SavedRepCSV)}
	setString(&params.QueryID, query)
	res, err := s.API.GetReportRun(r.Context(), params)
	got, ok := res.(*gen.GetReportRunOKTextCsvHeaders)
	if !ok {
		s.savedRepUnread(w, r, p, m, savedRepRunUnread, res, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="report-run-`+id.String()+`.csv"`)
	h.Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, got.Response.Data) // the headers are sent: a failed write is the browser gone, with no one left to tell
}

// savedRepUnreadable is a report or a run the API did not give: the
// operation, and the page that says so, with the list (nav) to go back
// to.
type savedRepUnreadable struct {
	op                   string
	title, heading, back i18n.Key
	nav                  string
}

// The report's and the run's pages that say the API did not give them.
var (
	savedRepReportUnread = savedRepUnreadable{op: "getReport", title: i18n.SavedRepOne, heading: i18n.SavedRepDocRefused, nav: ui.SavedReportsPath,
		back: i18n.SavedRepBackList}
	savedRepRunUnread = savedRepUnreadable{op: "getReportRun", title: i18n.SavedRepRunOne, heading: i18n.SavedRepRunRefused, nav: ui.ReportRunsPath,
		back: i18n.SavedRepBackRuns}
)

// savedRepUnread answers a report or a run the API did not give (its
// answer res, err): not found, or its refusal on a page of its own.
func (s *Server) savedRepUnread(w http.ResponseWriter, r *http.Request, p *person, m me, u savedRepUnreadable, res any, err error) {
	prob, show := s.refusal(w, r, p, u.op, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(u.title, u.nav, p, m), u.heading, u.nav, u.back,
			*explainIn(i18n.SavedRepProblems, u.heading, prob, m)))
	}
}

// savedRepResultsOf are the results as the pages draw them, each titled
// by the specification's table or chart that names it (else by its
// query's id), with its CSV's address where there is one (csv nil: none).
func savedRepResultsOf(spec gen.ReportSpec, results []gen.AnalyticsResult, csv func(query string) string) []ui.SavedRepResult {
	titles := map[string]string{}
	for _, c := range spec.Charts {
		titles[c.QueryID] = c.Title
	}
	for _, t := range spec.Tables {
		titles[t.QueryID] = t.Title
	}
	out := make([]ui.SavedRepResult, 0, len(results))
	for _, res := range results {
		v := ui.SavedRepResult{Title: titles[res.QueryID], QueryID: res.QueryID, Total: len(res.Rows), Truncated: res.Truncated}
		if v.Title == "" {
			v.Title = res.QueryID
		}
		if csv != nil {
			v.CSV = csv(res.QueryID)
		}
		for _, c := range res.Columns {
			v.Columns = append(v.Columns, ui.SavedRepColumn{Label: c.Label, Measure: c.Kind == "measure"})
		}
		for _, row := range res.Rows[:min(len(res.Rows), savedRepShownRows)] {
			v.Rows = append(v.Rows, savedRepCells(res.Columns, row))
		}
		out = append(out, v)
	}
	return out
}

// savedRepCells are a row's cells as the API wrote them, each measure
// with its own currency or unit (else its column's).
func savedRepCells(columns []gen.AnalyticsColumn, row []gen.AnalyticsCell) []ui.SavedRepCell {
	out := make([]ui.SavedRepCell, 0, len(row))
	for i, c := range row {
		v := ui.SavedRepCell{Value: c.Value.Value, Null: c.Value.Null, Currency: c.Currency.Or(""), Unit: c.Unit.Or("")}
		if i < len(columns) {
			col := columns[i]
			v.Measure = col.Kind == "measure"
			if v.Currency == "" {
				v.Currency = col.Currency.Or("")
			}
			if v.Unit == "" {
				v.Unit = col.Unit.Or("")
			}
		}
		out = append(out, v)
	}
	return out
}
