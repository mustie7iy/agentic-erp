package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestIncomingPaymentCreditMemoRules (migration 000652; ADR-0063 As built
// V012): an item's difference credited by a credit memo names the memo,
// its amount and its reason together, the amount more than zero and less
// than the item, which the customer owed (a debit), and never beside a
// residual item, a write-off or a cash discount; the free text only with
// a memo; the memo is a customer invoice of the tenant. Then 000652's down
// is refused while an item names a memo, and runs once none does.
func TestIncomingPaymentCreditMemoRules(t *testing.T) {
	need(t)
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	tenant := id()
	if err := exec(tx, `INSERT INTO receivables.incoming_payment (tenant_id, id, document_number, legal_entity_id, customer_id, receipt_entry_year,
		receipt_entry_id, receipt_account_id, posting_date, currency, amount, clearing_entry_year, clearing_entry_id, created_by)
		VALUES ($1, $1, 'IP1', $1, $1, 2026, gen_random_uuid(), $1, '2026-03-21', 'EUR', 9000, 2026, gen_random_uuid(), $1)`, tenant); err != nil {
		t.Fatal(err)
	}
	failsWith(t, savepoint(tx, `INSERT INTO receivables.incoming_payment_item (tenant_id, incoming_payment_id, item_no, fiscal_year, journal_entry_id,
		line_no, amount, credit_memo_id, credit_memo_amount, credit_memo_reason) VALUES ($1, $1, 1, 2026, gen_random_uuid(), 1, 10000, $2, 1000, 'price_cut')`,
		tenant, id()), "incoming_payment_item_credit_memo_fk")
	if err := exec(tx, "SET LOCAL session_replication_role = replica"); err != nil { // foreign keys aside: the checks are what is tested next
		t.Fatal(err)
	}
	const item = `INSERT INTO receivables.incoming_payment_item (tenant_id, incoming_payment_id, item_no, fiscal_year, journal_entry_id, line_no, amount,
		credit_memo_id, credit_memo_amount, credit_memo_reason, credit_memo_reason_text, residual_amount, residual_line_no, residual_reason,
		write_off_amount, write_off_line_no, write_off_account_id, write_off_reason, cash_discount)
		VALUES ($1, $1, $2, 2026, gen_random_uuid(), 1, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`
	var none *int64
	var noLine *int32
	var noText *string
	var noID *uuid.UUID
	memo, credited, zero, part, line, account := id(), int64(1000), int64(0), int64(100), int32(4), id()
	reason, text, disputed, charges, empty, long, longText := "price_cut", "Agreed by phone", "disputed", "bank_charges", "", strings.Repeat("r", 41),
		strings.Repeat("t", 201)
	plain := func(amount int64, m *uuid.UUID, a *int64, r, x *string) []any {
		return []any{amount, m, a, r, x, none, noLine, noText, none, noLine, noID, noText, none}
	}
	beside := func(f func(args []any)) []any {
		args := plain(10000, &memo, &credited, &reason, noText)
		f(args)
		return args
	}
	cases := []struct {
		name string
		args []any // amount; memo, its amount, reason, text; residual amount, line, reason; write-off amount, line, account, reason; cash discount
		want string
	}{
		{"an item paid in full", plain(10000, noID, none, noText, noText), ""},
		{"a credited difference with its text", plain(10000, &memo, &credited, &reason, &text), ""},
		{"a memo without its amount", plain(10000, &memo, none, &reason, noText), "incoming_payment_item_credit_memo"},
		{"a memo without its reason", plain(10000, &memo, &credited, noText, noText), "incoming_payment_item_credit_memo"},
		{"an amount without a memo", plain(10000, noID, &credited, &reason, noText), "incoming_payment_item_credit_memo"},
		{"a text without a memo", plain(10000, noID, none, noText, &text), "incoming_payment_item_credit_memo"},
		{"a credit of zero", plain(10000, &memo, &zero, &reason, noText), "incoming_payment_item_credit_memo"},
		{"a credit of the whole item", plain(1000, &memo, &credited, &reason, noText), "incoming_payment_item_credit_memo"},
		{"a credit on a credit", plain(-10000, &memo, &credited, &reason, noText), "incoming_payment_item_credit_memo"},
		{"beside a residual", beside(func(a []any) { a[5], a[6], a[7] = &part, &line, &disputed }), "incoming_payment_item_credit_memo"},
		{"beside a write-off", beside(func(a []any) { a[8], a[9], a[10], a[11] = &part, &line, &account, &charges }), "incoming_payment_item_credit_memo"},
		{"beside a cash discount", beside(func(a []any) { a[12] = &part }), "incoming_payment_item_credit_memo"},
		{"an empty reason", plain(10000, &memo, &credited, &empty, noText), "incoming_payment_item_credit_memo_reason_length"},
		{"a reason of 41 characters", plain(10000, &memo, &credited, &long, noText), "incoming_payment_item_credit_memo_reason_length"},
		{"an empty text", plain(10000, &memo, &credited, &reason, &empty), "incoming_payment_item_credit_memo_text_length"},
		{"a text of 201 characters", plain(10000, &memo, &credited, &reason, &longText), "incoming_payment_item_credit_memo_text_length"},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := savepoint(tx, item, append([]any{tenant, int32(i + 1)}, c.args...)...)
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
	down := migrationNamed(t, "000652_incoming_payment_credit_memo").Down
	failsWith(t, savepoint(tx, down), "reverting would lose which memo and why")
	if err := exec(tx, `DELETE FROM receivables.incoming_payment_item WHERE tenant_id = $1 AND credit_memo_id IS NOT NULL`, tenant); err != nil {
		t.Fatal(err)
	}
	if err := exec(tx, down); err != nil {
		t.Fatalf("000652's down without a credited item: %v", err)
	}
}
