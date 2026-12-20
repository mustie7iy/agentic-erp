package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// An order item's catalog item (V219, migrations 000591-000592; ADR-0071
// As built V219).

const (
	catalogOrder = `INSERT INTO procurement.purchase_order (tenant_id, id, document_number, legal_entity_id, supplier_id, currency, order_date,
		payment_term_code, status, created_by, updated_by) VALUES ($1, $2, 'PO1', $3, gen_random_uuid(), 'EUR', '2026-06-15', 'NT30', 'draft', $1, $1)`
	catalogOrderItem = `INSERT INTO procurement.catalog_item (tenant_id, id, legal_entity_id, supplier_id, item_key, description, uom_code, currency,
		unit_price, created_by, updated_by) VALUES ($1, $2, $3, gen_random_uuid(), 'PAPER', 'Paper', 'EA', 'EUR', 500, $1, $1)`
	orderItemOf = `INSERT INTO procurement.purchase_order_item (tenant_id, purchase_order_id, item_no, description, quantity, uom_code, unit_price,
		account_id, account_assignment, catalog_item_id) VALUES ($1, $2, 1, 'Paper', 2, 'EA', 500, gen_random_uuid(), 'none', $3)`
)

// TestPurchaseOrderItemCatalogItem: an order item names no catalog item or
// one that exists in its tenant, and the foreign key is validated.
func TestPurchaseOrderItemCatalogItem(t *testing.T) {
	need(t)
	type scene struct{ tenant, order, entity, catalogItem uuid.UUID }
	for _, c := range []struct {
		name string
		run  func(tx pgx.Tx, s scene) error
		want string // empty: allowed
	}{
		{"an item the buyer entered", func(tx pgx.Tx, s scene) error {
			return all(tx, step(catalogOrder, s.tenant, s.order, s.entity), step(orderItemOf, s.tenant, s.order, nil))
		}, ""},
		{"an item ordered from a catalog item", func(tx pgx.Tx, s scene) error {
			return all(tx, step(catalogOrder, s.tenant, s.order, s.entity), step(catalogOrderItem, s.tenant, s.catalogItem, s.entity),
				step(orderItemOf, s.tenant, s.order, s.catalogItem))
		}, ""},
		{"an item from a catalog item that does not exist", func(tx pgx.Tx, s scene) error {
			return all(tx, step(catalogOrder, s.tenant, s.order, s.entity), step(orderItemOf, s.tenant, s.order, s.catalogItem))
		}, "purchase_order_item_catalog_item_fkey"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), order: id(), entity: id(), catalogItem: id()}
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
	var validated bool
	if err := testDB.QueryRow(context.Background(), `SELECT convalidated FROM pg_constraint WHERE conname = 'purchase_order_item_catalog_item_fkey'`).Scan(&validated); err != nil {
		t.Fatal(err)
	}
	if !validated {
		t.Error("purchase_order_item_catalog_item_fkey: got not validated, want validated (000592)")
	}
}

// TestPurchaseOrderItemCatalogItemsDownRefused (migration 000591): the
// down refuses, rather than loses, which order items were ordered from
// the catalog (06 §6.4).
func TestPurchaseOrderItemCatalogItemsDownRefused(t *testing.T) {
	need(t)
	tenant, order, entity, catalogItem := id(), id(), id(), id()
	downRefused(t, migrationNamed(t, "000591_purchase_order_item_catalog_item").Down, tenant, []stmt{
		step(catalogOrder, tenant, order, entity), step(catalogOrderItem, tenant, catalogItem, entity), step(orderItemOf, tenant, order, catalogItem)},
		"purchase_order_item_catalog_items_kept")
}
