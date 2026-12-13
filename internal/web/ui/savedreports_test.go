package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// savedRepComponents are the lane savedreports's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func savedRepComponents() map[string]templ.Component {
	r := refusal()
	act := &SavedRepAction{Action: "/saved-reports/1/run", CSRF: "c", ETag: `"1"`, Key: "k"}
	return map[string]templ.Component{
		"SavedReports":          SavedReports(signedIn(), savedRepList(true)),
		"saved reports plain":   savedRepListPage(savedRepList(false)),
		"saved reports invalid": savedRepListPage(SavedRepList{Invalid: true}),
		"saved reports refused": savedRepListPage(SavedRepList{Refusal: &r}),
		"ReportRuns":            ReportRuns(signedIn(), SavedRepRunList{Rows: savedRepRunsFixture(), More: "/report-runs?page=2"}),
		"report runs invalid":   savedRepRunsPage(SavedRepRunList{Invalid: true}),
		"report runs refused":   savedRepRunsPage(SavedRepRunList{Refusal: &r}),
		"SavedReport":           SavedReport(signedIn(), savedRepPage(true)),
		"saved report bare":     savedRepDocument(SavedRepPage{ID: "1", Title: "R"}),
		"saved report viewer":   savedRepDocument(savedRepPage(false)),
		"saved report refused":  savedRepDocument(SavedRepPage{Refusal: &r, RunsError: &r, Owned: true, SharesError: &r}),
		"saved reports plans":   savedRepListPage(SavedRepList{Rows: savedRepPlanRows()}),
		"SavedRepAnswerPage": SavedRepAnswerPage(signedIn(), SavedRepAnswer{ID: "1", Title: "Revenue", Question: "How much?", Through: "2026-10-21",
			Assumptions: []string{"Posted only"}, Commentary: "Up", Results: savedRepResultsFixture(), Again: act}),
		"saved report answer none": savedRepAnswerDocument(SavedRepAnswer{ID: "1", Title: "Revenue"}),
		"ReportRun": ReportRun(signedIn(), SavedRepRunPage{Row: savedRepRunsFixture()[0], Kept: day, SHA256: "ab", Commentary: "Up",
			Results: savedRepResultsFixture()}),
		"report run failed": savedRepRunDocument(SavedRepRunPage{Row: SavedRepRunRow{Report: "Revenue", Status: Label{Raw: "failed"}, State: "failed"},
			FailCode: "analytics.busy", FailDetail: "Try later"}),
		"NewSavedReport":             NewSavedReport(signedIn(), savedRepForm(false)),
		"saved report form wrong":    savedRepFormPage(savedRepForm(true)),
		"saved report form barred":   savedRepFormPage(SavedRepForm{Barred: true}),
		"saved report form no model": savedRepFormPage(SavedRepForm{ModelError: &r}),
		"SavedRepSchedulePage": SavedRepSchedulePage(signedIn(), SavedRepScheduleForm{ID: "1", Title: "Revenue", CSRF: "c", ETag: `"1"`, Key: "k",
			Companies: []Option{{Value: "2000", Text: "2000 Acme", Selected: true}}, Values: map[string]string{FieldSavedRepFrequency: "weekly",
				FieldSavedRepWeekday: "3"}}),
		"saved report schedule typed": savedRepSchedulePage(SavedRepScheduleForm{ID: "1", Values: map[string]string{FieldSavedRepCompany: "2000"},
			Errors: map[string]FormSaid{FieldSavedRepDay: {Key: i18n.SavedRepDayNeeded}}, Refusal: &r}),
		"saved report schedule barred": savedRepSchedulePage(SavedRepScheduleForm{Barred: true}),
		"SavedRepSharePage": SavedRepSharePage(signedIn(), SavedRepShareForm{ID: "1", Title: "Revenue", CSRF: "c", Key: "k",
			People: []Option{{Value: "p1", Text: "Vera Viewer"}}, Roles: []Option{{Value: "r1", Text: "CTRL Controller"}}, Values: map[string]string{}}),
		"saved report share typed": savedRepSharePage(SavedRepShareForm{ID: "1", Values: map[string]string{FieldSavedRepPerson: "x"},
			Errors: map[string]FormSaid{FieldSavedRepPerson: {Code: "request.reference_not_found"}}, Refusal: &r}),
		"saved report share barred": savedRepSharePage(SavedRepShareForm{Barred: true}),
	}
}

