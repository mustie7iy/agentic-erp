package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// savedRepPerms are every permission the saved reports' pages hide by,
// with the companies'.
var savedRepPerms = []string{permSavedRepRead, permWriteReports, permSpendAnalytics, permSavedRepPeople, permReadCompanies}

// savedRepIDs are a stubbed tenant's ids: the person, the report, a
// share, a kept run, a colleague, a role and a company.
type savedRepIDs struct{ me, rep, share, run, peer, role, company uuid.UUID }

func newSavedRepIDs() savedRepIDs {
	return savedRepIDs{me: uuid.New(), rep: uuid.New(), share: uuid.New(), run: uuid.New(), peer: uuid.New(), role: uuid.New(), company: uuid.New()}
}

// savedRepJSON is the report: its owner's, active, scheduled weekly on
// Wednesdays in company 2000, with two queries.
func savedRepJSON(id savedRepIDs, access, status string) *gen.Report {
	return &gen.Report{ID: id.rep, Version: 3, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, Title: "Revenue by company",
		Question: gen.NewOptString("What is our revenue?"), Spec: gen.ReportSpec{Title: "Revenue by company", Commentary: gen.NewOptString("Revenue rose."),
			Tables: []gen.ReportTable{{Title: "Revenue table", QueryID: "main"}}},
		Queries: gen.ReportQueries{"main": {Measures: []string{"revenue"}, By: []string{"company"}, OrderBy: gen.NewOptString("revenue"),
			Desc: gen.NewOptBool(true), Limit: gen.NewOptInt(10), Where: []gen.AnalyticsFilter{{Dim: "company", Op: "in", Values: []string{"2000"}}}},
			"another": {Measures: []string{"spend"}}},
		OwnerID: id.me, OwnerName: "Carla Controller", Status: status, Access: access,
		Schedule: gen.NewOptReportSchedule(gen.ReportSchedule{Frequency: "weekly", Company: "2000", Weekday: gen.NewOptInt32(3), From: stubDay})}
}

// savedRepResultsJSON are a result of the report's table, cut by the
// API, with a dimension, an amount, a quantity and a null, a row with a
// cell beyond its columns; a chart's; and one no specification names.
func savedRepResultsJSON() []gen.AnalyticsResult {
	cols := []gen.AnalyticsColumn{{Name: "company", Label: "Company", Kind: "dimension"}, {Name: "revenue", Label: "Revenue", Kind: "measure",
		Currency: gen.NewOptString("EUR")}, {Name: "qty", Label: "Quantity", Kind: "measure", Unit: gen.NewOptString("EA")}}
	cell := func(v string) gen.AnalyticsCell { return gen.AnalyticsCell{Value: gen.NilString{Value: v}} }
	main := gen.AnalyticsResult{QueryID: "main", Columns: cols, Source: "s", AsOf: stubDay, DataThrough: "2026-10-21", Truncated: true,
		Definitions: []gen.AnalyticsDefinition{}, Rows: [][]gen.AnalyticsCell{{cell("2000"), cell("-1250.50"), cell("12.000")},
			{cell("1000"), {Value: gen.NilString{Value: "9.99"}, Currency: gen.NewOptString("USD")}, {Value: gen.NilString{Null: true}, Unit: gen.NewOptString("KG")},
				cell("extra")}}}
	chart := gen.AnalyticsResult{QueryID: "trend", Columns: cols[:1], Rows: [][]gen.AnalyticsCell{}, Source: "s", AsOf: stubDay, DataThrough: "x",
		Definitions: []gen.AnalyticsDefinition{}}
	bare := chart
	bare.QueryID = "unnamed"
	return []gen.AnalyticsResult{main, chart, bare}
}

// savedRepRunJSON is a kept run of the report in the status.
func savedRepRunJSON(id savedRepIDs, status string) *gen.ReportRun {
	run := &gen.ReportRun{ID: id.run, ReportID: id.rep, ReportTitle: "Revenue by company", RunDate: stubDay, Status: status, RunAs: id.me,
		RunAsName: "Carla Controller", Companies: []string{"2000"}, Permissions: []string{}, CreatedAt: stubDay, Results: []gen.AnalyticsResult{}}
	if status == "failed" {
		run.Failure = gen.NewOptReportRunFailure(gen.ReportRunFailure{Code: "analytics.invalid_query", Detail: "no such metric"})
		return run
	}
	run.SHA256, run.DataThrough = gen.NewOptString(strings.Repeat("ab", 32)), gen.NewOptString("2026-10-21")
	run.Spec = gen.NewOptReportSpec(gen.ReportSpec{Title: "Revenue by company", Assumptions: []string{"Posted entries only"},
		Commentary: gen.NewOptString("Up"), Tables: []gen.ReportTable{{Title: "Revenue table", QueryID: "main"}},
		Charts: []gen.ReportChart{{Title: "Trend", Type: "line", QueryID: "trend", X: "company", Measure: "revenue"}}})
	run.Results = savedRepResultsJSON()
	return run
}

// savedRepModelJSON is the governed model: two metrics, one without a
// label, and a dimension.
const savedRepModelJSON = `{"config_version":4,"model":{"metrics":[{"name":"revenue","label":"Revenue"},{"name":"spend"}],
	"dimensions":[{"name":"company","label":"Company"}]}}`

// savedRepKeys are the idempotency keys the API was sent, by operation.
type savedRepKeys struct {
	mu   sync.Mutex
	sent []string
}

// answer records the request's key and answers with status and body.
func (k *savedRepKeys) answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		k.mu.Lock()
		k.sent = append(k.sent, r.Header.Get("Idempotency-Key"))
		k.mu.Unlock()
		answer(status, body)(w, r)
	}
}

// last is the last key sent.
func (k *savedRepKeys) last() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.sent) == 0 {
		return ""
	}
	return k.sent[len(k.sent)-1]
}

