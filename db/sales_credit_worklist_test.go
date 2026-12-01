package db

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// blockScene is an order of a tenant for the credit block's rules: the
// order and a person.
type blockScene struct{ tenant, order, actor uuid.UUID }

// The statements of the credit block's rules (migration 000527).
const (
	blockHeader = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
		currency, payment_term_code, net_amount, status, credit_block, created_by, updated_by)
		VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'draft', 'none', $1, $1)`
	blockItem = `INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id) VALUES ($1, $2, 1, 'Bracket', 5, 'EA', 100, 1, 100, gen_random_uuid())`
	// blockConfirm confirms the order with the block and its record
	// (credit_blocked_at, credit_block_gross, credit_block_gross_local).
	blockConfirm = `UPDATE sales.sales_order SET status = 'confirmed', credit_block = $2, credit_blocked_at = $3, credit_block_gross = $4,
		credit_block_gross_local = $5, version = version + 1 WHERE id = $1`
	blockRelease = `UPDATE sales.sales_order SET credit_block = 'released', credit_released_by = $2, credit_released_by_name = 'Ruth Receivables',
		credit_released_at = '2026-03-14T10:00:00Z', version = version + 1 WHERE id = $1`
	blockCancel = `UPDATE sales.sales_order SET status = 'cancelled', credit_block = $2, cancellation_reason = 'Not paid', cancelled_at = now(),
		cancelled_by = $3, cancelled_by_name = 'Ruth Receivables', version = version + 1 WHERE id = $1`
	blockAt = "2026-03-13T10:00:00Z"
	// blockWritten writes a confirmed order with the credit block and
	// record given, as no application writes one: an insert, which the
	// order's update triggers do not see, so only its checks judge it.
	blockWritten = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency,
		payment_term_code, net_amount, status, credit_block, credit_blocked_at, credit_block_gross, credit_block_gross_local, created_by, updated_by)
		VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'confirmed', $3, $4, $5, $6, $1, $1)`
)

func blockDraft(s blockScene) []stmt {
	return []stmt{step(blockHeader, s.tenant, s.order), step(blockItem, s.tenant, s.order)}
}

// creditBlocked is the order confirmed blocked, with its block's record.
func blockedOrder(s blockScene, more ...stmt) []stmt {
	return append(append(blockDraft(s), step(blockConfirm, s.order, "blocked", blockAt, 11900, 11900)), more...)
}

