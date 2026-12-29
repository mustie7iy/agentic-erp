package web

import (
	"cmp"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The watchers' list and a watcher's page (ADR-0077 §1, As built T96c).
// The page reads the watcher and the first page of its alerts: with
// getCurrentPrincipal three calls. Its actions are real forms with the
// watcher's ETag as If-Match and their own idempotency keys, so a double
// click or a resubmit replays the first answer.

// metricMaxMetric is the API's longest metric name.
const metricMaxMetric = 100

// The watchers' status tabs in order, active first (the list's default),
// and their labels.
var (
	metricWatcherViews  = []string{"active", "paused", "failed", "removed", ui.MetricAll}
	metricWatcherLabels = []i18n.Key{i18n.MetricStatusActive, i18n.MetricStatusPaused, i18n.MetricStatusFailed, i18n.MetricStatusRemoved,
		i18n.MetricTabAll}
)

// metricWatcherList is the person's watchers by status, by name: one
// metric's, and those a snooze holds or none does, when the address asks.
func (s *Server) metricWatcherList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.MetricWatcherList{Metric: strings.TrimSpace(q.Get(ui.FieldMetricMetric)), Snoozed: q.Get(ui.FieldMetricSnoozed),
		Metrics: listedOrTyped(s.lookupList(r.Context(), m, ui.LookupMetric, uuid.Nil))}
	tabs, asked := metricTabs(ui.MetricWatchersFor, q, metricWatcherLabels, metricWatcherViews)
	l.Tabs, l.Status = tabs, cmp.Or(asked, ui.MetricAll)
	if m.may(permMetricWrite) {
		l.New = ui.NewMetricWatcherPath
	}
	params := gen.ListMetricWatchersParams{PageSize: gen.NewOptInt32(metricPageSize), OrderBy: gen.NewOptString("name")}
	setString(&params.Status, asked)
	setString(&params.Metric, l.Metric)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	switch l.Snoozed {
	case "true", "false":
		params.Snoozed = gen.NewOptBool(l.Snoozed == "true")
	case "":
	default:
		l.Invalid = true
	}
	status := http.StatusOK
	if l.Invalid = l.Invalid || utf8.RuneCountInString(l.Metric) > metricMaxMetric; l.Invalid {
		status = http.StatusBadRequest
	} else {
		res, err := s.API.ListMetricWatchers(r.Context(), params)
		if page, ok := res.(*gen.MetricWatcherPage); ok {
			l.Rows, l.More = metricWatcherRows(page.Items), nextList(ui.MetricWatchersFor, q, page.NextPageToken)
		} else {
			prob, show := s.refusal(w, r, p, "listMetricWatchers", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.MetricProblems, i18n.MetricRefused, prob, m), int(prob.Status)
		}
	}
	s.render(w, r, status, ui.MetricWatchers(s.page(i18n.MetricTitle, ui.MetricWatchersPath, p, m), l))
}

// metricWatcherRows are a page of watchers as the list shows them.
func metricWatcherRows(items []gen.MetricWatcher) []ui.MetricWatcherRow {
	out := make([]ui.MetricWatcherRow, 0, len(items))
	for _, w := range items {
		out = append(out, ui.MetricWatcherRow{Path: ui.MetricWatcherPath(w.ID.String()), Name: w.Name, Metric: w.Metric, Company: w.Company.Or(""),
			Grain: w.Grain, Status: w.Status, Condition: metricCondition(w.Condition), Snoozed: instantOf(w.SnoozedUntil)})
	}
	return out
}

// metricWatcherDocument is a watcher's page.
func (s *Server) metricWatcherDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showMetricWatcher(w, r, p, m, id, http.StatusOK, metricShown{})
}

// metricShown is what a watcher's page shows besides the watcher: the
// API's refusal of what was asked, the evaluation just made, and the
// snooze's day typed with what is wrong with it and the key its form
// keeps (nothing was sent under it).
type metricShown struct {
	refused    *ui.Refusal
	evaluation *ui.MetricEvaluation
	until, key string
	untilError i18n.Key
}

