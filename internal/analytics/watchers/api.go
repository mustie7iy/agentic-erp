package watchers

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

func filtersFromAPI(in []gen.AnalyticsFilter) []analytics.Filter {
	out := make([]analytics.Filter, len(in))
	for i, f := range in {
		out[i] = analytics.Filter{Dim: f.Dim, Op: f.Op, Values: f.Values}
	}
	return out
}

func filtersToAPI(in []analytics.Filter) []gen.AnalyticsFilter {
	out := make([]gen.AnalyticsFilter, len(in))
	for i, f := range in {
		out[i] = gen.AnalyticsFilter{Dim: f.Dim, Op: f.Op, Values: append([]string{}, f.Values...)}
	}
	return out
}

func conditionFromAPI(c gen.MetricWatcherCondition) Condition {
	return Condition{Kind: c.Kind, Value: c.Value.Value, Currency: c.Currency.Value, Percent: c.Percent.Value, Periods: c.Periods.Value}
}

func conditionToAPI(c Condition) gen.MetricWatcherCondition {
	out := gen.MetricWatcherCondition{Kind: c.Kind, Value: apitypes.OptText(c.Value), Currency: apitypes.OptText(c.Currency),
		Percent: apitypes.OptText(c.Percent)}
	if c.Periods != 0 {
		out.Periods = gen.NewOptInt32(c.Periods)
	}
	return out
}

// toAPI is a watcher as the API gives it at now: its snooze shown while
// it holds the watcher.
func toAPI(w Watcher, now time.Time) gen.MetricWatcher {
	return gen.MetricWatcher{SnoozedUntil: apitypes.OptDateTime(w.snoozedAt(now)), ID: w.ID, Version: w.Version, CreatedAt: w.CreatedAt, CreatedBy: w.CreatedBy, UpdatedAt: w.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(w.UpdatedBy), Name: w.Name, Metric: w.Metric, Filters: filtersToAPI(w.Filters),
		Company: apitypes.OptText(w.Company), PlanCategory: apitypes.OptText(w.PlanCategory), Grain: w.Grain, Condition: conditionToAPI(w.Condition), Status: w.Status,
		FailureCode: apitypes.OptText(w.FailureCode), FailureDetail: apitypes.OptText(w.FailureDetail)}
}

// alertToAPI is an alert as the API gives it, with the names of its
// creator and acknowledger.
func alertToAPI(a Alert, names map[uuid.UUID]string) gen.MetricAlert {
	findings := make([]gen.MetricAlertFinding, len(a.Findings))
	for i, f := range a.Findings {
		findings[i] = gen.MetricAlertFinding{Company: f.Company, Currency: apitypes.OptText(f.Currency), Figure: f.Figure,
			ComparedWith: f.ComparedWith, Percent: apitypes.OptText(f.Percent)}
	}
	out := gen.MetricAlert{ID: a.ID, Version: a.Version, WatcherID: a.WatcherID, WatcherName: a.WatcherName, Metric: a.Metric,
		PlanCategory: apitypes.OptText(a.PlanCategory), Grain: a.Grain,
		Condition: conditionToAPI(a.Condition), FiscalYear: a.FiscalYear, FiscalPeriod: apitypes.OptInt32(a.FiscalPeriod),
		Companies: a.Companies, Findings: findings, Status: a.Status, RaisedAt: a.RaisedAt, RaisedAs: a.RaisedAs, RaisedAsName: names[a.RaisedAs],
		AcknowledgedAt: apitypes.OptDateTime(a.AcknowledgedAt), AcknowledgedBy: apitypes.OptUUID(a.AcknowledgedBy)}
	if a.AcknowledgedBy != nil {
		out.AcknowledgedByName = gen.NewOptString(names[*a.AcknowledgedBy])
	}
	return out
}

// evaluationToAPI is an evaluation as the API gives it.
func evaluationToAPI(ev Evaluation, names map[uuid.UUID]string) gen.MetricWatcherEvaluation {
	out := gen.MetricWatcherEvaluation{Watcher: toAPI(ev.Watcher, ev.Now), Series: make([]gen.MetricWatcherSeries, len(ev.Series)), Raised: ev.Raised,
		Held: ev.Held}
	if at := ev.At; at != nil {
		out.FiscalYear = gen.NewOptInt32(int32(at.year)) //nolint:gosec // a fiscal year of four digits (metric_alert_fiscal_year_check)
		if at.month != 0 {
			out.FiscalPeriod = gen.NewOptInt32(int32(at.month)) //nolint:gosec // a fiscal month, 1 to 12
		}
	}
	for i, j := range ev.Series {
		out.Series[i] = gen.MetricWatcherSeries{Company: j.Company, Currency: apitypes.OptText(j.Currency), Figure: j.Figure.String(),
			ComparedWith: apitypes.OptText(j.ComparedWith), Percent: apitypes.OptText(j.Percent), Holds: j.Holds}
	}
	if ev.Alert != nil {
		out.Alert = gen.NewOptMetricAlert(alertToAPI(*ev.Alert, names))
	}
	return out
}