// savedRepStubs are the API's answers to the saved reports' pages.
func savedRepStubs(t *testing.T, id savedRepIDs) *stubbed {
	t.Helper()
	rep := savedRepJSON(id, "owner", "active")
	list := gen.ReportPage{Items: []gen.Report{*rep, *savedRepJSON(id, "editor", "archived")}, NextPageToken: gen.NewOptString("r2")}
	list.Items[1].Schedule = gen.OptReportSchedule{}
	runs := gen.ReportRunPage{Items: []gen.ReportRun{*savedRepRunJSON(id, "succeeded"), *savedRepRunJSON(id, "failed")}, NextPageToken: gen.NewOptString("u2")}
	shares := gen.ReportSharePage{Items: []gen.ReportShare{{ID: id.share, Version: 2, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, ReportID: id.rep,
		ReportTitle: "Revenue by company", PrincipalID: gen.NewOptUUID(id.peer), PrincipalName: gen.NewOptString("Vera Viewer"), Status: "active"},
		{ID: uuid.New(), Version: 1, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, ReportID: id.rep, ReportTitle: "Revenue by company",
			RoleID: gen.NewOptUUID(id.role), RoleCode: gen.NewOptString("CTRL"), RoleName: gen.NewOptString("Controller"), Status: "ended"}},
		NextPageToken: gen.NewOptString("s2")}
	results := gen.ReportResults{ReportID: id.rep, Title: "Revenue by company", Spec: savedRepRunJSON(id, "succeeded").Spec.Value,
		Results: savedRepResultsJSON(), DataThrough: "2026-10-21"}
	people := fmt.Sprintf(`{"items":[%s,%s]}`, savedRepPrincipal(id.me, "Carla Controller"), savedRepPrincipal(id.peer, "Vera Viewer"))
	roles := fmt.Sprintf(`{"items":[{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"code":"CTRL","name":"Controller","status":"active","permission_codes":[]}]}`, id.role, id.me)
	reports := "/v1/reports/" + id.rep.String()
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                      answer(200, materialMeJSON(id.me, savedRepPerms...)),
		"GET /v1/legal-entities":          answer(200, `{"items":[`+companyJSON(id.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/reports":                 answerOf(t, &list),
		"GET /v1/reports/":                answerOf(t, rep),
		"GET " + reports + "/shares":      answerOf(t, &shares),
		"GET /v1/report-runs":             answerOf(t, &runs),
		"GET /v1/report-runs/":            answerOf(t, savedRepRunJSON(id, "succeeded")),
		"GET /v1/analytics-model":         answer(200, savedRepModelJSON),
		"GET /v1/principals":              answer(200, people),
		"GET /v1/roles":                   answer(200, roles),
		"POST /v1/reports":                savedRepAnswerOf(t, 201, rep),
		"POST " + reports + ":run":        answerOf(t, &results),
		"POST " + reports + ":remove":     answerOf(t, rep),
		"POST " + reports + ":schedule":   answerOf(t, rep),
		"POST " + reports + ":unschedule": answerOf(t, rep),
		"POST " + reports + "/shares":     savedRepAnswerOf(t, 201, &shares.Items[0]),
		"POST " + reports + "/shares/":    answerOf(t, &shares.Items[0]),
	}}
}

// savedRepAnswerOf answers v with status.
func savedRepAnswerOf(t *testing.T, status int, v json.Marshaler) http.HandlerFunc {
	t.Helper()
	return answer(status, string(must(t, v)))
}

