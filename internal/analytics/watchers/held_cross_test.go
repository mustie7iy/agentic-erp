package watchers_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestPausedPlanWatcher (T96c × batch 100F's watchers on plan categories,
// batch 108F's integration): a watcher of a plan category's variance,
// paused, is judged against that category's plan and raises nothing, the
// worker passes it over without reading its metric, and resumed it raises
// the period's alert naming the category, as any other watcher does.
func TestPausedPlanWatcher(t *testing.T) {
	e := setup(t, "ledger.cost_center.read", "ledger.cost_center.change", "ledger.period.read")
	e.Controller(t)
	c := e.Centers(t)
	expense := e.Account(t, "2000", "610000")
	e.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-02", "posting_date": "2026-03-02",
		"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "300.00", "currency": "EUR"}, "cost_center_id": %q},
		{"account_id": %q, "amount": {"amount": "-300.00", "currency": "EUR"}}]}`, e.DE, expense, c.Cost, e.Account(t, "2000", "100000")), "")
	e.Plan(t, "FC", e.DE, 2026, "f1", fixture.PlanLine(c.Cost, false, expense, 3, "250.00", "EUR"))
	w := watch(t, e.Client, `{"name": "Over the forecast", "metric": "plan_variance", "plan_category": "FC", "company": "2000", "grain": "month",
		"filters": [{"dim": "cost_center", "op": "in", "values": ["CC100"]}], "condition": {"kind": "above", "value": "40", "currency": "EUR"}}`)
	paused := act(t, e.Client, w, "pause", "")
	ev := evaluate(t, e.Client, paused)
	if got := fmt.Sprint(ev["held"], " ", ev["raised"], " ", ev["alert"], " ", series(ev)); got != "true false <nil> [2000 EUR 50.00 40 - true]" {
		t.Errorf("a paused plan watcher evaluated: got %s, want March's actual less FC's plan judged, held, nothing raised", got)
	}
	answers := 0
	run := worker(t, counted{queries: queries{m: model(t), res: march()}, n: &answers})
	if err := run.Refreshed(context.Background(), e.Tenant.ID); err != nil {
		t.Fatal(err)
	}
	if answers != 0 {
		t.Errorf("the worker's answers for a paused plan watcher: got %d, want none", answers)
	}
	if a, n := e.alerts(t, w); a != 0 || n != 0 {
		t.Errorf("a paused plan watcher's alerts and events: got %d and %d, want none", a, n)
	}
	ev = evaluate(t, e.Client, act(t, e.Client, paused, "resume", ""))
	alert, _ := ev["alert"].(map[string]any)
	if got := fmt.Sprint(ev["held"], " ", ev["raised"], " ", alert["plan_category"]); got != "false true FC" {
		t.Errorf("resumed and evaluated: got held, raised and plan category %s, want the alert raised on FC", got)
	}
}

// counted answers as its queries do and counts the answers asked for.
type counted struct {
	queries
	n *int
}

func (c counted) Answer(ctx context.Context, m *analytics.Model, q analytics.Query, companies []string) (*analytics.Result, error) {
	*c.n++
	return c.queries.Answer(ctx, m, q, companies)
}

// TestWorkerLeavesHeldWatchersOut (T96c, batch 108F's integration): a
// refresh's round reads the metric of the watchers no hold keeps, and of
// no paused or snoozed one, so a held watcher takes no part of the round.
// Once a snooze ends the watcher is evaluated as an active one is: one
// whose creator was blocked during the snooze is passed over with the
// creator's refusal logged (identity.principal_blocked, PO 2026-11-03),
// as TestWorker passes over an active one's, and raises nothing.
func TestWorkerLeavesHeldWatchersOut(t *testing.T) {
	at := today
	clock := func() time.Time { return at }
	e := setupAt(t, clock, alertPerms...)
	ctx := context.Background()
	active := watch(t, e.Client, aboveFour)
	act(t, e.Client, watch(t, e.Client, aboveFour), "pause", "")
	snoozed := act(t, e.Client, watch(t, e.Client, aboveFour), "snooze", until(today.Add(time.Hour)))
	reader := e.Reader(t, "Bea Blocked", e.DE)
	blocked := act(t, e.As(reader), watch(t, e.As(reader), aboveFour), "snooze", until(today.Add(time.Hour)))
	answers := 0
	run := worker(t, counted{queries: queries{m: model(t), res: march()}, n: &answers})
	run.Now, run.Watchers.Now = clock, clock
	if err := run.Refreshed(ctx, e.Tenant.ID); err != nil {
		t.Fatal(err)
	}
	if answers != 1 {
		t.Errorf("answers read in a round with one watcher not held: got %d, want 1", answers)
	}
	if a, _ := e.alerts(t, active); a != 1 {
		t.Errorf("the active watcher's alerts: got %d, want 1", a)
	}
	pgtest.Exec(t, `UPDATE identity.principal SET status = 'blocked', version = version + 1 WHERE id = $1`, reader.ID)
	at = today.Add(2 * time.Hour)
	var logged bytes.Buffer
	run.Log = slog.New(slog.NewTextHandler(&logged, nil))
	if err := run.Refreshed(ctx, e.Tenant.ID); err != nil {
		t.Fatalf("a snooze ended with its creator blocked: got %v, want the watcher passed over", err)
	}
	if answers != 3 {
		t.Errorf("answers read after the snoozes ended: got %d, want 3 (the active watcher and the snooze whose creator acts)", answers)
	}
	if a, n := e.alerts(t, snoozed); a != 1 || n != 1 {
		t.Errorf("the ended snooze's alerts and events: got %d and %d, want one of each", a, n)
	}
	if a, n := e.alerts(t, blocked); a != 0 || n != 0 {
		t.Errorf("the blocked creator's watcher's alerts and events: got %d and %d, want none", a, n)
	}
	if log := logged.String(); !strings.Contains(log, "identity.principal_blocked") || !strings.Contains(log, apitest.String(t, blocked, "id")) {
		t.Errorf("log: got %q, want the blocked creator's watcher passed over", log)
	}
}
