package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// metricStub is a stub API holding three watchers (SPEND, active and
// snoozed; PAUSED; FAILED, whose metric left the model), an open alert of
// the first, company 3000, and a model of two metrics and a dimension.
// perms are the person's permissions, down names the one call that
// answers 503 ("" for none), answers holds the writes' answers by
// operation and bodies what each write was last sent, with its
// Idempotency-Key in keys.
type metricStub struct {
	st                      *stubbed
	perms, down             atomic.Value
	mu                      sync.Mutex
	answers                 map[string]http.HandlerFunc
	bodies, keys            map[string]string
	writes                  atomic.Int32
	active, paused, failed  gen.MetricWatcher
	alert                   gen.MetricAlert
	evaluation              gen.MetricWatcherEvaluation
	activeID, alertID, comp uuid.UUID
	me                      uuid.UUID // the signed-in person, who created the active watcher
}

// metricPerms are every permission the metric screens hide by.
var metricPerms = []string{permMetricRead, permMetricWrite, permMetricAlerts, permMetricAlertAck, permSpendAnalytics, permReadCompanies}

// metricModelJSON is a model of two metrics and a dimension.
const metricModelJSON = `{"config_version":3,"model":{"metrics":[{"name":"spend","label":"Spend"},{"name":"revenue","label":"Revenue"}],
	"dimensions":[{"name":"supplier","label":"Supplier"}]}}`