// savedRepList is the list: a page of the person's own reports, one
// scheduled weekly and one shared with them unscheduled, or none.
func savedRepList(full bool) SavedRepList {
	l := SavedRepList{Tabs: []StatusTab{{Label: i18n.SavedRepViewMine, Path: SavedReportsPath, Current: true}}}
	if !full {
		return l
	}
	l.New, l.More = NewSavedReportPath, "/saved-reports?page=2"
	l.Rows = []SavedRepRow{{Path: "/saved-reports/1", Title: "Revenue by company", Question: "What is our revenue?", Owner: "Carla",
		Access: Label{Key: i18n.SavedRepAccessOwner}, AccessState: "owner", Status: Label{Key: i18n.SavedRepStatusActive}, State: "active",
		Schedule: &SavedRepPlan{Frequency: Label{Key: i18n.SavedRepFreqWeekly}, State: "weekly", Weekday: 1, Company: "2000", From: day}},
		{Path: "/saved-reports/2", Title: "Spend", Owner: "Ben", Access: Label{Raw: "editor"}, AccessState: "editor", Status: Label{Raw: "archived"},
			State: "archived"}}
	return l
}

// savedRepPlanRows are reports of every schedule the list words.
func savedRepPlanRows() []SavedRepRow {
	var rows []SavedRepRow
	for _, p := range []*SavedRepPlan{nil, {State: "monthly", DayOfMonth: 5, Company: "2000"}, {State: "weekly", Weekday: 9, Company: "2000"},
		{State: "hourly", Frequency: Label{Raw: "hourly"}, Company: "2000"}} {
		rows = append(rows, SavedRepRow{Path: "/saved-reports/1", Title: "R", Status: Label{Raw: "active"}, Schedule: p})
	}
	return rows
}

// savedRepRunsFixture are two kept runs: one succeeded, one failed.
func savedRepRunsFixture() []SavedRepRunRow {
	return []SavedRepRunRow{{Path: "/report-runs/1", Report: "Revenue", ReportPath: "/saved-reports/1", Day: day, Status: Label{Key: i18n.SavedRepStatusSucceeded},
		State: "succeeded", RunAs: "Carla", Companies: []string{"1000", "2000"}, Through: "2026-10-21"},
		{Path: "/report-runs/2", Report: "Revenue", Day: day, Status: Label{Key: i18n.SavedRepStatusFailed}, State: "failed", RunAs: "Carla"}}
}

// savedRepResultsFixture are a result of every kind of cell, cut by the page and
// by the API, with its CSV, and an empty one.
func savedRepResultsFixture() []SavedRepResult {
	return []SavedRepResult{{Title: "Revenue by company", QueryID: "main", CSV: "/report-runs/1?format=csv&query_id=main", Total: 300, Truncated: true,
		Columns: []SavedRepColumn{{Label: "Company"}, {Label: "Revenue", Measure: true}, {Label: "Stock", Measure: true}, {Label: "Ratio", Measure: true},
			{Label: "Cover", Measure: true}},
		Rows: [][]SavedRepCell{{{Value: "2000"}, {Value: "-1250.50", Currency: "EUR", Measure: true}, {Value: "12.000000", Unit: "EA", Measure: true},
			{Value: "0.2500", Measure: true}, {Null: true, Measure: true}}}},
		{Title: "q2", QueryID: "q2"}}
}

