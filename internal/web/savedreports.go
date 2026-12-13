package web

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Saved reports (list, new, page with runs and shares, run, schedule,
// share, remove) and their runs with the CSV of a run (batch 122, lane
// savedreports; ADR-0044, ADR-0076, ADR-0085). Its names begin with
// SavedRep: Report… are Finance's reports (reports.go). This file is the
// lane's: its routes, its inventory and the list; a report's page and its
// actions are in savedreports_page.go, the new report's form in
// savedreports_form.go, the schedule's and the share's forms in
// savedreports_forms.go, the kept runs in savedreports_runs.go.
// routes.go and operations.go already call both and need no further
// change.
//
// A saved report (ADR-0076) is a dashboard specification and the
// semantic queries behind it, its owner's: they run, schedule, share and
// remove it; a person it is shared with (directly or through a role)
// reads and runs it and reads its kept runs, each run computed with
// their own company access and permissions. The API decides every
// reader's access (analytics.report_run_access); the page shows the
// owner whom the report is shared with, since a share gives its readers
// the report's rows, and sharing is a person's decision alone (x-agent:
// false). Nothing here sums or computes a figure: each measure is shown
// as the API wrote it, an amount with its currency.

// The lane's permissions besides permWriteReports (operations.go) and
// the analytics query's (permSpendAnalytics, spend.go): the reports'
// reads, and the people and roles a report is shared with.
const (
	permSavedRepRead   = "analytics.report.read"
	permSavedRepPeople = "identity.access.read"
)

// savedRepPageSize is how many reports or runs a list shows;
// savedRepListSize how many runs and shares a report's page lists.
const (
	savedRepPageSize = 25
	savedRepListSize = 10
)

// The lane's reads, each hidden by its operation's x-permission, and the
// reads of each page.
var (
	opSavedRepGet  = Operation{ID: "getReport", HiddenBy: permSavedRepRead}
	opSavedRepPage = []Operation{opMe, opSavedRepGet, {ID: "listReportRuns", HiddenBy: permSavedRepRead},
		{ID: "listReportShares", HiddenBy: permSavedRepRead}}
	opSavedRepForm     = []Operation{opMe, {ID: "getAnalyticsModel", HiddenBy: permSpendAnalytics}}
	opSavedRepSchedule = []Operation{opMe, opSavedRepGet, opCompanies}
	opSavedRepShare    = []Operation{opMe, opSavedRepGet, {ID: "listPrincipals", HiddenBy: permSavedRepPeople},
		{ID: "listRoles", HiddenBy: permSavedRepPeople}}
	// opSavedRepActs are the report page's actions by segment, each
	// answered by the page read again when the API refuses it.
	opSavedRepActs = map[string]Operation{
		ui.SavedRepRun:        {ID: "runReport", HiddenBy: permSavedRepRead},
		ui.SavedRepRemove:     {ID: "removeReport", HiddenBy: permWriteReports},
		ui.SavedRepUnschedule: {ID: "unscheduleReport", HiddenBy: permWriteReports},
	}
)

// savedReportRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// The new report's literal segment wins over a report's id.
func (s *Server) savedReportRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.SavedReportsPath, s.signedIn(s.savedRepList))
	route("GET "+ui.NewSavedReportPath, s.signedIn(s.savedRepNew))
	route("POST "+ui.NewSavedReportPath, s.signedIn(s.csrf(s.savedRepCreate)))
	route("GET "+ui.SavedReportsPath+"/{id}", s.signedIn(s.savedRepDocument))
	for segment := range opSavedRepActs {
		route("POST "+ui.SavedReportsPath+"/{id}/"+segment, s.signedIn(s.csrf(s.savedRepAct(segment))))
	}
	route("GET "+ui.SavedReportsPath+"/{id}/"+ui.SavedRepSchedule, s.signedIn(s.savedRepScheduleForm))
	route("POST "+ui.SavedReportsPath+"/{id}/"+ui.SavedRepSchedule, s.signedIn(s.csrf(s.savedRepScheduleSend)))
	route("GET "+ui.SavedReportsPath+"/{id}/"+ui.SavedRepShares+"/new", s.signedIn(s.savedRepShareForm))
	route("POST "+ui.SavedReportsPath+"/{id}/"+ui.SavedRepShares+"/new", s.signedIn(s.csrf(s.savedRepShareSend)))
	route("POST "+ui.SavedReportsPath+"/{id}/"+ui.SavedRepShares+"/{share}/"+ui.SavedRepShareEnd, s.signedIn(s.csrf(s.savedRepShareEnd)))
	route("GET "+ui.ReportRunsPath, s.signedIn(s.savedRepRunList))
	route("GET "+ui.ReportRunsPath+"/{id}", s.signedIn(s.savedRepRunPage))
}

// savedRepScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var savedRepScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /saved-reports":                 {opMe, {ID: "listReports", HiddenBy: permSavedRepRead}},
		"GET /saved-reports/new":             opSavedRepForm,
		"POST /saved-reports/new":            slices.Concat([]Operation{{ID: "createReport", HiddenBy: permWriteReports}}, opSavedRepForm),
		"GET /saved-reports/{id}":            opSavedRepPage,
		"GET /saved-reports/{id}/schedule":   opSavedRepSchedule,
		"POST /saved-reports/{id}/schedule":  slices.Concat([]Operation{{ID: "scheduleReport", HiddenBy: permWriteReports}}, opSavedRepSchedule),
		"GET /saved-reports/{id}/shares/new": opSavedRepShare,
		"POST /saved-reports/{id}/shares/new": slices.Concat([]Operation{{ID: "createReportShare", HiddenBy: permWriteReports, HumanOnly: true}},
			opSavedRepShare),
		"POST /saved-reports/{id}/shares/{share}/end": slices.Concat([]Operation{{ID: "endReportShare", HiddenBy: permWriteReports,
			HumanOnly: true}}, opSavedRepPage),
		"GET /report-runs":      {opMe, {ID: "listReportRuns", HiddenBy: permSavedRepRead}},
		"GET /report-runs/{id}": {opMe, {ID: "getReportRun", HiddenBy: permSavedRepRead}},
	}
	for segment, op := range opSavedRepActs {
		screens["POST /saved-reports/{id}/"+segment] = slices.Concat([]Operation{op}, opSavedRepPage)
	}
	return screens
}()

// The words for a report's, a share's and a run's status, the person's
// access and a schedule's frequency, and the list's views: the person's
// own reports first, then those shared with them and the removed.
var (
	savedRepStatuses = map[string]i18n.Key{"active": i18n.SavedRepStatusActive, "removed": i18n.SavedRepStatusRemoved,
		"ended": i18n.SavedRepStatusEnded, "succeeded": i18n.SavedRepStatusSucceeded, "failed": i18n.SavedRepStatusFailed}
	savedRepAccesses    = map[string]i18n.Key{"owner": i18n.SavedRepAccessOwner, "viewer": i18n.SavedRepAccessViewer}
	savedRepFrequencies = map[string]i18n.Key{"daily": i18n.SavedRepFreqDaily, "weekly": i18n.SavedRepFreqWeekly,
		"monthly": i18n.SavedRepFreqMonthly}
	savedRepViews = []struct {
		view  string
		label i18n.Key
	}{{"", i18n.SavedRepViewMine}, {ui.SavedRepViewShared, i18n.SavedRepViewShared}, {ui.SavedRepViewRemoved, i18n.SavedRepViewRemoved}}
)

// savedRepList is the saved reports' list (listReports), by title: the
// person's own active reports unless the view asks for those shared with
// them or the removed.
func (s *Server) savedRepList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.SavedRepList{Tabs: savedRepTabs(q)}
	if m.may(permWriteReports) {
		l.New = ui.NewSavedReportPath
	}
	status := http.StatusOK
	if params, valid := savedRepListParams(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListReports(ctx, params)
		page, ok := res.(*gen.ReportPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listReports", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.SavedRepProblems, i18n.SavedRepRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = savedRepRows(page.Items), nextList(ui.SavedReportsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.SavedReports(s.page(i18n.SavedRepTitle, ui.SavedReportsPath, p, m), l))
}

// savedRepTabs are the list's views, each a tab.
func savedRepTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(savedRepViews))
	for _, v := range savedRepViews {
		tabs = append(tabs, ui.StatusTab{Label: v.label, Path: ui.SavedReportsFor(url.Values{ui.FieldSavedRepView: {v.view}}),
			Current: q.Get(ui.FieldSavedRepView) == v.view})
	}
	return tabs
}

// savedRepListParams are the API's filters the view asks for: the
// person's own active reports, those shared with them, or every removed
// one; ok is false for a view the list does not have.
func savedRepListParams(q url.Values) (gen.ListReportsParams, bool) {
	params := gen.ListReportsParams{PageSize: gen.NewOptInt32(savedRepPageSize), OrderBy: gen.NewOptString("title")}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	switch q.Get(ui.FieldSavedRepView) {
	case "":
		params.Status, params.Shared = gen.NewOptString("active"), gen.NewOptBool(false)
	case ui.SavedRepViewShared:
		params.Status, params.Shared = gen.NewOptString("active"), gen.NewOptBool(true)
	case ui.SavedRepViewRemoved:
		params.Status = gen.NewOptString("removed")
	default:
		return params, false
	}
	return params, true
}

// savedRepRows are a page of reports as the list shows them.
func savedRepRows(items []gen.Report) []ui.SavedRepRow {
	out := make([]ui.SavedRepRow, 0, len(items))
	for _, rp := range items {
		out = append(out, ui.SavedRepRow{Path: ui.SavedReportPath(rp.ID.String()), Title: rp.Title, Question: rp.Question.Or(""), Owner: rp.OwnerName,
			Access: labelOf(savedRepAccesses, rp.Access), AccessState: rp.Access, Status: labelOf(savedRepStatuses, rp.Status), State: rp.Status,
			Schedule: savedRepPlanOf(rp.Schedule)})
	}
	return out
}

// savedRepPlanOf is a report's schedule as the pages show it, nil for
// none.
func savedRepPlanOf(o gen.OptReportSchedule) *ui.SavedRepPlan {
	sc, ok := o.Get()
	if !ok {
		return nil
	}
	return &ui.SavedRepPlan{Frequency: labelOf(savedRepFrequencies, sc.Frequency), State: sc.Frequency, Weekday: sc.Weekday.Or(0),
		DayOfMonth: sc.DayOfMonth.Or(0), Company: sc.Company, From: sc.From}
}