func tagOf(w Watcher) gen.OptString { return gen.NewOptString(etag.Format(w.Version)) }

// CreateMetricWatcher implements POST /v1/metric-watchers.
func (e *Endpoints) CreateMetricWatcher(ctx context.Context, req *gen.MetricWatcherCreate, _ gen.CreateMetricWatcherParams) (gen.CreateMetricWatcherRes, error) {
	w, err := e.Set(ctx, NewWatcher{Name: req.Name, Metric: req.Metric, Filters: filtersFromAPI(req.Filters), Company: req.Company.Value,
		PlanCategory: req.PlanCategory.Value, Grain: req.Grain, Condition: conditionFromAPI(req.Condition)})
	if err != nil {
		return nil, err
	}
	return &gen.MetricWatcherHeaders{ETag: tagOf(w), Location: gen.NewOptString("/v1/metric-watchers/" + w.ID.String()), Response: toAPI(w, clock.Now(e.Now))}, nil
}

// GetMetricWatcher implements GET /v1/metric-watchers/{id}.
func (e *Endpoints) GetMetricWatcher(ctx context.Context, params gen.GetMetricWatcherParams) (gen.GetMetricWatcherRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	w, err := watcher(ctx, tx, p.ID, params.ID, false)
	if err != nil {
		return nil, err
	}
	return &gen.GetMetricWatcherOKHeaders{ETag: tagOf(w), Response: toAPI(w, clock.Now(e.Now))}, nil
}

// changed answers a watcher after a change with its ETag: removed,
// paused, snoozed or resumed. The four operations declare the same 200
// (a MetricWatcher with ETag and Idempotent-Replayed), for which ogen
// generates one header type named after the first of them
// alphabetically, pauseMetricWatcher: remove returns the Pause-named
// type too, and gets its own only if its 200 comes to differ.
func (e *Endpoints) changed(w Watcher, err error) (*gen.PauseMetricWatcherOKHeaders, error) {
	if err != nil {
		return nil, err
	}
	return &gen.PauseMetricWatcherOKHeaders{ETag: tagOf(w), Response: toAPI(w, clock.Now(e.Now))}, nil
}

// RemoveMetricWatcher implements POST /v1/metric-watchers/{id}:remove.
func (e *Endpoints) RemoveMetricWatcher(ctx context.Context, params gen.RemoveMetricWatcherParams) (gen.RemoveMetricWatcherRes, error) {
	return e.changed(Remove(ctx, params.ID, etag.IfMatch(params.IfMatch)))
}

// PauseMetricWatcher implements POST /v1/metric-watchers/{id}:pause.
func (e *Endpoints) PauseMetricWatcher(ctx context.Context, params gen.PauseMetricWatcherParams) (gen.PauseMetricWatcherRes, error) {
	return e.changed(e.Pause(ctx, params.ID, etag.IfMatch(params.IfMatch)))
}

// SnoozeMetricWatcher implements POST /v1/metric-watchers/{id}:snooze.
func (e *Endpoints) SnoozeMetricWatcher(ctx context.Context, req *gen.MetricWatcherSnooze, params gen.SnoozeMetricWatcherParams) (gen.SnoozeMetricWatcherRes, error) {
	return e.changed(e.Snooze(ctx, params.ID, req.Until, etag.IfMatch(params.IfMatch)))
}

// ResumeMetricWatcher implements POST /v1/metric-watchers/{id}:resume.
func (e *Endpoints) ResumeMetricWatcher(ctx context.Context, params gen.ResumeMetricWatcherParams) (gen.ResumeMetricWatcherRes, error) {
	return e.changed(e.Resume(ctx, params.ID, etag.IfMatch(params.IfMatch)))
}

