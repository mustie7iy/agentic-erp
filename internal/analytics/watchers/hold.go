package watchers

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A watcher held (T96c; ADR-0077 As built): paused until its creator
// resumes it, or snoozed until an instant, after which it is evaluated
// again with no action. A held watcher raises no alert, and none is raised
// later for the evaluations it missed: the next evaluation judges the
// latest period then. Its open alerts stay as they are.

// holding is a change of a watcher's hold: the status and snooze it sets,
// or the refusal of the watcher as it is at now.
type holding func(w Watcher, now time.Time) (status string, snoozedUntil *time.Time, err error)

// Pause pauses one of the caller's active watchers at the caller's version
// of it, ending any snooze; a paused one is refused.
func (e *Endpoints) Pause(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (Watcher, error) {
	return e.hold(ctx, id, ifMatch, "pause", func(w Watcher, _ time.Time) (string, *time.Time, error) {
		if w.Status == Paused {
			return "", nil, errPaused(w)
		}
		return Paused, nil, nil
	})
}

// Snooze snoozes one of the caller's active watchers until an instant
// after now, replacing an earlier snooze; a paused one is refused, to be
// resumed first.
func (e *Endpoints) Snooze(ctx context.Context, id uuid.UUID, until time.Time, ifMatch func(int32) error) (Watcher, error) {
	return e.hold(ctx, id, ifMatch, "snooze", func(w Watcher, now time.Time) (string, *time.Time, error) {
		switch {
		case w.Status == Paused:
			return "", nil, errPaused(w)
		case !until.After(now):
			return "", nil, problem.Invalid("analytics.invalid_watcher", "until", "A watcher is snoozed until an instant after now.")
		}
		return Active, &until, nil
	})
}

// Resume resumes one of the caller's paused or snoozed watchers: active,
// with no snooze. One that neither holds is refused.
func (e *Endpoints) Resume(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (Watcher, error) {
	return e.hold(ctx, id, ifMatch, "resume", func(w Watcher, now time.Time) (string, *time.Time, error) {
		if !w.held(now) {
			return "", nil, problem.Conflict("analytics.watcher_not_held", "Metric watcher "+w.Name+" is neither paused nor snoozed: it is evaluated already.")
		}
		return Active, nil, nil
	})
}

// errPaused refuses pausing or snoozing a paused watcher.
func errPaused(w Watcher) *problem.Problem {
	return problem.Conflict("analytics.watcher_paused", "Metric watcher "+w.Name+" is paused: resume it first.")
}

// hold changes the hold of one of the caller's open watchers, locked, at
// the caller's version of it, by change, with its audit record naming the
// hold before and after.
func (e *Endpoints) hold(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, action string, change holding) (Watcher, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Watcher{}, err
	}
	w, err := watcher(ctx, tx, p.ID, id, true)
	if err != nil {
		return Watcher{}, err
	}
	if err := ifMatch(w.Version); err != nil {
		return Watcher{}, err
	}
	if !w.open() {
		return Watcher{}, errInactive(w)
	}
	now := clock.Now(e.Now)
	status, until, err := change(w, now)
	if err != nil {
		return Watcher{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE analytics.metric_watcher SET status = $2, snoozed_until = $3, version = version + 1, updated_by = $4
		WHERE id = $1 AND status IN ('active', 'paused')`, w.ID, status, until, p.ID); err != nil {
		return Watcher{}, fmt.Errorf("analytics: %s metric watcher %s: %w", action, w.ID, err)
	}
	after, err := watcher(ctx, tx, p.ID, w.ID, false)
	if err != nil {
		return Watcher{}, err
	}
	return after, recordWatcher(ctx, after, action, map[string]any{"name": after.Name, "status_before": w.Status, "status": after.Status,
		"snoozed_until_before": w.snoozedAt(now), "snoozed_until": after.SnoozedUntil})
}
