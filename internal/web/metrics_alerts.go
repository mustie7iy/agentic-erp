package web

import (
	"cmp"
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The alerts' list, an alert's page and its acknowledgement (ADR-0077
// §3, §5): an alert is listed and found only for a person who may access
// every company it is of and read its metric's data, so a figure reaches
// no one the query would refuse; the API decides it, the screen shows
// what it answers.

// The alerts' status tabs in order, open first (the list's default), and
// their labels.
var (
	metricAlertViews  = []string{"open", "acknowledged", ui.MetricAll}
	metricAlertLabels = []i18n.Key{i18n.MetricStatusOpen, i18n.MetricStatusAcknowledged, i18n.MetricTabAll}
)

// metricAlertList is the alerts by status, the latest first: one
// watcher's when the address names it.
func (s *Server) metricAlertList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	tabs, asked := metricTabs(ui.MetricAlertsFor, q, metricAlertLabels, metricAlertViews)
	l := ui.MetricAlertList{Tabs: tabs, Status: cmp.Or(asked, ui.MetricAll), Watcher: q.Get(ui.FieldMetricWatcher)}
	params := gen.ListMetricAlertsParams{PageSize: gen.NewOptInt32(metricPageSize)}
	setString(&params.Status, asked)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	status := http.StatusOK
	if params.WatcherID, ok = idParam(l.Watcher); !ok {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListMetricAlerts(r.Context(), params)
		if page, ok := res.(*gen.MetricAlertPage); ok {
			l.Rows, l.More = metricAlertRows(page.Items), nextList(ui.MetricAlertsFor, q, page.NextPageToken)
		} else {
			prob, show := s.refusal(w, r, p, "listMetricAlerts", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.MetricProblems, i18n.MetricAlertsRefused, prob, m), int(prob.Status)
		}
	}
	s.render(w, r, status, ui.MetricAlerts(s.page(i18n.MetricAlertsTitle, ui.MetricAlertsPath, p, m), l))
}

// metricAlertDocument is an alert's page.
func (s *Server) metricAlertDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showMetricAlert(w, r, p, m, id, http.StatusOK, nil)
}

// showMetricAlert reads the alert and renders its page with status: its
// acknowledgement fresh while it is open, for a person who may
// acknowledge, and the API's refusal of what was asked.
func (s *Server) showMetricAlert(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	res, err := s.API.GetMetricAlert(r.Context(), gen.GetMetricAlertParams{ID: id})
	got, ok := res.(*gen.MetricAlertHeaders)
	if !ok {
		s.metricUnread(w, r, p, m, "getMetricAlert", res, err, i18n.MetricAlertRefused, ui.MetricAlertsPath)
		return
	}
	a := got.Response
	page := ui.MetricAlertPage{ID: a.ID.String(), Watcher: a.WatcherName, Metric: a.Metric, PlanCategory: a.PlanCategory.Or(""), Grain: a.Grain,
		Status: a.Status, Condition: metricCondition(a.Condition), Year: a.FiscalYear, Period: a.FiscalPeriod.Or(0), Raised: a.RaisedAt,
		RaisedAs: a.RaisedAsName, Acked: instantOf(a.AcknowledgedAt), AckedBy: a.AcknowledgedByName.Or(""),
		Done: metricDone[r.URL.Query().Get("done")], Refusal: refused, Audit: auditLink(m, a.ID)}
	for _, f := range a.Findings {
		page.Findings = append(page.Findings, ui.MetricSeriesRow{Company: f.Company, Currency: f.Currency.Or(""), Figure: f.Figure,
			ComparedWith: f.ComparedWith, Percent: f.Percent.Or(""), Holds: true})
	}
	// A watcher is its creator's own: another person's is not found to
	// anyone else (getMetricWatcher), so only its creator is led to it
	// (the crawl's findings: a 404 for the administrator).
	if m.may(permMetricRead) && a.RaisedAs == m.ID {
		page.WatcherPath = ui.MetricWatcherPath(a.WatcherID.String())
	}
	if a.Status == "open" && m.may(permMetricAlertAck) {
		page.Ack = &ui.MetricAction{Action: ui.MetricAlertPath(page.ID) + "/" + ui.MetricAcknowledge, CSRF: p.CSRF,
			ETag: got.ETag.Or(etag.Format(a.Version)), Key: uuid.NewString()}
	}
	s.render(w, r, status, ui.MetricAlertDocument(s.page(i18n.MetricAlertOne, ui.MetricAlertsPath, p, m), page))
}

// metricAcknowledge acknowledges the alert at the version read: done,
// its page says so; refused, it is read again and drawn with the
// refusal.
func (s *Server) metricAcknowledge(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.MetricAlertPath(id.String()), i18n.MetricBackAlert)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.AcknowledgeMetricAlert(r.Context(), gen.AcknowledgeMetricAlertParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.AcknowledgeMetricAlertOKHeaders); ok {
		http.Redirect(w, r, metricDonePath(ui.MetricAlertPath(id.String()), ui.MetricAcknowledge), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "acknowledgeMetricAlert", res, err); show {
		s.showMetricAlert(w, r, p, m, id, int(prob.Status), explainIn(i18n.MetricProblems, i18n.MetricActionRefused, prob, m))
	}
}