// savedRepPrincipal is an active person.
func savedRepPrincipal(id uuid.UUID, name string) string {
	return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"kind":"human","display_name":%q,"all_companies":true,"status":"active"}`, id, id, name)
}

// The API's refusals the pages explain, and its failure.
var (
	savedRepDenied  = answer(403, problemJSON(403, "identity.permission_missing"))
	savedRepMissing = answer(404, problemJSON(404, "request.not_found"))
	savedRepDown    = answer(503, problemJSON(503, "platform.unavailable"))
)

// savedRepPostAs posts the fields with the session's token and a key.
func savedRepPostAs(b *browser, token, path string, fields url.Values) response {
	v := url.Values{"csrf_token": {token}}
	if !fields.Has(ui.FieldIdempotency) {
		v.Set(ui.FieldIdempotency, uuid.NewString())
	}
	for k, vs := range fields {
		v[k] = vs
	}
	return b.do(http.MethodPost, path, v)
}

// savedRepFields are a form's fields as the page drew it.
func savedRepFields(p page, action string) url.Values {
	form := p.form(action)
	return url.Values{ui.FieldIdempotency: {field(form, ui.FieldIdempotency)}, ui.FieldIfMatch: {field(form, ui.FieldIfMatch)}}
}

// TestSavedRepListsStubbed: the reports' list asks the API for each
// view's reports, shows a report of a status, access and schedule it
// does not know as they are, and offers the next page and the new
// report's form to a person who may save one; the runs' list keeps a
// report's runs by their outcome. A view, a report or an outcome of no
// valid form is refused before the API; the API's refusal is said in the
// table's place.
func TestSavedRepListsStubbed(t *testing.T) {
	t.Parallel()
	id := newSavedRepIDs()
	st := savedRepStubs(t, id)
	_, b, _ := stubStack(t, st)
	l := b.get(ui.SavedReportsFor(url.Values{ui.FieldPage: {"r1"}})).page(t)
	holds(t, "the list", l.mainText(), "Revenue by company What is our revenue? Carla Controller Owner Weekly on Wednesday, dated in company 2000 Active",
		"editor Not scheduled archived", "New report")
	sent := st.asked("shared")
	for k, want := range map[string]string{"status": "active", "shared": "false", "page_token": "r1", "order_by": "title", "page_size": "25"} {
		if got := sent.Get(k); got != want {
			t.Errorf("the list's query %s: got %q, want %q", k, got, want)
		}
	}
	links := linksOf(l)
	for _, want := range []string{ui.SavedReportPath(id.rep.String()), ui.NewSavedReportPath, ui.SavedReportsFor(url.Values{ui.FieldPage: {"r2"}}),
		ui.SavedReportsFor(url.Values{ui.FieldSavedRepView: {ui.SavedRepViewShared}})} {
		if !links[want] {
			t.Errorf("link %q: not on the list", want)
		}
	}
	for view, want := range map[string]string{ui.SavedRepViewShared: "active true", ui.SavedRepViewRemoved: "removed "} {
		b.get(ui.SavedReportsFor(url.Values{ui.FieldSavedRepView: {view}}))
		q := st.asked("status")
		if got := q.Get("status") + " " + q.Get("shared"); got != want {
			t.Errorf("view %s: got %q, want %q", view, got, want)
		}
	}
	r := b.get(ui.SavedReportsFor(url.Values{ui.FieldSavedRepView: {"everything"}}))
	status(t, "an unknown view", r, http.StatusBadRequest)

	runs := b.get(ui.ReportRunsFor(url.Values{ui.FieldSavedRepReport: {id.rep.String()}, ui.FieldStatus: {"failed"}})).page(t)
	holds(t, "the runs", runs.mainText(), "Revenue by company Succeeded Carla Controller 2000 2026-10-21", "Failed")
	if got := st.asked("report_id"); got.Get("report_id") != id.rep.String() || got.Get("status") != "failed" {
		t.Errorf("the runs' query: got %v, want the report and failed", got)
	}
	if !linksOf(runs)[ui.ReportRunPath(id.run.String())] {
		t.Error("the runs: no link to the run")
	}
	b.get(ui.ReportRunsPath)
	if st.asked("page_size").Has("status") {
		t.Error("every run: got a status filter, want none")
	}
	for name, q := range map[string]string{"outcome": "status=running", "report": "report_id=nope"} {
		status(t, name, b.get(ui.ReportRunsPath+"?"+q), http.StatusBadRequest)
	}

	st.routes["GET /v1/reports"], st.routes["GET /v1/report-runs"] = savedRepDenied, savedRepDenied
	holds(t, "list refused", b.get(ui.SavedReportsPath).page(t).mainText(), "The saved reports could not be read")
	holds(t, "runs refused", b.get(ui.ReportRunsPath).page(t).mainText(), "The report runs could not be read")
	st.routes["GET /v1/reports"], st.routes["GET /v1/report-runs"] = savedRepDown, savedRepDown
	for _, path := range []string{ui.SavedReportsPath, ui.ReportRunsPath} {
		if r := b.get(path); r.status < 500 {
			t.Errorf("%s with the API down: got %d", path, r.status)
		}
	}
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permSavedRepRead))
	st.routes["GET /v1/reports"] = answer(200, `{"items":[]}`)
	reader := b.get(ui.SavedReportsPath).page(t).mainText()
	holds(t, "a reader", reader, "No report here yet.")
	if strings.Contains(reader, "New report") {
		t.Error("a reader: the list offers a new report")
	}
}

// TestSavedRepPageStubbed: the owner's page shows the report's facts, its
// queries by id, its runs and whom it is shared with, each list with its
// next page, and offers the actions; a run is answered with its results
// at once, a removal and the end of a schedule or a share by the page
// saying so, each sent with the form's key at the version read; a
// refusal draws the page again with a new key. A viewer's page reads no
// shares and offers no change, a removed report no action; the lists'
// refusals are said in their place.
func TestSavedRepPageStubbed(t *testing.T) {
	t.Parallel()
	id := newSavedRepIDs()
	st := savedRepStubs(t, id)
	_, b, token := stubStack(t, st)
	path := ui.SavedReportPath(id.rep.String())
	doc := b.get(path + "?done=created").page(t)
	holds(t, "the page", doc.mainText(), "The report was saved.", "Revenue by company", "What is our revenue? Owner Carla Controller",
		"Weekly on Wednesday, dated in company 2000", "Vera Viewer Person", "CTRL Controller Role", "Ended", "another spend", "main revenue company 1",
		"Revenue rose.", "End the share", "End the schedule", "Remove the report")
	if a, m := strings.Index(doc.mainText(), "another spend"), strings.Index(doc.mainText(), "main revenue"); a > m {
		t.Error("the queries: got main before another, want them by id")
	}
	links := linksOf(doc)
	for _, want := range []string{path + "?runs_page=u2", path + "?shares_page=s2", ui.ReportRunsOf(id.rep.String()), ui.NewSavedRepSharePath(id.rep.String()),
		ui.SavedRepPart(id.rep.String(), ui.SavedRepSchedule)} {
		if !links[want] {
			t.Errorf("link %q: not on the page", want)
		}
	}

	run := ui.SavedRepPart(id.rep.String(), ui.SavedRepRun)
	keys := &savedRepKeys{}
	st.routes["POST /v1/reports/"+id.rep.String()+":run"] = keys.answer(200, string(must(t, savedRepAnswerJSON(id))))
	fields := savedRepFields(doc, run)
	answered := savedRepPostAs(b, token, run, fields)
	status(t, "run", answered, http.StatusOK)
	holds(t, "run", answered.page(t).mainText(), "Run on current data", "Revenue table", "Trend", "unnamed", "Run again")
	if keys.last() != fields.Get(ui.FieldIdempotency) {
		t.Errorf("run: sent key %q, want the form's %q", keys.last(), fields.Get(ui.FieldIdempotency))
	}
	for segment, done := range map[string]string{ui.SavedRepRemove: "removed", ui.SavedRepUnschedule: "unscheduled"} {
		action := ui.SavedRepPart(id.rep.String(), segment)
		r := savedRepPostAs(b, token, action, savedRepFields(doc, action))
		if r.status != http.StatusSeeOther || r.location() != path+"?done="+done {
			t.Errorf("%s: got %d to %q, want 303 to ?done=%s", segment, r.status, r.location(), done)
		}
	}
	end := ui.SavedRepShareEndPath(id.rep.String(), id.share.String())
	r := savedRepPostAs(b, token, end, savedRepFields(doc, end))
	if r.status != http.StatusSeeOther || r.location() != path+"?done=share_ended" {
		t.Errorf("share's end: got %d to %q", r.status, r.location())
	}

	remove := ui.SavedRepPart(id.rep.String(), ui.SavedRepRemove)
	st.routes["POST /v1/reports/"+id.rep.String()+":remove"] = keys.answer(409, problemJSON(409, "analytics.report_removed"))
	sent := savedRepFields(doc, remove)
	r = savedRepPostAs(b, token, remove, sent)
	status(t, "remove refused", r, http.StatusConflict)
	again := r.page(t)
	holds(t, "remove refused", again.mainText(), "The report could not be removed", "The report was removed: it is no longer run")
	if got := field(again.form(remove), ui.FieldIdempotency); got == sent.Get(ui.FieldIdempotency) || keys.last() != sent.Get(ui.FieldIdempotency) {
		t.Errorf("remove refused: sent %q, drawn again with %q, want the form's key sent and a new one drawn", keys.last(), got)
	}
	st.routes["POST /v1/reports/"+id.rep.String()+"/shares/"] = answer(409, problemJSON(409, "analytics.report_share_ended"))
	holds(t, "end refused", savedRepPostAs(b, token, end, savedRepFields(doc, end)).page(t).mainText(), "The share could not be ended",
		"The share was ended already.")
	st.routes["POST /v1/reports/"+id.rep.String()+":run"] = savedRepDown
	if r := savedRepPostAs(b, token, run, savedRepFields(doc, run)); r.status < 500 {
		t.Errorf("run with the API down: got %d, want its failure", r.status)
	}
	st.routes["POST /v1/reports/"+id.rep.String()+"/shares/"] = savedRepDown
	if r := savedRepPostAs(b, token, end, savedRepFields(doc, end)); r.status < 500 {
		t.Errorf("end with the API down: got %d, want its failure", r.status)
	}
	for name, p := range map[string]string{"no version": run, "no version to end": end} {
		status(t, name, savedRepPostAs(b, token, p, nil), http.StatusBadRequest)
	}
	for name, p := range map[string]string{"report": "/saved-reports/nope/run", "share": ui.SavedRepShareEndPath(id.rep.String(), "nope"),
		"report of the share": "/saved-reports/nope/shares/" + id.share.String() + "/end"} {
		status(t, name, savedRepPostAs(b, token, p, url.Values{ui.FieldIfMatch: {`"3"`}}), http.StatusNotFound)
	}

	shares := "GET /v1/reports/" + id.rep.String() + "/shares"
	st.routes["GET /v1/report-runs"], st.routes[shares] = savedRepDenied, savedRepDenied
	holds(t, "lists refused", b.get(path).page(t).mainText(), "The report runs could not be read", "Whom the report is shared with could not be read")
	st.routes[shares] = savedRepDown
	if r := b.get(path); r.status < 500 {
		t.Errorf("shares with the API down: got %d", r.status)
	}
	st.routes["GET /v1/report-runs"] = savedRepDown
	if r := b.get(path); r.status < 500 {
		t.Errorf("runs with the API down: got %d", r.status)
	}
	st.routes["GET /v1/report-runs"] = answer(200, `{"items":[]}`)
	st.routes["GET /v1/reports/"] = answerOf(t, savedRepJSON(id, "viewer", "active"))
	st.routes[shares] = savedRepDown
	viewer := b.get(path).page(t).mainText()
	holds(t, "a viewer", viewer, "Carla Controller shared this report with you", "Run on current data")
	if strings.Contains(viewer, "Remove the report") || strings.Contains(viewer, "Shared with nobody") {
		t.Error("a viewer: offered a change or shown the shares")
	}
	st.routes["GET /v1/reports/"] = answerOf(t, savedRepJSON(id, "owner", "removed"))
	st.routes[shares] = answer(200, `{"items":[]}`)
	if removed := b.get(path).page(t).mainText(); strings.Contains(removed, "Run on current data") {
		t.Error("a removed report: offered a run")
	}
	st.routes["GET /v1/reports/"] = savedRepMissing
	status(t, "missing", b.get(path), http.StatusNotFound)
	status(t, "no id", b.get("/saved-reports/nope"), http.StatusNotFound)
	st.routes["GET /v1/reports/"] = savedRepDenied
	holds(t, "denied", b.get(path).page(t).mainText(), "The report could not be read", "Back to the saved reports")
	st.routes["GET /v1/reports/"] = savedRepDown
	if r := b.get(path); r.status < 500 {
		t.Errorf("the report with the API down: got %d", r.status)
	}
}

// savedRepAnswerJSON is a run of the report on current data.
func savedRepAnswerJSON(id savedRepIDs) json.Marshaler {
	return &gen.ReportResults{ReportID: id.rep, Title: "Revenue by company", Spec: savedRepRunJSON(id, "succeeded").Spec.Value,
		Results: savedRepResultsJSON(), DataThrough: "2026-10-21"}
}

// must is v's JSON.
func must(t *testing.T, v json.Marshaler) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestSavedRepRunStubbed: a kept run's page shows its facts and its
// results as the worker kept them, each titled by its table or chart and
// with its CSV, which streams the API's own; a failed run says its
// problem; a run kept from the person, a CSV refused and a run not found
// are said on pages of their own.
func TestSavedRepRunStubbed(t *testing.T) {
	t.Parallel()
	id := newSavedRepIDs()
	st := savedRepStubs(t, id)
	_, b, _ := stubStack(t, st)
	path := ui.ReportRunPath(id.run.String())
	csvPath := ui.ReportRunCSVPath(id.run.String(), "main")
	p := b.get(path).page(t)
	holds(t, "the run", p.mainText(), "Revenue by company", "Carla Controller", "Posted entries only", "Up", "Revenue table", "Company Revenue Quantity",
		"Trend", "unnamed", strings.Repeat("ab", 32))
	if !linksOf(p)[csvPath] {
		t.Errorf("the run: no link to %s", csvPath)
	}
	kept := st.routes["GET /v1/report-runs/"]
	st.routes["GET /v1/report-runs/"] = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("format") != "csv" || r.URL.Query().Get("query_id") != "main" {
			kept(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		_, _ = w.Write([]byte("company,revenue,currency\n2000,-1250.50,EUR\n")) // a test's own stub
	}
	r := b.get(csvPath)
	status(t, "the CSV", r, http.StatusOK)
	if r.body != "company,revenue,currency\n2000,-1250.50,EUR\n" || !strings.HasPrefix(r.header.Get("Content-Type"), "text/csv") ||
		!strings.Contains(r.header.Get("Content-Disposition"), "report-run-"+id.run.String()+".csv") {
		t.Errorf("the CSV: got %q as %q, %q", r.body, r.header.Get("Content-Type"), r.header.Get("Content-Disposition"))
	}
	st.routes["GET /v1/report-runs/"] = answer(422, problemJSON(422, "analytics.report_run_failed"))
	r = b.get(csvPath)
	status(t, "CSV refused", r, http.StatusUnprocessableEntity)
	holds(t, "CSV refused", r.page(t).mainText(), "The run failed and kept no result.", "Back to the report runs")
	st.routes["GET /v1/report-runs/"] = answerOf(t, savedRepRunJSON(id, "failed"))
	holds(t, "failed", b.get(path).page(t).mainText(), "The run failed: analytics.invalid_query", "no such metric")
	st.routes["GET /v1/report-runs/"] = answer(403, problemJSON(403, "analytics.report_run_access"))
	holds(t, "kept from the person", b.get(path).page(t).mainText(), "do not cover every company and dataset this run read")
	st.routes["GET /v1/report-runs/"] = savedRepMissing
	status(t, "missing", b.get(path), http.StatusNotFound)
	status(t, "no id", b.get(ui.ReportRunsPath+"/nope"), http.StatusNotFound)
	st.routes["GET /v1/report-runs/"] = savedRepDown
	if r := b.get(path); r.status < 500 {
		t.Errorf("the run with the API down: got %d", r.status)
	}
}

// TestSavedRepNewStubbed: the new report's form offers the model's
// metrics and dimensions, those the explorer's address names ticked (one
// the model has not kept at the end); saved, the report is the query and
// a table of it under the title, and its page says so. The form's own
// checks keep its key; the API's refusal is said above the form and
// beside the field it names, drawn with a new key. A person who may not
// save reports is told so with 403; the model's refusal takes the form's
// place.
func TestSavedRepNewStubbed(t *testing.T) {
	t.Parallel()
	id := newSavedRepIDs()
	st := savedRepStubs(t, id)
	_, b, token := stubStack(t, st)
	p := b.get(ui.NewSavedReportFor(url.Values{ui.FieldSavedRepMetric: {"revenue", "bookings"}, ui.FieldSavedRepTitle: {"Revenue"}})).page(t)
	holds(t, "the form", p.mainText(), "Revenue revenue", "spend spend", "bookings bookings", "Company company")
	for _, want := range []string{"revenue", "bookings"} {
		if !savedRepMarked(p, "input", want, "checked") {
			t.Errorf("the form: %q not ticked", want)
		}
	}
	if savedRepMarked(p, "input", "spend", "checked") || !strings.Contains(p.raw, `value="Revenue"`) {
		t.Error("the form: spend ticked or the title not held")
	}
	var body string
	keys := &savedRepKeys{}
	created := keys.answer(201, string(must(t, savedRepJSON(id, "owner", "active"))))
	st.routes["POST /v1/reports"] = func(w http.ResponseWriter, r *http.Request) {
		b := new(strings.Builder)
		_, _ = io.Copy(b, r.Body) // a test's own stub
		body = b.String()
		created(w, r)
	}
	good := url.Values{ui.FieldSavedRepTitle: {" Revenue "}, ui.FieldSavedRepQuestion: {"How much?"}, ui.FieldSavedRepMetric: {"revenue", "revenue", " "},
		ui.FieldSavedRepDimension: {"company"}, ui.FieldSavedRepOrderBy: {"company"}, ui.FieldSavedRepDesc: {"true"}, ui.FieldSavedRepLimit: {"20"}}
	r := savedRepPostAs(b, token, ui.NewSavedReportPath, good)
	if r.status != http.StatusSeeOther || r.location() != ui.SavedReportPath(id.rep.String())+"?done=created" {
		t.Fatalf("created: got %d to %q", r.status, r.location())
	}
	for _, want := range []string{`"title":"Revenue"`, `"question":"How much?"`, `"tables":[{"title":"Revenue","query_id":"main"}]`,
		`"main":{"measures":["revenue"],"by":["company"]`, `"order_by":"company"`, `"desc":true`, `"limit":20`} {
		if !strings.Contains(body, want) {
			t.Errorf("the report sent: %q missing in %s", want, body)
		}
	}

	st.routes["POST /v1/reports"] = keys.answer(422, `{"type":"about:blank","title":"Bad","status":422,"code":"analytics.invalid_query",
		"errors":[{"field":"title","code":"x","message":"m"},{"field":"elsewhere","code":"x","message":"m"}]}`)
	sent := uuid.NewString()
	refused := savedRepPostAs(b, token, ui.NewSavedReportPath, with(good, ui.FieldIdempotency, sent))
	status(t, "refused", refused, http.StatusUnprocessableEntity)
	rp := refused.page(t)
	holds(t, "refused", rp.mainText(), "The report could not be saved")
	if got := field(rp.form(ui.NewSavedReportPath), ui.FieldIdempotency); got == sent || keys.last() != sent {
		t.Errorf("refused: sent %q, drawn again with %q, want %q sent and a new key drawn", keys.last(), got, sent)
	}
	st.routes["POST /v1/reports"] = savedRepDown
	if r := savedRepPostAs(b, token, ui.NewSavedReportPath, good); r.status < 500 {
		t.Errorf("the API down: got %d", r.status)
	}
	status(t, "no key", savedRepPostAs(b, token, ui.NewSavedReportPath, url.Values{ui.FieldIdempotency: {"nope"}}), http.StatusBadRequest)

	st.routes["GET /v1/analytics-model"] = answer(200, `{"config_version":4,"model":{"metrics":{"revenue":1}}}`)
	holds(t, "a model unread", b.get(ui.NewSavedReportPath).page(t).mainText(), "The model has none.")
	st.routes["GET /v1/analytics-model"] = savedRepDenied
	r = b.get(ui.NewSavedReportPath)
	status(t, "model refused", r, http.StatusForbidden)
	holds(t, "model refused", r.page(t).mainText(), "The analytics model could not be read")
	st.routes["GET /v1/analytics-model"] = savedRepDown
	if r := b.get(ui.NewSavedReportPath); r.status < 500 {
		t.Errorf("the model with the API down: got %d", r.status)
	}
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permSavedRepRead))
	for name, r := range map[string]response{"GET": b.get(ui.NewSavedReportPath), "POST": savedRepPostAs(b, token, ui.NewSavedReportPath, good)} {
		status(t, "barred "+name, r, http.StatusForbidden)
		holds(t, "barred "+name, r.page(t).mainText(), "Saving, scheduling and sharing reports needs a permission you do not hold.")
	}
}

// TestSavedRepNewChecksStubbed: each field the new report's form checks
// is refused before the API with the field's words, the form drawn again
// with the key it was sent with.
func TestSavedRepNewChecksStubbed(t *testing.T) {
	t.Parallel()
	_, b, token := stubStack(t, savedRepStubs(t, newSavedRepIDs()))
	long := func(n int) string { return strings.Repeat("x", n) }
	many := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("m%d", i)
		}
		return out
	}
	for name, tc := range map[string]struct {
		v    url.Values
		want string
	}{
		"no title":       {url.Values{ui.FieldSavedRepMetric: {"revenue"}}, "Give the report a title."},
		"a long title":   {url.Values{ui.FieldSavedRepTitle: {long(201)}, ui.FieldSavedRepMetric: {"revenue"}}, "A title has at most 200 characters."},
		"long question":  {url.Values{ui.FieldSavedRepTitle: {"R"}, ui.FieldSavedRepQuestion: {long(2001)}, ui.FieldSavedRepMetric: {"revenue"}}, "at most 2,000"},
		"no metric":      {url.Values{ui.FieldSavedRepTitle: {"R"}}, "Choose at least one metric."},
		"many metrics":   {url.Values{ui.FieldSavedRepTitle: {"R"}, ui.FieldSavedRepMetric: many(21)}, "Choose at most 20 metrics and 10 dimensions."},
		"many dims":      {url.Values{ui.FieldSavedRepTitle: {"R"}, ui.FieldSavedRepMetric: {"r"}, ui.FieldSavedRepDimension: many(11)}, "at most 20 metrics"},
		"a long name":    {url.Values{ui.FieldSavedRepTitle: {"R"}, ui.FieldSavedRepMetric: {long(101)}}, "at most 20 metrics"},
		"order unchosen": {url.Values{ui.FieldSavedRepTitle: {"R"}, ui.FieldSavedRepMetric: {"r"}, ui.FieldSavedRepOrderBy: {"x"}}, "Order by a metric"},
		"limit":          {url.Values{ui.FieldSavedRepTitle: {"R"}, ui.FieldSavedRepMetric: {"r"}, ui.FieldSavedRepLimit: {"501"}}, "from 1 to 500"},
		"limit not a nr": {url.Values{ui.FieldSavedRepTitle: {"R"}, ui.FieldSavedRepMetric: {"r"}, ui.FieldSavedRepLimit: {"ten"}}, "from 1 to 500"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			key := uuid.NewString()
			r := savedRepPostAs(b, token, ui.NewSavedReportPath, with(tc.v, ui.FieldIdempotency, key))
			status(t, name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.want)
			if got := field(p.form(ui.NewSavedReportPath), ui.FieldIdempotency); got != key {
				t.Errorf("got key %q, want the one sent, %q", got, key)
			}
		})
	}
}

// TestSavedRepFormsStubbed: the schedule's form holds the report's
// schedule and offers the companies by code; set, the schedule is sent at
// the version read with the form's key, a weekday for a weekly one alone
// and a day for a monthly one. The share's form offers the active people
// but the person and the active roles, or their typed ids to one who may
// not list them; shared, the share names one of them. Each form's own
// checks keep its key, the API's refusal draws it with a new one; a
// person who may not change reports is told so with 403.
func TestSavedRepFormsStubbed(t *testing.T) {
	t.Parallel()
	id := newSavedRepIDs()
	st := savedRepStubs(t, id)
	_, b, token := stubStack(t, st)
	rep := id.rep.String()
	schedule, share := ui.SavedRepPart(rep, ui.SavedRepSchedule), ui.NewSavedRepSharePath(rep)
	sp := b.get(schedule).page(t)
	holds(t, "the schedule", sp.mainText(), "Schedule the report", "2000 Acme GmbH")
	for _, want := range []string{"weekly", "3", "2000"} {
		if !savedRepMarked(sp, "option", want, "selected") {
			t.Errorf("the schedule: %q not selected", want)
		}
	}
	keys := &savedRepKeys{}
	var sent []string
	st.routes["POST /v1/reports/"+rep+":schedule"] = func(w http.ResponseWriter, r *http.Request) {
		b := new(strings.Builder)
		_, _ = io.Copy(b, r.Body) // a test's own stub
		sent = append(sent, r.Header.Get("If-Match")+" "+b.String())
		keys.answer(200, string(must(t, savedRepJSON(id, "owner", "active"))))(w, r)
	}
	fields := savedRepFields(sp, schedule)
	for _, v := range []url.Values{{ui.FieldSavedRepFrequency: {"weekly"}, ui.FieldSavedRepCompany: {"2000"}, ui.FieldSavedRepWeekday: {"7"}},
		{ui.FieldSavedRepFrequency: {"monthly"}, ui.FieldSavedRepCompany: {"2000"}, ui.FieldSavedRepDay: {"28"}, ui.FieldSavedRepWeekday: {"2"}}} {
		r := savedRepPostAs(b, token, schedule, savedRepMerge(fields, v))
		if r.status != http.StatusSeeOther || r.location() != ui.SavedReportPath(rep)+"?done=scheduled" {
			t.Errorf("scheduled: got %d to %q", r.status, r.location())
		}
	}
	want := []string{`"3" {"frequency":"weekly","company":"2000","weekday":7}`, `"3" {"frequency":"monthly","company":"2000","day_of_month":28}`}
	if strings.Join(sent, "|") != strings.Join(want, "|") || keys.last() != fields.Get(ui.FieldIdempotency) {
		t.Errorf("scheduled: sent %q with %q, want %q with the form's key", sent, keys.last(), want)
	}
	for name, tc := range map[string]struct {
		v    url.Values
		want string
	}{
		"no frequency": {url.Values{ui.FieldSavedRepFrequency: {"hourly"}, ui.FieldSavedRepCompany: {"2000"}}, "Choose daily, weekly or monthly."},
		"no company":   {url.Values{ui.FieldSavedRepFrequency: {"daily"}}, "Choose the company whose date dates the runs."},
		"no weekday":   {url.Values{ui.FieldSavedRepFrequency: {"weekly"}, ui.FieldSavedRepCompany: {"2000"}}, "Choose the weekday it runs on."},
		"day 29":       {url.Values{ui.FieldSavedRepFrequency: {"monthly"}, ui.FieldSavedRepCompany: {"2000"}, ui.FieldSavedRepDay: {"29"}}, "from 1 to 28"},
	} {
		savedRepKept(t, b, token, name, schedule, savedRepMerge(fields, tc.v), tc.want)
	}
	st.routes["POST /v1/reports/"+rep+":schedule"] = keys.answer(422, problemJSON(422, "analytics.unknown_company"))
	savedRepRenewed(t, b, token, keys, schedule, savedRepMerge(fields, url.Values{ui.FieldSavedRepFrequency: {"daily"}, ui.FieldSavedRepCompany: {"9"}}),
		"The configuration has no company with this code.")
	st.routes["POST /v1/reports/"+rep+":schedule"] = savedRepDown
	if r := savedRepPostAs(b, token, schedule, savedRepMerge(fields, url.Values{ui.FieldSavedRepFrequency: {"daily"}, ui.FieldSavedRepCompany: {"9"}})); r.status < 500 {
		t.Errorf("schedule with the API down: got %d", r.status)
	}
	status(t, "no version", savedRepPostAs(b, token, schedule, nil), http.StatusBadRequest)
	status(t, "no id", savedRepPostAs(b, token, "/saved-reports/nope/schedule", nil), http.StatusNotFound)

	shp := b.get(share).page(t)
	holds(t, "the share", shp.mainText(), "Share the report", "Vera Viewer", "CTRL Controller")
	if strings.Contains(shp.mainText(), "Carla Controller") {
		t.Error("the share: offers the person themselves")
	}
	var shared []string
	st.routes["POST /v1/reports/"+rep+"/shares"] = func(w http.ResponseWriter, r *http.Request) {
		b := new(strings.Builder)
		_, _ = io.Copy(b, r.Body) // a test's own stub
		shared = append(shared, b.String())
		keys.answer(201, `{"id":"`+id.share.String()+`","version":1,"created_at":"2026-10-22T10:00:00Z","created_by":"`+id.me.String()+
			`","updated_at":"2026-10-22T10:00:00Z","report_id":"`+rep+`","report_title":"R","status":"active"}`)(w, r)
	}
	key := url.Values{ui.FieldIdempotency: {field(shp.form(share), ui.FieldIdempotency)}}
	for _, v := range []url.Values{{ui.FieldSavedRepPerson: {id.peer.String()}}, {ui.FieldSavedRepRole: {id.role.String()}}} {
		if r := savedRepPostAs(b, token, share, savedRepMerge(key, v)); r.status != http.StatusSeeOther || r.location() != ui.SavedReportPath(rep)+"?done=shared" {
			t.Errorf("shared: got %d to %q", r.status, r.location())
		}
	}
	if want := `{"principal_id":"` + id.peer.String() + `"}|{"role_id":"` + id.role.String() + `"}`; strings.Join(shared, "|") != want {
		t.Errorf("shared: sent %q, want %q", shared, want)
	}
	for name, tc := range map[string]struct {
		v    url.Values
		want string
	}{
		"none":      {url.Values{}, "Choose a person or a role."},
		"both":      {url.Values{ui.FieldSavedRepPerson: {id.peer.String()}, ui.FieldSavedRepRole: {id.role.String()}}, "not both"},
		"no person": {url.Values{ui.FieldSavedRepPerson: {"vera"}}, "This is not an id."},
		"no role":   {url.Values{ui.FieldSavedRepRole: {"ctrl"}}, "This is not an id."},
	} {
		savedRepKept(t, b, token, name, share, savedRepMerge(key, tc.v), tc.want)
	}
	st.routes["POST /v1/reports/"+rep+"/shares"] = keys.answer(409, problemJSON(409, "analytics.report_share_exists"))
	savedRepRenewed(t, b, token, keys, share, savedRepMerge(key, url.Values{ui.FieldSavedRepPerson: {id.peer.String()}}),
		"The report is already shared with this person or role.")
	st.routes["POST /v1/reports/"+rep+"/shares"] = savedRepDown
	if r := savedRepPostAs(b, token, share, url.Values{ui.FieldSavedRepPerson: {id.peer.String()}}); r.status < 500 {
		t.Errorf("share with the API down: got %d", r.status)
	}
	status(t, "no key", savedRepPostAs(b, token, share, url.Values{ui.FieldIdempotency: {"nope"}}), http.StatusBadRequest)
	status(t, "no id", savedRepPostAs(b, token, "/saved-reports/nope/shares/new", nil), http.StatusNotFound)

	st.routes["GET /v1/principals"], st.routes["GET /v1/roles"], st.routes["GET /v1/legal-entities"] = savedRepDown, savedRepDown, savedRepDown
	holds(t, "unlisted", b.get(share).page(t).mainText(), "The person's id: you may not list people.", "The role's id: you may not list roles.")
	st.routes["GET /v1/reports/"] = answerOf(t, &gen.Report{ID: id.rep, Version: 1, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, Title: "R",
		Spec: gen.ReportSpec{Title: "R"}, Queries: gen.ReportQueries{}, OwnerID: id.me, OwnerName: "C", Status: "active", Access: "owner"})
	if p := b.get(schedule).page(t); !savedRepMarked(p, "option", "daily", "selected") {
		t.Error("an unscheduled report: the form does not hold daily")
	}
	st.routes["GET /v1/reports/"] = savedRepMissing
	status(t, "missing", b.get(schedule), http.StatusNotFound)
	status(t, "no id's form", b.get("/saved-reports/nope/schedule"), http.StatusNotFound)
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permSavedRepRead))
	for name, r := range map[string]response{"schedule": b.get(schedule), "share": b.get(share),
		"schedule sent": savedRepPostAs(b, token, schedule, fields), "share sent": savedRepPostAs(b, token, share, key)} {
		status(t, "barred "+name, r, http.StatusForbidden)
	}
}

