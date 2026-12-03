package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// An award withdrawn (T82j, migration 000549_rfq_award_withdrawal): a
// withdrawal names the RFQ's award as it stands, once its document is
// cancelled, and is kept; a quotation's outcome is undone only then; the
// RFQ is published again only after both, without its award.

const (
	withdrawalSQL = `INSERT INTO procurement.rfq_award_withdrawal (tenant_id, id, rfq_id, supplier_quotation_id, contract_id, purchase_order_id,
		award_reason, reason, withdrawn_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	cancelContractSQL = `UPDATE procurement.contract SET status = 'cancelled', version = version + 1 WHERE id = $1`
	undoOutcomesSQL   = `UPDATE procurement.supplier_quotation SET status = 'recorded', version = version + 1 WHERE rfq_id = $1 AND status <> 'recorded'`
	republishSQL      = `UPDATE procurement.rfq SET status = 'published', contract_id = NULL, purchase_order_id = NULL, award_reason = NULL,
		version = version + 1 WHERE id = $1`
)

// withdrawalFixture is newOrderAwards with the published RFQ awarded to
// the supplier's quotation as order with a reason, and the other RFQ to
// the supplier's quotation (third) as contract.
type withdrawalFixture struct {
	orderAwardFixture
}

func newWithdrawals(t *testing.T) withdrawalFixture {
	t.Helper()
	f := withdrawalFixture{newOrderAwards(t)}
	mustApp(t, f.tenant, orderAwarding(f.quotation, f.published, f.order, "Delivers in time"))
	mustApp(t, f.tenant, awarding(f.third, f.other, f.contract))
	return f
}

// withdrawing records the withdrawal of the other RFQ's contract award, as
// the application does after cancelling the contract.
func (f withdrawalFixture) withdrawing(reason string) func(tx pgx.Tx) error {
	return func(tx pgx.Tx) error {
		return exec(tx, withdrawalSQL, f.tenant, id(), f.other, f.third, f.contract, nil, nil, reason, f.actor)
	}
}

// withdrawn is the whole withdrawal of the other RFQ's award: the contract
// cancelled, the withdrawal recorded, the outcomes undone and the RFQ
// published again.
func (f withdrawalFixture) withdrawn(tx pgx.Tx) error {
	return all(tx, step(cancelContractSQL, f.contract), step(withdrawalSQL, f.tenant, id(), f.other, f.third, f.contract, nil, nil, "Not needed", f.actor),
		step(undoOutcomesSQL, f.other), step(republishSQL, f.other))
}

// TestRFQAwardWithdrawalRules: what the database refuses of a withdrawal,
// as the application role and, for the triggers' rules, as the owner.
func TestRFQAwardWithdrawalRules(t *testing.T) {
	need(t)
	f := newWithdrawals(t)
	cancelled := func(rest ...stmt) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error { return all(tx, append([]stmt{step(cancelContractSQL, f.contract)}, rest...)...) }
	}
	insert := func(rfq, quotation, contract, order, awardReason any, reason string) stmt {
		return step(withdrawalSQL, f.tenant, id(), rfq, quotation, contract, order, awardReason, reason, f.actor)
	}
	const (
		ofAward      = "names its awarded quotation, its document and its reason"
		notCancelled = "once the document it created is cancelled"
		republished  = "is published again only once its award's withdrawal is recorded and each of its quotations is recorded again"
	)
	for name, c := range map[string]struct {
		do      func(tx pgx.Tx) error
		want    string
		trigger bool
	}{
		"the contract not cancelled": {f.withdrawing("Not needed"), notCancelled, true},
		"a quotation not awarded":    {cancelled(insert(f.other, f.second, f.contract, nil, nil, "R")), ofAward, true},
		"another reason":             {cancelled(insert(f.other, f.third, f.contract, nil, "Cheaper", "R")), ofAward, true},
		"another document": {cancelled(step(cancelOrderSQL, f.otherOrder), insert(f.other, f.third, nil, f.otherOrder, nil, "R")),
			ofAward, true},
		"an RFQ not awarded": {cancelled(insert(f.sourced, f.sourcedQuote, f.contract, nil, nil, "R")), ofAward, true},
		"a blank reason":     {cancelled(insert(f.other, f.third, f.contract, nil, nil, "  ")), "rfq_award_withdrawal_reason_check", false},
		"a reason too long": {cancelled(insert(f.other, f.third, f.contract, nil, nil, strings.Repeat("R", 501))),
			"rfq_award_withdrawal_reason_check", false},
		"an outcome undone without a withdrawal": {cancelled(step(undoOutcomesSQL, f.other)), "undone only with its RFQ's award withdrawn", true},
		"an outcome undone while published":      {twice(f.sourcedQuote, "awarded", "recorded"), "undone only with its RFQ's award withdrawn", true},
		"published without a withdrawal":         {cancelled(step(republishSQL, f.other)), republished, true},
		"published with an outcome left": {func(tx pgx.Tx) error {
			return all(tx, step(cancelContractSQL, f.contract), insert(f.other, f.third, f.contract, nil, nil, "R"), step(republishSQL, f.other))
		}, republished, true},
		"published keeping the contract": {func(tx pgx.Tx) error {
			return all(tx, step(cancelContractSQL, f.contract), insert(f.other, f.third, f.contract, nil, nil, "R"), step(undoOutcomesSQL, f.other),
				step(`UPDATE procurement.rfq SET status = 'published', version = version + 1 WHERE id = $1`, f.other))
		}, "rfq_awarded_to_one_document", false},
		"back to a draft": {cancelled(step(`UPDATE procurement.rfq SET status = 'draft', contract_id = NULL, version = version + 1 WHERE id = $1`, f.other)),
			"stays awarded to its contract or purchase order", true},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, asApp(t, f.tenant, c.do), c.want)
			if c.trigger {
				failsWith(t, asApp(t, f.tenant, asOwner(c.do)), c.want)
			}
		})
	}
}

// TestRFQAwardWithdrawn: the withdrawal the database accepts, for an award
// to a contract and one to an order; the RFQ is awarded again to the
// other supplier and the withdrawal is kept, unchangeable.
func TestRFQAwardWithdrawn(t *testing.T) {
	need(t)
	f := newWithdrawals(t)
	mustApp(t, f.tenant, f.withdrawn)
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, step(cancelOrderSQL, f.order), step(withdrawalSQL, f.tenant, id(), f.published, f.quotation, nil, f.order, "Delivers in time", "Late", f.actor),
			step(undoOutcomesSQL, f.published), step(republishSQL, f.published))
	})
	mustApp(t, f.tenant, awarding(f.second, f.other, f.otherContract))
	var status string
	var withdrawals int
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT (SELECT status FROM procurement.rfq WHERE id = $1),
			(SELECT count(*) FROM procurement.rfq_award_withdrawal WHERE rfq_id IN ($1, $2))`, f.other, f.published).Scan(&status, &withdrawals)
	})
	if status != "awarded" || withdrawals != 2 {
		t.Errorf("the RFQ awarded again and the withdrawals kept: got %s and %d, want awarded and 2", status, withdrawals)
	}
	for name, sql := range map[string]string{
		"changed": `UPDATE procurement.rfq_award_withdrawal SET reason = 'Other' WHERE rfq_id = $1`,
		"deleted": `DELETE FROM procurement.rfq_award_withdrawal WHERE rfq_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			do := func(tx pgx.Tx) error { return exec(tx, sql, f.other) }
			failsWith(t, asApp(t, f.tenant, do), "permission denied")
			failsWith(t, asApp(t, f.tenant, asOwner(do)), "is insert-only")
		})
	}
}

// TestRFQAwardWithdrawalRevert (000549's down): the revert is refused
// while a withdrawn award exists, which the previous version cannot hold.
func TestRFQAwardWithdrawalRevert(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000549_rfq_award_withdrawal").Down
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // the test only reads the refusal; nothing is kept
	tenant := id()
	// The scene without the triggers (the foreign keys' among them).
	if err := all(tx, step(`SET LOCAL session_replication_role = replica`), step(withdrawalSQL, tenant, id(), id(), id(), id(), nil, nil, "R", uuid.New()),
		step(`SET LOCAL session_replication_role = DEFAULT`)); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "000549 cannot be reverted")
}

// TestRFQAwardWithdrawalChecks: a withdrawal names one document, a
// contract or an order, withdrawn once. The checks hold beneath the
// trigger, which refuses these first by the award's single document, so
// they are met with the triggers off.
func TestRFQAwardWithdrawalChecks(t *testing.T) {
	need(t)
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // the test only reads the refusals; nothing is kept
	tenant, contract, order := id(), id(), id()
	insert := func(contract, order any) stmt {
		return step(withdrawalSQL, tenant, id(), id(), id(), contract, order, nil, "R", uuid.New())
	}
	for name, c := range map[string]struct {
		stmts []stmt
		want  string
	}{
		"two documents":              {[]stmt{insert(id(), id())}, "rfq_award_withdrawal_one_document"},
		"no document":                {[]stmt{insert(nil, nil)}, "rfq_award_withdrawal_one_document"},
		"a contract withdrawn twice": {[]stmt{insert(contract, nil), insert(contract, nil)}, "rfq_award_withdrawal_contract_once"},
		"an order withdrawn twice":   {[]stmt{insert(nil, order), insert(nil, order)}, "rfq_award_withdrawal_order_once"},
	} {
		t.Run(name, func(t *testing.T) {
			err := all(tx, append([]stmt{step(`SAVEPOINT one`), step(`SET LOCAL session_replication_role = replica`)}, c.stmts...)...)
			failsWith(t, err, c.want)
			if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT one`); err != nil {
				t.Fatal(err)
			}
		})
	}
}
