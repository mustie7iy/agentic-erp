package inventory_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// Batch 106S's cross-lane check of a receipt into quality inspection
// (S1c4) against the expired batch's check at goods issue (S2f3, batch
// 105S) and the stock types (S1c3, batch 102S). The receipt's reversal
// after its stock is released is TestReceiptIntoQualityInspection's
// (409 inventory.insufficient_stock).

// TestReceiptIntoInspectionKeepsBatchDates (batch 106S: S1c4 × S2f3):
// where company 2000 checks batch expiry, a batch-managed material's
// receipt into quality inspection creates its batch with its dates, held
// in quality inspection stock alone. An issue to a cost center from it is
// refused for the batch's expiry when the batch has expired (422
// inventory.batch_expired, read before any stock) and for the stock when
// it has not (409 inventory.insufficient_stock: quality inspection stock
// is not issued), so the code answered does not depend on the stock type.
func TestReceiptIntoInspectionKeepsBatchDates(t *testing.T) {
	e := trackedEnv{orderEnv: setupOrdersWith(t, func(c *config.Config) {
		receiving(c)
		c.Company("2000").Batches.ExpiryCheck = true
	}, "inventory.batch.write", "procurement.order.release")}
	e.sealant, e.gauge = e.batchMaterial(t, "Thread sealant"), e.serialMaterial(t, "Pressure gauge")
	e.po = e.trackedOrder(t)
	for _, b := range []map[string]any{batchOf("OLD", "2020-01-01", "2020-06-01"), batchOf("NEW", "2026-01-01", "2099-12-31")} {
		gr, _ := e.Must(201, "POST", "/v1/goods-receipts", e.trackedReceipt(t, e.tracked(1, "5", map[string]any{"batch": b,
			"stock_type": "quality_inspection"})), "")
		if got := receiptTypes(t, gr); got != "1:quality_inspection" {
			t.Errorf("batch %v's receipt: got %s, want 1:quality_inspection", b["number"], got)
		}
	}
	for _, c := range []struct {
		number, expiry, stock, code string
		want                        int
	}{
		{"OLD", "2020-06-01", "0 / 5 / 0", "inventory.batch_expired", 422},
		{"NEW", "2099-12-31", "0 / 5 / 0", "inventory.insufficient_stock", 409},
	} {
		t.Run(c.number, func(t *testing.T) {
			page, _ := e.Must(200, "GET", batches+"?material_id="+e.sealant+"&number="+c.number, "", "")
			b := rows(t, page, "items")[0]
			if b["expiry_date"] != c.expiry {
				t.Errorf("batch %s's expiry date: got %v, want %s", c.number, b["expiry_date"], c.expiry)
			}
			stock, _ := e.Must(200, "GET", "/v1/batch-stock?material_id="+e.sealant+"&batch_id="+b["id"].(string), "", "")
			if got := typed(rows(t, stock, "items")[0]); got != c.stock {
				t.Errorf("batch %s's stock: got %s, want %s", c.number, got, c.stock)
			}
			e.Problem(c.want, c.code, "POST", docs, body(t, "201", e.item("1", "EA", map[string]any{"material_id": e.sealant, "batch_id": b["id"],
				"cost_center_id": e.c1})), "")
		})
	}
}
