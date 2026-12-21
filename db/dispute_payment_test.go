package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestDisputeCasePayment (migration 000594, V078): a dispute case names
// the incoming payment it was opened from by id and number, both or
// neither, the number 1 to 40 characters; the application cannot change
// either once the case is opened. 000594's down is refused while a case
// names a payment, and with none drops the columns.
func TestDisputeCasePayment(t *testing.T) {
	need(t)
	f := newFixture(t)
	insert := func(row uuid.UUID, payment, number any) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, `INSERT INTO collections.dispute_case (tenant_id, id, legal_entity_id, customer_id, customer_number, fiscal_year, journal_entry_id,
				line_no, document_number, currency, disputed_amount, currency_lc, disputed_amount_lc, reason, status, created_by, updated_by,
				incoming_payment_id, incoming_payment_number)
				VALUES ($1, $2, $3, $4, 'BP1', 2026, gen_random_uuid(), 1, 'DR1', 'EUR', 100, 'EUR', 100, 'Short', 'open', $5, $5, $6, $7)`,
				f.tenant, row, f.entity, f.supplier, f.actor, payment, number)
		}
	}
	// A case has its items by the end of its transaction (TestDisputeCaseRules' disputeCaseItems).
	withItems := func(fn func(tx pgx.Tx) error) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			if err := fn(tx); err != nil {
				return err
			}
			return exec(tx, disputeCaseItems)
		}
	}
	named := id()
	mustApp(t, f.tenant, withItems(insert(named, id(), "IP1")))
	mustApp(t, f.tenant, withItems(insert(id(), nil, nil)))
	for _, c := range []struct {
		name   string
		insert func(tx pgx.Tx) error
		fails  string
	}{
		{"a payment without its number", insert(id(), id(), nil), "dispute_case_payment_check"},
		{"a number without its payment", insert(id(), nil, "IP1"), "dispute_case_payment_check"},
		{"an empty number", insert(id(), id(), ""), "dispute_case_payment_number_check"},
	} {
		t.Run(c.name, func(t *testing.T) { failsOn(t, asApp(t, f.tenant, c.insert), c.fails) })
	}
	t.Run("its payment changed", func(t *testing.T) {
		err := asApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, `UPDATE collections.dispute_case SET incoming_payment_id = gen_random_uuid() WHERE id = $1`, named)
		})
		failsWith(t, err, "permission denied")
	})
	t.Run("reverted", func(t *testing.T) {
		ctx := context.Background()
		tx, err := testDB.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if err := exec(tx, "SET LOCAL session_replication_role = replica"); err != nil { // a closed case's trigger aside: the guard is what is tested
			t.Fatal(err)
		}
		down := migrationNamed(t, "000594_dispute_case_payment").Down
		failsWith(t, savepoint(tx, down), "dispute cases name incoming payments")
		if err := exec(tx, `UPDATE collections.dispute_case SET incoming_payment_id = NULL, incoming_payment_number = NULL`); err != nil { // every test's rows
			t.Fatal(err)
		}
		if err := exec(tx, down); err != nil {
			t.Fatalf("000594's down without a payment named: %v", err)
		}
		var column bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM information_schema.columns WHERE table_schema = 'collections' AND table_name = 'dispute_case'
			AND column_name = 'incoming_payment_id')`).Scan(&column); err != nil {
			t.Fatal(err)
		}
		if column {
			t.Error("after reverting 000594: got incoming_payment_id, want it dropped")
		}
	})
}
