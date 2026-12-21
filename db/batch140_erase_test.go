package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestBatch140Erasure (batch 140's cross check): platform.erase_tenant
// erases a tenant holding a row of every column the batch's migrations
// added: a scrapping out of quality inspection (553, 000590), a count item
// of blocked stock (count_item.stock_type, 000592), a deleted schedule
// line (schedule_line.is_deleted, 000594), an order item ordered from a
// catalog item (purchase_order_item.catalog_item_id, 000595, whose
// foreign key erase_tenant's passes delete around) and the e-invoice of a
// customer down payment (outgoing_einvoice.customer_document, 000597).
// Nothing of the tenant is left in those tables.
func TestBatch140Erasure(t *testing.T) {
	need(t)
	f := newCallOffs(t)
	count := newCountBatchScene()
	count.tenant = f.tenant
	scrap := inventoryScene{tenant: f.tenant, company: id(), doc: id()}
	order, catalog := id(), id()
	einvoice := outgoingScene{tenant: f.tenant, actor: f.actor, doc: id(), invoice: id()}
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		// received()[:5]: the valuation, the 561, both batches and the stock
		// row, before any movement, as TestCountStockTypeRules takes them.
		return all(tx, append(count.received()[:5], count.document(count.count, "PI1", nil), count.typedItem(count.count, 1, &count.l1, "blocked"),
			step(transferDocument, scrap.tenant, scrap.doc, scrap.company, "MD1", "553", nil),
			step(`UPDATE procurement.schedule_line SET is_deleted = true, version = version + 1 WHERE id = $1`, f.second),
			step(callOffOrderSQL, f.tenant, order, "PO9", f.entity, f.supplier, nil, f.actor),
			step(catalogOrderItem, f.tenant, catalog, f.entity), step(orderItemOf, f.tenant, order, catalog),
			einvoice.einvoiceOf("customer_down_payment"))...)
	})
	var erased map[string]any
	if err := testDB.QueryRow(context.Background(), `SELECT platform.erase_tenant($1)`, f.tenant).Scan(&erased); err != nil {
		t.Fatalf("erase: got %v, want the tenant erased", err)
	}
	for table, left := range map[string]string{
		"inventory.count_item":            `SELECT count(*) FROM inventory.count_item WHERE tenant_id = $1 AND stock_type = 'blocked'`,
		"inventory.material_document":     `SELECT count(*) FROM inventory.material_document WHERE tenant_id = $1 AND movement_type = '553'`,
		"procurement.schedule_line":       `SELECT count(*) FROM procurement.schedule_line WHERE tenant_id = $1 AND is_deleted`,
		"procurement.purchase_order_item": `SELECT count(*) FROM procurement.purchase_order_item WHERE tenant_id = $1 AND catalog_item_id IS NOT NULL`,
		"procurement.catalog_item":        `SELECT count(*) FROM procurement.catalog_item WHERE tenant_id = $1`,
		"einvoicing.outgoing_einvoice":    `SELECT count(*) FROM einvoicing.outgoing_einvoice WHERE tenant_id = $1 AND customer_document = 'customer_down_payment'`,
	} {
		t.Run(table, func(t *testing.T) {
			if n, _ := erased[table].(float64); n < 1 {
				t.Errorf("rows erased: got %v, want at least 1 (counts %v)", erased[table], erased)
			}
			var n int
			if err := testDB.QueryRow(context.Background(), left, f.tenant).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 0 {
				t.Errorf("the batch's rows left: got %d, want 0", n)
			}
		})
	}
}
