package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// watcherOfPlan sets a watcher of plan_variance in the plan category: $3.
const watcherOfPlan = `INSERT INTO analytics.metric_watcher (tenant_id, id, name, metric, grain, condition, percent, plan_category, created_by, updated_by)
	VALUES ($1, $2, 'Over the forecast', 'plan_variance', 'month', 'change', '10', $3, $1, $1)`

// TestMetricWatcherPlanCategory (migration 000497; ADR-0044 As built, the
// plan category in the watchers): a watcher names at most one plan
// category, by a code as a plan category has it, and it is set with the
// watcher, never changed.
func TestMetricWatcherPlanCategory(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name string
		run  func(s watcherScene) []stmt
		want string // empty: allowed
	}{
		{"the forecast FC", func(s watcherScene) []stmt { return []stmt{step(watcherOfPlan, s.tenant, s.watcher, "FC")} }, ""},
		{"none", func(s watcherScene) []stmt { return []stmt{step(watcherOfPlan, s.tenant, s.watcher, nil)} }, ""},
		{"a code in lower case", func(s watcherScene) []stmt { return []stmt{step(watcherOfPlan, s.tenant, s.watcher, "fc")} },
			"metric_watcher_plan_category_check"},
		{"a code of 11 characters", func(s watcherScene) []stmt { return []stmt{step(watcherOfPlan, s.tenant, s.watcher, "FORECAST_26")} },
			"metric_watcher_plan_category_check"},
		{"an empty code", func(s watcherScene) []stmt { return []stmt{step(watcherOfPlan, s.tenant, s.watcher, "")} },
			"metric_watcher_plan_category_check"},
		{"the category changed", func(s watcherScene) []stmt {
			return []stmt{step(watcherOfPlan, s.tenant, s.watcher, "FC"),
				step(`UPDATE analytics.metric_watcher SET plan_category = 'PLAN', version = version + 1 WHERE id = $1`, s.watcher)}
		}, "permission denied"},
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

// TestMetricWatcherPlanCategoryDown (migration 000497; 06 §6.4): the down
// refuses while a watcher names a plan category, which the previous
// version cannot hold, and with none drops the column.
func TestMetricWatcherPlanCategoryDown(t *testing.T) {
	need(t)
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s := watcherScene{tenant: id(), watcher: id()}
	if err := exec(tx, watcherOfPlan, s.tenant, s.watcher, "FC"); err != nil {
		t.Fatal(err)
	}
	down := migrationNamed(t, "000497_metric_watcher_plan_category").Down
	if err := savepoint(tx, down); err == nil {
		t.Fatal("000497's down with a watcher of FC: got it reverted, want it refused")
	} else {
		failsWith(t, err, "the previous version cannot hold them")
	}
	if err := exec(tx, `DELETE FROM analytics.metric_watcher WHERE plan_category IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if err := exec(tx, down); err != nil {
		t.Fatalf("000497's down with no watcher of a plan category: %v", err)
	}
	var columns int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'analytics' AND table_name = 'metric_watcher' AND column_name = 'plan_category'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if columns != 0 {
		t.Errorf("after the down, plan_category columns: got %d, want 0", columns)
	}
}