// savedRepMerge is a and b in one.
func savedRepMerge(a, b url.Values) url.Values {
	out := url.Values{}
	for _, v := range []url.Values{a, b} {
		for k, vs := range v {
			out[k] = vs
		}
	}
	return out
}

// savedRepKept: the form refused before the API says why and is drawn
// again with the key it was sent with.
func savedRepKept(t *testing.T, b *browser, token, name, action string, v url.Values, want string) {
	t.Helper()
	r := savedRepPostAs(b, token, action, v)
	status(t, name, r, http.StatusUnprocessableEntity)
	p := r.page(t)
	holds(t, name, p.mainText(), want)
	if got := field(p.form(action), ui.FieldIdempotency); got != v.Get(ui.FieldIdempotency) {
		t.Errorf("%s: got key %q, want the one sent, %q", name, got, v.Get(ui.FieldIdempotency))
	}
}

// savedRepRenewed: the API's refusal is said above the form, which is
// drawn again with a new key, the one sent being the form's.
func savedRepRenewed(t *testing.T, b *browser, token string, keys *savedRepKeys, action string, v url.Values, want string) {
	t.Helper()
	r := savedRepPostAs(b, token, action, v)
	p := r.page(t)
	holds(t, action, p.mainText(), want)
	if got, key := field(p.form(action), ui.FieldIdempotency), v.Get(ui.FieldIdempotency); got == key || keys.last() != key {
		t.Errorf("%s: sent %q, drawn again with %q, want %q sent and a new key drawn", action, keys.last(), got, key)
	}
}

