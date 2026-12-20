package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of analytics' forms (PO 2026-12-16, ADR-0052 As built
// 2026-12-16: the form ledger): metric watchers with their actions and
// alerts, saved reports with their runs, schedules and shares, and
// statistical key figures with their values, each form filled in as its
// page draws it, sent wrong once and then right, its result read on the
// list, on the detail page and through the API. A form that is a button
// alone has its refusal waived (formledger_test.go's waived). A watcher's
// evaluation and a report's run are answered on a page of their own,
// drawn from the API's answer (trip.answered).

// metricTrips is the stack of a tenant whose approver watches metrics:
// company 2000 has 500.00 EUR of revenue in March 2026 (a year the
// fixture always sets up), and the approver's watchers on it, each made
// through the API, by name: one evaluated, its alert raised and open, and
// one for each action besides.
type metricTrips struct {
	stack
	who      pgtest.Actor      // the approver, who reads what they made
	watchers map[string]string // by name
	alert    string
}

func newMetricTrips(t *testing.T) metricTrips {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "partner.supplier.read", "ledger.entry.post", "ledger.entry.read", "ledger.account.read", "analytics.query.run",
		"analytics.watcher.read", "analytics.watcher.write", "analytics.alert.read", "analytics.alert.acknowledge")
	f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-15", "posting_date": "2026-03-15",
		"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "500.00", "currency": "EUR"}},
		{"account_id": %q, "amount": {"amount": "-500.00", "currency": "EUR"}}]}`, f.DE, f.Account(t, "2000", "100000"), f.Account(t, "2000", "400000")), "")
	as := f.As(f.Approver)
	m := metricTrips{who: f.Approver, watchers: map[string]string{}}
	for i, name := range []string{"Raised before", "Evaluated here", "Paused here", "Snoozed here", "Removed here"} {
		w, _ := as.Must(201, "POST", "/v1/metric-watchers", fmt.Sprintf(`{"name": %q, "metric": "revenue", "company": "2000", "grain": "month",
			"condition": {"kind": "above", "value": "%d.00", "currency": "EUR"}}`, name, 100+i), "")
		m.watchers[name] = apitest.String(t, w, "id")
		if i == 0 {
			ev, _ := as.Must(200, "POST", "/v1/metric-watchers/"+m.watchers[name]+":evaluate", "", fmt.Sprintf(`"%v"`, w["version"]))
			m.alert = apitest.String(t, ev["alert"].(map[string]any), "id")
		}
	}
	m.stack = stackFor(t, f.Tenant, f.Approver)
	return m
}

// watcherState is what the API holds of a watcher: its status and the
// instant a snooze holds it until.
func (m metricTrips) watcherState(name string) func(t *testing.T) string {
	return func(t *testing.T) string {
		t.Helper()
		code, w := apiRead(t, m.stack, m.who, "/v1/metric-watchers/"+m.watchers[name])
		if code != http.StatusOK {
			return fmt.Sprintf("status=%d", code)
		}
		// The API writes the instant in its own zone: read in UTC, the day
		// the snooze holds until starts at its 00:00.
		until := "<nil>"
		if at, err := time.Parse(time.RFC3339, fmt.Sprint(w["snoozed_until"])); err == nil {
			until = at.UTC().Format(time.RFC3339)
		}
		return fmt.Sprintf("name=%v status=%v snoozed_until=%s", w["name"], w["status"], until)
	}
}

// TestRoundTripsOfMetricWatchers: a watcher set on company 2000's revenue
// above 50.00 EUR (refused first for a value that is no number), another
// evaluated, its alert raised (a button), one paused and resumed
// (buttons), one snoozed (refused first for a day that is none), one
// removed (a button), and the alert raised before acknowledged (a
// button).
func TestRoundTripsOfMetricWatchers(t *testing.T) {
	endToEnd(t)
	m := newMetricTrips(t)
	who := m.who
	v := visiting(t, m.stack)
	named := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, w := range apiItems(t, m.stack, who, "/v1/metric-watchers?status=active") {
			if w["name"] == "Revenue above 50" {
				out = append(out, fmt.Sprintf("name=%v status=%v", w["name"], w["status"]))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /metric-watchers/new", page: "/metric-watchers/new", form: "metric-form",
		wrong: map[string]string{"name": "Revenue above 50", "metric": "revenue", "company": "2000", "grain": "month", "kind": "above", "value": "fifty",
			"currency": "EUR"}, field: "value", right: map[string]string{"value": "50.00"},
		read: named, want: "name=Revenue above 50 status=active", done: "The watcher was set.",
		shown: []string{"Revenue above 50", "Above 50.00 EUR"}, list: "/metric-watchers", listed: []string{"Revenue above 50"}})

	page := func(name string) string { return "/metric-watchers/" + m.watchers[name] }
	alerts := func(t *testing.T) string {
		t.Helper()
		return apiList(t, m.stack, who, "/v1/metric-alerts?watcher_id="+m.watchers["Evaluated here"], "watcher_name", "status", "fiscal_year",
			"fiscal_period", "companies")
	}
	roundTrip(t, v, trip{route: "POST /metric-watchers/{id}/evaluate", page: page("Evaluated here"), form: "metric-evaluate", answered: true,
		read: alerts, want: "watcher_name=Evaluated here status=open fiscal_year=2026 fiscal_period=3 companies=[2000]",
		done: "The condition holds: an alert was raised for the period.", shown: []string{"500.00"},
		list: "/metric-alerts?watcher_id=" + m.watchers["Evaluated here"], listed: []string{"Evaluated here"}})

	paused := page("Paused here")
	roundTrip(t, v, trip{route: "POST /metric-watchers/{id}/pause", page: paused, form: "metric-pause",
		read: m.watcherState("Paused here"), want: "name=Paused here status=paused snoozed_until=<nil>", done: "The watcher was paused.",
		shown: []string{"Paused"}, list: "/metric-watchers?status=paused", listed: []string{"Paused here"}})
	roundTrip(t, v, trip{route: "POST /metric-watchers/{id}/resume", page: paused, form: "metric-resume",
		read: m.watcherState("Paused here"), want: "name=Paused here status=active snoozed_until=<nil>", done: "The watcher was resumed.",
		shown: []string{"Active"}, list: "/metric-watchers?status=active", listed: []string{"Paused here"}})

	until := daysFromNow(7)
	roundTrip(t, v, trip{route: "POST /metric-watchers/{id}/snooze", page: page("Snoozed here"), form: "metric-snooze",
		wrong: map[string]string{"until": "next week"}, field: "until", right: map[string]string{"until": until},
		read: m.watcherState("Snoozed here"), want: "name=Snoozed here status=active snoozed_until=" + until + "T00:00:00Z",
		done: "The watcher was snoozed.", shown: []string{"Snoozed until"}, list: "/metric-watchers?snoozed=true", listed: []string{"Snoozed here"}})

	roundTrip(t, v, trip{route: "POST /metric-watchers/{id}/remove", page: page("Removed here"), form: "metric-remove",
		read: m.watcherState("Removed here"), want: "name=Removed here status=removed snoozed_until=<nil>", done: "The watcher was removed.",
		shown: []string{"Removed"}, list: "/metric-watchers?status=removed", listed: []string{"Removed here"}})

	alert := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, m.stack, who, "/v1/metric-alerts/"+m.alert, "watcher_name", "status")
	}
	roundTrip(t, v, trip{route: "POST /metric-alerts/{id}/acknowledge", page: "/metric-alerts/" + m.alert, form: "metric-acknowledge",
		read: alert, want: "watcher_name=Raised before status=acknowledged", done: "The alert was acknowledged.",
		shown: []string{"Raised before", "Acknowledged"}, list: "/metric-alerts?status=acknowledged", listed: []string{"Raised before"}})
}

// savedRepTrips is the stack of a tenant whose approver keeps reports,
// with object storage for the runs a schedule keeps: company 2000 has
// 500.00 EUR of revenue in March 2026, and the approver's reports of the
// revenue by company, made through the API, by title: one to run,
// schedule, unschedule and share, one to remove. The requester, a person
// of the tenant, is whom a report is shared with.
type savedRepTrips struct {
	stack
	who               pgtest.Actor      // the approver, the reports' owner
	reports           map[string]string // by title
	requester, role   string
	roleName, company string
}

func newSavedRepTrips(t *testing.T) savedRepTrips {
	t.Helper()
	perms := slices.Concat([]string{"tenancy.org.read", "analytics.report.read", "analytics.report.write", "analytics.query.run", "identity.access.read",
		"partner.supplier.read"}, fixture.JournalPermissions)
	f := fixture.NewWith(t, nil, nil, perms...)
	f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-15", "posting_date": "2026-03-15",
		"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "500.00", "currency": "EUR"}},
		{"account_id": %q, "amount": {"amount": "-500.00", "currency": "EUR"}}]}`, f.DE, f.Account(t, "2000", "100000"), f.Account(t, "2000", "400000")), "")
	approver := f.As(f.Approver)
	s := savedRepTrips{who: f.Approver, reports: map[string]string{}, requester: f.Tenant.Human.ID.String()}
	for _, title := range []string{"Revenue by company", "Revenue to remove"} {
		rep, _ := approver.Must(201, "POST", "/v1/reports", fmt.Sprintf(`{"spec": {"title": %q, "question": "What is our revenue by company?",
			"tables": [{"title": %q, "query_id": "main"}]}, "queries": {"main": {"measures": ["revenue"], "by": ["company"], "order_by": "revenue",
			"desc": true, "limit": 10}}}`, title, title), "")
		s.reports[title] = apitest.String(t, rep, "id")
	}
	objects := blobstore.Dir{Root: t.TempDir()}
	s.stack = stackWith(t, f.Tenant, f.Approver, func(cfg *app.Config) { cfg.Objects = objects })
	roles := apiItems(t, s.stack, f.Approver, "/v1/roles?status=active")
	if len(roles) == 0 {
		t.Fatal("no role to share with")
	}
	s.role, s.roleName = fmt.Sprint(roles[0]["id"]), fmt.Sprint(roles[0]["name"])
	for _, c := range apiItems(t, s.stack, f.Approver, "/v1/legal-entities") {
		if c["code"] == "2000" {
			s.company = fmt.Sprint(c["code"])
		}
	}
	if s.company == "" {
		t.Fatal("no company 2000")
	}
	return s
}