// newMetricStub is the stub behind a signed-in browser; every write
// answers as done until a test says otherwise.
func newMetricStub(t *testing.T) (*metricStub, *browser) {
	t.Helper()
	ms := &metricStub{bodies: map[string]string{}, keys: map[string]string{}, comp: uuid.New(), me: uuid.New()}
	ms.perms.Store(metricPerms)
	ms.down.Store("")
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	watcher := func(name, status string) gen.MetricWatcher {
		return gen.MetricWatcher{ID: uuid.New(), Version: 2, CreatedAt: at, CreatedBy: uuid.New(), UpdatedAt: at, Name: name, Metric: "spend",
			Filters: []gen.AnalyticsFilter{}, Grain: "month", Status: status,
			Condition: gen.MetricWatcherCondition{Kind: "above", Value: gen.NewOptString("50000.00"), Currency: gen.NewOptString("CAD")}}
	}
	ms.active, ms.paused, ms.failed = watcher("SPEND", "active"), watcher("PAUSED", "paused"), watcher("FAILED", "failed")
	ms.active.SnoozedUntil, ms.active.Company = gen.NewOptDateTime(at.AddDate(0, 1, 0)), gen.NewOptString("3000")
	ms.active.Filters = []gen.AnalyticsFilter{{Dim: "supplier", Op: "in", Values: []string{"V1"}}}
	ms.failed.FailureCode, ms.failed.FailureDetail = gen.NewOptString("analytics.watcher_metric_removed"), gen.NewOptString("gone")
	ms.activeID = ms.active.ID
	ms.alert = gen.MetricAlert{ID: uuid.New(), Version: 1, WatcherID: ms.activeID, WatcherName: "SPEND", Metric: "spend", Grain: "month",
		Condition: ms.active.Condition, FiscalYear: 2026, FiscalPeriod: gen.NewOptInt32(3), Companies: []string{"3000"}, Status: "open", RaisedAt: at,
		RaisedAs: ms.me, RaisedAsName: "Ada Approver", Findings: []gen.MetricAlertFinding{{Company: "3000", Currency: gen.NewOptString("CAD"),
			Figure: "60000.00", ComparedWith: "50000.00"}}}
	ms.alertID = ms.alert.ID
	ms.evaluation = gen.MetricWatcherEvaluation{Watcher: ms.active, FiscalYear: gen.NewOptInt32(2026), FiscalPeriod: gen.NewOptInt32(3), Raised: true,
		Alert: gen.NewOptMetricAlert(ms.alert), Series: []gen.MetricWatcherSeries{{Company: "3000", Currency: gen.NewOptString("CAD"), Figure: "60000.00",
			ComparedWith: gen.NewOptString("50000.00"), Holds: true}}}
	ms.answers = map[string]http.HandlerFunc{
		"createMetricWatcher": answer(201, mustJSON(t, &ms.active)),
		"evaluate":            answerOf(t, &ms.evaluation),
		"pause":               answerOf(t, &ms.paused),
		"snooze":              answerOf(t, &ms.active),
		"resume":              answerOf(t, &ms.active),
		"remove":              answerOf(t, &ms.active),
		"acknowledge":         answerOf(t, &ms.alert),
	}
	ms.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	for key, h := range ms.routes(t) {
		ms.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if ms.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, _ := stubStack(t, ms.st)
	return ms, b
}

// routes are the stub's answers by method and path.
func (ms *metricStub) routes(t *testing.T) map[string]http.HandlerFunc {
	t.Helper()
	write := func(op string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ms.writes.Add(1)
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
			ms.mu.Lock()
			ms.bodies[op], ms.keys[op] = string(body), r.Header.Get("Idempotency-Key")
			h := ms.answers[op]
			ms.mu.Unlock()
			h(w, r)
		}
	}
	verb := func(w http.ResponseWriter, r *http.Request) {
		_, v, _ := strings.Cut(r.URL.Path, ":")
		write(v)(w, r)
	}
	return map[string]http.HandlerFunc{
		"GET /v1/me": ms.whoami,
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(ms.comp, "3000", "Acme Canada", "CA", "CAD")+`,`+
			companyJSON(uuid.New(), "1000", "Acme US", "US", "USD")+`]}`),
		"GET /v1/analytics-model": answer(200, metricModelJSON),
		"GET /v1/metric-watchers": answerOf(t, &gen.MetricWatcherPage{Items: []gen.MetricWatcher{ms.active, ms.paused, ms.failed},
			NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/metric-watchers/": func(w http.ResponseWriter, r *http.Request) {
			for _, v := range []gen.MetricWatcher{ms.active, ms.paused, ms.failed} {
				if strings.HasSuffix(r.URL.Path, v.ID.String()) {
					answerOf(t, &v)(w, r)
					return
				}
			}
			answer(404, problemJSON(404, "request.not_found"))(w, r)
		},
		"POST /v1/metric-watchers":  write("createMetricWatcher"),
		"POST /v1/metric-watchers/": verb,
		"GET /v1/metric-alerts":     answerOf(t, &gen.MetricAlertPage{Items: []gen.MetricAlert{ms.alert}, NextPageToken: gen.NewOptString("a2")}),
		"GET /v1/metric-alerts/": func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ms.alertID.String()) {
				answerOf(t, &ms.alert)(w, r)
				return
			}
			answer(404, problemJSON(404, "request.not_found"))(w, r)
		},
		"POST /v1/metric-alerts/": verb,
	}
}

// answerWith sets the answer of a write.
func (ms *metricStub) answerWith(op string, h http.HandlerFunc) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	ms.answers[op] = h
}

// sent is what the write was last sent and its idempotency key.
func (ms *metricStub) sent(op string) (body, key string) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	return ms.bodies[op], ms.keys[op]
}

