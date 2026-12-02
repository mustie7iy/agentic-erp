package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// hold sets the watcher's status and snooze, $2 and $3, at the next
// version, as pausing, snoozing and resuming do.
func (s watcherScene) hold(status string, snoozedUntil any) stmt {
	return step(`UPDATE analytics.metric_watcher SET status = $2, snoozed_until = $3, version = version + 1 WHERE id = $1`, s.watcher, status, snoozedUntil)
}

// TestMetricWatcherPause (T96c, migration 000545; ADR-0077 As built): a
// watcher is paused and resumed, and an active one is snoozed until an
// instant; a snooze holds an active watcher alone; a paused watcher is
// removed or fails, after which it stays fixed.
func TestMetricWatcherPause(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name string
		run  func(s watcherScene) []stmt
		want string // empty: allowed
	}{
		{"paused and resumed", func(s watcherScene) []stmt { return []stmt{s.above(), s.hold("paused", nil), s.hold("active", nil)} }, ""},
		{"snoozed, then snoozed again", func(s watcherScene) []stmt {
			return []stmt{s.above(), s.hold("active", "2026-12-01T08:00:00Z"), s.hold("active", "2026-12-02T08:00:00Z")}
		}, ""},
		{"a paused watcher removed", func(s watcherScene) []stmt { return []stmt{s.above(), s.hold("paused", nil), s.end("removed", "", "")} }, ""},
		{"a paused watcher failed", func(s watcherScene) []stmt {
			return []stmt{s.above(), s.hold("paused", nil), s.end("failed", "analytics.watcher_metric_removed", "No metric.")}
		}, ""},
		{"a paused watcher snoozed", func(s watcherScene) []stmt { return []stmt{s.above(), s.hold("paused", "2026-12-01T08:00:00Z")} },
			"metric_watcher_snooze"},
		{"a snoozed watcher removed with its snooze", func(s watcherScene) []stmt {
			return []stmt{s.above(), s.hold("active", "2026-12-01T08:00:00Z"), s.end("removed", "", "")}
		}, "metric_watcher_snooze"},
		{"a removed watcher resumed", func(s watcherScene) []stmt {
			return []stmt{s.above(), s.end("removed", "", ""), s.hold("active", nil)}
		}, "metric_watcher_fixed"},
		{"a removed watcher paused", func(s watcherScene) []stmt {
			return []stmt{s.above(), s.end("removed", "", ""), s.hold("paused", nil)}
		}, "metric_watcher_fixed"},
		{"paused without the next version", func(s watcherScene) []stmt {
			return []stmt{s.above(), step(`UPDATE analytics.metric_watcher SET status = 'paused' WHERE id = $1`, s.watcher)}
		}, "optimistic lock"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := watcherScene{tenant: id(), watcher: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// TestMetricWatcherPausedFixedForTheOwner (T96c, migration 000545): a
// removed watcher stays as it is for the owner of the table too, whom no
// grant holds back, though a paused one changes.
func TestMetricWatcherPausedFixedForTheOwner(t *testing.T) {
	need(t)
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s := watcherScene{tenant: id(), watcher: id()}
	if err := all(tx, s.above(), s.hold("paused", nil), s.end("removed", "", "")); err != nil {
		t.Fatalf("a paused watcher removed by the owner: %v", err)
	}
	failsWith(t, exec(tx, `UPDATE analytics.metric_watcher SET status = 'paused', version = version + 1 WHERE id = $1`, s.watcher), "metric_watcher_fixed")
}

// TestMetricWatcherPauseDown (T96c, migration 000545; 06 §6.4): the down
// refuses while a watcher is paused or snoozed until an instant to come,
// which the previous version would evaluate, and with a snooze ended
// alone reverts.
func TestMetricWatcherPauseDown(t *testing.T) {
	need(t)
	ctx := context.Background()
	down := migrationNamed(t, "000545_metric_watcher_pause").Down
	for name, hold := range map[string]func(s watcherScene) stmt{
		"paused":  func(s watcherScene) stmt { return s.hold("paused", nil) },
		"snoozed": func(s watcherScene) stmt { return s.hold("active", "infinity") },
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			s := watcherScene{tenant: id(), watcher: id()}
			if err := all(tx, s.above(), hold(s)); err != nil {
				t.Fatal(err)
			}
			if err := savepoint(tx, down); err == nil {
				t.Fatalf("000545's down with a watcher %s: got it reverted, want it refused", name)
			} else {
				failsWith(t, err, "the previous version cannot hold them")
			}
		})
	}
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s := watcherScene{tenant: id(), watcher: id()}
	if err := all(tx, s.above(), s.hold("active", "2020-01-01T00:00:00Z")); err != nil {
		t.Fatal(err)
	}
	if err := exec(tx, down); err != nil {
		t.Fatalf("000545's down with a snooze ended: %v", err)
	}
}
