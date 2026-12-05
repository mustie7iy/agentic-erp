package watchers_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/analytics/watchers"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// aboveFour is a watcher of revenue above 400 EUR by month, which March's
// 500.00 in 2000 holds.
const aboveFour = `{"name": "Revenue above 400", "metric": "revenue", "grain": "month", "condition": {"kind": "above", "value": "400", "currency": "EUR"}}`

// act posts the watcher's action (pause, snooze, resume) at its version
// with the body and returns the watcher after it.
func act(t *testing.T, c apitest.Client, w map[string]any, action, body string) map[string]any {
	t.Helper()
	after, _ := c.Must(200, "POST", "/v1/metric-watchers/"+apitest.String(t, w, "id")+":"+action, body, etag(w))
	return after
}

// refuse posts the watcher's action at its version and wants the refusal.
func refuse(c apitest.Client, w map[string]any, action, body string, status int, code string) map[string]any {
	id, _ := w["id"].(string)
	return c.Problem(status, code, "POST", "/v1/metric-watchers/"+id+":"+action, body, etag(w))
}

// until is a snooze's body ending at.
func until(at time.Time) string { return `{"until": "` + at.Format(time.RFC3339) + `"}` }

// actions are the watcher's audit actions, oldest first, each with who
// took it.
func (e env) actions(t *testing.T, w map[string]any) string {
	t.Helper()
	var got string
	pgtest.Scan(t, `SELECT coalesce(string_agg(action || ' ' || (actor_id = $3)::text, ', ' ORDER BY seq), '') FROM audit.audit_event
		WHERE tenant_id = $1 AND object_id = $2`, []any{e.Tenant.ID, apitest.String(t, w, "id"), e.Tenant.Human.ID}, &got)
	return got
}

// TestPauseAndResume (T96c): a paused watcher is judged and raises
// nothing, and nothing is raised for it later; resumed, its next
// evaluation raises the period's alert. A paused watcher is paused and
// snoozed no more; an active one is not resumed; each change takes the
// next version and is audited with who took it.
func TestPauseAndResume(t *testing.T) {
	e := setup(t)
	w := watch(t, e.Client, aboveFour)
	paused := act(t, e.Client, w, "pause", "")
	if got := fmt.Sprint(paused["status"], " ", paused["version"], " ", paused["snoozed_until"]); got != "paused 2 <nil>" {
		t.Errorf("paused: got %s, want paused 2 with no snooze", got)
	}
	refuse(e.Client, w, "pause", "", 412, "request.version_mismatch")
	ev := evaluate(t, e.Client, paused)
	if got := fmt.Sprint(ev["held"], " ", ev["raised"], " ", ev["alert"], " ", series(ev)); got != "true false <nil> [2000 EUR 500.00 400 - true]" {
		t.Errorf("a paused watcher evaluated: got %s, want March judged as holding, held, nothing raised", got)
	}
	if a, n := e.alerts(t, w); a != 0 || n != 0 {
		t.Errorf("a paused watcher's alerts and events: got %d and %d, want none", a, n)
	}
	refuse(e.Client, paused, "pause", "", 409, "analytics.watcher_paused")
	refuse(e.Client, paused, "snooze", until(today.Add(time.Hour)), 409, "analytics.watcher_paused")
	listed, _ := e.Must(200, "GET", "/v1/metric-watchers?status=paused", "", "")
	if got := len(listed["items"].([]any)); got != 1 {
		t.Errorf("paused watchers: got %d, want 1", got)
	}
	resumed := act(t, e.Client, paused, "resume", "")
	if got := fmt.Sprint(resumed["status"], " ", resumed["version"]); got != "active 3" {
		t.Errorf("resumed: got %s, want active 3", got)
	}
	refuse(e.Client, resumed, "resume", "", 409, "analytics.watcher_not_held")
	ev = evaluate(t, e.Client, resumed)
	if got := fmt.Sprint(ev["held"], " ", ev["raised"]); got != "false true" {
		t.Errorf("resumed and evaluated: got held and raised %s, want the alert raised", got)
	}
	if a, n := e.alerts(t, w); a != 1 || n != 1 {
		t.Errorf("alerts and events after the resume: got %d and %d, want one of each", a, n)
	}
	t.Run("an open alert stays as it is", func(t *testing.T) {
		again := act(t, e.Client, resumed, "pause", "")
		ev := evaluate(t, e.Client, again)
		alert, _ := ev["alert"].(map[string]any)
		if got := fmt.Sprint(ev["held"], " ", ev["raised"], " ", alert["status"], " ", alert["version"]); got != "true false open 1" {
			t.Errorf("paused after the alert: got %s, want the period's alert answered as it was", got)
		}
		removed := act(t, e.Client, again, "remove", "")
		if removed["status"] != "removed" {
			t.Errorf("a paused watcher removed: got %v, want removed", removed["status"])
		}
		for _, action := range []string{"pause", "resume"} {
			refuse(e.Client, removed, action, "", 409, "analytics.watcher_inactive")
		}
		refuse(e.Client, removed, "snooze", until(today.Add(time.Hour)), 409, "analytics.watcher_inactive")
	})
	if got, want := e.actions(t, w), "analytics.metric_watcher.create true, analytics.metric_watcher.pause true, analytics.metric_watcher.resume true, "+
		"analytics.metric_watcher.pause true, analytics.metric_watcher.remove true"; got != want {
		t.Errorf("audit: got %s, want %s", got, want)
	}
}