// ran is what the API answers of a report's run, without keeping it: the
// report's version, the runs kept of it, and the rows of its result.
func (s savedRepTrips) ran(t *testing.T, who pgtest.Actor, id string) string {
	t.Helper()
	code, rep := apiRead(t, s.stack, who, "/v1/reports/"+id)
	if code != http.StatusOK {
		t.Fatalf("GET /v1/reports/%s: got %d %v, want 200", id, code, rep)
	}
	runs := len(apiItems(t, s.stack, who, "/v1/report-runs?report_id="+id))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/reports/"+id+":run", nil)
	req.Header.Set("If-Match", fmt.Sprintf(`"%v"`, rep["version"]))
	req.Header.Set("Idempotency-Key", uuid.NewString())
	code, res := apiDo(t, s.stack, who, req)
	if code != http.StatusOK {
		t.Fatalf("POST /v1/reports/%s:run: got %d %v, want 200", id, code, res)
	}
	var rows []string
	results, _ := res["results"].([]any) // a run without results answers none
	for _, r := range results {
		if m, ok := r.(map[string]any); ok {
			rows = append(rows, fmt.Sprint(m["rows"]))
		}
	}
	return fmt.Sprintf("version=%v runs=%d rows=%s", rep["version"], runs, strings.Join(rows, ";"))
}

