package inventory_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// TestConstraints: the database's refusals the context registers answer
// with their problems (takeStock refuses a shortage, freeze an open count
// and blocked a posting under a count first, so the database's refusals
// are reached only should a line pass them; takeBatches refuses a
// batch's shortage first, S2f, and takeSerials a serial number in
// stock or not, S2g).
func TestConstraints(t *testing.T) {
	for constraint, want := range map[string]string{"stock_not_negative": "inventory.insufficient_stock",
		"count_item_one_open": "inventory.count_open", "count_posting_block": "inventory.posting_blocked", "batch_stock_not_negative": "inventory.insufficient_stock",
		"transit_batch_stock_not_negative": "inventory.insufficient_stock",
		"serial_in_stock_once":             "inventory.serial_in_stock", "serial_issued_from_stock": "inventory.serial_not_in_stock",
		// takeSerials refuses a unit in transit, or one not in transit by the
		// goods issue a receipt names, first (S2g3).
		"serial_held_in_transit": "inventory.serial_in_transit", "serial_from_transit": "inventory.serial_not_in_transit",
		// takeStock and takeBatches refuse a stock type's shortage first (S1c3).
		"stock_quality_inspection_not_negative": "inventory.insufficient_stock", "stock_blocked_not_negative": "inventory.insufficient_stock",
		"batch_stock_quality_inspection_not_negative": "inventory.insufficient_stock", "batch_stock_blocked_not_negative": "inventory.insufficient_stock"} {
		t.Run(constraint, func(t *testing.T) {
			p := problem.From(&pgconn.PgError{Code: "23514", ConstraintName: constraint})
			if p.Code != want || p.Status != 409 {
				t.Errorf("got %d %s, want 409 %s", p.Status, p.Code, want)
			}
		})
	}
	// CreateBatch refuses an expiry before the manufacture date first.
	if p := problem.From(&pgconn.PgError{Code: "23514", ConstraintName: "batch_dates"}); p.Code != "inventory.batch_dates" || p.Status != 422 {
		t.Errorf("batch_dates: got %d %s, want 422 inventory.batch_dates", p.Status, p.Code)
	}
}