// EvaluateMetricWatcher implements POST /v1/metric-watchers/{id}:evaluate.
func (e *Endpoints) EvaluateMetricWatcher(ctx context.Context, params gen.EvaluateMetricWatcherParams) (gen.EvaluateMetricWatcherRes, error) {
	ev, err := e.Evaluate(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	var alerts []Alert
	if ev.Alert != nil {
		alerts = append(alerts, *ev.Alert)
	}
	names, err := e.names(ctx, alerts)
	if err != nil {
		return nil, err
	}
	return &gen.MetricWatcherEvaluationHeaders{ETag: tagOf(ev.Watcher), Response: evaluationToAPI(ev, names)}, nil
}

var watcherSort = pagination.Sort{Default: "name", Fields: []pagination.Field{{Name: "name", Column: "name", Type: "text"}}}

// ListMetricWatchers implements GET /v1/metric-watchers: the caller's
// watchers by name, filtered by status, metric and whether a snooze holds
// them now.
func (e *Endpoints) ListMetricWatchers(ctx context.Context, params gen.ListMetricWatchersParams) (gen.ListMetricWatchersRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	status, metric, snoozed := apitypes.Ptr[string](params.Status), apitypes.Ptr[string](params.Metric), apitypes.Ptr[bool](params.Snoozed)
	ks, err := e.Pages.Keyset(watcherSort, fmt.Sprintf("listMetricWatchers|%s|%q|%t|%t", params.Status.Value, params.Metric.Value,
		params.Snoozed.Set, params.Snoozed.Value),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("analytics: page of metric watchers: %w", err)
	}
	now := clock.Now(e.Now)
	q, args := ks.SQL(watcherSelect+` WHERE created_by = $1 AND ($2::text IS NULL OR status = $2) AND ($3::text IS NULL OR metric = $3)
		AND ($4::boolean IS NULL OR coalesce(snoozed_until > $5, false) = $4)`, []any{p.ID, status, metric, snoozed, now})
	rows, _ := tx.Query(ctx, q, args...)
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Watcher, error) { return scanWatcher(r) })
	if err != nil {
		return nil, fmt.Errorf("analytics: list metric watchers: %w", err)
	}
	items, next := apitypes.PageOf(ks, list, func(w Watcher) (string, uuid.UUID) { return w.Name, w.ID },
		func(w Watcher) gen.MetricWatcher { return toAPI(w, now) })
	return &gen.MetricWatcherPage{Items: items, NextPageToken: next}, nil
}

// oneAlert is a single alert as the API gives it, with its ETag.
func (e *Endpoints) oneAlert(ctx context.Context, a Alert, err error) (gen.MetricAlert, gen.OptString, error) {
	if err != nil {
		return gen.MetricAlert{}, gen.OptString{}, err
	}
	names, err := e.names(ctx, []Alert{a})
	if err != nil {
		return gen.MetricAlert{}, gen.OptString{}, err
	}
	return alertToAPI(a, names), gen.NewOptString(etag.Format(a.Version)), nil
}

// GetMetricAlert implements GET /v1/metric-alerts/{id}.
func (e *Endpoints) GetMetricAlert(ctx context.Context, params gen.GetMetricAlertParams) (gen.GetMetricAlertRes, error) {
	a, err := e.GetAlert(ctx, params.ID)
	out, tag, err := e.oneAlert(ctx, a, err)
	if err != nil {
		return nil, err
	}
	return &gen.MetricAlertHeaders{ETag: tag, Response: out}, nil
}

// AcknowledgeMetricAlert implements POST /v1/metric-alerts/{id}:acknowledge.
func (e *Endpoints) AcknowledgeMetricAlert(ctx context.Context, params gen.AcknowledgeMetricAlertParams) (gen.AcknowledgeMetricAlertRes, error) {
	a, err := e.Acknowledge(ctx, params.ID, etag.IfMatch(params.IfMatch))
	out, tag, err := e.oneAlert(ctx, a, err)
	if err != nil {
		return nil, err
	}
	return &gen.AcknowledgeMetricAlertOKHeaders{ETag: tag, Response: out}, nil
}

var alertSort = pagination.Sort{Default: "raised_at", DefaultDesc: true,
	Fields: []pagination.Field{{Name: "raised_at", Column: "raised_at", Type: "timestamptz"}}}

// ListMetricAlerts implements GET /v1/metric-alerts: the alerts the
// caller may see (ADR-0077 §5), the latest first, filtered by status and
// watcher.
func (e *Endpoints) ListMetricAlerts(ctx context.Context, params gen.ListMetricAlertsParams) (gen.ListMetricAlertsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	v, err := e.viewer(ctx)
	if err != nil {
		return nil, err
	}
	status, watcher := apitypes.Ptr[string](params.Status), apitypes.Ptr[uuid.UUID](params.WatcherID)
	ks, err := e.Pages.Keyset(alertSort, fmt.Sprintf("listMetricAlerts|%s|%s", params.Status.Value, watcher),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("analytics: page of metric alerts: %w", err)
	}
	cond, args := v.visible(3)
	q, args := ks.SQL(alertSelect+` WHERE ($1::text IS NULL OR status = $1) AND ($2::uuid IS NULL OR watcher_id = $2)`+cond,
		append([]any{status, watcher}, args...))
	rows, _ := tx.Query(ctx, q, args...)
	alerts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Alert, error) { return scanAlert(r) })
	if err != nil {
		return nil, fmt.Errorf("analytics: list metric alerts: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, alerts, func(a Alert) (string, uuid.UUID) { return pagination.Instant(a.RaisedAt), a.ID },
		func(page []Alert) (map[uuid.UUID]string, error) { return e.names(ctx, page) }, alertToAPI)
	if err != nil {
		return nil, err
	}
	return &gen.MetricAlertPage{Items: items, NextPageToken: next}, nil
}