// queried is whether a call the stub answered had the query's key and
// value.
func (ms *metricStub) queried(key, value string) bool {
	ms.st.mu.Lock()
	defer ms.st.mu.Unlock()
	for _, q := range ms.st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// TestMetricWatchersStubbed: the list opens on the active watchers with a
// next page and the way to a new one; its tabs keep the filters; a snooze
// filter is sent as asked; a filter that is none is refused before the
// API is asked; a reader is offered no new watcher; the list refused is
// explained, the API down fails the page.
func TestMetricWatchersStubbed(t *testing.T) {
	ms, b := newMetricStub(t)
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the list": {"/metric-watchers?metric=spend&page=n1", http.StatusOK, []string{"SPEND", "Above 50000.00 CAD", "Every company", "Failed",
			`href="/metric-watchers?metric=spend&amp;page=n2"`, `href="/metric-watchers/new"`, `href="/metric-watchers?metric=spend&amp;status=paused"`}},
		"all":         {"/metric-watchers?status=all&snoozed=true", http.StatusOK, []string{"SPEND"}},
		"bad snooze":  {"/metric-watchers?snoozed=x", http.StatusBadRequest, []string{"filter"}},
		"long metric": {"/metric-watchers?metric=" + strings.Repeat("m", 101), http.StatusBadRequest, nil},
	})
	for key, value := range map[string]string{"page_token": "n1", "status": "active", "snoozed": "true"} {
		if !ms.queried(key, value) {
			t.Errorf("the list: got no %s=%s, want it sent", key, value)
		}
	}
	ms.perms.Store([]string{permMetricRead})
	if p := b.get("/metric-watchers").page(t); strings.Contains(p.raw, `href="/metric-watchers/new"`) {
		t.Error("a reader: got the way to a new watcher, want none")
	}
	ms.st.routes["GET /v1/metric-watchers"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/metric-watchers?snoozed=false")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The watchers cannot be shown")
	ms.st.routes["GET /v1/metric-watchers"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.get("/metric-watchers"), http.StatusServiceUnavailable)
}

// TestMetricWatcherStubbed: an active, snoozed watcher's page offers its
// evaluation, pause, snooze, resume and removal and lists its alerts; a
// paused one its evaluation, resume and removal; a failed one none, with
// why; a reader is told why there are none, and one who may not read
// alerts sees none; the alerts refused are said in their place, down fail
// the page; a watcher not found, no id, refused or down.
func TestMetricWatcherStubbed(t *testing.T) {
	ms, b := newMetricStub(t)
	active, paused, failed := "/metric-watchers/"+ms.activeID.String(), "/metric-watchers/"+ms.paused.ID.String(), "/metric-watchers/"+ms.failed.ID.String()
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"active": {active + "?done=pause", http.StatusOK, []string{"The watcher was paused.", `action="` + active + `/evaluate"`, `action="` + active + `/pause"`,
			`action="` + active + `/snooze"`, `action="` + active + `/resume"`, `action="` + active + `/remove"`, "supplier", "V1", "Fiscal year 2026, month 3",
			`href="/metric-alerts/` + ms.alertID.String() + `"`, "watcher_id=" + ms.activeID.String()}},
		"paused":    {paused, http.StatusOK, []string{`action="` + paused + `/resume"`, `action="` + paused + `/evaluate"`}},
		"failed":    {failed, http.StatusOK, []string{"no longer in the governed model", "evaluated no more"}},
		"not found": {"/metric-watchers/" + uuid.NewString(), http.StatusNotFound, nil},
		"no id":     {"/metric-watchers/x", http.StatusNotFound, nil},
	})
	if p := b.get(paused).page(t); strings.Contains(p.raw, paused+"/pause") || strings.Contains(p.raw, paused+"/snooze") {
		t.Error("paused: got a pause or a snooze, want neither")
	}
	ms.perms.Store([]string{permMetricRead})
	p := b.get(active).page(t)
	holds(t, "a reader", p.mainText(), "You may read this watcher but not evaluate or change it.")
	if strings.Contains(p.raw, "/metric-alerts/") {
		t.Error("no alerts' read: got the alerts, want none")
	}
	ms.perms.Store(metricPerms)
	ms.down.Store("GET /v1/metric-alerts")
	status(t, "alerts down", b.get(active), http.StatusServiceUnavailable)
	ms.down.Store("")
	ms.st.routes["GET /v1/metric-alerts"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get(active)
	status(t, "alerts refused", r, http.StatusOK)
	holds(t, "alerts refused", r.page(t).mainText(), "The alerts cannot be shown", "SPEND")
	ms.st.routes["GET /v1/metric-watchers/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r = b.get(active)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The watcher cannot be shown")
	ms.st.routes["GET /v1/metric-watchers/"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.get(active), http.StatusServiceUnavailable)
}