// TestSalesOrderCreditBlockRecord (T77e, T77f; migration 000527;
// ADR-0066, As built T77e and T77f): a blocked order records when it was
// blocked and its value then, both amounts or neither, never negative; an
// order blocked without a time (a server of the previous version) is
// dated by its transaction; a release clears the record and nothing else
// changes it. A confirmed blocked order is cancelled with its block
// rejected, keeping the record; no other order's block is rejected.
func TestSalesOrderCreditBlockRecord(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s blockScene) error
		want string // empty: allowed
	}{
		{"blocked with its record", func(tx pgx.Tx, s blockScene) error { return all(tx, blockedOrder(s)...) }, ""},
		{"blocked without its amounts", func(tx pgx.Tx, s blockScene) error {
			return all(tx, append(blockDraft(s), step(blockConfirm, s.order, "blocked", blockAt, nil, nil))...)
		}, ""},
		{"blocked with one amount", func(tx pgx.Tx, s blockScene) error {
			return all(tx, append(blockDraft(s), step(blockConfirm, s.order, "blocked", blockAt, 11900, nil))...)
		}, "sales_order_credit_block_record"},
		{"blocked with a negative amount", func(tx pgx.Tx, s blockScene) error {
			return all(tx, append(blockDraft(s), step(blockConfirm, s.order, "blocked", blockAt, -1, 11900))...)
		}, "sales_order_credit_block_record"},
		{"blocked with a negative amount in the company's currency", func(tx pgx.Tx, s blockScene) error {
			return all(tx, append(blockDraft(s), step(blockConfirm, s.order, "blocked", blockAt, 11900, -1))...)
		}, "sales_order_credit_block_record"},
		{"confirmed without a block, with a record", func(tx pgx.Tx, s blockScene) error {
			return all(tx, append(blockDraft(s), step(blockConfirm, s.order, "none", blockAt, nil, nil))...)
		}, "the record of its credit block is written when it is blocked"},
		{"a record without a block", func(tx pgx.Tx, s blockScene) error {
			return all(tx, step(blockWritten, s.tenant, s.order, "none", blockAt, nil, nil))
		}, "sales_order_credit_block_record"},
		{"amounts without a block", func(tx pgx.Tx, s blockScene) error {
			return all(tx, step(blockWritten, s.tenant, s.order, "none", nil, 11900, 11900))
		}, "sales_order_credit_block_record"},
		{"a block without its time", func(tx pgx.Tx, s blockScene) error {
			return all(tx, step(blockWritten, s.tenant, s.order, "blocked", nil, nil, nil))
		}, "sales_order_credit_block_record"},
		{"the record changed at the rejection", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(blockCancel, s.order, "rejected", s.actor),
				step(`UPDATE sales.sales_order SET credit_block_gross = 1, credit_block_gross_local = 1 WHERE id = $1`, s.order))...)
		}, "only a draft changes"},
		{"the record changed with a rejection", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(`UPDATE sales.sales_order SET status = 'cancelled', credit_block = 'rejected', cancellation_reason = 'Not paid',
				cancelled_at = now(), cancelled_by = $2, cancelled_by_name = 'Ruth Receivables', credit_block_gross = 1, version = version + 1
				WHERE id = $1`, s.order, s.actor))...)
		}, "the record of its credit block is written when it is blocked"},
		{"the record's time changed by a change", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(`INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version,
				net_amount_before, net_amount_after, credit_block_before, credit_block_after, items, created_by)
				VALUES ($1, gen_random_uuid(), $2, 1, 3, 100, 100, 'blocked', 'blocked', '[]', $1)`, s.tenant, s.order),
				step(`UPDATE sales.sales_order SET changes = 1, credit_blocked_at = now(), version = version + 1 WHERE id = $1`, s.order))...)
		}, "the record of its credit block is written when it is blocked"},
		{"rejected", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(blockCancel, s.order, "rejected", s.actor))...)
		}, ""},
		{"a blocked order cancelled, its block kept", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(blockCancel, s.order, "blocked", s.actor))...)
		}, ""},
		{"an order without a block rejected", func(tx pgx.Tx, s blockScene) error {
			return all(tx, append(blockDraft(s), step(blockConfirm, s.order, "none", nil, nil, nil), step(blockCancel, s.order, "rejected", s.actor))...)
		}, "only a draft changes"},
		{"a released order rejected", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(blockRelease, s.order, s.actor), step(blockCancel, s.order, "rejected", s.actor))...)
		}, "only a draft changes"},
		{"a draft rejected", func(tx pgx.Tx, s blockScene) error {
			return all(tx, append(blockDraft(s), step(blockCancel, s.order, "rejected", s.actor))...)
		}, "only a draft changes"},
		{"rejected and kept confirmed", func(tx pgx.Tx, s blockScene) error {
			return all(tx, blockedOrder(s, step(`UPDATE sales.sales_order SET credit_block = 'rejected', version = version + 1 WHERE id = $1`, s.order))...)
		}, "only a draft changes"},
		{"a confirmed order written rejected", func(tx pgx.Tx, s blockScene) error {
			return all(tx, step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency,
				payment_term_code, net_amount, status, credit_block, credit_blocked_at, created_by, updated_by)
				VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'confirmed', 'rejected', now(), $1, $1)`,
				s.tenant, s.order))
		}, "sales_order_credit_rejected"},
		{"an unknown block", func(tx pgx.Tx, s blockScene) error {
			return all(tx, append(blockDraft(s), step(blockConfirm, s.order, "refused", nil, nil, nil))...)
		}, "sales_order_credit_block_check"},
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

// TestSalesOrderCreditBlockRecordKept (migration 000527): the record of
// a block an application gives is kept as given and survives the order's
// rejection; one given without a time is dated by its transaction; a
// release clears it, and a block after the release records the new one.
func TestSalesOrderCreditBlockRecordKept(t *testing.T) {
	need(t)
	type record struct {
		block        string
		at           *time.Time
		gross, local *int64
	}
	read := func(tx pgx.Tx, order uuid.UUID) (record, error) {
		var r record
		return r, tx.QueryRow(t.Context(), `SELECT credit_block, credit_blocked_at, credit_block_gross, credit_block_gross_local
			FROM sales.sales_order WHERE id = $1`, order).Scan(&r.block, &r.at, &r.gross, &r.local)
	}
	at, _ := time.Parse(time.RFC3339, blockAt)
	t.Run("given, then rejected", func(t *testing.T) {
		s := blockScene{tenant: id(), order: id(), actor: id()}
		var got record
		if err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			err := all(tx, blockedOrder(s, step(blockCancel, s.order, "rejected", s.actor))...)
			if err == nil {
				got, err = read(tx, s.order)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if got.at == nil || !got.at.Equal(at) {
			t.Errorf("credit_blocked_at: got %v, want %v", got.at, at)
		}
		if got.gross == nil || got.local == nil || *got.gross != 11900 || *got.local != 11900 {
			t.Errorf("the amounts: got %v and %v, want 11900 and 11900", got.gross, got.local)
		}
	})
	t.Run("dated by the transaction, released, blocked again", func(t *testing.T) {
		s := blockScene{tenant: id(), order: id(), actor: id()}
		var old, released, again record
		var now time.Time
		if err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			err := all(tx, append(blockDraft(s), step(`UPDATE sales.sales_order SET status = 'confirmed', credit_block = 'blocked', version = version + 1
				WHERE id = $1`, s.order))...)
			if err == nil {
				err = tx.QueryRow(t.Context(), `SELECT now()`).Scan(&now)
			}
			if err == nil {
				old, err = read(tx, s.order)
			}
			if err == nil {
				err = all(tx, step(blockRelease, s.order, s.actor))
			}
			if err == nil {
				released, err = read(tx, s.order)
			}
			if err == nil {
				err = all(tx, step(`INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, net_amount_before,
					net_amount_after, credit_block_before, credit_block_after, items, created_by)
					VALUES ($1, gen_random_uuid(), $2, 1, 4, 100, 100, 'released', 'blocked', '[]', $1)`, s.tenant, s.order),
					step(`UPDATE sales.sales_order SET changes = 1, credit_block = 'blocked', credit_blocked_at = $2, credit_block_gross = 5,
						credit_block_gross_local = 4, credit_released_by = NULL, credit_released_by_name = NULL, credit_released_at = NULL,
						version = version + 1 WHERE id = $1`, s.order, blockAt))
			}
			if err == nil {
				again, err = read(tx, s.order)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if old.at == nil || !old.at.Equal(now) || old.gross != nil || old.local != nil {
			t.Errorf("a block written without its record: got %v, %v, %v; want the transaction's time %v and no amounts", old.at, old.gross, old.local, now)
		}
		if released.block != "released" || released.at != nil || released.gross != nil || released.local != nil {
			t.Errorf("released: got %s with %v, %v, %v; want released with no record", released.block, released.at, released.gross, released.local)
		}
		if again.at == nil || !again.at.Equal(at) || again.gross == nil || *again.gross != 5 || again.local == nil || *again.local != 4 {
			t.Errorf("blocked again: got %v, %v, %v; want %v, 5 and 4", again.at, again.gross, again.local, at)
		}
	})
}

// TestSalesOrderCreditBlockBackfilled (migrations 000527, 000528): an
// order blocked before the migration is dated by the latest audit record
// of the confirmation or change that checked its credit and blocked it,
// or, without one, by its last update; its amounts stay absent. An order
// without a block gets no record. The downs revert the columns.
func TestSalesOrderCreditBlockBackfilled(t *testing.T) {
	conn := emptyDatabase(t)
	ctx := t.Context()
	up := migrateBefore(t, conn, "000527_sales_credit_block_worklist")
	validate := migrationNamed(t, "000528_validate_sales_credit_block_worklist")
	tenant, audited, unaudited, free := id(), id(), id(), id()
	audit := `INSERT INTO audit.audit_event (tenant_id, occurred_at, seq, actor_id, actor_kind, action, object_type, object_id, outcome, detail, hash)
		VALUES ($1, $2, $3, $1, 'human', $4, 'sales.sales_order', $5, 'success', $6::jsonb, decode(repeat('00', 32), 'hex'))`
	order := func(o uuid.UUID, number, block string) []stmt {
		return []stmt{
			step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency, payment_term_code,
				net_amount, status, created_by, updated_by) VALUES ($1, $2, $3, gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100,
				'draft', $1, $1)`, tenant, o, number),
			step(`UPDATE sales.sales_order SET status = 'confirmed', credit_block = $2, version = version + 1 WHERE id = $1`, o, block),
		}
	}
	checked := `{"credit_block": "blocked", "credit_check": {"has_limit": true}}`
	inTenant(t, conn, tenant, func(tx pgx.Tx) error {
		rows := append(append(order(audited, "SO1", "blocked"), order(unaudited, "SO2", "blocked")...), order(free, "SO3", "none")...)
		return all(tx, append(rows,
			step(audit, tenant, "2026-03-10T09:00:00Z", 1, "sales.sales_order.confirm", audited, `{"credit_block": "none", "credit_check": {"has_limit": true}}`),
			step(audit, tenant, "2026-03-11T09:00:00Z", 2, "sales.sales_order.change", audited, checked),
			// a change of the order blocked already checks nothing
			step(audit, tenant, "2026-03-12T09:00:00Z", 3, "sales.sales_order.change", audited, `{"credit_block": "blocked"}`),
			step(audit, tenant, "2026-03-13T09:00:00Z", 4, "sales.sales_order.cancel", audited, checked))...)
	})
	if _, err := migrate(ctx, conn, []Migration{up, validate}); err != nil {
		t.Fatal(err)
	}
	dated := func(o uuid.UUID) (at *time.Time, updated time.Time, gross *int64) {
		if err := conn.QueryRow(ctx, `SELECT credit_blocked_at, updated_at, credit_block_gross FROM sales.sales_order WHERE id = $1`, o).
			Scan(&at, &updated, &gross); err != nil {
			t.Fatal(err)
		}
		return at, updated, gross
	}
	want, _ := time.Parse(time.RFC3339, "2026-03-11T09:00:00Z")
	if at, _, gross := dated(audited); at == nil || !at.Equal(want) || gross != nil {
		t.Errorf("the audited order: got %v with amount %v, want %v, the change that blocked it, and no amount", at, gross, want)
	}
	if at, updated, _ := dated(unaudited); at == nil || !at.Equal(updated) {
		t.Errorf("the order the trail does not date: got %v, want its last update %v", at, updated)
	}
	if at, _, _ := dated(free); at != nil {
		t.Errorf("the order without a block: got %v, want no record", at)
	}
	for _, m := range []Migration{validate, up} {
		if _, err := conn.Exec(ctx, m.Down); err != nil {
			t.Fatalf("the down of %s: %v", m.Name, err)
		}
	}
}

// TestSalesOrderCreditBlockDownRefused (migrations 000528, 000527): the
// down of 000528 applies, and that of 000527 refuses while an order's block
// is rejected, which the previous version cannot hold.
func TestSalesOrderCreditBlockDownRefused(t *testing.T) {
	need(t)
	s := blockScene{tenant: id(), order: id(), actor: id()}
	ctx := t.Context()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	written := append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())},
		blockedOrder(s, step(blockCancel, s.order, "rejected", s.actor))...)
	if err := all(tx, written...); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"000528_validate_sales_credit_block_worklist", "000527_sales_credit_block_worklist"} {
		if name == "000527_sales_credit_block_worklist" {
			failsWith(t, exec(tx, migrationNamed(t, name).Down), "sales_order_credit_block_check")
			continue
		}
		if err := exec(tx, migrationNamed(t, name).Down); err != nil {
			t.Fatalf("the down of %s: %v", name, err)
		}
	}
}
