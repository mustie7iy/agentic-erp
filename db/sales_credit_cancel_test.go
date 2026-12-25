package db

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// creditCancel cancels a posted request with the reason on the date.
const creditCancel = `UPDATE sales.credit_memo_request SET status = 'cancelled', cancellation_reason = $2, cancellation_date = $3, reversal_entry_year = 2026,
	reversal_entry_id = gen_random_uuid(), version = version + 1, updated_by = tenant_id WHERE id = $1`

// posted is the scene's request by amount of 60 of billing item 1,
// approved and posted on 26 March, followed by more.
func (s creditScene) posted(more ...stmt) []stmt {
	return s.received(append([]stmt{s.byAmount(), s.amount(s.request, 1, 1, 60), step(creditDecision, s.request, "approved", nil), step(creditPost, s.request)},
		more...)...)
}

// TestCreditMemoRequestCancellation (V307, migration 000668; ADR-0067 As
// built V307): a posted request moves to cancelled once, naming the
// reason, of 1 to 200 characters that are not white space alone, the
// reversal's date, not before it posted, and the reversal's entry, all
// together, and keeping what it posted with; no other request names a
// cancellation, nothing else is cancelled, and a cancelled request never
// changes, by the tables' owner neither; a cancelled request frees what
// it asked for, as a rejected one does.
func TestCreditMemoRequestCancellation(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s creditScene) error
		want string // empty: allowed
	}{
		{"a posted request cancelled", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancel, s.request, "Wrong customer", "2026-03-26"))...)
		}, ""},
		{"a cancelled request frees what it asked for", func(tx pgx.Tx, s creditScene) error {
			second := id()
			return all(tx, s.posted(step(creditCancel, s.request, "Wrong customer", "2026-03-27"), s.header(second, "CR2", nil, "Goodwill", "open", nil),
				s.amount(second, 1, 1, 100))...)
		}, ""},
		{"a posted request still counts", func(tx pgx.Tx, s creditScene) error {
			second := id()
			return all(tx, s.posted(s.header(second, "CR2", nil, "Goodwill", "open", nil), s.amount(second, 1, 1, 41))...)
		}, "credited of 100 billed"},
		{"an approved request cancelled", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.byAmount(), step(creditDecision, s.request, "approved", nil), step(creditCancel, s.request, "x", "2026-03-26"))...)
		}, "only an open one changes"},
		{"an open request cancelled", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.byAmount(), step(creditCancel, s.request, "x", "2026-03-26"))...)
		}, "only an open one changes"},
		{"cancelled twice", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancel, s.request, "x", "2026-03-26"), step(creditCancel, s.request, "y", "2026-03-27"))...)
		}, "only an open one changes"},
		{"cancelled and its posting changed", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(`UPDATE sales.credit_memo_request SET status = 'cancelled', cancellation_reason = 'x', cancellation_date = '2026-03-27',
				reversal_entry_year = 2026, reversal_entry_id = gen_random_uuid(), customer_invoice_number = 'CI9', version = version + 1 WHERE id = $1`, s.request))...)
		}, "only an open one changes"},
		{"a cancelled request posted again, by the tables' owner", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancel, s.request, "x", "2026-03-26"), step(`SET LOCAL ROLE erp_owner`),
				step(`UPDATE sales.credit_memo_request SET status = 'posted', cancellation_reason = NULL, cancellation_date = NULL, reversal_entry_year = NULL,
					reversal_entry_id = NULL WHERE id = $1`, s.request))...)
		}, "only an open one changes"},
		{"cancelled without a reason", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancel, s.request, nil, "2026-03-26"))...)
		}, "credit_memo_request_cancelled"},
		{"a reason of white space", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancel, s.request, " ", "2026-03-26"))...)
		}, "credit_memo_request_cancelled"},
		{"a reason of 201 characters", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancel, s.request, strings.Repeat("x", 201), "2026-03-26"))...)
		}, "credit_memo_request_cancelled"},
		{"cancelled before it posted", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancel, s.request, "x", "2026-03-25"))...)
		}, "credit_memo_request_cancelled"},
		{"cancelled without a date", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancel, s.request, "x", nil))...)
		}, "credit_memo_request_cancelled"},
		{"cancelled without the reversal's entry", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(`UPDATE sales.credit_memo_request SET status = 'cancelled', cancellation_reason = 'x', cancellation_date = '2026-03-26',
				version = version + 1 WHERE id = $1`, s.request))...)
		}, "credit_memo_request_cancelled"},
		{"a posted request naming a cancellation", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(`UPDATE sales.credit_memo_request SET cancellation_reason = 'x' WHERE id = $1`, s.request))...)
		}, "only an open one changes"},
		{"cancelled with its credit memo taken off", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(`UPDATE sales.credit_memo_request SET status = 'cancelled', cancellation_reason = 'x', cancellation_date = '2026-03-26',
				reversal_entry_year = 2026, reversal_entry_id = gen_random_uuid(), customer_invoice_id = NULL, version = version + 1 WHERE id = $1`, s.request))...)
		}, "only an open one changes"},
		{"created cancelled without a posting, by the tables' owner", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(step(`SET LOCAL ROLE erp_owner`), step(`INSERT INTO sales.credit_memo_request (tenant_id, id, document_number, legal_entity_id,
				customer_id, billing_document_id, sales_order_id, request_date, reason, status, cancellation_reason, cancellation_date, reversal_entry_year,
				reversal_entry_id, created_by, updated_by)
				VALUES ($1, $2, 'CR1', $3, $4, $5, $6, '2026-03-25', 'x', 'cancelled', 'x', '2026-03-26', 2026, gen_random_uuid(), $7, $7)`,
				s.tenant, s.request, s.company, s.customer, s.doc, s.order, s.actor))...)
		}, "credit_memo_request_posted"},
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

