package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

const (
	// freeHeader is a request without a billing document: id, number, currency, billing document, sales order, returns order.
	freeHeader = `INSERT INTO sales.credit_memo_request (tenant_id, id, document_number, legal_entity_id, customer_id, billing_document_id,
		sales_order_id, returns_order_id, currency, request_date, reason, status, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $7, $8, $9, $6, '2026-03-25', 'Goodwill', 'open', $10, $10)`
	// freeLine is an item without a billing item: request, number, billing document, description, account, tax code, jurisdiction.
	freeLine = `INSERT INTO sales.credit_memo_request_item (tenant_id, request_id, item_no, billing_document_id, billing_item_no, net_amount,
		description, account_id, tax_code, tax_jurisdiction) VALUES ($1, $2, $3, $4, NULL, 100, $5, $6, $7, $8)`
)

// free is the scene's request without a billing document in the currency,
// naming the billing document, sales order and returns order given (nil
// for none).
func (s creditScene) free(currency, doc, order, returns any) stmt {
	return step(freeHeader, s.tenant, s.request, "CR1", s.company, s.customer, currency, doc, order, returns, s.actor)
}

// freeItem is an item without a billing item of the request.
func (s creditScene) freeItem(no int, doc, description, account, code, jurisdiction any) stmt {
	return step(freeLine, s.tenant, s.request, no, doc, description, account, code, jurisdiction)
}

// TestCreditMemoRequestWithoutDocument (V303, migration 000670; ADR-0067
// As built V303): a request names a billing document with its sales order
// and no currency of its own, or neither and its currency, a known one,
// and a returns order only with a billing document; an item names a
// billing item of its request's document, or, of a request without one,
// its description of 1 to 200 characters not white space alone, its
// account and a tax code with a jurisdiction only with a code; an item
// names a request that exists; a request without a billing document is
// decided and posted as one with one is.
func TestCreditMemoRequestWithoutDocument(t *testing.T) {
	need(t)
	account := id()
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s creditScene) error
		want string // empty: allowed
	}{
		{"a request without a billing document, approved and posted", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.free("EUR", nil, nil, nil), s.freeItem(1, nil, "Goodwill", account, "A1", nil), s.freeItem(2, nil, "Freight", account, nil, nil),
				step(creditDecision, s.request, "approved", nil), step(creditPost, s.request))...)
		}, ""},
		{"without a currency", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.free(nil, nil, nil, nil))...)
		}, "credit_memo_request_document"},
		{"an unknown currency", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.free("XQZ", nil, nil, nil))...)
		}, "credit_memo_request_currency_fkey"},
		{"a sales order without its billing document", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.free("EUR", nil, s.order, nil))...)
		}, "credit_memo_request_document"},
		{"a returns order without a billing document", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.free("EUR", nil, nil, s.returns))...)
		}, "credit_memo_request_document"},
		{"a billing document with a currency of its own", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.free("EUR", s.doc, s.order, nil))...)
		}, "credit_memo_request_document"},
		{"an item without a billing item of a request against a billing document", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.byAmount(), s.freeItem(1, nil, "Goodwill", account, nil, nil))...)
		}, "does not name the billing document its request is for"},
		{"an item of a billing document of a request without one", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.free("EUR", nil, nil, nil), s.amount(s.request, 1, 1, 10))...)
		}, "credit_memo_request_item_request_fkey"},
		{"an item without a description", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.free("EUR", nil, nil, nil), s.freeItem(1, nil, nil, account, nil, nil))...)
		}, "credit_memo_request_item_basis"},
		{"a description of white space", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.free("EUR", nil, nil, nil), s.freeItem(1, nil, " ", account, nil, nil))...)
		}, "credit_memo_request_item_basis"},
		{"an item without an account", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.free("EUR", nil, nil, nil), s.freeItem(1, nil, "Goodwill", nil, nil, nil))...)
		}, "credit_memo_request_item_basis"},
		{"a jurisdiction without a tax code", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.free("EUR", nil, nil, nil), s.freeItem(1, nil, "Goodwill", account, nil, "AE-DU"))...)
		}, "credit_memo_request_item_basis"},
		{"a billing item with a description", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.byAmount(), step(`INSERT INTO sales.credit_memo_request_item (tenant_id, request_id, item_no, billing_document_id,
				billing_item_no, net_amount, description) VALUES ($1, $2, 1, $3, 1, 10, 'x')`, s.tenant, s.request, s.doc))...)
		}, "credit_memo_request_item_basis"},
		{"a billing item with a tax code", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.byAmount(), step(`INSERT INTO sales.credit_memo_request_item (tenant_id, request_id, item_no, billing_document_id,
				billing_item_no, net_amount, tax_code) VALUES ($1, $2, 1, $3, 1, 10, 'A1')`, s.tenant, s.request, s.doc))...)
		}, "credit_memo_request_item_basis"},
		{"an item of no request", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.freeItem(1, nil, "Goodwill", account, nil, nil))...)
		}, "credit_memo_request_item_request_id_fkey"},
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

// TestCreditMemoRequestWithoutDocumentRevert (V303, migration 000670's
// down): the revert is refused while a request without a billing document
// exists, which the previous version cannot hold.
func TestCreditMemoRequestWithoutDocumentRevert(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000670_credit_memo_request_free").Down
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s := newCreditScene()
	if err := all(tx, append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())}, s.received(s.free("EUR", nil, nil, nil))...)...); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "000670 cannot be reverted")
}
