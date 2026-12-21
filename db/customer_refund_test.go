package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestCustomerRefunds (migration 000590, V011): a customer refund is
// requested first, for more than zero, a payment method one character, a
// reference not blank, its number once in its company; a cancelled one
// names its reason and a paid one its run, payment, entry and day, all of
// them or none. It moves only from requested to paid or cancelled; what
// was requested, and how it was paid, never change. Its items are its
// own, once each, positive, never changed.
func TestCustomerRefunds(t *testing.T) {
	need(t)
	f := newFixture(t)
	insert := func(row uuid.UUID, amount int, method any, reference any, status string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.customer_refund (tenant_id, id, document_number, legal_entity_id, customer_id, currency, amount,
				payment_method, reference, requested_on, status, created_by, updated_by) VALUES ($1, $2, gen_random_uuid()::text, $3, $4, 'USD', $5, $6, $7,
				'2026-04-02', $8, $9, $9)`, f.tenant, row, f.entity, f.supplier, amount, method, reference, status, f.actor)
		}
	}
	update := func(row uuid.UUID, set string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `UPDATE receivables.customer_refund SET `+set+`, version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.tenant, row)
		}
	}
	item := func(refund uuid.UUID, no, amount int, entry uuid.UUID) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.customer_refund_item (tenant_id, customer_refund_id, item_no, fiscal_year, journal_entry_id, line_no,
				amount, posting_date) VALUES ($1, $2, $3, 2026, $4, 2, $5, '2026-04-01')`, f.tenant, refund, no, entry, amount)
		}
	}
	requested, paid := id(), id()
	pay := `status = 'paid', payment_run_id = gen_random_uuid(), payment_run_number = 'PR1', payment_id = gen_random_uuid(), entry_year = 2026, entry_id = gen_random_uuid(),
		paid_on = '2026-04-03'`
	mustApp(t, f.tenant, insert(requested, 100, "T", "Overpaid", "requested"))
	mustApp(t, f.tenant, insert(paid, 100, nil, nil, "requested"))
	mustApp(t, f.tenant, update(paid, pay))
	entry := id()
	mustApp(t, f.tenant, item(requested, 1, 100, entry))
	for _, c := range []struct {
		name   string
		insert func(tx pgx.Tx) error
		fails  string
	}{
		{"zero", insert(id(), 0, nil, nil, "requested"), "customer_refund_amount_check"},
		{"a word for a method", insert(id(), 100, "wire", nil, "requested"), "customer_refund_payment_method_check"},
		{"a blank reference", insert(id(), 100, nil, " ", "requested"), "customer_refund_reference_check"},
		{"paid first", insert(id(), 100, nil, nil, "paid"), "customer_refund_lifecycle"},
		{"cancelled first", func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.customer_refund (tenant_id, id, document_number, legal_entity_id, customer_id, currency, amount,
				requested_on, status, cancel_reason, created_by, updated_by) VALUES ($1, $2, 'X1', $3, $4, 'USD', 100, '2026-04-02', 'cancelled', 'x', $5, $5)`,
				f.tenant, id(), f.entity, f.supplier, f.actor)
		}, "customer_refund_lifecycle"},
		{"a number twice", func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.customer_refund (tenant_id, id, document_number, legal_entity_id, customer_id, currency, amount,
				requested_on, status, created_by, updated_by) SELECT $1, $2, document_number, legal_entity_id, customer_id, currency, 100, requested_on,
				'requested', $3, $3 FROM receivables.customer_refund WHERE tenant_id = $1 AND id = $4`, f.tenant, id(), f.actor, requested)
		}, "customer_refund_number"},
		{"an item twice", item(requested, 2, 100, entry), "customer_refund_item_once"},
		{"an item of nothing", item(requested, 3, 0, id()), "customer_refund_item_amount_check"},
		{"an item numbered 0", item(requested, 0, 100, id()), "customer_refund_item_item_no_check"},
		{"an item of no refund", item(id(), 1, 100, id()), "customer_refund_item_tenant_id_customer_refund_id_fkey"},
		{"a credit memo of nothing", func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO receivables.customer_refund (tenant_id, id, document_number, legal_entity_id, customer_id, currency, amount,
				requested_on, status, customer_invoice_id, created_by, updated_by) VALUES ($1, $2, 'X2', $3, $4, 'USD', 100, '2026-04-02', 'requested', $5, $6, $6)`,
				f.tenant, id(), f.entity, f.supplier, id(), f.actor)
		}, "customer_refund_invoice_fkey"},
	} {
		t.Run(c.name, func(t *testing.T) { failsOn(t, asApp(t, f.tenant, c.insert), c.fails) })
	}
	for _, c := range []struct {
		name string
		row  uuid.UUID
		set  string
		fail string
	}{
		{"paid without its entry", requested, "status = 'paid'", "customer_refund_paid"},
		{"paid without its run", requested, "status = 'paid', payment_id = gen_random_uuid(), entry_year = 2026, entry_id = gen_random_uuid(), paid_on = '2026-04-03'",
			"customer_refund_paid"},
		{"paid without the run's number", requested,
			"status = 'paid', payment_run_id = gen_random_uuid(), payment_id = gen_random_uuid(), entry_year = 2026, entry_id = gen_random_uuid(), paid_on = '2026-04-03'",
			"customer_refund_paid"},
		{"its entry named while requested", requested,
			"payment_run_id = gen_random_uuid(), payment_id = gen_random_uuid(), entry_year = 2026, entry_id = gen_random_uuid(), paid_on = '2026-04-03'",
			"customer_refund_paid"},
		{"cancelled without a reason", requested, "status = 'cancelled'", "customer_refund_cancel_reason"},
		{"its amount changed", requested, "amount = 50", "customer_refund_fixed"},
		{"its method changed", requested, "payment_method = 'S'", "customer_refund_fixed"},
		{"cancelled once paid", paid, "status = 'cancelled', cancel_reason = 'x'", "customer_refund_lifecycle"},
		{"requested again once paid", paid, "status = 'requested', payment_run_id = NULL, payment_id = NULL, entry_year = NULL, entry_id = NULL, paid_on = NULL",
			"customer_refund_lifecycle"},
		{"its payment changed", paid, "payment_id = gen_random_uuid()", "customer_refund_fixed"},
		{"its credit memo changed", requested, "customer_invoice_id = gen_random_uuid()", "customer_refund_fixed"},
	} {
		t.Run(c.name, func(t *testing.T) { failsOn(t, asApp(t, f.tenant, update(c.row, c.set)), c.fail) })
	}
	mustApp(t, f.tenant, update(requested, "status = 'cancelled', cancel_reason = 'The customer buys again'"))
	t.Run("its reason changed once cancelled", func(t *testing.T) {
		failsOn(t, asApp(t, f.tenant, update(requested, "cancel_reason = 'Another'")), "customer_refund_fixed")
	})
	t.Run("an item changed", func(t *testing.T) {
		_, err := testDB.Exec(context.Background(), "UPDATE receivables.customer_refund_item SET amount = 1 WHERE tenant_id = $1", f.tenant)
		failsWith(t, err, "insert-only")
	})
}

