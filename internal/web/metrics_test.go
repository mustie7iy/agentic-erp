package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// metricStack is the workspace in front of a configured tenant whose
// approver watches metrics and reads the ledger: company 2000 has 500.00
// EUR of revenue posted on 15 March 2026.
func metricStack(t *testing.T) *stack {
	t.Helper()
	perms := []string{"ledger.entry.post", "ledger.entry.read", "ledger.account.read", permMetricRead, permMetricWrite, permMetricAlerts, permMetricAlertAck,
		permSpendAnalytics}
	return newStack(t, stackOptions{permissions: perms, seed: func(f fixture.Env) {
		f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-15", "posting_date": "2026-03-15",
			"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "500.00", "currency": "EUR"}},
			{"account_id": %q, "amount": {"amount": "-500.00", "currency": "EUR"}}]}`, f.DE, f.Account(t, "2000", "100000"),
			f.Account(t, "2000", "400000")), "")
	}})
}

// TestMetricWatchers: against the real API, a watcher on company 2000's
// revenue above 100.00 EUR by month is set through the form, and the same
// form sent again sets no second one (the API replays it); evaluated, it
// raises an alert for March 2026 with the figure as the API wrote it, and
// evaluated again raises none; the alert is listed, shown and
// acknowledged, once though the form is sent twice; the watcher is
// paused, resumed, snoozed and removed, after which it has no action.
// Each route calls only what its inventory lists.
func TestMetricWatchers(t *testing.T) {
	t.Parallel()
	s := metricStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, route, r, http.StatusOK)
		inventoried(t, route, rec.take())
		p := r.page(t)
		holds(t, route, p.mainText(), wants...)
		return p
	}
	post := func(route, path string, v url.Values, want int) response {
		t.Helper()
		r := b.do(http.MethodPost, path, v)
		status(t, route, r, want)
		inventoried(t, route, rec.take())
		return r
	}
	const newPath = "/metric-watchers/new"
	form := get("GET /metric-watchers/new", newPath, "Revenue (revenue)", "2000")
	if len(form.raw) >= 100<<10 {
		t.Errorf("the form with every metric and dimension: got %d bytes, want under 100 KB", len(form.raw))
	}
	v := formValues(formTo(form, newPath))
	// The harness reads an unchosen select as its last option; a browser
	// sends the first, the dimension's "no filter".
	for k, x := range map[string]string{"name": "Revenue above 100", "metric": "revenue", "company": "2000", "value": "100.00", "currency": "eur",
		"dimension": ""} {
		v.Set(k, x)
	}
	r := post("POST /metric-watchers/new", newPath, v, http.StatusSeeOther)
	watcher := strings.TrimSuffix(r.location(), "?done=created")
	if again := post("POST /metric-watchers/new", newPath, v, http.StatusSeeOther); again.location() != r.location() {
		t.Errorf("resubmit: got %q, want the watcher set the first time, %q", again.location(), r.location())
	}
	if n := strings.Count(get("GET /metric-watchers", "/metric-watchers", "Revenue above 100").raw, `href="`+watcher+`"`); n != 1 {
		t.Errorf("resubmit: got %d watchers, want one", n)
	}
	p := get("GET /metric-watchers/{id}", r.location(), "The watcher was set", "Above 100.00 EUR", "2000")
	first := post("POST /metric-watchers/{id}/evaluate", watcher+"/evaluate", formValues(formTo(p, watcher+"/evaluate")), http.StatusOK)
	holds(t, "evaluated", first.page(t).mainText(), "an alert was raised", "Fiscal year 2026, month 3", "500.00", "100.00", "Holds")
	again := post("POST /metric-watchers/{id}/evaluate", watcher+"/evaluate", formValues(formTo(first.page(t), watcher+"/evaluate")), http.StatusOK)
	holds(t, "evaluated again", again.page(t).mainText(), "raised before", "500.00")
	checkMetricAlert(t, b, rec, watcher)
	for _, verb := range []string{"pause", "resume"} {
		post("POST /metric-watchers/{id}/"+verb, watcher+"/"+verb, formValues(formTo(metricNow(t, b, rec, watcher), watcher+"/"+verb)), http.StatusSeeOther)
	}
	v = formValues(formTo(metricNow(t, b, rec, watcher), watcher+"/snooze"))
	v.Set("until", time.Now().AddDate(0, 1, 0).Format(time.DateOnly))
	r = post("POST /metric-watchers/{id}/snooze", watcher+"/snooze", v, http.StatusSeeOther)
	holds(t, "snoozed", b.get(r.location()).page(t).mainText(), "The watcher was snoozed.", "Snoozed until")
	rec.take()
	r = post("POST /metric-watchers/{id}/remove", watcher+"/remove", formValues(formTo(metricNow(t, b, rec, watcher), watcher+"/remove")), http.StatusSeeOther)
	p = get("GET /metric-watchers/{id}", r.location(), "The watcher was removed.", "Removed", "evaluated no more")
	if strings.Contains(p.raw, watcher+"/evaluate") {
		t.Error("removed: got its evaluation, want no action")
	}
}

// metricNow is the watcher's page as it is now, its calls left out of
// the next route's.
func metricNow(t *testing.T, b *browser, rec *recorded, path string) page {
	t.Helper()
	p := b.get(path).page(t)
	rec.take()
	return p
}

// checkMetricAlert finds the watcher's open alert in the list, opens it,
// and acknowledges it, sending the form twice.
func checkMetricAlert(t *testing.T, b *browser, rec *recorded, watcher string) {
	t.Helper()
	rec.take()
	r := b.get("/metric-alerts")
	status(t, "the alerts", r, http.StatusOK)
	inventoried(t, "GET /metric-alerts", rec.take())
	list := r.page(t)
	holds(t, "the alerts", list.mainText(), "Revenue above 100", "Fiscal year 2026, month 3", "Open")
	at := strings.Index(list.raw, `href="/metric-alerts/`)
	if at < 0 {
		t.Fatalf("the alerts: got none linked in %s", list.mainText())
	}
	alert := strings.SplitN(list.raw[at+len(`href="`):], `"`, 2)[0]
	r = b.get(alert)
	status(t, "the alert", r, http.StatusOK)
	inventoried(t, "GET /metric-alerts/{id}", rec.take())
	p := r.page(t)
	holds(t, "the alert", p.mainText(), "500.00", "100.00", "Open")
	if !strings.Contains(p.raw, `href="`+watcher+`"`) {
		t.Errorf("the alert: got no way to its watcher %s", watcher)
	}
	v := formValues(formTo(p, alert+"/acknowledge"))
	for _, what := range []string{"acknowledged", "sent again"} {
		r = b.do(http.MethodPost, alert+"/acknowledge", v)
		status(t, what, r, http.StatusSeeOther)
		inventoried(t, "POST /metric-alerts/{id}/acknowledge", rec.take())
	}
	holds(t, "acknowledged", b.get(r.location()).page(t).mainText(), "The alert was acknowledged.", "Acknowledged by")
	rec.take()
}