// TestRoundTripsOfSavedReports: a report of the revenue by company saved
// from the explorer's query (refused first without a title), another run
// on current data (a button, answered on a page of its own), scheduled
// monthly (refused first for a day the months do not all have) and its
// schedule ended (a button), shared with a role (refused first for a
// person and a role chosen at once) and the share ended (a button), and
// the second removed (a button).
func TestRoundTripsOfSavedReports(t *testing.T) {
	endToEnd(t)
	s := newSavedRepTrips(t)
	who := s.who
	v := visiting(t, s.stack)
	titled := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, who, "/v1/reports?status=active") {
			out = append(out, fmt.Sprintf("%v %v", r["title"], r["status"]))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /saved-reports/new", page: "/saved-reports/new?metric=revenue&dimension=company", form: "savedrep-form",
		wrong: map[string]string{"title": "", "question": "Which company sells most?"}, field: "title", right: map[string]string{"title": "Revenue, ranked"},
		read: titled, want: "Revenue by company active,Revenue to remove active,Revenue, ranked active", done: "The report was saved.",
		shown: []string{"Revenue, ranked", "Which company sells most?"}, list: "/saved-reports", listed: []string{"Revenue, ranked"}})

	id := s.reports["Revenue by company"]
	report := "/saved-reports/" + id
	// A run on current data keeps nothing (runs=0 before and after): the
	// API holds no trace of the form's run, so the evidence of it is the
	// result page it answers with, the figures shown there, and the same
	// figures from a run through the API (ran), which keeps nothing either.
	roundTrip(t, v, trip{route: "POST /saved-reports/{id}/run", page: report, form: "savedrep-run", answered: true,
		read: func(t *testing.T) string { t.Helper(); return s.ran(t, who, id) },
		want: "version=1 runs=0 rows=[[map[value:2000] map[currency:EUR value:500.00]]]",
		done: "Nothing of this run is kept.", shown: []string{"Revenue by company", "500.00"}, list: "/saved-reports", listed: []string{"Revenue by company"}})

	schedule := func(t *testing.T) string {
		t.Helper()
		_, rep := apiRead(t, s.stack, who, "/v1/reports/"+id)
		sc, _ := rep["schedule"].(map[string]any) // a report without a schedule holds none
		return fmt.Sprintf("version=%v frequency=%v company=%v day_of_month=%v", rep["version"], sc["frequency"], sc["company"], sc["day_of_month"])
	}
	roundTrip(t, v, trip{route: "POST /saved-reports/{id}/schedule", page: report + "/schedule", form: "savedrep-schedule",
		wrong: map[string]string{"frequency": "monthly", "company": s.company, "day_of_month": "31"}, field: "day_of_month",
		right: map[string]string{"day_of_month": "28"},
		read:  schedule, want: "version=2 frequency=monthly company=2000 day_of_month=28", done: "The report's schedule was set.",
		shown: []string{"Monthly on day 28, dated in company 2000"}, list: "/saved-reports", listed: []string{"Monthly on day 28, dated in company 2000"}})
	roundTrip(t, v, trip{route: "POST /saved-reports/{id}/unschedule", page: report, form: "savedrep-unschedule",
		read: schedule, want: "version=3 frequency=<nil> company=<nil> day_of_month=<nil>", done: "The report's schedule was ended.",
		shown: []string{"Not scheduled"}, list: "/saved-reports", listed: []string{"Not scheduled"}})

	shares := func(t *testing.T) string {
		t.Helper()
		return apiList(t, s.stack, who, "/v1/reports/"+id+"/shares", "principal_id", "role_id", "status")
	}
	roundTrip(t, v, trip{route: "POST /saved-reports/{id}/shares/new", page: report + "/shares/new", form: "savedrep-share",
		wrong: map[string]string{"principal_id": s.requester, "role_id": s.role}, field: "role_id", right: map[string]string{"principal_id": ""},
		read: shares, want: "principal_id=<nil> role_id=" + s.role + " status=active", done: "The report was shared.",
		shown: []string{s.roleName}, list: "/saved-reports", listed: []string{"Revenue by company"}})
	roundTrip(t, v, trip{route: "POST /saved-reports/{id}/shares/{share}/end", page: report, form: "savedrep-end-0",
		read: shares, want: "principal_id=<nil> role_id=" + s.role + " status=ended", done: "The share was ended",
		shown: []string{"Ended"}, list: "/saved-reports", listed: []string{"Revenue by company"}})

	removed := s.reports["Revenue to remove"]
	status := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, who, "/v1/reports/"+removed, "title", "status")
	}
	roundTrip(t, v, trip{route: "POST /saved-reports/{id}/remove", page: "/saved-reports/" + removed, form: "savedrep-remove",
		read: status, want: "title=Revenue to remove status=removed", done: "The report was removed.",
		shown: []string{"Revenue to remove", "Removed"}, list: "/saved-reports?view=removed", listed: []string{"Revenue to remove"}})
}