// TestSavedRepSignedOutStubbed: with the API unable to say who the person
// is, every page and form of the lane answers its failure and sends
// nothing.
func TestSavedRepSignedOutStubbed(t *testing.T) {
	t.Parallel()
	id := newSavedRepIDs()
	st := savedRepStubs(t, id)
	st.routes["GET /v1/me"] = savedRepDown
	_, b, token := stubStack(t, st)
	rep := id.rep.String()
	version := url.Values{ui.FieldIfMatch: {`"3"`}}
	for name, r := range map[string]response{
		"list": b.get(ui.SavedReportsPath), "runs": b.get(ui.ReportRunsPath), "run": b.get(ui.ReportRunPath(id.run.String())),
		"page": b.get(ui.SavedReportPath(rep)), "new": b.get(ui.NewSavedReportPath), "schedule": b.get(ui.SavedRepPart(rep, ui.SavedRepSchedule)),
		"share": b.get(ui.NewSavedRepSharePath(rep)), "create": savedRepPostAs(b, token, ui.NewSavedReportPath, nil),
		"act":       savedRepPostAs(b, token, ui.SavedRepPart(rep, ui.SavedRepRun), version),
		"end":       savedRepPostAs(b, token, ui.SavedRepShareEndPath(rep, id.share.String()), version),
		"scheduled": savedRepPostAs(b, token, ui.SavedRepPart(rep, ui.SavedRepSchedule), version),
		"shared":    savedRepPostAs(b, token, ui.NewSavedRepSharePath(rep), nil),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if r.status < 500 {
				t.Errorf("got %d, want the API's failure", r.status)
			}
		})
	}
	for _, q := range st.queries {
		if q.Has("frequency") {
			t.Errorf("sent %v while signed out", q)
		}
	}
}

// savedRepMarked is whether the page has an element of the value marked
// (checked, selected).
func savedRepMarked(p page, element, value, mark string) bool {
	found := false
	walk(p.doc, func(n *html.Node) {
		if n.Data != element || attrOf(n, "value") != value {
			return
		}
		for _, a := range n.Attr {
			found = found || a.Key == mark
		}
	})
	return found
}
