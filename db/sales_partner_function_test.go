package db

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// partnerFunctionScene is a tenant's customer sales data, whose partner
// functions a case writes.
type partnerFunctionScene struct{ tenant, salesData uuid.UUID }

// salesDataOf inserts the scene's customer sales data.
func salesDataOf(s partnerFunctionScene) stmt {
	return step(`INSERT INTO sales.customer_sales_data (tenant_id, id, legal_entity_id, customer_id, customer_number, created_by, updated_by)
		VALUES ($1, $2, gen_random_uuid(), gen_random_uuid(), 'BP1', $1, $1)`, s.tenant, s.salesData)
}

// partyOf inserts a party of the function from version 1, the default
// when def is true.
func partyOf(s partnerFunctionScene, function string, partner uuid.UUID, number string, def bool) stmt {
	return step(`INSERT INTO sales.customer_partner_function (tenant_id, id, sales_data_id, function, partner_id, partner_number, is_default,
		from_version, created_by) VALUES ($1, gen_random_uuid(), $2, $3, $4, $5, $6, 1, $1)`, s.tenant, s.salesData, function, partner, number, def)
}

// TestCustomerPartnerFunctionRules (V230, migration 000657; ADR-0067 As
// built V230): a partner function of a customer's sales data is ship_to,
// bill_to or payer, names a party by id and a number of 1 to 40
// characters and the version it holds from; of the current set a party
// is named once per function and each function has one default, a
// bill-to party and a payer being always their function's; a row is only
// ended, at a later version, and never deleted; and a tenant's rows are
// its own.
func TestCustomerPartnerFunctionRules(t *testing.T) {
	need(t)
	a, b := id(), id()
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s partnerFunctionScene) error
		want string // empty: allowed
	}{
		{"ship-to parties, a bill-to party and a payer", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "ship_to", a, "BP2", true), partyOf(s, "ship_to", b, "BP3", false),
				partyOf(s, "bill_to", a, "BP2", true), partyOf(s, "payer", b, "BP3", true))
		}, ""},
		{"an unknown function", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "sold_to", a, "BP2", true))
		}, "customer_partner_function_function_check"},
		{"a number of nothing", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "ship_to", a, "", true))
		}, "customer_partner_function_partner_number_check"},
		{"a number of 41 characters", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "ship_to", a, strings.Repeat("9", 41), true))
		}, "customer_partner_function_partner_number_check"},
		{"from version 0", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), step(`INSERT INTO sales.customer_partner_function (tenant_id, id, sales_data_id, function, partner_id,
				partner_number, is_default, from_version, created_by) VALUES ($1, gen_random_uuid(), $2, 'payer', $3, 'BP2', true, 0, $1)`, s.tenant, s.salesData, a))
		}, "customer_partner_function_from_version_check"},
		{"unknown sales data", func(tx pgx.Tx, s partnerFunctionScene) error { return all(tx, partyOf(s, "ship_to", a, "BP2", true)) },
			"customer_partner_function_sales_data"},
		{"a bill-to party not the default", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "bill_to", a, "BP2", false))
		}, "customer_partner_function_single_default"},
		{"a payer not the default", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "payer", a, "BP2", false))
		}, "customer_partner_function_single_default"},
		{"a party twice for a function", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "ship_to", a, "BP2", true), partyOf(s, "ship_to", a, "BP2", false))
		}, "customer_partner_function_once"},
		{"two default ship-to parties", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "ship_to", a, "BP2", true), partyOf(s, "ship_to", b, "BP3", true))
		}, "customer_partner_function_one_default"},
		{"a second payer", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "payer", a, "BP2", true), partyOf(s, "payer", b, "BP3", true))
		}, "customer_partner_function_one_default"},
		{"a set replaced at the next version", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "payer", a, "BP2", true),
				step(`UPDATE sales.customer_partner_function SET until_version = 2`),
				step(`INSERT INTO sales.customer_partner_function (tenant_id, id, sales_data_id, function, partner_id, partner_number, is_default,
					from_version, created_by) VALUES ($1, gen_random_uuid(), $2, 'payer', $3, 'BP2', true, 2, $1)`, s.tenant, s.salesData, a))
		}, ""},
		{"ended at the version it holds from", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "payer", a, "BP2", true), step(`UPDATE sales.customer_partner_function SET until_version = 1`))
		}, "customer_partner_function_until_check"},
		{"the party changed", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "payer", a, "BP2", true), step(`UPDATE sales.customer_partner_function SET partner_id = $1`, b))
		}, "permission denied"},
		{"the default changed", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "ship_to", a, "BP2", true), step(`UPDATE sales.customer_partner_function SET is_default = false`))
		}, "permission denied"},
		{"deleted", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(s, "payer", a, "BP2", true), step(`DELETE FROM sales.customer_partner_function`))
		}, "permission denied"},
		{"another tenant's row", func(tx pgx.Tx, s partnerFunctionScene) error {
			return all(tx, salesDataOf(s), partyOf(partnerFunctionScene{tenant: id(), salesData: s.salesData}, "payer", a, "BP2", true))
		}, "row-level security"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := partnerFunctionScene{tenant: id(), salesData: id()}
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

// TestCustomerPartnerFunctionDownRefused (000657): the down refuses,
// rather than drops, a customer's partner function, which the previous
// version cannot hold (06 §6.4).
func TestCustomerPartnerFunctionDownRefused(t *testing.T) {
	need(t)
	s := partnerFunctionScene{tenant: id(), salesData: id()}
	downRefused(t, migrationNamed(t, "000657_sales_customer_partner_function").Down, s.tenant,
		[]stmt{salesDataOf(s), partyOf(s, "ship_to", id(), "BP2", true)}, "customers' partner functions exist")
}
