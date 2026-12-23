package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The statements of the credit block's moves of migration 000636.
const (
	// recheckChange keeps change 1 of the order, blocked before it, with
	// the block it leaves ($3).
	recheckChange = `INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, net_amount_before,
		net_amount_after, credit_block_before, credit_block_after, items, created_by)
		VALUES ($1, gen_random_uuid(), $2, 1, 3, 100, 90, 'blocked', $3, '[]', $1)`
	// recheckLifted writes change 1 lifting the order's block, its record
	// given as it was, as the application's change writes it.
	recheckLifted = `UPDATE sales.sales_order SET changes = 1, credit_block = 'none', version = version + 1 WHERE id = $1`
	// recheckKept writes change 1 keeping the block with a new value.
	recheckKept = `UPDATE sales.sales_order SET changes = 1, credit_block_gross = 9000, credit_block_gross_local = 8000, version = version + 1
		WHERE id = $1`
	// recheckAtDelivery blocks a confirmed order without a change, as the
	// check at a delivery does, with its record ($2: its time, nil for
	// none).
	recheckAtDelivery = `UPDATE sales.sales_order SET credit_block = 'blocked', credit_blocked_at = $2, credit_block_gross = 11900,
		credit_block_gross_local = 11900, version = version + 1 WHERE id = $1`
)

// TestSalesOrderCreditRecheckRules (V063; migration 000636; ADR-0066, As
// built V063): a confirmed order not blocked is blocked without a change,
// as the check at a delivery blocks it, dated by its transaction when no
// time is given; a draft or a released order is not. A blocked order's
// change lifts its block, which clears its record, or keeps it with a new
// value and its date; a block is not lifted, nor its value changed,
// without a change, nor a released order's release ended by a lift.
func TestSalesOrderCreditRecheckRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s blockScene) error
		want string // empty: allowed
	}{
		{"blocked at a delivery", func(tx pgx.Tx, s blockScene) error {
			return all(tx, append(blockDraft(s), step(blockConfirm, s.order, "none", nil, nil, nil), step(recheckAtDelivery, s.order, blockAt))...)
		}, ""},
		{"a draft blocked without a change", func(tx pgx.Tx, s blockScene) error {
			return all(tx, append(blockDraft(s), step(recheckAtDelivery, s.order, blockAt))...)
		}, "only a draft changes"},
		{"a released order blocked without a change", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(blockRelease, s.order, s.actor), step(recheckAtDelivery, s.order, blockAt))...)
		}, "only a draft changes"},
		{"a block lifted by a change", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(recheckChange, s.tenant, s.order, "none"), step(recheckLifted, s.order))...)
		}, ""},
		{"a block lifted without a change", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(`UPDATE sales.sales_order SET credit_block = 'none', version = version + 1 WHERE id = $1`, s.order))...)
		}, "only a draft changes"},
		{"a release ended by a lift", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(blockRelease, s.order, s.actor), step(recheckChange, s.tenant, s.order, "none"),
				step(`UPDATE sales.sales_order SET changes = 1, credit_block = 'none', credit_released_by = NULL, credit_released_by_name = NULL,
					credit_released_at = NULL, version = version + 1 WHERE id = $1`, s.order))...)
		}, "only a draft changes"},
		{"a blocked order's value checked again", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(recheckChange, s.tenant, s.order, "blocked"), step(recheckKept, s.order))...)
		}, ""},
		{"a blocked order's value changed without a change", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(`UPDATE sales.sales_order SET credit_block_gross = 9000, credit_block_gross_local = 8000,
				version = version + 1 WHERE id = $1`, s.order))...)
		}, "only a draft changes"}, // the change rule, which runs first, refuses it before the record's trigger would
		{"a kept block's date moved by a change", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(recheckChange, s.tenant, s.order, "blocked"),
				step(`UPDATE sales.sales_order SET changes = 1, credit_blocked_at = $2, credit_block_gross = 9000, credit_block_gross_local = 8000,
					version = version + 1 WHERE id = $1`, s.order, "2026-06-02T09:00:00Z"))...)
		}, "the record of its credit block is written when it is blocked"},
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

