package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// savedRepPermissions are what the saved reports' tests give the
// approver: the reports' reads and changes, the analytics queries and the
// ledger they read, and the people and roles a report is shared with.
var savedRepPermissions = slices.Concat([]string{permSavedRepRead, permWriteReports, permSpendAnalytics, permSavedRepPeople}, fixture.JournalPermissions)

// savedRepPost posts form's own fields (its key and version) with more,
// and wants a redirect to the report's page saying done.
func savedRepPost(t *testing.T, b *browser, rec *recorded, route string, form *html.Node, action string, more url.Values, done string) string {
	t.Helper()
	v := values(form, "")
	v.Del("comment")
	for name, vs := range more {
		v[name] = vs
	}
	r := b.do(http.MethodPost, action, v)
	if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done="+done) {
		t.Fatalf("%s: got %d to %q, want 303 to ?done=%s: %s", route, r.status, r.location(), done, r.body)
	}
	inventoried(t, route, rec.take())
	return r.location()
}

// TestSavedReports: against the real API, the approver saves revenue by
// company from the explorer's query, runs it on current data, schedules
// it daily in company 2000 and ends the schedule, shares it with another
// person and ends the share, then removes it; the lists and the runs'
// pages answer. Each route calls only the operations its inventory
// lists.
func TestSavedReports(t *testing.T) {
	t.Parallel()
	s := newStack(t, stackOptions{permissions: savedRepPermissions, seed: func(fixture.Env) {}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, want int, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, path, r, want)
		p := r.page(t)
		holds(t, path, p.mainText(), wants...)
		inventoried(t, route, rec.take())
		return p
	}
	get("GET /saved-reports", ui.SavedReportsPath, http.StatusOK, "No report here yet.", "New report")
	explorer := ui.NewSavedReportFor(url.Values{ui.FieldSavedRepMetric: {"revenue"}, ui.FieldSavedRepDimension: {"company"}})
	form := get("GET /saved-reports/new", explorer, http.StatusOK, "Metrics", "Dimensions", "Save the report").form(ui.NewSavedReportPath)
	r := b.do(http.MethodPost, ui.NewSavedReportPath, url.Values{"csrf_token": {field(form, "csrf_token")}, "idempotency_key": {field(form, "idempotency_key")},
		"title": {"Revenue by company"}, "question": {"What is our revenue?"}, "metric": {"revenue"}, "dimension": {"company"}, "order_by": {"revenue"},
		"desc": {"true"}, "limit": {"10"}})
	if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=created") {
		t.Fatalf("created: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /saved-reports/new", rec.take())
	id := strings.TrimSuffix(strings.TrimPrefix(r.location(), ui.SavedReportsPath+"/"), "?done=created")
	doc := get("GET /saved-reports/{id}", r.location(), http.StatusOK, "The report was saved.", "Revenue by company", "What is our revenue?",
		"main revenue company 0 revenue, descending 10", "Shared with nobody.", "Not scheduled")

	run := ui.SavedRepPart(id, ui.SavedRepRun)
	v := values(doc.form(run), "")
	v.Del("comment")
	r = b.do(http.MethodPost, run, v)
	status(t, "run", r, http.StatusOK)
	holds(t, "run", r.page(t).mainText(), "Run on current data", "Revenue by company", "Run again")
	inventoried(t, "POST /saved-reports/{id}/run", rec.take())

	schedule := ui.SavedRepPart(id, ui.SavedRepSchedule)
	sf := get("GET /saved-reports/{id}/schedule", schedule, http.StatusOK, "Schedule the report", "2000 Acme GmbH").form(schedule)
	page := savedRepPost(t, b, rec, "POST /saved-reports/{id}/schedule", sf, schedule, url.Values{"frequency": {"daily"}, "company": {"2000"}},
		"scheduled")
	doc = get("GET /saved-reports/{id}", page, http.StatusOK, "The report's schedule was set.", "Daily, dated in company 2000")
	unschedule := ui.SavedRepPart(id, ui.SavedRepUnschedule)
	page = savedRepPost(t, b, rec, "POST /saved-reports/{id}/unschedule", doc.form(unschedule), unschedule, nil, "unscheduled")
	get("GET /saved-reports/{id}", page, http.StatusOK, "The report's schedule was ended.", "Not scheduled")

	share := ui.NewSavedRepSharePath(id)
	shp := get("GET /saved-reports/{id}/shares/new", share, http.StatusOK, "Share the report")
	person := savedRepOption(t, shp, "principal_id")
	page = savedRepPost(t, b, rec, "POST /saved-reports/{id}/shares/new", shp.form(share), share, url.Values{"principal_id": {person}}, "shared")
	doc = get("GET /saved-reports/{id}", page, http.StatusOK, "The report was shared.", "End the share")
	var end string
	for _, f := range doc.all("form", "") {
		if a := attrOf(f, "action"); strings.HasSuffix(a, "/"+ui.SavedRepShareEnd) {
			end = a
		}
	}
	page = savedRepPost(t, b, rec, "POST /saved-reports/{id}/shares/{share}/end", doc.form(end), end, nil, "share_ended")
	doc = get("GET /saved-reports/{id}", page, http.StatusOK, "The share was ended", "Ended")

	remove := ui.SavedRepPart(id, ui.SavedRepRemove)
	page = savedRepPost(t, b, rec, "POST /saved-reports/{id}/remove", doc.form(remove), remove, nil, "removed")
	get("GET /saved-reports/{id}", page, http.StatusOK, "The report was removed.", "Removed")
	get("GET /saved-reports", ui.SavedReportsFor(url.Values{ui.FieldSavedRepView: {ui.SavedRepViewRemoved}}), http.StatusOK, "Revenue by company")
	get("GET /saved-reports", ui.SavedReportsFor(url.Values{ui.FieldSavedRepView: {ui.SavedRepViewShared}}), http.StatusOK, "No report here yet.")
	get("GET /report-runs", ui.ReportRunsOf(id), http.StatusOK, "No run kept.")
	get("GET /report-runs/{id}", ui.ReportRunPath(uuid.NewString()), http.StatusNotFound)
}

// savedRepOption is the value of the select's first option that is not
// empty.
func savedRepOption(t *testing.T, p page, name string) string {
	t.Helper()
	for _, sel := range p.all("select", "") {
		if attrOf(sel, "name") != name {
			continue
		}
		var v string
		walk(sel, func(n *html.Node) {
			if n.Data == "option" && v == "" {
				v = attrOf(n, "value")
			}
		})
		if v != "" {
			return v
		}
	}
	t.Fatalf("no option of %s in %s", name, p.raw)
	return ""
}
