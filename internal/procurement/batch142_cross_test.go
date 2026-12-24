package procurement_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestBatch142CompletionErased (batch 142's cross check, erase_tenant over
// V381): a tenant whose order item was set delivery completed by hand and
// taken off again (two settings, insert-only) is erased, no setting left.
func TestBatch142CompletionErased(t *testing.T) {
	e := setup(t)
	path := e.releasedOrder(t)
	_, tag := e.Must(200, "GET", path, "", "")
	_, tag = e.Must(200, "POST", completing(path, "1"), `{"delivery_completed": true}`, tag)
	e.Must(200, "POST", completing(path, "1"), `{"delivery_completed": false}`, tag)
	var erased map[string]int64
	pgtest.Scan(t, `SELECT platform.erase_tenant($1)`, []any{e.Tenant.ID}, &erased)
	if got := erased["procurement.purchase_order_item_completion"]; got != 2 {
		t.Errorf("settings erased: got %d, want 2 (counts %v)", got, erased)
	}
	var left int
	pgtest.Scan(t, `SELECT count(*) FROM procurement.purchase_order_item_completion WHERE tenant_id = $1`, []any{e.Tenant.ID}, &left)
	if left != 0 {
		t.Errorf("settings left: got %d, want 0", left)
	}
}
