package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// kindHeader is a request of the scene's billing document of the kind,
// open, by amount or for the returns order: tenant, id, company,
// customer, billing document, sales order, returns order, kind, actor.
const kindHeader = `INSERT INTO sales.credit_memo_request (tenant_id, id, document_number, legal_entity_id, customer_id, billing_document_id,
	sales_order_id, returns_order_id, request_date, reason, status, kind, created_by, updated_by)
	VALUES ($1, $2, 'CR1', $3, $4, $5, $6, $7, '2026-03-25', 'Price', 'open', $8, $9, $9)`

// kind is the scene's request of the kind, for the returns order (nil: by amount).
func (s creditScene) kind(k string, returns any) stmt {
	return step(kindHeader, s.tenant, s.request, s.company, s.customer, s.doc, s.order, returns, k, s.actor)
}

// TestDebitMemoRequestRules (V302, migration 000672; ADR-0067 As built
// V302): a request is of the kind credit_memo, the default, or
// debit_memo; a debit memo request is for no returns order and its items
// are held to nothing billed, nor do they count against what a credit
// memo request may ask of a billing item.
func TestDebitMemoRequestRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s creditScene) error
		want string // empty: allowed
	}{
		{"a credit memo request by default", func(tx pgx.Tx, s creditScene) error {
			if err := all(tx, s.received(s.byAmount())...); err != nil {
				return err
			}
			var got string
			if err := tx.QueryRow(context.Background(), `SELECT kind FROM sales.credit_memo_request WHERE id = $1`, s.request).Scan(&got); err != nil {
				return err
			}
			if got != "credit_memo" {
				t.Errorf("kind: got %s, want credit_memo", got)
			}
			return nil
		}, ""},
		{"a debit memo request above what was billed, then a credit of the whole billed amount", func(tx pgx.Tx, s creditScene) error {
			other := id()
			return all(tx, s.received(s.kind("debit_memo", nil), s.amount(s.request, 1, 1, 1000000),
				s.header(other, "CR2", nil, "Goodwill", "open", nil), s.amount(other, 1, 1, 100))...)
		}, ""},
		{"a kind of none of these", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.kind("rebate", nil))...)
		}, "credit_memo_request_kind"},
		{"a debit memo request for a returns order", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.kind("debit_memo", s.returns))...)
		}, "credit_memo_request_debit"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newCreditScene()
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

// TestDebitMemoRequestRevert (V302, migration 000672's down): the revert
// is refused while a debit memo request exists, which the previous
// version cannot hold.
func TestDebitMemoRequestRevert(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000672_credit_memo_request_debit").Down
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s := newCreditScene()
	if err := all(tx, append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())},
		s.received(s.kind("debit_memo", nil))...)...); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "000672 cannot be reverted")
}