// TestSalesOrderCreditRecheckRecord (migration 000636): a block made at a
// delivery without a time is dated by its transaction; a block lifted by
// a change has no record left; one a change keeps has the value given
// and its first date.
func TestSalesOrderCreditRecheckRecord(t *testing.T) {
	need(t)
	read := func(tx pgx.Tx, order uuid.UUID) (block string, at *time.Time, gross *int64, err error) {
		err = tx.QueryRow(context.Background(), `SELECT credit_block, credit_blocked_at, credit_block_gross FROM sales.sales_order WHERE id = $1`,
			order).Scan(&block, &at, &gross)
		return block, at, gross, err
	}
	first, _ := time.Parse(time.RFC3339, blockAt)
	cases := []struct {
		name  string
		rows  func(s blockScene) []stmt
		block string
		at    func(now time.Time) *time.Time
		gross *int64
	}{
		{"blocked at a delivery without a time", func(s blockScene) []stmt {
			return append(blockDraft(s), step(blockConfirm, s.order, "none", nil, nil, nil), step(recheckAtDelivery, s.order, nil))
		}, "blocked", func(now time.Time) *time.Time { return &now }, new(int64(11900))},
		{"lifted", func(s blockScene) []stmt {
			return blockedOrder(s, step(recheckChange, s.tenant, s.order, "none"), step(recheckLifted, s.order))
		}, "none", func(time.Time) *time.Time { return nil }, nil},
		{"kept", func(s blockScene) []stmt {
			return blockedOrder(s, step(recheckChange, s.tenant, s.order, "blocked"), step(recheckKept, s.order))
		}, "blocked", func(time.Time) *time.Time { return &first }, new(int64(9000))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := blockScene{tenant: id(), order: id(), actor: id()}
			var block string
			var at *time.Time
			var gross *int64
			var now time.Time
			if err := asApp(t, s.tenant, func(tx pgx.Tx) error {
				if err := all(tx, c.rows(s)...); err != nil {
					return err
				}
				if err := tx.QueryRow(context.Background(), `SELECT now()`).Scan(&now); err != nil {
					return err
				}
				var err error
				block, at, gross, err = read(tx, s.order)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			want := c.at(now)
			if block != c.block {
				t.Errorf("credit_block: got %s, want %s", block, c.block)
			}
			if (at == nil) != (want == nil) || at != nil && !at.Equal(*want) {
				t.Errorf("credit_blocked_at: got %v, want %v", at, want)
			}
			if !samePtr(gross, c.gross) {
				t.Errorf("credit_block_gross: got %v, want %v", gross, c.gross)
			}
		})
	}
}

// TestSalesOrderCreditRecheckDown (migration 000636): its down restores
// 000538's rules, under which a change no longer lifts a block nor a
// confirmed order is blocked without one.
func TestSalesOrderCreditRecheckDown(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000636_sales_credit_recheck").Down
	for name, c := range map[string]struct {
		rows func(s blockScene) []stmt
		want string
	}{
		"a block lifted by a change": {func(s blockScene) []stmt {
			return blockedOrder(s, step(recheckChange, s.tenant, s.order, "none"), step(recheckLifted, s.order))
		}, "only a draft changes"},
		"blocked at a delivery": {func(s blockScene) []stmt {
			return append(blockDraft(s), step(blockConfirm, s.order, "none", nil, nil, nil), step(recheckAtDelivery, s.order, blockAt))
		}, "only a draft changes"},
		"a blocked order's value checked again": {func(s blockScene) []stmt {
			return blockedOrder(s, step(recheckChange, s.tenant, s.order, "blocked"), step(recheckKept, s.order))
		}, "the record of its credit block is written when it is blocked"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			s := blockScene{tenant: id(), order: id(), actor: id()}
			if err := all(tx, step(down), step(`SET LOCAL ROLE erp_app`), step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())); err != nil {
				t.Fatal(err)
			}
			failsWith(t, all(tx, c.rows(s)...), c.want)
		})
	}
}