// TestRefundPayments (migrations 000590–000592, V011): a payment of kind
// refund names its refund, and only such a payment names one; a run pays a
// refund once. A refund a run leaves out is excluded once, for a reason a
// refund can have, with an amount, in a run that exists.
func TestRefundPayments(t *testing.T) {
	need(t)
	f := newFixture(t)
	run, refund := id(), id()
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return exec(tx, `INSERT INTO payments.payment_run (tenant_id, id, document_number, legal_entity_id, run_date, due_by, currency, total_amount, status,
			proposed_by, created_by, updated_by) VALUES ($1,$2,'PR1',$3,'2026-07-31','2026-07-31','USD',300,'proposed',$4,$4,$4)`, f.tenant, run, f.entity, f.actor)
	})
	pay := func(kind string, refund any) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO payments.payment (tenant_id, id, payment_run_id, supplier_id, bank_account_id, amount, currency, end_to_end_id, created_by,
				kind, customer_refund_id) VALUES ($1, $2, $3, $4, $5, 100, 'USD', left(md5(random()::text), 20), $6, $7, $8)`,
				f.tenant, id(), run, f.supplier, id(), f.actor, kind, refund)
		}
	}
	exclude := func(refund uuid.UUID, reason string, amount int) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO payments.refund_exclusion (tenant_id, payment_run_id, customer_refund_id, customer_id, reason_code, amount)
				VALUES ($1, $2, $3, $4, $5, $6)`, f.tenant, run, refund, f.supplier, reason, amount)
		}
	}
	mustApp(t, f.tenant, pay("refund", refund))
	mustApp(t, f.tenant, exclude(id(), "customer_blocked", 100))
	for _, c := range []struct {
		name   string
		insert func(tx pgx.Tx) error
		fails  string
	}{
		{"a refund's payment naming none", pay("refund", nil), "payment_customer_refund"},
		{"items naming a refund", pay("items", id()), "payment_customer_refund"},
		{"another kind", pay("rebate", nil), "payment_kind_check"},
		{"a refund twice in a run", pay("refund", refund), "payment_refund_once"},
		{"excluded twice", func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO payments.refund_exclusion (tenant_id, payment_run_id, customer_refund_id, customer_id, reason_code, amount)
				SELECT tenant_id, payment_run_id, customer_refund_id, customer_id, 'no_bank_account', 50 FROM payments.refund_exclusion WHERE tenant_id = $1`, f.tenant)
		}, "refund_exclusion_pkey"},
		{"a supplier's reason", exclude(id(), "supplier_blocked", 100), "refund_exclusion_reason_code_check"},
		{"nothing excluded", exclude(id(), "no_bank_account", 0), "refund_exclusion_amount_check"},
		{"of no run", func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO payments.refund_exclusion (tenant_id, payment_run_id, customer_refund_id, customer_id, reason_code, amount)
				VALUES ($1, $2, $3, $4, 'no_bank_account', 100)`, f.tenant, id(), id(), f.supplier)
		}, "refund_exclusion_tenant_id_payment_run_id_fkey"},
	} {
		t.Run(c.name, func(t *testing.T) { failsOn(t, asApp(t, f.tenant, c.insert), c.fails) })
	}
}