// TestMetricActsStubbed: each action is sent at the watcher read with
// the form's key; paused, snoozed (to the start of the day typed, UTC),
// resumed or removed, the page says so; evaluated, it shows the
// evaluation; a day that is none is said before the API is asked and the
// form keeps its key; the API's refusal of the day is said beside it with
// a fresh key; another refusal is drawn on the page; a form with no
// version, a watcher that is no id and the API down.
func TestMetricActsStubbed(t *testing.T) {
	ms, b := newMetricStub(t)
	active := "/metric-watchers/" + ms.activeID.String()
	for _, verb := range []string{"pause", "resume", "remove"} {
		r := costPlanPost(b, active, active+"/"+verb, nil)
		status(t, verb, r, http.StatusSeeOther)
		if r.location() != active+"?done="+verb {
			t.Errorf("%s: got %q, want the watcher saying so", verb, r.location())
		}
		if _, key := ms.sent(verb); key == "" {
			t.Errorf("%s: got no idempotency key, want the form's", verb)
		}
	}
	r := costPlanPost(b, active, active+"/evaluate", nil)
	status(t, "evaluate", r, http.StatusOK)
	holds(t, "evaluate", r.page(t).mainText(), "an alert was raised", "60,000.00", "Holds")
	r = costPlanPost(b, active, active+"/snooze", url.Values{"until": {"2027-01-05"}})
	status(t, "snooze", r, http.StatusSeeOther)
	if body, _ := ms.sent("snooze"); !strings.Contains(body, `"until":"2027-01-05T00:00:00Z"`) {
		t.Errorf("snooze: got %s, want the start of the day in UTC", body)
	}
	key := uuid.NewString()
	r = costPlanPost(b, active, active+"/snooze", url.Values{"until": {"x"}, "idempotency_key": {key}})
	status(t, "bad day", r, http.StatusUnprocessableEntity)
	if got := field(formTo(r.page(t), active+"/snooze"), "idempotency_key"); got != key {
		t.Errorf("bad day: got key %q, want the one sent, %q (nothing was sent under it)", got, key)
	}
	ms.answerWith("snooze", answer(422, problemJSON(422, "analytics.invalid_watcher")))
	r = costPlanPost(b, active, active+"/snooze", url.Values{"until": {"2020-01-01"}, "idempotency_key": {key}})
	status(t, "past day", r, http.StatusUnprocessableEntity)
	holds(t, "past day", r.page(t).mainText(), "Choose a day after today.", "a snooze must end after now")
	if got := field(formTo(r.page(t), active+"/snooze"), "idempotency_key"); got == key || got == "" {
		t.Errorf("past day: got key %q, want a fresh one", got)
	}
	ms.answerWith("resume", answer(409, problemJSON(409, "analytics.watcher_not_held")))
	r = costPlanPost(b, active, active+"/resume", nil)
	status(t, "not held", r, http.StatusConflict)
	holds(t, "not held", r.page(t).mainText(), "The action was not taken", "nothing to resume")
	ms.answerWith("pause", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", costPlanPost(b, active, active+"/pause", nil), http.StatusServiceUnavailable)
	status(t, "no version", costPlanPost(b, active, active+"/pause", url.Values{"if_match": {""}}), http.StatusBadRequest)
	status(t, "no id", b.do(http.MethodPost, "/metric-watchers/x/pause", url.Values{"csrf_token": {b.csrf()}}), http.StatusNotFound)
	token := b.csrf()
	ms.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who down", b.do(http.MethodPost, active+"/pause", url.Values{"csrf_token": {token}, "if_match": {`"2"`},
		"idempotency_key": {uuid.NewString()}}), http.StatusServiceUnavailable)
}

