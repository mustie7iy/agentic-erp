package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Plan lines without a center (V169, migrations 000581-000582; ADR-0050
// §8 As built "Plan on accounts without a center").

// TestPlanLineWithoutACenter: a line may name no center, the account's
// plan of the company as a whole, never both centers; plan_line_once
// keeps one current such line per category, company, year, account and
// period (its centers NULLS NOT DISTINCT), and a replaced one makes way
// for the next.
func TestPlanLineWithoutACenter(t *testing.T) {
	need(t)
	f := newPlan(t)
	var first string
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		if err := exec(tx, planLineSQL, f.tenant, f.batch, f.open, f.entity, 1, nil, nil, f.account, nil, nil, f.actor); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(), `SELECT id::text FROM controlling.plan_line WHERE batch_id = $1 AND cost_center_id IS NULL
			AND profit_center_id IS NULL`, f.batch).Scan(&first)
	})
	t.Run("a second current line of the account and period without a center", func(t *testing.T) {
		failsWith(t, f.try(t, planLineSQL, f.tenant, f.later, f.open, f.entity, 1, nil, nil, f.account, nil, nil, f.actor), "plan_line_once")
	})
	t.Run("a line on both centers", func(t *testing.T) {
		failsWith(t, f.try(t, planLineSQL, f.tenant, f.later, f.open, f.entity, 2, f.cc, f.pc, f.account, nil, nil, f.actor),
			"plan_line_at_most_one_center")
	})
	t.Run("another period, and the replaced line making way", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			if err := exec(tx, planLineSQL, f.tenant, f.later, f.open, f.entity, 2, nil, nil, f.account, nil, nil, f.actor); err != nil {
				return err
			}
			if err := exec(tx, `UPDATE controlling.plan_line SET replaced_by_batch_id = $2 WHERE id = $1::uuid`, first, f.later); err != nil {
				return err
			}
			return exec(tx, planLineSQL, f.tenant, f.later, f.open, f.entity, 1, nil, nil, f.account, nil, nil, f.actor)
		})
	})
}

// TestPlanLineWithoutACenterDown: 000582's down and then 000581's remove
// the lines without a center, which the check 000581's puts back refuses,
// and keep the others.
func TestPlanLineWithoutACenterDown(t *testing.T) {
	need(t)
	f := newPlan(t)
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return exec(tx, planLineSQL, f.tenant, f.later, f.open, f.entity, 2, nil, nil, f.account, nil, nil, f.actor)
	})
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	for _, name := range []string{"000582_validate_plan_line_account_level", "000581_plan_line_account_level"} {
		if err := exec(tx, migrationNamed(t, name).Down); err != nil {
			t.Fatalf("the down of %s: got %v, want it to pass", name, err)
		}
	}
	var without, kept int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE cost_center_id IS NULL AND profit_center_id IS NULL), count(*)
		FROM controlling.plan_line WHERE tenant_id = $1`, f.tenant).Scan(&without, &kept); err != nil {
		t.Fatal(err)
	}
	want := 2 // the fixture's lines on a cost center and on a profit center
	if without != 0 || kept != want {
		t.Errorf("the tenant's lines after the down: got %d without a center of %d, want 0 of %d", without, kept, want)
	}
	if err := savepoint(tx, planLineSQL, f.tenant, f.later, f.open, f.entity, 3, nil, nil, f.account, nil, nil, f.actor); err == nil {
		t.Error("a line without a center after the down: got it written, want plan_line_one_center to refuse it")
	} else {
		failsWith(t, err, "plan_line_one_center")
	}
}