// TestSnooze (T96c): a snooze holds a watcher until its instant, after
// which the worker evaluates it again with no action and raises the
// period's alert; a snooze replaces the one before; one not after now is
// refused; resuming or pausing ends it. The read and the list show a
// snooze while it holds.
func TestSnooze(t *testing.T) {
	at := today
	clock := func() time.Time { return at }
	e := setupAt(t, clock)
	w := watch(t, e.Client, aboveFour)
	for name, end := range map[string]time.Time{"in the past": today.Add(-time.Minute), "now": today} {
		t.Run(name, func(t *testing.T) {
			p := refuse(e.Client, w, "snooze", until(end), 422, "analytics.invalid_watcher")
			if got := fmt.Sprint(p["errors"]); !strings.Contains(got, "until") {
				t.Errorf("errors: got %s, want the field until", got)
			}
		})
	}
	first := act(t, e.Client, w, "snooze", until(today.Add(time.Hour)))
	snoozed := act(t, e.Client, first, "snooze", until(today.Add(2*time.Hour)))
	if got := fmt.Sprint(snoozed["status"], " ", snoozed["version"]); got != "active 3" {
		t.Errorf("snoozed again: got %s, want active 3", got)
	}
	if end, err := time.Parse(time.RFC3339, fmt.Sprint(snoozed["snoozed_until"])); err != nil || !end.Equal(today.Add(2*time.Hour)) {
		t.Errorf("snoozed until: got %v (%v), want the second snooze's end, %s", snoozed["snoozed_until"], err, today.Add(2*time.Hour))
	}
	ev := evaluate(t, e.Client, snoozed)
	if got := fmt.Sprint(ev["held"], " ", ev["raised"]); got != "true false" {
		t.Errorf("a snoozed watcher evaluated: got held and raised %s, want held, nothing raised", got)
	}
	run := worker(t, queries{m: model(t), res: march()})
	run.Now, run.Watchers.Now = clock, clock
	if err := run.Refreshed(context.Background(), e.Tenant.ID); err != nil {
		t.Fatal(err)
	}
	if a, _ := e.alerts(t, w); a != 0 {
		t.Errorf("alerts while snoozed: got %d, want none", a)
	}
	e.wantListed(t, "snoozed=true", "Revenue above 400")
	e.wantListed(t, "snoozed=false", "")
	at = today.Add(2 * time.Hour)
	read, _ := e.Must(200, "GET", "/v1/metric-watchers/"+apitest.String(t, w, "id"), "", "")
	if got := fmt.Sprint(read["status"], " ", read["version"], " ", read["snoozed_until"]); got != "active 3 <nil>" {
		t.Errorf("at the snooze's end: got %s, want active 3, no snooze shown", got)
	}
	e.wantListed(t, "snoozed=true", "")
	e.wantListed(t, "snoozed=false", "Revenue above 400")
	refuse(e.Client, read, "resume", "", 409, "analytics.watcher_not_held")
	if err := run.Refreshed(context.Background(), e.Tenant.ID); err != nil {
		t.Fatal(err)
	}
	if a, n := e.alerts(t, w); a != 1 || n != 1 {
		t.Errorf("alerts and events after the snooze: got %d and %d, want one of each", a, n)
	}
	t.Run("ended by resuming or pausing", func(t *testing.T) {
		for action, status := range map[string]string{"resume": "active", "pause": "paused"} {
			o := watch(t, e.Client, aboveFour)
			after := act(t, e.Client, act(t, e.Client, o, "snooze", until(at.Add(time.Hour))), action, "")
			if got := fmt.Sprint(after["status"], " ", after["snoozed_until"]); got != status+" <nil>" {
				t.Errorf("%s a snoozed watcher: got %s, want %s with no snooze", action, got, status)
			}
		}
	})
}

// wantListed wants the caller's watchers under the filter to be the
// names, joined by ", ".
func (e env) wantListed(t *testing.T, filter, names string) {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/metric-watchers?"+filter, "", "")
	var got []string
	for _, w := range page["items"].([]any) {
		got = append(got, w.(map[string]any)["name"].(string))
	}
	if strings.Join(got, ", ") != names {
		t.Errorf("watchers listed with %s: got %v, want %s", filter, got, names)
	}
}

// TestPausedWatcherFails (T96c): a paused watcher whose metric left the
// model fails at its next evaluation, as an active one does.
func TestPausedWatcherFails(t *testing.T) {
	e := setup(t)
	w := act(t, e.Client, watch(t, e.Client, aboveFour), "pause", "")
	var failed watchers.Evaluation
	if err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		var err error
		failed, err = endpoints(t, queries{m: &analytics.Model{}}).Evaluate(ctx, uuid.MustParse(apitest.String(t, w, "id")), func(int32) error { return nil })
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(failed.Watcher.Status, " ", failed.Watcher.FailureCode, " ", failed.Held); got != "failed analytics.watcher_metric_removed false" {
		t.Errorf("a paused watcher without its metric: got %s, want it failed", got)
	}
}