// metricFormValues are a new watcher's fields, typed for spend above
// 50,000.00 CAD in company 3000 by month.
func metricFormValues() url.Values {
	return url.Values{"name": {"Spend above"}, "metric": {"spend"}, "company": {"3000"}, "grain": {"month"}, "kind": {"above"}, "value": {"50000.00"},
		"currency": {"cad"}, "dimension": {"supplier"}, "values": {"V1, V2,"}, "plan_category": {""}}
}

// TestMetricNewStubbed: the form offers the model's metrics and the
// companies; it sets the watcher with exactly the condition's settings
// and the form's key, and leads to it; what is wrong is said before the
// API is asked, each condition's settings checked, and the form keeps its
// key; the API's refusal names its fields, with a fresh key; a person who
// may not set watchers is told so with 403 and no write; a model that
// cannot be read or holds no list leaves the metric typed; a form with no
// key is refused; the API down fails it.
func TestMetricNewStubbed(t *testing.T) {
	ms, b := newMetricStub(t)
	const path = "/metric-watchers/new"
	holds(t, "the form", b.get(path).page(t).mainText(), "Spend (spend)", "3000 Acme Canada", "Supplier (supplier)")
	r := costPlanPost(b, path, path, metricFormValues())
	status(t, "set", r, http.StatusSeeOther)
	if want := "/metric-watchers/" + ms.activeID.String() + "?done=created"; r.location() != want {
		t.Errorf("set: got %q, want %q", r.location(), want)
	}
	body, key := ms.sent("createMetricWatcher")
	for _, want := range []string{`"currency":"CAD"`, `"values":["V1","V2"]`, `"company":"3000"`} {
		if !strings.Contains(body, want) || key == "" {
			t.Errorf("set: got %s with key %q, want %s and a key", body, key, want)
		}
	}
	if strings.Contains(body, "percent") {
		t.Errorf("set: got %s, want no percentage for above", body)
	}
	checkMetricWrong(t, b, path)
	v := metricFormValues()
	v.Set("kind", "deviation")
	v.Set("percent", "12.5")
	v.Set("periods", "3")
	v.Set("dimension", "")
	v.Set("values", "")
	status(t, "a deviation", costPlanPost(b, path, path, v), http.StatusSeeOther)
	if body, _ = ms.sent("createMetricWatcher"); !strings.Contains(body, `"periods":3`) || !strings.Contains(body, `"filters":[]`) ||
		strings.Contains(body, `"value"`) {
		t.Errorf("a deviation: got %s, want its percentage and periods, no value and no filter", body)
	}
	ms.answerWith("createMetricWatcher", answer(422, `{"type":"about:blank","title":"x","status":422,"code":"analytics.invalid_watcher",
		"errors":[{"field":"condition.currency","code":"invalid","message":"x"},{"field":"filters[0].dim","code":"x","message":"x"},{"field":"other","code":"x","message":"x"}]}`))
	key = uuid.NewString()
	v = metricFormValues()
	v.Set("idempotency_key", key)
	r = costPlanPost(b, path, path, v)
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The watcher was not set", "a currency is for a money metric only")
	if got := field(formTo(r.page(t), path), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: got key %q, want a fresh one (the API keeps its refusal under %q)", got, key)
	}
	ms.answerWith("createMetricWatcher", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", costPlanPost(b, path, path, metricFormValues()), http.StatusServiceUnavailable)
	status(t, "no key", costPlanPost(b, path, path, url.Values{"idempotency_key": {""}}), http.StatusBadRequest)
	ms.st.routes["GET /v1/analytics-model"] = answer(200, `{"config_version":3,"model":{}}`)
	if p := b.get(path).page(t); !strings.Contains(p.raw, `id="metric-metric" name="metric" translate="no" type="text"`) {
		t.Errorf("no list: got %s, want the metric typed", p.mainText())
	}
	ms.st.routes["GET /v1/analytics-model"] = answer(403, problemJSON(403, "identity.permission_missing"))
	holds(t, "no model", b.get(path).page(t).mainText(), "New watcher")
	token := b.csrf()
	ms.perms.Store([]string{permMetricRead})
	writes := ms.writes.Load()
	r = b.get(path)
	status(t, "barred", r, http.StatusForbidden)
	holds(t, "barred", r.page(t).mainText(), "You may not set watchers")
	status(t, "barred post", b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}), http.StatusForbidden)
	if ms.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}

