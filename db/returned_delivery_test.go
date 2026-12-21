package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A customer's return receipt names the delivery it returns (V433,
// migration 000596; ADR-0083 As built V433).

const (
	issuedDelivery = `INSERT INTO sales.delivery (tenant_id, id, sales_order_id, delivery_no, delivery_date, created_by, outbound_delivery_id,
		outbound_delivery_number, material_document_id, material_document_number) VALUES ($1, $2, $3, $4, '2026-03-14', $1, gen_random_uuid(), $5,
		gen_random_uuid(), $5)`
	issuedItem = `INSERT INTO sales.delivery_item (tenant_id, delivery_id, sales_order_id, order_item_no, quantity, cost_amount, cost_currency)
		VALUES ($1, $2, $3, $4, $5, 100, 'EUR')`
	returnedDelivery = `INSERT INTO sales.return_receipt_item_delivery (tenant_id, receipt_id, item_no, delivery_id) VALUES ($1, $2, $3, $4)`
)

// deliveryScene is the returns scene's order of 7 and 2 brackets
// delivered by goods issues (first: 4 and 2; second: 1 of item 1; last:
// 1 of item 1, reversed in the cases that need it) and by hand (1 of item
// 1), billed 6 and 2, with the returns order of 4 of billing item 1 and 2
// of billing item 2 and its two receipts, both posted with their costs.
type deliveryScene struct {
	returnStockScene
	first, second, hand, last uuid.UUID
}

func newDeliveryScene() deliveryScene {
	return deliveryScene{returnStockScene: newReturnStockScene(), first: id(), second: id(), hand: id(), last: id()}
}