// TestCreditMemoRequestCancellationRevert (V307, migration 000668's down):
// the revert is refused while a request is cancelled or a credit memo
// entered from a source document is reversed, what the previous version
// cannot hold.
func TestCreditMemoRequestCancellationRevert(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000668_credit_memo_request_cancel").Down
	for _, c := range []struct {
		name  string
		setup func(tx pgx.Tx) error
	}{
		{"a request cancelled", func(tx pgx.Tx) error {
			s := newCreditScene()
			return all(tx, append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())},
				s.posted(step(creditCancel, s.request, "x", "2026-03-26"))...)...)
		}},
		{"a sales credit memo reversed", func(tx pgx.Tx) error {
			tenant := id()
			return all(tx, step(`INSERT INTO receivables.customer_invoice (tenant_id, id, document_number, legal_entity_id, customer_id, kind, invoice_date,
				currency, net_amount, tax_amount, gross_amount, status, created_by, updated_by, source_document_id, source_document_number, posting_date,
				payment_term_code, net_due_date, journal_entry_year, journal_entry_id, reversal_date, reversal_entry_year, reversal_entry_id, reversal_reason)
				VALUES ($1, $1, 'CI1', $1, $1, 'credit_memo', '2026-03-10', 'EUR', 100, 0, 100, 'reversed', $1, $1, gen_random_uuid(), 'CR1', '2026-03-12',
				'NT30', '2026-04-09', 2026, gen_random_uuid(), '2026-03-12', 2026, gen_random_uuid(), 'Wrong customer')`, tenant))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if err := c.setup(tx); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "000668 cannot be reverted")
		})
	}
}

// creditCancelInvoiced cancels a posted request by an additional tax
// invoice named by the id and number given (V307b).
const creditCancelInvoiced = `UPDATE sales.credit_memo_request SET status = 'cancelled', cancellation_reason = 'x', cancellation_date = '2026-03-26',
	reversal_entry_year = 2026, reversal_entry_id = gen_random_uuid(), cancellation_invoice_id = $2, cancellation_invoice_number = $3, version = version + 1,
	updated_by = tenant_id WHERE id = $1`

// TestCreditMemoRequestCancellationInvoice (V307b, migration 000676;
// ADR-0067 As built V307b): a cancelled request may name the additional
// tax invoice its cancellation posted, by id and number together; no
// other request names one, and a cancelled request's never changes.
func TestCreditMemoRequestCancellationInvoice(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s creditScene) error
		want string // empty: allowed
	}{
		{"cancelled by a tax invoice", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancelInvoiced, s.request, id(), "DD1"))...)
		}, ""},
		{"the invoice's id without its number", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancelInvoiced, s.request, id(), nil))...)
		}, "credit_memo_request_cancellation_invoice"},
		{"the invoice's number without its id", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancelInvoiced, s.request, nil, "DD1"))...)
		}, "credit_memo_request_cancellation_invoice"},
		{"a number of 41 characters", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancelInvoiced, s.request, id(), strings.Repeat("9", 41)))...)
		}, "cancellation_invoice_number_check"},
		{"a posted request naming a tax invoice, by the tables' owner", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(`SET LOCAL ROLE erp_owner`), step(`ALTER TABLE sales.credit_memo_request DISABLE TRIGGER USER`),
				step(`UPDATE sales.credit_memo_request SET cancellation_invoice_id = gen_random_uuid(), cancellation_invoice_number = 'DD1' WHERE id = $1`, s.request))...)
		}, "credit_memo_request_cancellation_invoice"},
		{"a cancelled request's tax invoice changed", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(creditCancelInvoiced, s.request, id(), "DD1"),
				step(`UPDATE sales.credit_memo_request SET cancellation_invoice_number = 'DD2' WHERE id = $1`, s.request))...)
		}, "only an open one changes"},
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

// TestCreditMemoRequestCancellationInvoiceRevert (V307b, migration
// 000676's down): the revert is refused while a request names the tax
// invoice its cancellation posted or a debit memo names a reference, what
// the previous version cannot hold.
func TestCreditMemoRequestCancellationInvoiceRevert(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000676_credit_cancel_tax_invoice").Down
	for _, c := range []struct {
		name  string
		setup func(tx pgx.Tx) error
	}{
		{"a request cancelled by a tax invoice", func(tx pgx.Tx) error {
			s := newCreditScene()
			return all(tx, append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())},
				s.posted(step(creditCancelInvoiced, s.request, id(), "DD1"))...)...)
		}},
		{"a debit memo naming a reference", func(tx pgx.Tx) error {
			tenant := id()
			return all(tx, step(`SET LOCAL session_replication_role = replica`), step(`INSERT INTO receivables.customer_invoice (tenant_id, id, document_number, legal_entity_id, customer_id, kind, invoice_date,
				currency, net_amount, tax_amount, gross_amount, status, created_by, updated_by, source_document_id, source_document_number, reference_invoice_id)
				VALUES ($1, $1, 'CI1', $1, $1, 'debit_memo', '2026-03-10', 'EUR', 100, 0, 100, 'draft', $1, $1, gen_random_uuid(), 'CR1', gen_random_uuid())`, tenant))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if err := c.setup(tx); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "000676 cannot be reverted")
		})
	}
}