// showMetricWatcher reads the watcher and renders its page with status:
// its actions fresh (its current ETag, new idempotency keys) and the
// first page of its alerts.
func (s *Server) showMetricWatcher(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, shown metricShown) {
	res, err := s.API.GetMetricWatcher(r.Context(), gen.GetMetricWatcherParams{ID: id})
	got, ok := res.(*gen.GetMetricWatcherOKHeaders)
	if !ok {
		s.metricUnread(w, r, p, m, "getMetricWatcher", res, err, i18n.MetricOneRefused, ui.MetricWatchersPath)
		return
	}
	v := got.Response
	page := ui.MetricWatcherPage{ID: v.ID.String(), Name: v.Name, Metric: v.Metric, Company: v.Company.Or(""), PlanCategory: v.PlanCategory.Or(""),
		Grain: v.Grain, Status: v.Status, Condition: metricCondition(v.Condition), Filters: metricFilters(v.Filters),
		Snoozed: instantOf(v.SnoozedUntil), FailureCode: v.FailureCode.Or(""), Failure: v.FailureDetail.Or(""), Created: v.CreatedAt,
		Updated: v.UpdatedAt, Done: metricDone[r.URL.Query().Get("done")], Refusal: shown.refused, Evaluation: shown.evaluation,
		Audit: auditLink(m, v.ID)}
	metricForms(&page, v, p, m, got.ETag.Or(etag.Format(v.Version)), shown)
	if !s.metricWatcherAlerts(w, r, p, m, v.ID, &page) {
		return
	}
	s.render(w, r, status, ui.MetricWatcherDocument(s.page(i18n.MetricOne, ui.MetricWatchersPath, p, m), page))
}

// metricUnread answers a watcher or an alert the API did not give: not
// found, or its refusal on a page of its own leading back to its list
// (the API down is already answered).
func (s *Server) metricUnread(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error, title i18n.Key,
	back string) {
	prob, show := s.refusal(w, r, p, op, res, err)
	if !show {
		return
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	why := explainIn(i18n.MetricProblems, title, prob, m)
	s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(title, back, p, m), title, back, i18n.MetricBack, *why))
}

// metricFilters are a watcher's filters as the page shows them.
func metricFilters(in []gen.AnalyticsFilter) []ui.MetricFilter {
	out := make([]ui.MetricFilter, 0, len(in))
	for _, f := range in {
		out = append(out, ui.MetricFilter{Dim: f.Dim, Op: f.Op, Values: f.Values})
	}
	return out
}

// metricForms are the watcher's actions as its status allows them, for
// a person who may change watchers: an active one is evaluated, paused,
// snoozed or removed, and resumed while a snooze holds it; a paused one
// evaluated, resumed or removed; one removed or failed has none, nor
// does a status the API adds later.
func metricForms(page *ui.MetricWatcherPage, v gen.MetricWatcher, p *person, m me, tag string, shown metricShown) {
	if !m.may(permMetricWrite) {
		page.Why = i18n.MetricNotYours
		return
	}
	form := func(verb string) *ui.MetricAction {
		return &ui.MetricAction{Action: ui.MetricWatcherPath(v.ID.String()) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	switch v.Status {
	case "active":
		page.Evaluate, page.Pause, page.Snooze, page.Remove = form(ui.MetricEvaluate), form(ui.MetricPause), form(ui.MetricSnooze),
			form(ui.MetricRemove)
		page.Snooze.Until, page.Snooze.UntilError, page.Snooze.Key = shown.until, shown.untilError, keptOrNew(shown.key)
		if v.SnoozedUntil.Set {
			page.Resume = form(ui.MetricResume)
		}
	case "paused":
		page.Evaluate, page.Resume, page.Remove = form(ui.MetricEvaluate), form(ui.MetricResume), form(ui.MetricRemove)
	default:
		page.Why = i18n.MetricInactive
	}
}

// metricWatcherAlerts reads the first page of the watcher's alerts, the
// latest first, for a person who may read alerts. ok is false when the
// answer is already written; a refusal is shown in their place.
func (s *Server) metricWatcherAlerts(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, page *ui.MetricWatcherPage) bool {
	if !m.may(permMetricAlerts) {
		page.NoAlerts = true
		return true
	}
	page.AlertsAll = ui.MetricAlertsFor(url.Values{ui.FieldMetricWatcher: {id.String()}, ui.FieldStatus: {ui.MetricAll}})
	res, err := s.API.ListMetricAlerts(r.Context(), gen.ListMetricAlertsParams{WatcherID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(metricPageSize)})
	got, ok := res.(*gen.MetricAlertPage)
	if !ok {
		page.AlertsRefusal, ok = s.inPlace(w, r, p, m, i18n.MetricProblems, "listMetricAlerts", res, err, i18n.MetricAlertsRefused, "alerts-refusal")
		return ok
	}
	page.Alerts = metricAlertRows(got.Items)
	return true
}