// checkMetricWrong sends forms the workspace refuses before the API is
// asked: each says what is wrong and keeps the form's key.
func checkMetricWrong(t *testing.T, b *browser, path string) {
	t.Helper()
	for name, tc := range map[string]struct {
		set   url.Values
		wants []string
	}{
		"empty":     {url.Values{"name": {""}, "metric": {""}, "grain": {"week"}, "kind": {"x"}}, []string{"Type a name", "Choose the metric", "by month or by year", "Choose a condition."}},
		"below":     {url.Values{"kind": {"below"}, "value": {"x"}, "currency": {"EURO"}, "plan_category": {"plan!"}}, []string{"Type the value as a number", "three letters", "plan category's code"}},
		"change":    {url.Values{"kind": {"change"}, "percent": {"1234567"}}, []string{"Type a percentage"}},
		"deviation": {url.Values{"kind": {"deviation"}, "percent": {"25"}, "periods": {"13"}}, []string{"from 1 to 12"}},
		"no values": {url.Values{"values": {" , "}}, []string{"Type the values of the dimension."}},
		"no dim":    {url.Values{"dimension": {""}}, []string{"Choose the dimension"}},
	} {
		t.Run(name, func(t *testing.T) {
			v, key := metricFormValues(), uuid.NewString()
			for k, x := range tc.set {
				v[k] = x
			}
			v.Set("idempotency_key", key)
			r := costPlanPost(b, path, path, v)
			status(t, name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.wants...)
			if got := field(formTo(p, path), "idempotency_key"); got != key {
				t.Errorf("got key %q, want the one sent, %q (nothing was sent under it)", got, key)
			}
		})
	}
}

// whoami answers getCurrentPrincipal as the stub's person, with the
// permissions the test holds now.
func (ms *metricStub) whoami(w http.ResponseWriter, r *http.Request) {
	var p map[string]any
	if err := json.Unmarshal([]byte(meJSON(ms.perms.Load().([]string)...)), &p); err != nil {
		answer(500, problemJSON(500, "platform.internal"))(w, r)
		return
	}
	p["id"] = ms.me.String()
	b, err := json.Marshal(p)
	if err != nil {
		answer(500, problemJSON(500, "platform.internal"))(w, r)
		return
	}
	answer(200, string(b))(w, r)
}