// savedRepPage is a report's page: its owner's, scheduled, with its
// actions, runs, queries and a share of each kind; or a viewer's, with
// none of them.
func savedRepPage(owner bool) SavedRepPage {
	rp := SavedRepPage{ID: "1", Title: "Revenue by company", Question: "What is our revenue?", Owner: "Carla", Created: day,
		Status: Label{Key: i18n.SavedRepStatusActive}, State: "active", Runs: savedRepRunsFixture(), RunsMore: "/saved-reports/1?runs_page=2",
		RunsAll: ReportRunsOf("1"), Queries: []SavedRepQuery{{ID: "main", Measures: []string{"revenue"}, By: []string{"company"}, Filters: 1, OrderBy: "revenue",
			Desc: true, Limit: 10}, {ID: "q2", Measures: []string{"spend"}, OrderBy: "spend"}, {ID: "q3", Measures: []string{"count"}}}}
	if !owner {
		rp.Access, rp.AccessState = Label{Key: i18n.SavedRepAccessViewer}, "viewer"
		return rp
	}
	act := func(seg string) *SavedRepAction {
		return &SavedRepAction{Action: SavedRepPart("1", seg), CSRF: "c", ETag: `"1"`, Key: "k-" + seg}
	}
	rp.Access, rp.AccessState, rp.Owned, rp.Done, rp.Commentary = Label{Key: i18n.SavedRepAccessOwner}, "owner", true, "created", "Revenue rose."
	rp.Run, rp.Remove, rp.Unschedule = act(SavedRepRun), act(SavedRepRemove), act(SavedRepUnschedule)
	rp.ScheduleForm, rp.ShareForm = SavedRepPart("1", SavedRepSchedule), NewSavedRepSharePath("1")
	rp.Schedule = &SavedRepPlan{Frequency: Label{Key: i18n.SavedRepFreqDaily}, State: "daily", Company: "2000", From: day}
	rp.Shares = []SavedRepShare{{Person: "Vera Viewer", Since: day, Status: Label{Key: i18n.SavedRepStatusActive}, State: "active",
		End: &SavedRepAction{Action: SavedRepShareEndPath("1", "s1"), CSRF: "c", ETag: `"1"`, Key: "k"}},
		{RoleCode: "CTRL", RoleName: "Controller", Since: day, Status: Label{Key: i18n.SavedRepStatusEnded}, State: "ended"}}
	rp.SharesMore = "/saved-reports/1?shares_page=2"
	return rp
}

// savedRepForm is the new report's form: from the explorer's query, or
// with every field wrong and the API's refusal.
func savedRepForm(wrong bool) SavedRepForm {
	f := SavedRepForm{CSRF: "c", Key: "k", Values: map[string]string{FieldSavedRepTitle: "Revenue", FieldSavedRepOrderBy: "revenue",
		FieldSavedRepDesc: "true"}, Metrics: []SavedRepMetric{{Name: "revenue", Label: "Revenue", Chosen: true}, {Name: "spend", Label: "Spend"}},
		Dimensions: []SavedRepMetric{{Name: "company", Label: "Company", Chosen: true}}}
	if wrong {
		r := refusal()
		f.Refusal, f.Metrics = &r, nil
		f.Errors = map[string]FormSaid{FieldSavedRepTitle: {Key: i18n.SavedRepTitleNeeded}, FieldSavedRepMetric: {Key: i18n.SavedRepMetricNeeded},
			FieldSavedRepDimension: {Code: "analytics.invalid_query"}}
	}
	return f
}

// TestSavedRepPaths: the lane's own addresses, each built from the
// shared ones.
func TestSavedRepPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"report part":      {SavedRepPart("r1", SavedRepRun), "/saved-reports/r1/run"},
		"new share":        {NewSavedRepSharePath("r1"), "/saved-reports/r1/shares/new"},
		"share's end":      {SavedRepShareEndPath("r1", "s1"), "/saved-reports/r1/shares/s1/end"},
		"list's view":      {SavedReportsFor(url.Values{FieldSavedRepView: {SavedRepViewShared}}), "/saved-reports?view=shared"},
		"explorer's query": {NewSavedReportFor(url.Values{FieldSavedRepMetric: {"revenue"}, FieldSavedRepTitle: {""}}), "/saved-reports/new?metric=revenue"},
		"runs of a report": {ReportRunsOf("r1"), "/report-runs?report_id=r1"},
		"a run's CSV":      {ReportRunCSVPath("u1", "main"), "/report-runs/u1?format=csv&query_id=main"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// TestSavedRepShares: the owner's page says whom the report is shared
// with, a person by name and a role by its code, and offers the end of
// an active share alone; a viewer's page shows no shares at all.
func TestSavedRepShares(t *testing.T) {
	ctx := locale(t)
	var owner, viewer strings.Builder
	if err := SavedReport(signedIn(), savedRepPage(true)).Render(ctx, &owner); err != nil {
		t.Fatal(err)
	}
	if err := SavedReport(signedIn(), savedRepPage(false)).Render(ctx, &viewer); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Shared with", "Vera Viewer", "CTRL", "Controller", `action="/saved-reports/1/shares/s1/end"`} {
		if !strings.Contains(owner.String(), want) {
			t.Errorf("the owner's page: %q missing", want)
		}
	}
	if n := strings.Count(owner.String(), "/shares/"); n != 2 {
		t.Errorf("the owner's page: got %d share forms and links, want the end of the active share and the new share's link", n)
	}
	if strings.Contains(viewer.String(), "Vera Viewer") || strings.Contains(viewer.String(), "/shares/") {
		t.Error("a viewer's page: shows the report's shares")
	}
}
