package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestCustomerDownPaymentAccount (migrations 000562 and 000563; ADR-0037
// As built V005): a company's customer_down_payment account takes a
// customer's line exactly when it carries special G/L indicator A, is
// fixed once determined and its removal refused, as the supplier's.
func TestCustomerDownPaymentAccount(t *testing.T) {
	need(t)
	f := newFixture(t)
	dp, customer := id(), id()
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx,
			step(`INSERT INTO ledger.gl_account (tenant_id, id, chart_id, number, name, account_type, reconciliation_kind, status, created_by, updated_by)
				VALUES ($1, $2, $3, '260000', 'Down payments received', 'liability', 'customer', 'active', $4, $4)`, f.tenant, dp, f.chart, f.actor),
			step(`INSERT INTO ledger.company_account (tenant_id, legal_entity_id, account_id, created_by, updated_by) VALUES ($1, $2, $3, $4, $4)`,
				f.tenant, f.entity, dp, f.actor),
			step(`INSERT INTO ledger.account_determination (tenant_id, legal_entity_id, key, account_id, updated_by) VALUES ($1, $2, 'customer_down_payment', $3, $4)`,
				f.tenant, f.entity, dp, f.actor))
	})
	post := func(account uuid.UUID, special any) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			je := id()
			return all(tx,
				step(`INSERT INTO ledger.journal_entry (tenant_id, fiscal_year, id, legal_entity_id, ledger_id, fiscal_period, document_type,
					document_number, document_date, posting_date, currency_tc, currency_lc, currency_gc, rate_tc_lc, rate_lc_gc, source_context, posted_by)
					VALUES ($1,2026,$2,$3,$4,4,'DZ',$5,'2026-04-02','2026-04-02','USD','USD','EUR',1,0.9,'receivables',$6)`,
					f.tenant, je, f.entity, f.ledger, je.String()[24:], f.actor),
				step(`INSERT INTO ledger.journal_line (tenant_id, fiscal_year, journal_entry_id, line_no, legal_entity_id, ledger_id, fiscal_period,
					posting_date, account_id, amount_tc, amount_lc, amount_gc) VALUES ($1,2026,$2,1,$3,$4,4,'2026-04-02',$5,100,100,90)`,
					f.tenant, je, f.entity, f.ledger, f.bank),
				step(`INSERT INTO ledger.journal_line (tenant_id, fiscal_year, journal_entry_id, line_no, legal_entity_id, ledger_id, fiscal_period,
					posting_date, account_id, amount_tc, amount_lc, amount_gc, partner_id, special_gl) VALUES ($1,2026,$2,2,$3,$4,4,'2026-04-02',$5,-100,-100,-90,$6,$7)`,
					f.tenant, je, f.entity, f.ledger, account, customer, special))
		}
	}
	mustApp(t, f.tenant, post(dp, "A"))
	t.Run("without the indicator", func(t *testing.T) {
		failsOn(t, asApp(t, f.tenant, post(dp, nil)), "journal_line_special_gl_account")
	})
	t.Run("changed", func(t *testing.T) {
		failsOn(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, `UPDATE ledger.account_determination SET account_id = $2, version = version + 1 WHERE tenant_id = $1 AND key = 'customer_down_payment'`,
				f.tenant, f.ap)
		}), "account_determination_down_payment_fixed")
	})
	t.Run("removed", func(t *testing.T) {
		failsOn(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO ledger.account_determination_removal (tenant_id, legal_entity_id, key, account_id, removed_by)
				VALUES ($1, $2, 'customer_down_payment', $3, $4)`, f.tenant, f.entity, dp, f.actor)
		}), "account_determination_removal_kept")
	})
}

// downPayment is a customer down payment row of the fixture's company:
// its columns besides the tenant's, the company's and the actor's; a nil
// taxCode for none.
type downPayment struct {
	id          uuid.UUID
	amount, tax int
	taxCode     any
	status      string
}

// TestCustomerDownPayments (migration 000562, V005): a customer down
// payment is requested or received first, for more than zero, with tax
// only with a tax code and below its amount, a jurisdiction only with a
// code; a received one names its receipt, entry and posting date, a
// cancelled one its reason and a reversed one its reversal and reason. It
// moves only from requested to cancelled or received, from received to
// cleared or reversed and from cleared back to received; what was
// requested, and how it was received, never change.
func TestCustomerDownPayments(t *testing.T) {
	need(t)
	f := newFixture(t)
	insert := func(d downPayment) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.down_payment (tenant_id, id, document_number, legal_entity_id, customer_id, currency, amount, tax_code,
				tax_amount, due_date, status, created_by, updated_by) VALUES ($1, $2, gen_random_uuid()::text, $3, $4, 'USD', $5, $6, $7,
				'2026-04-02', $8, $9, $9)`, f.tenant, d.id, f.entity, f.supplier, d.amount, d.taxCode, d.tax, d.status, f.actor)
		}
	}
	requested, received := id(), id()
	receive := `status = 'received', receipt_entry_year = 2026, receipt_entry_id = gen_random_uuid(), entry_year = 2026, entry_id = gen_random_uuid(),
		posting_date = '2026-04-03'`
	update := func(row uuid.UUID, set string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `UPDATE receivables.down_payment SET `+set+`, version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, row)
		}
	}
	mustApp(t, f.tenant, insert(downPayment{id: requested, amount: 10500, taxCode: "S5", tax: 500, status: "requested"}))
	mustApp(t, f.tenant, insert(downPayment{id: received, amount: 10500, taxCode: "S5", tax: 500, status: "requested"}))
	mustApp(t, f.tenant, update(received, receive))
	for _, c := range []struct {
		name   string
		insert func(tx pgx.Tx) error
		fails  string
	}{
		{"zero", insert(downPayment{id: id(), amount: 0, tax: 0, status: "requested"}), "down_payment_amount_check"},
		{"tax without a code", insert(downPayment{id: id(), amount: 100, tax: 10, status: "requested"}), "down_payment_tax"},
		{"tax of the whole amount", insert(downPayment{id: id(), amount: 100, taxCode: "S5", tax: 100, status: "requested"}), "down_payment_tax"},
		{"cancelled first", insert(downPayment{id: id(), amount: 100, tax: 0, status: "cancelled"}), "down_payment_lifecycle"},
		{"received without its entry", insert(downPayment{id: id(), amount: 100, tax: 0, status: "received"}), "down_payment_received"},
		{"a jurisdiction without a code", func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.down_payment (tenant_id, id, document_number, legal_entity_id, customer_id, currency, amount,
				tax_jurisdiction, due_date, status, created_by, updated_by) VALUES ($1, $2, 'X1', $3, $4, 'USD', 100, 'AE-DU', '2026-04-02', 'requested', $5, $5)`,
				f.tenant, id(), f.entity, f.supplier, f.actor)
		}, "down_payment_tax"},
		{"a number twice", func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.down_payment (tenant_id, id, document_number, legal_entity_id, customer_id, currency, amount,
				due_date, status, created_by, updated_by) SELECT $1, $2, document_number, legal_entity_id, customer_id, currency, 100, due_date, 'requested', $3, $3
				FROM receivables.down_payment WHERE tenant_id = $1 AND id = $4`, f.tenant, id(), f.actor, requested)
		}, "down_payment_number"},
	} {
		t.Run(c.name, func(t *testing.T) { failsOn(t, asApp(t, f.tenant, c.insert), c.fails) })
	}
	for _, c := range []struct {
		name string
		row  uuid.UUID
		set  string
		fail string
	}{
		{"cleared while requested", requested, "status = 'cleared'", "down_payment_lifecycle"},
		{"amount changed", requested, "status = 'cancelled', cancel_reason = 'x', amount = 100", "down_payment_fixed"},
		{"cancelled without a reason", requested, "status = 'cancelled'", "down_payment_cancel_reason"},
		{"received without its entry", requested, "status = 'received'", "down_payment_received"},
		{"its receipt changed", received, "receipt_entry_id = gen_random_uuid()", "down_payment_fixed"},
		{"reversed without its reversal", received, "status = 'reversed'", "down_payment_reversed"},
		{"reversed without a reason", received, "status = 'reversed', reversal_entry_year = 2026, reversal_entry_id = gen_random_uuid()", "down_payment_reversed"},
		{"cancelled once received", received, "status = 'cancelled', cancel_reason = 'x'", "down_payment_lifecycle"},
	} {
		t.Run(c.name, func(t *testing.T) { failsOn(t, asApp(t, f.tenant, update(c.row, c.set)), c.fail) })
	}
	mustApp(t, f.tenant, update(received, "status = 'cleared'"))
	mustApp(t, f.tenant, update(received, "status = 'received'"))
	mustApp(t, f.tenant, update(received, "status = 'reversed', reversal_entry_year = 2026, reversal_entry_id = gen_random_uuid(), reversal_reason = 'x'"))
	t.Run("received again once reversed", func(t *testing.T) {
		failsOn(t, asApp(t, f.tenant, update(received, "status = 'received'")), "down_payment_lifecycle")
	})
}

// TestCustomerDownPaymentsRevert: 000563's down leaves the checks
// unvalidated; 000564's down drops the clearings' table first; 000562's
// down is refused while a company names a customer
// down payment account or a down payment exists, and with neither drops
// the table and restores the checks, the key then refused.
func TestCustomerDownPaymentsRevert(t *testing.T) {
	need(t)
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := exec(tx, "SET LOCAL session_replication_role = replica"); err != nil { // foreign keys aside: the checks are what is tested
		t.Fatal(err)
	}
	tenant := id()
	if err := savepoint(tx, movementTypeKey, tenant, "customer_down_payment"); err != nil {
		t.Fatalf("the key after the last migration: %v", err)
	}
	if err := exec(tx, migrationNamed(t, "000563_validate_customer_down_payments").Down); err != nil {
		t.Fatalf("000563's down: %v", err)
	}
	down := migrationNamed(t, "000562_customer_down_payments").Down
	if err := savepoint(tx, down); err == nil {
		t.Fatal("000562's down with the key set: got it reverted, want it refused")
	} else {
		failsWith(t, err, "the previous version cannot hold them")
	}
	// Every test's rows, this tenant's key among them: the guard reads all.
	// 000562's check knows no key of a later migration either (000590's,
	// which other packages' tests commit).
	if err := exec(tx, `DELETE FROM ledger.account_determination WHERE key IN ('customer_down_payment', 'lease_modification_gain', 'lease_modification_loss');
		DELETE FROM receivables.down_payment_clearing;
		DELETE FROM receivables.down_payment`); err != nil {
		t.Fatal(err)
	}
	if err := exec(tx, migrationNamed(t, "000564_customer_down_payment_clearings").Down); err != nil { // the later migration first
		t.Fatalf("000564's down: %v", err)
	}
	if err := exec(tx, down); err != nil {
		t.Fatalf("000562's down without the key: %v", err)
	}
	if err := savepoint(tx, movementTypeKey, tenant, "customer_down_payment"); !violates(err, "account_determination_key_check") {
		t.Errorf("after reverting 000562, the key: got %v, want a violation of account_determination_key_check", err)
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('receivables.down_payment') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Error("after reverting 000562: got receivables.down_payment, want it dropped")
	}
}

// TestCustomerDownPaymentClearings (migration 000564, V005 step 2): a
// clearing takes a received down payment against a posted invoice of its
// company, customer and currency, more than zero with less tax; the
// clearings in force never take more than the down payment, its tax or
// the invoice's gross less its posted credit memos; a clearing only goes from active to reset, naming
// the reversal of its entry.
func TestCustomerDownPaymentClearings(t *testing.T) {
	need(t)
	f := newFixture(t)
	dp, requested := id(), id()
	invoice := func(row uuid.UUID, currency, status string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			if err := exec(tx, `INSERT INTO receivables.customer_invoice (tenant_id, id, document_number, legal_entity_id, customer_id, kind, invoice_date,
				currency, net_amount, tax_amount, gross_amount, status, created_by, updated_by)
				VALUES ($1, $2, $3, $4, $5, 'invoice', '2026-04-05', $6, 5715, 285, 6000, 'draft', $7, $7)`,
				f.tenant, row, row.String()[24:], f.entity, f.supplier, currency, f.actor); err != nil || status == "draft" {
				return err
			}
			return exec(tx, `UPDATE receivables.customer_invoice SET status = 'posted', posting_date = '2026-04-05', payment_term_code = 'NT30',
				net_due_date = '2026-05-05', journal_entry_year = 2026, journal_entry_id = gen_random_uuid(), version = version + 1 WHERE tenant_id = $1 AND id = $2`,
				f.tenant, row)
		}
	}
	posted, other, draft, euros, credited := id(), id(), id(), id(), id()
	for _, do := range []func(tx pgx.Tx) error{
		func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.down_payment (tenant_id, id, document_number, legal_entity_id, customer_id, currency, amount, tax_code,
				tax_amount, due_date, status, created_by, updated_by) VALUES ($1, $2, gen_random_uuid()::text, $3, $4, 'USD', 10500, 'S5', 500,
				'2026-04-02', 'requested', $5, $5), ($1, $6, gen_random_uuid()::text, $3, $4, 'USD', 10500, 'S5', 500, '2026-04-02', 'requested', $5, $5)`,
				f.tenant, dp, f.entity, f.supplier, f.actor, requested)
		},
		func(tx pgx.Tx) error {
			return exec(tx, `UPDATE receivables.down_payment SET status = 'received', receipt_entry_year = 2026, receipt_entry_id = gen_random_uuid(),
				entry_year = 2026, entry_id = gen_random_uuid(), posting_date = '2026-04-03', version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, dp)
		},
		invoice(posted, "USD", "posted"), invoice(other, "USD", "posted"), invoice(draft, "USD", "draft"), invoice(euros, "EUR", "posted"),
		invoice(credited, "USD", "posted"),
		func(tx pgx.Tx) error { // a credit memo of 0.01 against it
			return exec(tx, `INSERT INTO receivables.customer_invoice (tenant_id, id, document_number, legal_entity_id, customer_id, kind, reference_invoice_id,
				invoice_date, currency, net_amount, tax_amount, gross_amount, status, created_by, updated_by, posting_date, payment_term_code, net_due_date,
				journal_entry_year, journal_entry_id) VALUES ($1, gen_random_uuid(), 'CM1', $2, $3, 'credit_memo', $4, '2026-04-05', 'USD', 1, 0, 1, 'posted',
				$5, $5, '2026-04-05', 'NT30', '2026-05-05', 2026, gen_random_uuid())`, f.tenant, f.entity, f.supplier, credited, f.actor)
		},
	} {
		mustApp(t, f.tenant, do)
	}
	clear := func(row, of, against uuid.UUID, amount, tax int, status string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.down_payment_clearing (tenant_id, id, down_payment_id, invoice_id, amount, tax_amount, entry_year, entry_id,
				posting_date, residual, status, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, 2026, gen_random_uuid(), '2026-04-06', true, $7, $8, $8)`,
				f.tenant, row, of, against, amount, tax, status, f.actor)
		}
	}
	first := id()
	mustApp(t, f.tenant, clear(first, dp, posted, 6000, 300, "active"))
	for _, c := range []struct {
		name string
		do   func(tx pgx.Tx) error
		fail string
	}{
		{"zero", clear(id(), dp, other, 0, 0, "active"), "down_payment_clearing_amount_check"},
		{"all of it tax", clear(id(), dp, other, 100, 100, "active"), "down_payment_clearing_tax"},
		{"reset first", clear(id(), dp, other, 100, 5, "reset"), "down_payment_clearing_reset"},
		{"a down payment not received", clear(id(), requested, other, 100, 5, "active"), "down_payment_clearing_invoice"},
		{"a draft", clear(id(), dp, draft, 100, 5, "active"), "down_payment_clearing_invoice"},
		{"another currency", clear(id(), dp, euros, 100, 5, "active"), "down_payment_clearing_invoice"},
		{"more than the invoice", clear(id(), dp, posted, 1, 0, "active"), "down_payment_clearing_exceeds"},
		{"more than the down payment", clear(id(), dp, other, 4501, 200, "active"), "down_payment_clearing_exceeds"},
		{"more than its tax", clear(id(), dp, other, 4500, 201, "active"), "down_payment_clearing_exceeds"},
		{"more than the invoice less its credit memo", clear(id(), dp, credited, 6000, 285, "active"), "down_payment_clearing_exceeds"},
		{"its amount changed", func(tx pgx.Tx) error {
			return exec(tx, `UPDATE receivables.down_payment_clearing SET amount = 5000, version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, first)
		}, "down_payment_clearing_fixed"},
		{"reset without its reversal", func(tx pgx.Tx) error {
			return exec(tx, `UPDATE receivables.down_payment_clearing SET status = 'reset', version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, first)
		}, "down_payment_clearing_reset"},
	} {
		t.Run(c.name, func(t *testing.T) { failsOn(t, asApp(t, f.tenant, c.do), c.fail) })
	}
	mustApp(t, f.tenant, clear(id(), dp, other, 4500, 200, "active"))
	reset := func(tx pgx.Tx) error {
		return exec(tx, `UPDATE receivables.down_payment_clearing SET status = $3, reset_entry_year = 2026, reset_entry_id = gen_random_uuid(),
			version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, first, "reset")
	}
	mustApp(t, f.tenant, reset)
	t.Run("active again", func(t *testing.T) {
		failsOn(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, `UPDATE receivables.down_payment_clearing SET status = 'active', reset_entry_year = NULL, reset_entry_id = NULL,
				version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, first)
		}), "down_payment_clearing_fixed")
	})
	mustApp(t, f.tenant, clear(id(), dp, posted, 6000, 300, "active")) // the reset clearing takes nothing
}

