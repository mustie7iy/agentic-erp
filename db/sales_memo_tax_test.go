package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// memoPost posts a request as creditPost does, naming the deadline and
// the debit's tax dates given (V303b, V302b).
const memoPost = `UPDATE sales.credit_memo_request SET status = 'posted', posting_date = '2026-03-26', customer_invoice_id = gen_random_uuid(),
	customer_invoice_number = 'CI1', journal_entry_year = 2026, journal_entry_id = gen_random_uuid(), tax_document_deadline = $2,
	original_supply_date = $3, tax_rate_date = $4, tax_reporting_period = $5, version = version + 1, updated_by = tenant_id WHERE id = $1`

// memoHeader is the scene's request of the kind against its billing
// document, open, naming its tax choice and event date (V303b).
const memoHeader = `INSERT INTO sales.credit_memo_request (tenant_id, id, document_number, legal_entity_id, customer_id, billing_document_id,
	sales_order_id, request_date, reason, status, kind, credit_tax, event_date, created_by, updated_by)
	VALUES ($1, $2, 'CR1', $3, $4, $5, $6, '2026-03-25', 'Price', 'open', $7, $8, $9, $10, $10)`

// memo is the scene's request of the kind with its tax choice and event date.
func (s creditScene) memo(kind string, choice, event any) stmt {
	return step(memoHeader, s.tenant, s.request, s.company, s.customer, s.doc, s.order, kind, choice, event, s.actor)
}

