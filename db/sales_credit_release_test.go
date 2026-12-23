package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// releaseLifted lifts a confirmed order's block without a change, as the
// check after a payment does (V064; migration 000647).
const releaseLifted = `UPDATE sales.sales_order SET credit_block = 'none', version = version + 1 WHERE id = $1`

// TestSalesOrderCreditReleaseRules (V064; migration 000647; ADR-0066, As
// built V064): a confirmed order blocked for credit has its block lifted
// without a change; a released order is not moved back to none, a draft
// not lifted, a cancelled order's block not lifted, nor a block lifted to
// released or rejected without the release's or the rejection's own move.
func TestSalesOrderCreditReleaseRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s blockScene) error
		want string // empty: allowed
	}{
		{"a blocked order lifted without a change", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(releaseLifted, s.order))...)
		}, ""},
		{"a released order moved to none", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(blockRelease, s.order, s.actor), step(`UPDATE sales.sales_order SET credit_block = 'none',
				credit_released_by = NULL, credit_released_by_name = NULL, credit_released_at = NULL, version = version + 1 WHERE id = $1`, s.order))...)
		}, "only a draft changes"},
		{"a cancelled blocked order lifted", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(blockCancel, s.order, "blocked", s.actor), step(releaseLifted, s.order))...)
		}, "only a draft changes"},
		{"a draft's block moved", func(tx pgx.Tx, s blockScene) error {
			return all(tx, append(blockDraft(s), step(`UPDATE sales.sales_order SET credit_block = 'released', version = version + 1 WHERE id = $1`,
				s.order))...)
		}, "only a draft changes"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := blockScene{tenant: id(), order: id(), actor: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return c.run(tx, s) })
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

// TestSalesOrderCreditReleaseRecord (migration 000647): a block lifted
// without a change leaves no record of it, its change count as it was.
func TestSalesOrderCreditReleaseRecord(t *testing.T) {
	need(t)
	s := blockScene{tenant: id(), order: id(), actor: id()}
	var block string
	var at *time.Time
	var gross, local *int64
	var changes int
	if err := asApp(t, s.tenant, func(tx pgx.Tx) error {
		if err := all(tx, blockedOrder(s, step(releaseLifted, s.order))...); err != nil {
			return err
		}
		return tx.QueryRow(context.Background(), `SELECT credit_block, credit_blocked_at, credit_block_gross, credit_block_gross_local, changes
			FROM sales.sales_order WHERE id = $1`, s.order).Scan(&block, &at, &gross, &local, &changes)
	}); err != nil {
		t.Fatal(err)
	}
	if block != "none" {
		t.Errorf("credit_block: got %s, want none", block)
	}
	if at != nil || gross != nil || local != nil {
		t.Errorf("the block's record: got %v, %v and %v, want none", at, gross, local)
	}
	if changes != 0 {
		t.Errorf("changes: got %d, want 0", changes)
	}
}

// TestSalesOrderCreditReleaseDown (migration 000647): its down restores
// 000636's rule, under which a block is lifted only by a change, and
// refuses nothing: an order a payment lifted reads as one never blocked.
func TestSalesOrderCreditReleaseDown(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000647_sales_credit_release_on_payment").Down
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	lifted := blockScene{tenant: id(), order: id(), actor: id()}
	if err := all(tx, step(`SET LOCAL ROLE erp_app`), step(`SELECT set_config('app.tenant_id', $1, true)`, lifted.tenant.String())); err != nil {
		t.Fatal(err)
	}
	if err := all(tx, blockedOrder(lifted, step(releaseLifted, lifted.order))...); err != nil {
		t.Fatalf("an order lifted before the down: got %v, want no error", err)
	}
	if err := all(tx, step(`RESET ROLE`), step(down), step(`SET LOCAL ROLE erp_app`)); err != nil {
		t.Fatalf("the down with an order lifted by a payment: got %v, want no error", err)
	}
	s := blockScene{tenant: lifted.tenant, order: uuid.New(), actor: id()}
	failsWith(t, all(tx, blockedOrder(s, step(releaseLifted, s.order))...), "only a draft changes")
}