// TestCustomerRefundsRevert: 000592's and 000591's downs undo the index and
// the validation (000593's down first, refused while a refund names a
// credit memo); a reservation is the ledger's payments' or receivables'
// alone; 000590's down is refused while a refund, a refund's payment or
// exclusion or a refund's reservation exists, and with none drops the
// tables and the column and restores the kinds and owners, validated.
func TestCustomerRefundsRevert(t *testing.T) {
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
	f := fixtureIDs()
	if err := exec(tx, `INSERT INTO receivables.customer_refund (tenant_id, id, document_number, legal_entity_id, customer_id, currency, amount,
		requested_on, status, created_by, updated_by, customer_invoice_id) VALUES ($1, $2, 'RF1', $3, $4, 'USD', 100, '2026-04-02', 'requested', $5, $5, $6)`,
		f.tenant, id(), f.entity, f.supplier, f.actor, id()); err != nil {
		t.Fatal(err)
	}
	// 000593's down is refused while a refund names a credit memo (V015).
	memo := migrationNamed(t, "000593_customer_refund_invoice").Down
	failsWith(t, savepoint(tx, memo), "customer refunds name credit memos")
	if err := exec(tx, `UPDATE receivables.customer_refund SET customer_invoice_id = NULL`); err != nil { // the trigger is off in replica mode
		t.Fatal(err)
	}
	if err := exec(tx, memo); err != nil {
		t.Fatalf("000593's down without a credit memo named: %v", err)
	}
	var column bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM information_schema.columns WHERE table_schema = 'receivables' AND table_name = 'customer_refund'
		AND column_name = 'customer_invoice_id')`).Scan(&column); err != nil {
		t.Fatal(err)
	}
	if column {
		t.Error("after reverting 000593: got customer_invoice_id, want it dropped")
	}
	for _, name := range []string{"000592_payment_refund_once", "000591_customer_refunds_validate"} {
		if err := exec(tx, migrationNamed(t, name).Down); err != nil {
			t.Fatalf("%s's down: %v", name, err)
		}
	}
	// A refund holds its items in the ledger: the reservation's owner is
	// receivables or payments, nothing else.
	reserve := func(owner string) error {
		return savepoint(tx, `INSERT INTO ledger.item_reservation (tenant_id, owner_id, fiscal_year, journal_entry_id, line_no, owner_context, owner_reference,
			created_by) VALUES ($1, $2, 2026, $3, 1, $4, 'customer refund RF1', $5)`, f.tenant, id(), id(), owner, f.actor)
	}
	if err := reserve("receivables"); err != nil {
		t.Errorf("a reservation by receivables: %v", err)
	}
	failsOn(t, reserve("sales"), "item_reservation_owner_context_check")
	down := migrationNamed(t, "000590_customer_refunds").Down
	if err := savepoint(tx, down); err == nil {
		t.Fatal("000590's down with a refund: got it reverted, want it refused")
	} else {
		failsWith(t, err, "the previous version cannot hold them")
	}
	// Every test's rows: the guard reads all.
	if err := exec(tx, `DELETE FROM payments.refund_exclusion; DELETE FROM payments.payment WHERE kind = 'refund'; DELETE FROM receivables.customer_refund_item;
		DELETE FROM receivables.customer_refund; DELETE FROM ledger.item_reservation WHERE owner_context = 'receivables'`); err != nil {
		t.Fatal(err)
	}
	if err := exec(tx, down); err != nil {
		t.Fatalf("000590's down without refunds: %v", err)
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('receivables.customer_refund') IS NOT NULL OR to_regclass('payments.refund_exclusion') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Error("after reverting 000590: got its tables, want them dropped")
	}
	for _, c := range []struct{ name, table, want string }{
		{"payment_kind_check", "payments.payment", "CHECK ((kind = ANY (ARRAY['items'::text, 'down_payment'::text])))"},
		{"item_reservation_owner_context_check", "ledger.item_reservation", "CHECK ((owner_context = 'payments'::text))"},
	} {
		var def string
		var validated bool
		if err := tx.QueryRow(ctx, `SELECT pg_get_constraintdef(oid), convalidated FROM pg_constraint WHERE conname = $1 AND conrelid = $2::regclass`,
			c.name, c.table).Scan(&def, &validated); err != nil {
			t.Fatal(err)
		}
		if def != c.want || !validated {
			t.Errorf("after reverting 000590, %s: got %s (validated %t), want %s validated", c.name, def, validated, c.want)
		}
	}
}