// TestMemoTaxRules (V303b, V302b; migrations 000678, 000680; ADR-0067 As
// built V303b, V302b): a credit memo request against a billing document
// may name its tax choice, with_tax or without_tax, and the date of its
// event, not after its request date; posted, the date its tax document
// was due by, never before the event; a posted debit memo request its
// tax dates, the rate date and the period together, the original supply
// never after the rate date; nothing else names them, and a
// cancellation keeps them and the deadline as posted.
func TestMemoTaxRules(t *testing.T) {
	need(t)
	debit := func(s creditScene, more ...stmt) []stmt {
		return s.received(append([]stmt{s.kind("debit_memo", nil), s.amount(s.request, 1, 1, 60), step(creditDecision, s.request, "approved", nil)}, more...)...)
	}
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s creditScene) error
		want string // empty: allowed
	}{
		{"a credit without tax, its event before it, posted with its deadline", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.memo("credit_memo", "without_tax", "2026-03-20"), s.amount(s.request, 1, 1, 60),
				step(creditDecision, s.request, "approved", nil), step(memoPost, s.request, "2026-04-03", nil, nil, nil))...)
		}, ""},
		{"a choice of none of these", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.memo("credit_memo", "half", nil))...)
		}, "credit_memo_request_credit_tax"},
		{"a debit memo request's choice", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.memo("debit_memo", "with_tax", nil))...)
		}, "credit_memo_request_credit_tax"},
		{"an event after the request", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.memo("credit_memo", nil, "2026-03-26"))...)
		}, "credit_memo_request_event_date"},
		{"an open request's deadline, by the tables' owner", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.byAmount(), step(`SET LOCAL ROLE erp_owner`), step(`ALTER TABLE sales.credit_memo_request DISABLE TRIGGER USER`),
				step(`UPDATE sales.credit_memo_request SET tax_document_deadline = '2026-04-08' WHERE id = $1`, s.request))...)
		}, "credit_memo_request_tax_document_deadline"},
		{"a deadline before the event", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.memo("credit_memo", nil, "2026-03-20"), s.amount(s.request, 1, 1, 60), step(creditDecision, s.request, "approved", nil),
				step(memoPost, s.request, "2026-03-19", nil, nil, nil))...)
		}, "credit_memo_request_tax_document_deadline"},
		{"a debit posted with its tax dates", func(tx pgx.Tx, s creditScene) error {
			return all(tx, debit(s, step(memoPost, s.request, nil, "2026-03-10", "2026-03-10", "2026-03"))...)
		}, ""},
		{"a new supply's debit with no original supply", func(tx pgx.Tx, s creditScene) error {
			return all(tx, debit(s, step(memoPost, s.request, nil, nil, "2026-03-26", "2026-03"))...)
		}, ""},
		{"a rate date without its period", func(tx pgx.Tx, s creditScene) error {
			return all(tx, debit(s, step(memoPost, s.request, nil, nil, "2026-03-26", nil))...)
		}, "credit_memo_request_tax_dates"},
		{"an original supply without a rate date", func(tx pgx.Tx, s creditScene) error {
			return all(tx, debit(s, step(memoPost, s.request, nil, "2026-03-10", nil, nil))...)
		}, "credit_memo_request_tax_dates"},
		{"an original supply after the rate date", func(tx pgx.Tx, s creditScene) error {
			return all(tx, debit(s, step(memoPost, s.request, nil, "2026-03-20", "2026-03-10", "2026-03"))...)
		}, "credit_memo_request_tax_dates"},
		{"a period of month 13", func(tx pgx.Tx, s creditScene) error {
			return all(tx, debit(s, step(memoPost, s.request, nil, nil, "2026-03-26", "2026-13"))...)
		}, "tax_reporting_period_check"},
		{"a debit cancelled keeping its tax dates", func(tx pgx.Tx, s creditScene) error {
			return all(tx, debit(s, step(memoPost, s.request, nil, "2026-03-10", "2026-03-10", "2026-03"), step(`UPDATE sales.credit_memo_request SET status = 'cancelled', cancellation_reason = 'x', cancellation_date = '2026-03-27', reversal_entry_year = 2026,
				reversal_entry_id = gen_random_uuid(), version = version + 1, updated_by = tenant_id WHERE id = $1`, s.request))...)
		}, ""},
		{"a debit cancelled with its rate date moved", func(tx pgx.Tx, s creditScene) error {
			return all(tx, debit(s, step(memoPost, s.request, nil, "2026-03-10", "2026-03-10", "2026-03"),
				step(`UPDATE sales.credit_memo_request SET status = 'cancelled', cancellation_reason = 'x', cancellation_date = '2026-03-27', reversal_entry_year = 2026,
				reversal_entry_id = gen_random_uuid(), version = version + 1, updated_by = tenant_id, tax_rate_date = '2026-03-26' WHERE id = $1`, s.request))...)
		}, "only an open one changes"},
		{"a debit cancelled with its period cleared", func(tx pgx.Tx, s creditScene) error {
			return all(tx, debit(s, step(memoPost, s.request, nil, nil, "2026-03-26", "2026-03"),
				step(`UPDATE sales.credit_memo_request SET status = 'cancelled', cancellation_reason = 'x', cancellation_date = '2026-03-27', reversal_entry_year = 2026,
				reversal_entry_id = gen_random_uuid(), version = version + 1, updated_by = tenant_id, tax_rate_date = NULL, tax_reporting_period = NULL WHERE id = $1`, s.request))...)
		}, "only an open one changes"},
		{"a credit cancelled with its deadline moved", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.received(s.memo("credit_memo", nil, "2026-03-20"), s.amount(s.request, 1, 1, 60), step(creditDecision, s.request, "approved", nil),
				step(memoPost, s.request, "2026-04-03", nil, nil, nil), step(`UPDATE sales.credit_memo_request SET status = 'cancelled', cancellation_reason = 'x', cancellation_date = '2026-03-27', reversal_entry_year = 2026,
				reversal_entry_id = gen_random_uuid(), version = version + 1, updated_by = tenant_id, tax_document_deadline = '2026-04-10' WHERE id = $1`, s.request))...)
		}, "only an open one changes"},
		{"a credit's tax dates", func(tx pgx.Tx, s creditScene) error {
			return all(tx, s.posted(step(`UPDATE sales.credit_memo_request SET tax_rate_date = '2026-03-26', tax_reporting_period = '2026-03' WHERE id = $1`,
				s.request))...)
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

// TestMemoTaxRevert (migrations 000678's and 000680's downs): each revert
// is refused while what it added is named, which the previous version
// cannot hold.
func TestMemoTaxRevert(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name, migration, want string
		setup                 func(s creditScene) []stmt
	}{
		{"a request naming its event", "000678_memo_goodwill", "000678 cannot be reverted", func(s creditScene) []stmt {
			return s.received(s.memo("credit_memo", nil, "2026-03-20"))
		}},
		{"a company naming a goodwill account", "000678_memo_goodwill", "000678 cannot be reverted", func(s creditScene) []stmt {
			return []stmt{step(`SET LOCAL session_replication_role = replica`), step(movementTypeKey, s.tenant, "goodwill_expense")}
		}},
		{"a debit naming its tax dates", "000680_debit_memo_tax_dates", "000680 cannot be reverted", func(s creditScene) []stmt {
			return s.received(s.kind("debit_memo", nil), s.amount(s.request, 1, 1, 60), step(creditDecision, s.request, "approved", nil),
				step(memoPost, s.request, nil, nil, "2026-03-26", "2026-03"))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			s := newCreditScene()
			if err := all(tx, append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())}, c.setup(s)...)...); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, migrationNamed(t, c.migration).Down), c.want)
		})
	}
}