// issued are the scene's order, deliveries, billing, returns order and
// receipts, followed by more.
func (s deliveryScene) issued(more ...stmt) []stmt {
	out := []stmt{step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
			currency, payment_term_code, net_amount, status, created_by, updated_by)
			VALUES ($1, $2, 'SO1', $3, $4, '2026-03-12', 'EUR', 'NT30', 200, 'draft', $1, $1)`, s.tenant, s.order, s.company, s.customer),
		step(`INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price,
			price_unit, net_amount, account_id) VALUES ($1, $2, 1, 'Bracket', 7, 'EA', 100, 1, 100, gen_random_uuid()),
			($1, $2, 2, 'Bracket', 2, 'EA', 100, 1, 100, gen_random_uuid())`, s.tenant, s.order),
		step(`UPDATE sales.sales_order SET status = 'confirmed', version = version + 1, updated_by = tenant_id WHERE id = $1`, s.order),
		step(issuedDelivery, s.tenant, s.first, s.order, 1, "OD1"), step(issuedItem, s.tenant, s.first, s.order, 1, "4"),
		step(issuedItem, s.tenant, s.first, s.order, 2, "2"),
		step(issuedDelivery, s.tenant, s.second, s.order, 2, "OD2"), step(issuedItem, s.tenant, s.second, s.order, 1, "1"),
		step(`INSERT INTO sales.delivery (tenant_id, id, sales_order_id, delivery_no, delivery_date, created_by) VALUES ($1, $2, $3, 3, '2026-03-14', $1)`,
			s.tenant, s.hand, s.order),
		step(`INSERT INTO sales.delivery_item (tenant_id, delivery_id, sales_order_id, order_item_no, quantity) VALUES ($1, $2, $3, 1, 1)`,
			s.tenant, s.hand, s.order),
		step(issuedDelivery, s.tenant, s.last, s.order, 4, "OD4"), step(issuedItem, s.tenant, s.last, s.order, 1, "1"),
		step(`INSERT INTO sales.billing_document (tenant_id, id, document_number, legal_entity_id, customer_id, sales_order_id, billing_date,
			currency, net_amount, status, created_by, updated_by) VALUES ($1, $2, 'BD1', $3, $4, $5, '2026-03-15', 'EUR', 150, 'created', $1, $1)`,
			s.tenant, s.doc, s.company, s.customer, s.order),
		step(`INSERT INTO sales.billing_document_item (tenant_id, billing_document_id, item_no, sales_order_id, order_item_no, quantity, net_amount)
			VALUES ($1, $2, 1, $3, 1, 6, 50), ($1, $2, 2, $3, 2, 2, 100)`, s.tenant, s.doc, s.order),
		s.post(s.doc), s.made(), s.line(s.returns, 1, 1, "4"), s.line(s.returns, 2, 2, "2"),
		step(`UPDATE sales.returns_order SET status = 'confirmed', version = version + 1, updated_by = tenant_id WHERE id = $1`, s.returns),
		step(returnStockReceipt, s.tenant, s.receipt, s.returns, 1), step(returnStockReceiptItem, s.tenant, s.receipt, s.returns, 1),
		step(returnStockReceiptItem, s.tenant, s.receipt, s.returns, 2),
		step(returnStockReceipt, s.tenant, s.second, s.returns, 2), step(returnStockReceiptItem, s.tenant, s.second, s.returns, 1),
		s.posting(), step(returnStockCost, s.tenant, s.receipt, 1, 25), step(returnStockCost, s.tenant, s.receipt, 2, 50),
		step(returnStockPosting, s.tenant, s.second, s.returns, id(), "MD2", "EUR"), step(returnStockCost, s.tenant, s.second, 1, 25)}
	return append(out, more...)
}

// names is the receipt's item naming the delivery.
func (s deliveryScene) names(receipt uuid.UUID, item int, delivery uuid.UUID) stmt {
	return step(returnedDelivery, s.tenant, receipt, item, delivery)
}

// TestReturnsNameTheirDelivery: a return receipt's item received into
// stock names a delivery by a goods issue not reversed of its own order
// item, whose receipts naming it take back no more than it delivered;
// the record is never changed or deleted, not even by the table's owner.
func TestReturnsNameTheirDelivery(t *testing.T) {
	need(t)
	const named = "names a goods issue not reversed that delivered its own sales order item"
	cases := []struct {
		name string
		run  func(s deliveryScene) []stmt
		want string // empty: allowed
	}{
		{"both items name the first goods issue, the second receipt the second", func(s deliveryScene) []stmt {
			return s.issued(s.names(s.receipt, 1, s.first), s.names(s.receipt, 2, s.first), s.names(s.second, 1, s.second))
		}, ""},
		{"two receipts beyond what the second delivered", func(s deliveryScene) []stmt {
			return s.issued(s.names(s.receipt, 1, s.second), s.names(s.second, 1, s.second))
		}, "take back no more than it delivered"},
		{"an item the goods issue did not deliver", func(s deliveryScene) []stmt {
			return s.issued(s.names(s.receipt, 2, s.second))
		}, named},
		{"a delivery by hand", func(s deliveryScene) []stmt { return s.issued(s.names(s.receipt, 1, s.hand)) }, named},
		{"a goods issue reversed", func(s deliveryScene) []stmt {
			return s.issued(step(`INSERT INTO sales.delivery_reversal (tenant_id, delivery_id, sales_order_id, reversal_date, material_document_id,
				material_document_number, created_by) VALUES ($1, $2, $3, '2026-03-15', gen_random_uuid(), 'MD9', $1)`, s.tenant, s.last, s.order),
				s.names(s.receipt, 1, s.last))
		}, named},
		{"a delivery of another order", func(s deliveryScene) []stmt {
			return s.issued(append(s.billedOrder(s.otherOrder, s.otherDoc, "2", "5"),
				step(`INSERT INTO sales.return_receipt_item_delivery (tenant_id, receipt_id, item_no, delivery_id)
					SELECT $1, $2, 1, id FROM sales.delivery WHERE sales_order_id = $3`, s.tenant, s.receipt, s.otherOrder))...)
		}, named},
		{"no delivery", func(s deliveryScene) []stmt { return s.issued(s.names(s.receipt, 1, id())) }, "return_receipt_item_delivery_delivery_fkey"},
		{"an item with no cost", func(s deliveryScene) []stmt { return s.issued(s.names(s.second, 2, s.first)) }, "return_receipt_item_delivery_cost_fkey"},
		{"named twice", func(s deliveryScene) []stmt {
			return s.issued(s.names(s.receipt, 1, s.first), s.names(s.receipt, 1, s.second))
		}, "return_receipt_item_delivery_pkey"},
		{"changed", func(s deliveryScene) []stmt {
			return s.issued(s.names(s.receipt, 1, s.first), step(`UPDATE sales.return_receipt_item_delivery SET delivery_id = $1`, s.second))
		}, "permission denied"},
		{"deleted", func(s deliveryScene) []stmt {
			return s.issued(s.names(s.receipt, 1, s.first), step(`DELETE FROM sales.return_receipt_item_delivery`))
		}, "permission denied"},
		{"changed by the table's owner", func(s deliveryScene) []stmt {
			return s.issued(s.names(s.receipt, 1, s.first), step(`SET LOCAL ROLE erp_owner`),
				step(`UPDATE sales.return_receipt_item_delivery SET delivery_id = $1`, s.second))
		}, "is insert-only"},
		{"deleted by the table's owner", func(s deliveryScene) []stmt {
			return s.issued(s.names(s.receipt, 1, s.first), step(`SET LOCAL ROLE erp_owner`), step(`DELETE FROM sales.return_receipt_item_delivery`))
		}, "is insert-only"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newDeliveryScene()
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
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

// TestReturnsNameTheirDeliveryDownRefused: 000596's down migration
// refuses to drop the deliveries return receipts name (06 §6.4: a down
// migration loses no data), reading every tenant's rows.
func TestReturnsNameTheirDeliveryDownRefused(t *testing.T) {
	need(t)
	s := newDeliveryScene()
	downRefused(t, migrationNamed(t, "000596_return_receipt_names_delivery").Down, s.tenant, s.issued(s.names(s.receipt, 1, s.first)),
		"return receipts name the deliveries they return")
}