// TestCustomerDownPaymentClearingsRevert: 000564's down is refused while a
// clearing exists and with none drops the table.
func TestCustomerDownPaymentClearingsRevert(t *testing.T) {
	need(t)
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := exec(tx, "SET LOCAL session_replication_role = replica"); err != nil { // foreign keys aside: the guard is what is tested
		t.Fatal(err)
	}
	if err := exec(tx, `INSERT INTO receivables.down_payment_clearing (tenant_id, id, down_payment_id, invoice_id, amount, tax_amount, entry_year, entry_id,
		posting_date, residual, status, created_by, updated_by) VALUES ($1, $1, $1, $1, 1, 0, 2026, $1, '2026-04-06', false, 'active', $1, $1)`, id()); err != nil {
		t.Fatal(err)
	}
	down := migrationNamed(t, "000564_customer_down_payment_clearings").Down
	if err := savepoint(tx, down); err == nil {
		t.Fatal("000564's down with a clearing: got it reverted, want it refused")
	} else {
		failsWith(t, err, "the previous version cannot hold them")
	}
	if err := exec(tx, `DELETE FROM receivables.down_payment_clearing`); err != nil {
		t.Fatal(err)
	}
	if err := exec(tx, down); err != nil {
		t.Fatalf("000564's down without clearings: %v", err)
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('receivables.down_payment_clearing') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Error("after reverting 000564: got receivables.down_payment_clearing, want it dropped")
	}
}
