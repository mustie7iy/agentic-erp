package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// underDeliveryOrder is a draft purchase order of the fixture with an
// item of 10 EA whose under-delivery tolerance is pct.
func underDeliveryOrder(f fixture, pct string) []stmt {
	po := id()
	return []stmt{
		step(`INSERT INTO procurement.purchase_order (tenant_id, id, document_number, legal_entity_id, supplier_id, currency, order_date, payment_term_code,
				status, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, 'USD', '2026-08-01', 'NT30', 'draft', $6, $6)`, f.tenant, po, po.String()[24:], f.entity, f.supplier, f.actor),
		step(`INSERT INTO procurement.purchase_order_item (tenant_id, purchase_order_id, item_no, description, quantity, uom_code, unit_price, account_id,
				under_delivery_pct)
			VALUES ($1, $2, 1, 'Paper', 10, 'EA', 250, $3, $4::numeric)`, f.tenant, po, f.expense, pct),
	}
}

// TestUnderDeliveryTolerance (S1e3, migration 000509; ADR-0082 As built
// S1e3): an order item's under-delivery tolerance is a percentage from 0
// to 100, 0 when none is given.
func TestUnderDeliveryTolerance(t *testing.T) {
	need(t)
	f := newFixture(t)
	for _, c := range []struct {
		name, pct string
		want      string // empty: allowed
	}{
		{"none", "0", ""},
		{"a fraction", "2.5", ""},
		{"all", "100", ""},
		{"below zero", "-0.000001", "purchase_order_item_under_delivery_pct_check"},
		{"above all", "100.000001", "purchase_order_item_under_delivery_pct_check"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := asApp(t, f.tenant, func(tx pgx.Tx) error { return all(tx, underDeliveryOrder(f, c.pct)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
	t.Run("the default", func(t *testing.T) {
		po := id()
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			return all(tx, step(`INSERT INTO procurement.purchase_order (tenant_id, id, document_number, legal_entity_id, supplier_id, currency, order_date,
					payment_term_code, status, created_by, updated_by)
				VALUES ($1, $2, $3, $4, $5, 'USD', '2026-08-01', 'NT30', 'draft', $6, $6)`, f.tenant, po, po.String()[24:], f.entity, f.supplier, f.actor),
				step(`INSERT INTO procurement.purchase_order_item (tenant_id, purchase_order_id, item_no, description, quantity, uom_code, unit_price, account_id)
				VALUES ($1, $2, 1, 'Paper', 10, 'EA', 250, $3)`, f.tenant, po, f.expense))
		})
		var got string
		if err := asApp(t, f.tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT trim_scale(under_delivery_pct)::text FROM procurement.purchase_order_item WHERE purchase_order_id = $1`,
				po).Scan(&got)
		}); err != nil {
			t.Fatal(err)
		}
		if got != "0" {
			t.Errorf("under-delivery tolerance: got %s, want 0", got)
		}
	})
}

// TestUnderDeliveryDownRefused: 000509's down migration refuses to drop
// the under-delivery tolerances items carry (06 §6.4: a down migration
// loses no data), reading every tenant's rows.
func TestUnderDeliveryDownRefused(t *testing.T) {
	need(t)
	f := newFixture(t)
	downRefused(t, migrationNamed(t, "000509_under_delivery_tolerance").Down, f.tenant, underDeliveryOrder(f, "5"),
		"purchase order items with an under-delivery tolerance exist")
}
