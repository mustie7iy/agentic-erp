package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// orderWithParties inserts a tenant's sales order of the customer with
// the parties given, nil for none stored.
func orderWithParties(tenant, order, customer uuid.UUID, shipTo, billTo, payer *uuid.UUID) stmt {
	return step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency,
		payment_term_code, net_amount, status, created_by, updated_by, ship_to_id, bill_to_id, payer_id)
		VALUES ($1, $2, 'SO9', gen_random_uuid(), $3, '2099-01-01', 'EUR', 'NT30', 100, 'draft', $1, $1, $4, $5, $6)`,
		tenant, order, customer, shipTo, billTo, payer)
}

// TestSalesOrderPartyRules (V251, migration 000601; ADR-0067 As built
// V251): an order stores its ship-to, bill-to and payer parties all
// three or, as one created before V251, none; and they are never changed.
func TestSalesOrderPartyRules(t *testing.T) {
	need(t)
	a, b := id(), id()
	cases := []struct {
		name string
		run  func(tx pgx.Tx, tenant, order uuid.UUID) error
		want string // empty: allowed
	}{
		{"all three", func(tx pgx.Tx, tenant, order uuid.UUID) error {
			return all(tx, orderWithParties(tenant, order, a, &b, &a, &a))
		}, ""},
		{"none, as before V251", func(tx pgx.Tx, tenant, order uuid.UUID) error {
			return all(tx, orderWithParties(tenant, order, a, nil, nil, nil))
		}, ""},
		{"a ship-to party alone", func(tx pgx.Tx, tenant, order uuid.UUID) error {
			return all(tx, orderWithParties(tenant, order, a, &b, nil, nil))
		}, "sales_order_parties_check"},
		{"no payer", func(tx pgx.Tx, tenant, order uuid.UUID) error {
			return all(tx, orderWithParties(tenant, order, a, &b, &a, nil))
		}, "sales_order_parties_check"},
		{"a party changed", func(tx pgx.Tx, tenant, order uuid.UUID) error {
			return all(tx, orderWithParties(tenant, order, a, &a, &a, &a), step(`UPDATE sales.sales_order SET ship_to_id = $1`, b))
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tenant := id()
			err := asApp(t, tenant, func(tx pgx.Tx) error { return c.run(tx, tenant, id()) })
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

// TestSalesOrderPartiesDownRefused (000601): the down refuses, rather
// than drops, an order's party other than its customer, which the
// previous version cannot hold (06 §6.4), and takes parties that are
// each the customer.
func TestSalesOrderPartiesDownRefused(t *testing.T) {
	need(t)
	tenant, customer, other := id(), id(), id()
	down := migrationNamed(t, "000601_sales_order_parties").Down
	downRefused(t, down, tenant, []stmt{orderWithParties(tenant, id(), customer, &other, &customer, &customer)},
		"sales orders name ship-to, bill-to or payer parties other than their customer")
}