// TestMetricAlertsStubbed: the alerts' list opens on the open ones with
// a next page; one watcher's, and every status; a watcher that is no id
// is refused before the API is asked; the list refused is explained, the
// API down fails it. An alert's page leads to its watcher (its creator's
// alone: another person's watcher is not found to them) and offers its
// acknowledgement, sent at the version read with the form's key; refused,
// the page is drawn again with the refusal; a person who may not
// acknowledge, or read watchers, is offered neither; not found, no id,
// no version, refused and down.
func TestMetricAlertsStubbed(t *testing.T) {
	ms, b := newMetricStub(t)
	alert := "/metric-alerts/" + ms.alertID.String()
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the list":  {"/metric-alerts", http.StatusOK, []string{"SPEND", "Fiscal year 2026, month 3", `href="` + alert + `"`, "page=a2"}},
		"of one":    {"/metric-alerts?status=all&watcher_id=" + ms.activeID.String(), http.StatusOK, []string{"SPEND"}},
		"bad id":    {"/metric-alerts?watcher_id=x", http.StatusBadRequest, nil},
		"the alert": {alert + "?done=acknowledge", http.StatusOK, []string{"The alert was acknowledged.", "60,000.00", "Ada Approver", `href="/metric-watchers/` + ms.activeID.String() + `"`, `action="` + alert + `/acknowledge"`}},
		"not found": {"/metric-alerts/" + uuid.NewString(), http.StatusNotFound, nil},
		"no id":     {"/metric-alerts/x", http.StatusNotFound, nil},
	})
	if !ms.queried("status", "open") || !ms.queried("watcher_id", ms.activeID.String()) {
		t.Error("the list: got no open status or watcher sent, want both")
	}
	r := costPlanPost(b, alert, alert+"/acknowledge", nil)
	status(t, "acknowledged", r, http.StatusSeeOther)
	if _, key := ms.sent("acknowledge"); r.location() != alert+"?done=acknowledge" || key == "" {
		t.Errorf("acknowledged: got %q with key %q, want the alert saying so and a key", r.location(), key)
	}
	ms.answerWith("acknowledge", answer(409, problemJSON(409, "analytics.alert_acknowledged")))
	r = costPlanPost(b, alert, alert+"/acknowledge", nil)
	status(t, "twice", r, http.StatusConflict)
	holds(t, "twice", r.page(t).mainText(), "acknowledged already")
	ms.answerWith("acknowledge", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "ack down", costPlanPost(b, alert, alert+"/acknowledge", nil), http.StatusServiceUnavailable)
	status(t, "no version", costPlanPost(b, alert, alert+"/acknowledge", url.Values{"if_match": {""}}), http.StatusBadRequest)
	status(t, "no id post", b.do(http.MethodPost, "/metric-alerts/x/acknowledge", url.Values{"csrf_token": {b.csrf()}}), http.StatusNotFound)
	token := b.csrf()
	ms.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who down", b.do(http.MethodPost, alert+"/acknowledge", url.Values{"csrf_token": {token}, "if_match": {`"1"`},
		"idempotency_key": {uuid.NewString()}}), http.StatusServiceUnavailable)
	ms.st.routes["GET /v1/me"] = ms.whoami
	ms.perms.Store([]string{permMetricAlerts})
	if p := b.get(alert).page(t); strings.Contains(p.raw, "/acknowledge") || strings.Contains(p.raw, "/metric-watchers/") {
		t.Error("a reader: got the acknowledgement or the watcher's link, want neither")
	}
	// Another person's watcher is not found to the reader (the crawl's
	// 404), so an alert it raised does not lead to it.
	ms.perms.Store(metricPerms)
	ms.alert.RaisedAs = uuid.New()
	if p := b.get(alert).page(t); strings.Contains(p.raw, "/metric-watchers/") {
		t.Error("another person's alert: got the watcher's link, want none")
	}
	ms.alert.RaisedAs = ms.me
	ms.st.routes["GET /v1/metric-alerts"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r = b.get("/metric-alerts")
	status(t, "list refused", r, http.StatusForbidden)
	holds(t, "list refused", r.page(t).mainText(), "The alerts cannot be shown")
	ms.st.routes["GET /v1/metric-alerts"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "list down", b.get("/metric-alerts"), http.StatusServiceUnavailable)
	ms.st.routes["GET /v1/metric-alerts/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	status(t, "refused", b.get(alert), http.StatusForbidden)
}

// TestMetricWhoDownStubbed: each page fails when the person cannot be
// read.
func TestMetricWhoDownStubbed(t *testing.T) {
	ms, b := newMetricStub(t)
	ms.down.Store("GET /v1/me")
	for _, path := range []string{"/metric-watchers", "/metric-watchers/" + ms.activeID.String(), "/metric-alerts",
		"/metric-alerts/" + ms.alertID.String(), "/metric-watchers/new"} {
		status(t, path, b.get(path), http.StatusServiceUnavailable)
	}
}
