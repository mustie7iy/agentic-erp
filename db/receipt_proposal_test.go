package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestReceiptProposals (migration 000687, V008): a receipt proposal is
// made open, for more than zero, by a rule the rules have, in a
// confidence class, with a reason and a signature; a receipt has one open
// proposal. It is decided once: accepted naming its incoming payment,
// rejected with a reason, or superseded with neither, each with when and
// by whom; what was proposed never changes and a decided proposal is
// fixed. Its items are its own, once each, numbered 1 to 999, each a
// line of an entry, never zero, never changed or deleted.
func TestReceiptProposals(t *testing.T) {
	need(t)
	f := newFixture(t)
	const signature = "'0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef'"
	insert := func(row, receipt uuid.UUID, amount int, rule, confidence, reason, status string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.receipt_proposal (tenant_id, id, legal_entity_id, receipt_entry_year, receipt_entry_id, customer_id, currency,
				amount, rule, confidence, reason, signature, status, created_by, updated_by) VALUES ($1, $2, $3, 2026, $4, $5, 'USD', $6, $7, $8, $9, `+signature+`,
				$10, $11, $11)`, f.tenant, row, f.entity, receipt, f.supplier, amount, rule, confidence, reason, status, f.actor)
		}
	}
	update := func(row uuid.UUID, set string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `UPDATE receivables.receipt_proposal SET `+set+`, version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, row)
		}
	}
	item := func(proposal uuid.UUID, no, amount int, entry uuid.UUID) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.receipt_proposal_item (tenant_id, proposal_id, item_no, fiscal_year, journal_entry_id, line_no, amount)
				VALUES ($1, $2, $3, 2026, $4, 1, $5)`, f.tenant, proposal, no, entry, amount)
		}
	}
	open, rejected, receipt, entry := id(), id(), id(), id()
	decide := "decided_at = now(), decided_by = '" + f.actor.String() + "'"
	mustApp(t, f.tenant, insert(open, receipt, 100, "amount", "low", "The only item of the amount.", "open"))
	mustApp(t, f.tenant, item(open, 1, 100, entry))
	mustApp(t, f.tenant, insert(rejected, id(), 100, "payer_amount", "medium", "The payer's item.", "open"))
	mustApp(t, f.tenant, update(rejected, "status = 'rejected', decision_reason = 'Not theirs', "+decide))
	for _, c := range []struct {
		name   string
		insert func(tx pgx.Tx) error
		fails  string
	}{
		{"zero", insert(id(), id(), 0, "amount", "low", "x", "open"), "receipt_proposal_amount_check"},
		{"a rule the rules do not have", insert(id(), id(), 100, "guess", "low", "x", "open"), "receipt_proposal_rule_check"},
		{"a confidence that is no class", insert(id(), id(), 100, "amount", "certain", "x", "open"), "receipt_proposal_confidence_check"},
		{"a blank reason", insert(id(), id(), 100, "amount", "low", " ", "open"), "receipt_proposal_reason_check"},
		{"rejected first", insert(id(), id(), 100, "amount", "low", "x", "rejected"), "receipt_proposal_lifecycle"},
		{"a second open one for the receipt", insert(id(), receipt, 100, "amount", "low", "x", "open"), "receipt_proposal_open"},
		{"a signature that is no hash", func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.receipt_proposal (tenant_id, id, legal_entity_id, receipt_entry_year, receipt_entry_id, customer_id, currency,
				amount, rule, confidence, reason, signature, status, created_by, updated_by) VALUES ($1, $2, $3, 2026, $4, $5, 'USD', 100, 'amount', 'low', 'x', 'abc',
				'open', $6, $6)`, f.tenant, id(), f.entity, id(), f.supplier, f.actor)
		}, "receipt_proposal_signature_check"},
		{"an item twice", item(open, 2, 100, entry), "receipt_proposal_item_once"},
		{"an item of nothing", item(open, 3, 0, id()), "receipt_proposal_item_amount_check"},
		{"an item numbered 0", item(open, 0, 100, id()), "receipt_proposal_item_no_check"},
		{"an item numbered 1000", item(open, 1000, 100, id()), "receipt_proposal_item_no_check"},
		{"an item on line 0", func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.receipt_proposal_item (tenant_id, proposal_id, item_no, fiscal_year, journal_entry_id, line_no, amount)
				VALUES ($1, $2, 4, 2026, $3, 0, 100)`, f.tenant, open, id())
		}, "receipt_proposal_item_line_check"},
		{"a reason of 1001 characters", insert(id(), id(), 100, "amount", "low", strings.Repeat("x", 1001), "open"), "receipt_proposal_reason_check"},
		{"an item of no proposal", item(id(), 1, 100, id()), "receipt_proposal_item_proposal_fkey"},
	} {
		t.Run(c.name, func(t *testing.T) { failsOn(t, asApp(t, f.tenant, c.insert), c.fails) })
	}
	for _, c := range []struct {
		name string
		row  uuid.UUID
		set  string
		fail string
	}{
		{"decided without when and by whom", open, "status = 'superseded'", "receipt_proposal_decided"},
		{"decided when, by nobody", open, "status = 'superseded', decided_at = now()", "receipt_proposal_decided"},
		{"decided by somebody, never", open, "status = 'superseded', decided_by = gen_random_uuid()", "receipt_proposal_decided"},
		{"rejected for a reason of 2001 characters", open, "status = 'rejected', decision_reason = repeat('x', 2001), " + decide, "receipt_proposal_decision_reason_check"},
		{"accepted without its payment", open, "status = 'accepted', " + decide, "receipt_proposal_decided"},
		{"accepted by a payment that is none", open, "status = 'accepted', incoming_payment_id = gen_random_uuid(), " + decide, "receipt_proposal_payment_fkey"},
		{"rejected without a reason", open, "status = 'rejected', " + decide, "receipt_proposal_decided"},
		{"rejected for a blank reason", open, "status = 'rejected', decision_reason = ' ', " + decide, "receipt_proposal_decision_reason_check"},
		{"superseded with a reason", open, "status = 'superseded', decision_reason = 'x', " + decide, "receipt_proposal_decided"},
		{"a status it does not have", open, "status = 'applied', " + decide, "receipt_proposal_status_check"},
		{"its amount changed with the decision", open, "status = 'superseded', amount = 50, " + decide, "receipt_proposal_fixed"},
		{"its customer changed with the decision", open, "status = 'superseded', customer_id = gen_random_uuid(), " + decide, "receipt_proposal_fixed"},
		{"its reason changed while open", open, "reason = 'Another'", "receipt_proposal_lifecycle"},
		{"open again once rejected", rejected, "status = 'open', decision_reason = NULL, decided_at = NULL, decided_by = NULL", "receipt_proposal_lifecycle"},
		{"its reason changed once rejected", rejected, "decision_reason = 'Another'", "receipt_proposal_lifecycle"},
		{"superseded once rejected", rejected, "status = 'superseded', decision_reason = NULL", "receipt_proposal_lifecycle"},
	} {
		t.Run(c.name, func(t *testing.T) { failsOn(t, asApp(t, f.tenant, update(c.row, c.set)), c.fail) })
	}
	mustApp(t, f.tenant, update(open, "status = 'superseded', "+decide))
	t.Run("an open one again once the first is decided", func(t *testing.T) {
		mustApp(t, f.tenant, insert(id(), receipt, 100, "amount", "low", "x", "open"))
	})
	t.Run("an item changed", func(t *testing.T) {
		_, err := testDB.Exec(context.Background(), "UPDATE receivables.receipt_proposal_item SET amount = 1 WHERE tenant_id = $1", f.tenant)
		failsWith(t, err, "insert-only")
	})
	t.Run("an item deleted", func(t *testing.T) {
		_, err := testDB.Exec(context.Background(), "DELETE FROM receivables.receipt_proposal_item WHERE tenant_id = $1", f.tenant)
		failsWith(t, err, "insert-only")
	})
	t.Run("a proposal deleted", func(t *testing.T) {
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, "DELETE FROM receivables.receipt_proposal WHERE tenant_id = $1", f.tenant)
		}), "permission denied")
	})
}

// TestReceiptProposalsDownRefused (migration 000687): the down is refused
// while a proposal exists, reading every tenant's rows (06 §6.4: a down
// migration loses no data).
func TestReceiptProposalsDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000687_receipt_proposals").Down
	tenant := id()
	downRefused(t, down, tenant, []stmt{step(`INSERT INTO receivables.receipt_proposal (tenant_id, id, legal_entity_id, receipt_entry_year, receipt_entry_id,
		customer_id, currency, amount, rule, confidence, reason, signature, status, created_by, updated_by) VALUES ($1, gen_random_uuid(), gen_random_uuid(), 2026,
		gen_random_uuid(), gen_random_uuid(), 'USD', 100, 'amount', 'low', 'x', repeat('a', 64), 'open', gen_random_uuid(), gen_random_uuid())`, tenant)},
		"receipt proposals exist")
}

// TestReceiptProposalAssistant (migration 000688, V008, the assistant): a
// proposal of rule assistant names its session and a rule's names none; a
// session proposes once per receipt; the session is part of what was
// proposed, which never changes.
func TestReceiptProposalAssistant(t *testing.T) {
	need(t)
	f := newFixture(t)
	insert := func(row, receipt uuid.UUID, rule string, session *uuid.UUID) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.receipt_proposal (tenant_id, id, legal_entity_id, receipt_entry_year, receipt_entry_id, customer_id, currency,
				amount, rule, confidence, reason, signature, session_id, status, created_by, updated_by) VALUES ($1, $2, $3, 2026, $4, $5, 'USD', 100, $6, 'low',
				'The items add up.', repeat('a', 64), $7, 'open', $8, $8)`, f.tenant, row, f.entity, receipt, f.supplier, rule, session, f.actor)
		}
	}
	session, other, first, receipt := id(), id(), id(), id()
	decide := "decided_at = now(), decided_by = '" + f.actor.String() + "'"
	mustApp(t, f.tenant, insert(first, receipt, "assistant", &session))
	for _, c := range []struct {
		name   string
		change func(tx pgx.Tx) error
		fails  string
	}{
		{"the assistant's without a session", insert(id(), id(), "assistant", nil), "receipt_proposal_assistant"},
		{"a rule's with a session", insert(id(), id(), "amount", &other), "receipt_proposal_assistant"},
		{"its session changed with the decision", func(tx pgx.Tx) error {
			return exec(tx, `UPDATE receivables.receipt_proposal SET status = 'superseded', session_id = $3, `+decide+`, version = version + 1
				WHERE tenant_id = $1 AND id = $2`, f.tenant, first, other)
		}, "receipt_proposal_fixed"},
	} {
		t.Run(c.name, func(t *testing.T) { failsOn(t, asApp(t, f.tenant, c.change), c.fails) })
	}
	// Once the first is decided the receipt may have an open proposal again, but not the same session's.
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return exec(tx, `UPDATE receivables.receipt_proposal SET status = 'superseded', `+decide+`, version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, first)
	})
	t.Run("the session's second for the receipt", func(t *testing.T) {
		failsOn(t, asApp(t, f.tenant, insert(id(), receipt, "assistant", &session)), "receipt_proposal_session")
	})
	t.Run("another session's for the receipt, and the session's for another", func(t *testing.T) {
		mustApp(t, f.tenant, insert(id(), receipt, "assistant", &other))
		mustApp(t, f.tenant, insert(id(), id(), "assistant", &session))
	})
	t.Run("the permission is no approval", func(t *testing.T) {
		var approval bool
		if err := testDB.QueryRow(context.Background(), `SELECT is_approval FROM ref.permission WHERE code = 'receivables.receipt.propose'`).Scan(&approval); err != nil {
			t.Fatal(err)
		}
		if approval {
			t.Error("receivables.receipt.propose: got an approval permission, want none")
		}
	})
}

// TestReceiptProposalAssistantDownRefused (migration 000688): the down is
// refused while an assistant's proposal exists, reading every tenant's
// rows (06 §6.4: a down migration loses no data).
func TestReceiptProposalAssistantDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000688_receipt_proposal_assistant").Down
	tenant := id()
	downRefused(t, down, tenant, []stmt{step(`INSERT INTO receivables.receipt_proposal (tenant_id, id, legal_entity_id, receipt_entry_year, receipt_entry_id,
		customer_id, currency, amount, rule, confidence, reason, signature, session_id, status, created_by, updated_by) VALUES ($1, gen_random_uuid(),
		gen_random_uuid(), 2026, gen_random_uuid(), gen_random_uuid(), 'USD', 100, 'assistant', 'low', 'x', repeat('a', 64), gen_random_uuid(), 'open',
		gen_random_uuid(), gen_random_uuid())`, tenant)}, "receipt proposals exist")
}
