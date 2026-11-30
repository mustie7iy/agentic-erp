package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestReceiptStockTypeRules (S1c4; migrations 000530, 000531): a goods
// receipt's item names the stock type its material document's line moved,
// one of inventory's three, or none; a material's plant sends its receipts
// into quality inspection or not, not unless it is set, and the
// application sets it.
func TestReceiptStockTypeRules(t *testing.T) {
	need(t)
	price := int64(250)
	for _, c := range []struct {
		name      string
		stockType any    // nil: none
		want      string // empty: allowed
	}{
		{"none", nil, ""},
		{"unrestricted", "unrestricted", ""},
		{"quality inspection", "quality_inspection", ""},
		{"blocked", "blocked", ""},
		{"restricted use", "restricted", "goods_movement_item_stock_type"},
		{"empty", "", "goods_movement_item_stock_type"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			err := asApp(t, f.tenant, func(tx pgx.Tx) error {
				po, err := f.order(tx, &price)
				if err != nil {
					return err
				}
				if err := exec(tx, `UPDATE procurement.purchase_order SET status = 'released', version = version + 1 WHERE id = $1`, po); err != nil {
					return err
				}
				gm := uuid.Must(uuid.NewV7())
				if err := exec(tx, `INSERT INTO procurement.goods_movement (tenant_id, id, document_number, legal_entity_id, movement_type, document_date,
					posting_date, posted_by) VALUES ($1, $2, 'GR1', $3, '101', '2026-08-05', '2026-08-05', $4)`, f.tenant, gm, f.entity, f.actor); err != nil {
					return err
				}
				return exec(tx, `INSERT INTO procurement.goods_movement_item (tenant_id, goods_movement_id, item_no, purchase_order_id, po_item_no, quantity,
					uom_code, stock_type) VALUES ($1, $2, 1, $3, 1, 2, 'EA', $4)`, f.tenant, gm, po, c.stockType)
			})
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
	t.Run("a plant set and stopped", func(t *testing.T) {
		s := plantStatusScene{tenant: id(), material: id(), plant: id()}
		var inspecting bool
		err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			if err := all(tx, s.rows("", "")...); err != nil {
				return err
			}
			if err := tx.QueryRow(context.Background(), `SELECT receipts_to_quality_inspection FROM materials.plant_data`).Scan(&inspecting); err != nil {
				return err
			}
			if inspecting {
				t.Errorf("a plant written without it: got true, want false")
			}
			return all(tx, step(`UPDATE materials.plant_data SET receipts_to_quality_inspection = true`),
				step(`UPDATE materials.plant_data SET receipts_to_quality_inspection = false`))
		})
		if err != nil {
			t.Fatalf("got %v, want the application to set it", err)
		}
	})
}

// TestReceiptStockTypeDownRefused: 000530's down migration refuses to drop
// a plant that sends its receipts into quality inspection, or a goods
// receipt item that moved stock other than unrestricted (06 §6.4: a down
// migration loses no data), reading every tenant's rows; items that moved
// unrestricted stock, which the previous version reads every receipt as,
// it drops.
func TestReceiptStockTypeDownRefused(t *testing.T) {
	need(t)
	const want = "plants send receipts into quality inspection or goods receipts moved stock other than unrestricted"
	down := migrationNamed(t, "000530_receipts_into_quality_inspection").Down
	t.Run("a plant", func(t *testing.T) {
		s := plantStatusScene{tenant: id(), material: id(), plant: id()}
		downRefused(t, down, s.tenant, append(s.rows("", ""), step(`UPDATE materials.plant_data SET receipts_to_quality_inspection = true`)), want)
	})
	for name, stockType := range map[string]string{"quality inspection": "quality_inspection", "blocked": "blocked"} {
		t.Run(name, func(t *testing.T) {
			tenant := id()
			downRefused(t, down, tenant, receiptItemOf(tenant, stockType), want)
		})
	}
}

// receiptItemOf is a goods receipt with one item of the stock type,
// written with the triggers and foreign keys off (its order item would be
// a fixture's), as the guard reads only the item's columns.
func receiptItemOf(tenant uuid.UUID, stockType string) []stmt {
	gm := id()
	return []stmt{step(`SET LOCAL session_replication_role = replica`),
		step(`INSERT INTO procurement.goods_movement (tenant_id, id, document_number, legal_entity_id, movement_type, document_date,
			posting_date, posted_by) VALUES ($1, $2, 'GR1', $1, '101', '2026-08-05', '2026-08-05', $1)`, tenant, gm),
		step(`INSERT INTO procurement.goods_movement_item (tenant_id, goods_movement_id, item_no, purchase_order_id, po_item_no, quantity, uom_code,
			stock_type) VALUES ($1, $2, 1, $1, 1, 1, 'EA', $3)`, tenant, gm, stockType),
		step(`SET LOCAL session_replication_role = origin`)}
}
