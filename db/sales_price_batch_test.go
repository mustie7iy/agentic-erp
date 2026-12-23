package db

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestSalesPriceBatchRules (V276, migration 000614; ADR-0067 As built
// V276): a price batch is a change, an upload or a take-over from SAP
// (V277, migration 000635) of 1 to 5,000 records for
// a reason that is not white space and at most 200 characters, never
// changed or deleted, by the tables' owner neither; a price record names
// a batch of its tenant or none.
func TestSalesPriceBatchRules(t *testing.T) {
	need(t)
	const batch = `INSERT INTO sales.price_batch (tenant_id, id, legal_entity_id, origin, reason, records, created_by)
		VALUES ($1, $2, gen_random_uuid(), $3, $4, $5, $1)`
	const price = `INSERT INTO sales.price (tenant_id, id, legal_entity_id, item_key, uom_code, currency, unit_price, price_unit, valid_from, created_by, batch_id)
		VALUES ($1, gen_random_uuid(), gen_random_uuid(), 'BRACKET-M8', 'EA', 'EUR', 100, 1, '2026-03-10', $1, $2)`
	ok := func(tenant, id uuid.UUID) stmt { return step(batch, tenant, id, "change", "Price increase", 3) }
	cases := []struct {
		name string
		run  func(tenant, id uuid.UUID) func(pgx.Tx) error
		want string // empty: allowed
	}{
		{"a change and an upload with their records", func(tenant, id uuid.UUID) func(pgx.Tx) error {
			return func(tx pgx.Tx) error {
				other := uuid.New()
				return all(tx, ok(tenant, id), step(batch, tenant, other, "upload", "Price list", 5000), step(price, tenant, id), step(price, tenant, nil))
			}
		}, ""},
		{"a take-over from SAP", batchRow(batch, "sap", "Migration run", 1), ""},
		{"another origin", batchRow(batch, "copy", "r", 1), "price_batch_origin_check"},
		{"a reason of white space", batchRow(batch, "change", " ", 1), "price_batch_reason_check"},
		{"a reason of 201 characters", batchRow(batch, "change", strings.Repeat("x", 201), 1), "price_batch_reason_check"},
		{"no record", batchRow(batch, "change", "r", 0), "price_batch_records_check"},
		{"5,001 records", batchRow(batch, "change", "r", 5001), "price_batch_records_check"},
		{"a record of a batch that does not exist", func(tenant, _ uuid.UUID) func(pgx.Tx) error {
			return func(tx pgx.Tx) error { return all(tx, step(price, tenant, uuid.New())) }
		}, "price_batch_fk"},
		{"a batch changed by the tables' owner", func(tenant, id uuid.UUID) func(pgx.Tx) error {
			return func(tx pgx.Tx) error {
				return all(tx, ok(tenant, id), step(`SET LOCAL ROLE erp_owner`), step(`UPDATE sales.price_batch SET reason = 'other' WHERE id = $1`, id))
			}
		}, "is insert-only"},
		{"a batch deleted by the tables' owner", func(tenant, id uuid.UUID) func(pgx.Tx) error {
			return func(tx pgx.Tx) error {
				return all(tx, ok(tenant, id), step(`SET LOCAL ROLE erp_owner`), step(`DELETE FROM sales.price_batch WHERE id = $1`, id))
			}
		}, "is insert-only"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tenant := id()
			err := asApp(t, tenant, c.run(tenant, id()))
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

// batchRow is a case that inserts one row by the statement, its tenant and id
// first and then the values given.
func batchRow(query string, values ...any) func(tenant, id uuid.UUID) func(pgx.Tx) error {
	return func(tenant, id uuid.UUID) func(pgx.Tx) error {
		return func(tx pgx.Tx) error { return all(tx, step(query, append([]any{tenant, id}, values...)...)) }
	}
}

// TestSalesPriceBatchDown (migration 000614's down): the revert is
// refused, before it changes anything, while a price batch is recorded,
// which would go with its table.
func TestSalesPriceBatchDown(t *testing.T) {
	need(t)
	tenant := id()
	downRefused(t, migrationNamed(t, "000614_sales_price_batch").Down, tenant, []stmt{
		step(`INSERT INTO sales.price_batch (tenant_id, id, legal_entity_id, origin, reason, records, created_by)
			VALUES ($1, gen_random_uuid(), gen_random_uuid(), 'upload', 'Price list', 1, $1)`, tenant),
	}, "price_batches_kept")
}

// TestSalesPriceBatchSAPDown (migration 000635's down, V277): the revert
// is refused, before it changes anything, while a batch taken over from
// SAP is recorded, which the narrower CHECK would not hold.
func TestSalesPriceBatchSAPDown(t *testing.T) {
	need(t)
	tenant := id()
	downRefused(t, migrationNamed(t, "000635_sales_price_batch_sap").Down, tenant, []stmt{
		step(`INSERT INTO sales.price_batch (tenant_id, id, legal_entity_id, origin, reason, records, created_by)
			VALUES ($1, gen_random_uuid(), gen_random_uuid(), 'sap', 'Migration run', 1, $1)`, tenant),
	}, "sap_price_batches_kept")
}
