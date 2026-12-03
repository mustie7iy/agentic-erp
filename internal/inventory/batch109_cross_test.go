package inventory_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// TestStockTransportBlockedByARecountDocument (batch 109S: S2f4 × S2d5):
// the bracket's item of a counted document handed to a linked recount
// document leaves the bracket at S1 under the posting block, which the
// recount document now holds, so a stock transport order's goods issue
// (351) of it from S1 is refused naming the recount document; once the
// recount's differences are posted the same order issues. A batch-managed
// material is never counted (TestBatchRefusals: 422
// inventory.batch_not_supported), so no batch reaches a recount document.
func TestStockTransportBlockedByARecountDocument(t *testing.T) {
	e := setupWith(t, append(slices.Clone(transportPerms), "inventory.count.post")...)
	e.post(t, "561", e.item("10", "EA", nil))
	id := e.counted(t, []string{e.bracket}, "9")
	recount, _ := e.recountDoc(t, id, 201, 1)
	number := fmt.Sprint(recount["number"])
	o := e.transport(t, e.transportItem(e.bracket, "4", "EA", nil))
	path := transports + "/" + o["id"].(string)
	_, tag := e.Must(200, "GET", path, "", "")
	code, p, _ := e.Do("POST", path+":postGoodsIssue", "", tag)
	if code != 409 || p["code"] != "inventory.posting_blocked" || !strings.Contains(fmt.Sprint(p["detail"]), number) {
		t.Errorf("the 351 while the recount document is open: got %d %v, want 409 inventory.posting_blocked naming %s", code, p, number)
	}
	e.enter(t, recount["id"].(string), 200, [3]string{"1", "9", "EA"})
	e.postDiffs(t, recount["id"].(string), 200)
	if got := fmt.Sprint(e.step(t, o, "postGoodsIssue")["status"]); got != "in_transit" {
		t.Errorf("the 351 once the recount is posted: got status %s, want in_transit", got)
	}
}