// keyTrips is the stack of company 2000's cost centers
// (fixture.CostCenters) and its key figure EMPL with no value, signed in
// as the approver, a controller who keeps key figures.
type keyTrips struct {
	stack
	who          pgtest.Actor // the approver
	company, key string
}

func newKeyTrips(t *testing.T) keyTrips {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "ledger.entry.read", "ledger.account.read", "controlling.key_figure.read",
		"controlling.key_figure.write")
	f.CostCenters(t, nil)
	key, _ := f.Must(201, "POST", "/v1/statistical-key-figures", fmt.Sprintf(`{"legal_entity_id": %q, "code": "EMPL", "name": "Employees",
		"unit": "EA"}`, f.DE), "")
	return keyTrips{who: f.Approver, stack: stackFor(t, f.Tenant, f.Approver), company: f.DE.String(), key: apitest.String(t, key, "id")}
}

// TestRoundTripsOfKeyFigures: key figure FLOOR created (refused first for
// a code with a space) and EMPL's value for cost center 2000 posted in
// November of the fixture's first year (refused first for a period that
// is none).
func TestRoundTripsOfKeyFigures(t *testing.T) {
	endToEnd(t)
	k := newKeyTrips(t)
	who := k.who
	v := visiting(t, k.stack)
	keys := func(t *testing.T) string {
		t.Helper()
		return apiList(t, k.stack, who, "/v1/statistical-key-figures?legal_entity_id="+k.company, "code", "name", "unit")
	}
	roundTrip(t, v, trip{route: "POST /key-figures/new", page: "/key-figures/new?legal_entity_id=" + k.company, form: "alloc-key-form",
		wrong: map[string]string{"legal_entity_id": k.company, "code": "FLOOR SPACE", "name": "Floor space", "unit": "M2"}, field: "code",
		right: map[string]string{"code": "FLOOR"},
		read:  keys, want: "code=EMPL name=Employees unit=EA,code=FLOOR name=Floor space unit=M2", done: "The key figure was created.",
		shown: []string{"FLOOR", "Floor space"}, list: "/key-figures", listed: []string{"FLOOR", "Floor space"}})

	year := strconv.Itoa(fixture.Years()[0]) // always set up, whatever today's year
	values := func(t *testing.T) string {
		t.Helper()
		path := "/v1/statistical-key-figures/" + k.key + "/values?fiscal_year=" + year + "&fiscal_period=11"
		return apiList(t, k.stack, who, path, "cost_center_code", "value") + " " + apiFields(t, k.stack, who, path, "total")
	}
	key := "/key-figures/" + k.key
	roundTrip(t, v, trip{route: "POST /key-figures/{id}/post", page: key + "/post", form: "alloc-post-form", press: "alloc-post-send",
		wrong: map[string]string{"fiscal_year": year, "period": "17", "cost_center#1": "2000", "value#1": "2.5"}, field: "period",
		right: map[string]string{"period": "11"},
		read:  values, want: "cost_center_code=2000 value=2.5 total=2.5", done: "The values were posted.",
		shown: []string{"2000", "2.5"}, list: "/key-figures", listed: []string{"EMPL"}})
}
