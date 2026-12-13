package web

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A watcher's actions (ADR-0077 §2, As built T96c): each sent at the
// version read with the form's own key. Paused, snoozed, resumed or
// removed, the page says so; evaluated, it shows what the evaluation
// answered (the period judged, each series, the alert raised), drawn
// from the answer itself; refused, it is read again and drawn with the
// refusal.

// metricAct takes the action verb on the watcher.
func (s *Server) metricAct(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, ui.MetricWatcherPath(id.String()), i18n.MetricBackOne)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		var until time.Time
		if verb == ui.MetricSnooze {
			typed := strings.TrimSpace(r.PostForm.Get(ui.FieldMetricUntil))
			day, why := requiredDate(typed)
			if why != "" {
				// Nothing was sent: the form keeps its key.
				s.showMetricWatcher(w, r, p, m, id, http.StatusUnprocessableEntity, metricShown{until: typed, untilError: why, key: key})
				return
			}
			until = day
		}
		res, err := s.metricCall(r.Context(), verb, id, ifMatch, key, until)
		switch got := res.(type) {
		case *gen.MetricWatcherEvaluationHeaders:
			s.showMetricWatcher(w, r, p, m, id, http.StatusOK, metricShown{evaluation: metricEvaluationOf(got.Response)})
			return
		case *gen.PauseMetricWatcherOKHeaders:
			http.Redirect(w, r, metricDonePath(ui.MetricWatcherPath(id.String()), verb), http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, opMetricActions[verb].ID, res, err); show {
			shown := metricShown{refused: explainIn(i18n.MetricProblems, i18n.MetricActionRefused, prob, m)}
			if verb == ui.MetricSnooze && prob.Code == "analytics.invalid_watcher" {
				shown.until, shown.untilError = r.PostForm.Get(ui.FieldMetricUntil), i18n.MetricUntilInvalid
			}
			s.showMetricWatcher(w, r, p, m, id, int(prob.Status), shown)
		}
	}
}

// metricCall sends the action verb on the watcher; a snooze holds it
// until the start of the day typed, in UTC.
func (s *Server) metricCall(ctx context.Context, verb string, id uuid.UUID, ifMatch, key string, until time.Time) (any, error) {
	switch verb {
	case ui.MetricEvaluate:
		return s.API.EvaluateMetricWatcher(ctx, gen.EvaluateMetricWatcherParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.MetricPause:
		return s.API.PauseMetricWatcher(ctx, gen.PauseMetricWatcherParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.MetricSnooze:
		return s.API.SnoozeMetricWatcher(ctx, &gen.MetricWatcherSnooze{Until: until.UTC()},
			gen.SnoozeMetricWatcherParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.MetricResume:
		return s.API.ResumeMetricWatcher(ctx, gen.ResumeMetricWatcherParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	return s.API.RemoveMetricWatcher(ctx, gen.RemoveMetricWatcherParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}

// metricEvaluationOf is an evaluation as the page shows it.
func metricEvaluationOf(e gen.MetricWatcherEvaluation) *ui.MetricEvaluation {
	out := &ui.MetricEvaluation{Year: e.FiscalYear.Or(0), Period: e.FiscalPeriod.Or(0), Raised: e.Raised, Held: e.Held}
	for _, s := range e.Series {
		out.Series = append(out.Series, ui.MetricSeriesRow{Company: s.Company, Currency: s.Currency.Or(""), Figure: s.Figure,
			ComparedWith: s.ComparedWith.Or(""), Percent: s.Percent.Or(""), Holds: s.Holds})
	}
	if a, ok := e.Alert.Get(); ok {
		out.Alert = ui.MetricAlertPath(a.ID.String())
	}
	return out
}
