package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestSalesPriceFixedAmountRules (V265, migration 000609; ADR-0067 §11,
// As built V265): a fixed amount is a record of a condition type with a
// currency and an amount more than zero and nothing of a price or a
// discount; it has no scale; a price and a discount stay as they were and
// take no amount.
func TestSalesPriceFixedAmountRules(t *testing.T) {
	need(t)
	const record = `INSERT INTO sales.price (tenant_id, id, legal_entity_id, item_key, condition_type, uom_code, currency, unit_price, price_unit,
		percent, amount, valid_from, scale_basis, scale_uom_code, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'BRACKET-M8', $3, $4, $5, $6, $7, $8::numeric, $9, '2026-03-10', $10, $11, $1)`
	type scene struct{ tenant, company uuid.UUID }
	str := func(s string) *string { return &s }
	num := func(n int64) *int64 { return &n }
	var none *string
	var no *int64
	// fixed is a fixed amount of 25.00 EUR of the type given, with what
	// else is given.
	fixed := func(s scene, condition, unit *string, unitPrice, priceUnit *int64, percent *string, amount *int64) stmt {
		return step(record, s.tenant, s.company, condition, unit, "EUR", unitPrice, priceUnit, percent, amount, none, none)
	}
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s scene) error
		want string // empty: allowed
	}{
		{"a fixed discount and a flat fee", func(tx pgx.Tx, s scene) error {
			return all(tx, fixed(s, str("KF00"), none, no, no, none, num(2500)), fixed(s, str("ZFEE"), none, no, no, none, num(1)))
		}, ""},
		{"a price and a discount as before", func(tx pgx.Tx, s scene) error {
			return all(tx, step(record, s.tenant, s.company, none, "EA", "EUR", num(1250), num(1), none, no, none, none),
				step(record, s.tenant, s.company, "K007", none, none, no, no, "5", no, none, none))
		}, ""},
		{"an amount of zero", func(tx pgx.Tx, s scene) error { return all(tx, fixed(s, str("KF00"), none, no, no, none, num(0))) }, "price_amount_positive"},
		{"a negative amount", func(tx pgx.Tx, s scene) error { return all(tx, fixed(s, str("KF00"), none, no, no, none, num(-1))) }, "price_amount_positive"},
		{"a fixed amount without a type", func(tx pgx.Tx, s scene) error { return all(tx, fixed(s, none, none, no, no, none, num(2500))) }, "price_or_percent"},
		{"a fixed amount without a currency", func(tx pgx.Tx, s scene) error {
			return all(tx, step(record, s.tenant, s.company, "KF00", none, none, no, no, none, num(2500), none, none))
		}, "price_or_percent"},
		{"a fixed amount with a unit", func(tx pgx.Tx, s scene) error {
			return all(tx, fixed(s, str("KF00"), str("EA"), no, no, none, num(2500)))
		}, "price_or_percent"},
		{"a fixed amount with a price", func(tx pgx.Tx, s scene) error {
			return all(tx, fixed(s, str("KF00"), none, num(1250), no, none, num(2500)))
		}, "price_or_percent"},
		{"a fixed amount with a price unit", func(tx pgx.Tx, s scene) error {
			return all(tx, fixed(s, str("KF00"), none, no, num(1), none, num(2500)))
		}, "price_or_percent"},
		{"a fixed amount with a percent", func(tx pgx.Tx, s scene) error {
			return all(tx, fixed(s, str("KF00"), none, no, no, str("5"), num(2500)))
		}, "price_or_percent"},
		{"a price with an amount", func(tx pgx.Tx, s scene) error {
			return all(tx, step(record, s.tenant, s.company, none, "EA", "EUR", num(1250), num(1), none, num(2500), none, none))
		}, "price_or_percent"},
		{"a discount with an amount", func(tx pgx.Tx, s scene) error {
			return all(tx, step(record, s.tenant, s.company, "K007", none, none, no, no, "5", num(2500), none, none))
		}, "price_or_percent"},
		{"a fixed amount with a scale", func(tx pgx.Tx, s scene) error {
			return all(tx, step(record, s.tenant, s.company, "KF00", none, "EUR", no, no, none, num(2500), "quantity", "EA"))
		}, "price_amount_unscaled"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), company: id()}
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

// TestSalesPriceFixedAmountDown (V265, migration 000609's down; review
// round 2): the revert is refused, before it changes anything, while a
// fixed amount is recorded: records are never deleted, and the previous
// version would read it as a price without a price.
func TestSalesPriceFixedAmountDown(t *testing.T) {
	need(t)
	tenant := id()
	downRefused(t, migrationNamed(t, "000609_sales_price_fixed_amount").Down, tenant, []stmt{
		step(`INSERT INTO sales.price (tenant_id, id, legal_entity_id, item_key, condition_type, currency, amount, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), gen_random_uuid(), 'BRACKET-M8', 'KF00', 'EUR', 2500, '2026-03-10', $1)`, tenant),
	}, "price_fixed_amounts_kept")
}
