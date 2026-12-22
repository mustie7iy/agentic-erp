package shipping_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestReturnReceiptAcrossStockTypesAndSegments (batch 142's cross check,
// V433 and V432 x V354/V377's stock types and V158/V157's segments): a
// receipt of 2 cans of oil naming the delivery that issued them (V433)
// goes into unrestricted stock (a customer's return names no stock type),
// its cost of goods sold line on the returns order's segment (the value
// at the delivery's cost rather than the current price is the lane's
// TestCustomerReturnOfADelivery: here both are 1.00). Moved to blocked stock (344), the cans are not there
// to reverse: the receipt's reversal (V432) is refused with
// inventory.insufficient_stock and nothing changes; moved back (343), it
// is reversed and its 654 takes the cost of goods sold back onto the same
// segment. Then the tenant is erased (erase_tenant over V433's and V432's
// tables): nothing of the receipt's delivery or its reversal is left.
func TestReturnReceiptAcrossStockTypesAndSegments(t *testing.T) {
	e := setupWith(t, segmentsOn)
	oil := e.material(t, "Cutting oil", "trading_good")
	e.value(t, oil, "3000", "moving_average", "0.01")
	e.stocked(t, oil, "3", "3.00")
	order := e.order(t, false, e.ofMaterial(oil, "3 EA"))
	o, _ := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	key := rows(t, o, "items")[0]["item_key"]
	shipped, _ := e.shipped(t, order, "1 3 EA")
	day := shipped["goods_issue_date"].(string)
	ret, _ := e.returning(t, e.posted(t, order), "1 2 EA")
	delivery := e.salesDeliveries(t, order)[shipped["id"]]
	c, _ := e.Must(201, "POST", receiptsOf(ret), receipt(t, day, received("1 2 EA", naming(delivery, at(e.s1)))), "")
	cogs := e.Account(t, "2000", "519000")
	doc, _ := e.Must(200, "GET", "/v1/material-documents/"+c["material_document_id"].(string), "", "")
	if got, want := e.segmentLines(t, doc["journal_entry_id"].(string)), fmt.Sprintf("%s -2.00 EUR %s %v", cogs, e.customer, key); got != want {
		t.Errorf("the receipt's segment lines: got %q, want %q", got, want)
	}

	transfer := func(movementType string) {
		t.Helper()
		e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": movementType, "items": []any{e.stockItem(oil, "2", nil)}}), "")
	}
	transfer("344")
	before := e.valuationOf(t, oil)
	e.Problem(409, "inventory.insufficient_stock", "POST", reversing(ret, c["id"].(string)), "", e.returnsTag(t, ret))
	if v := e.valuationOf(t, oil); v != before {
		t.Errorf("the oil's valuation after the refused reversal: got %s, want %s", v, before)
	}
	transfer("343")
	got, _ := e.Must(200, "POST", reversing(ret, c["id"].(string)), "", e.returnsTag(t, ret))
	rdoc, _ := e.Must(200, "GET", "/v1/material-documents/"+got["reversal_material_document_id"].(string), "", "")
	if got, want := e.segmentLines(t, rdoc["journal_entry_id"].(string)), fmt.Sprintf("%s 2.00 EUR %s %v", cogs, e.customer, key); got != want {
		t.Errorf("the 654's segment lines: got %q, want %q", got, want)
	}

	var erased map[string]int64
	pgtest.Scan(t, `SELECT platform.erase_tenant($1)`, []any{e.Tenant.ID}, &erased)
	for _, table := range []string{"sales.return_receipt_item_delivery", "sales.return_receipt_reversal"} {
		if erased[table] != 1 {
			t.Errorf("%s erased: got %d, want 1 (counts %v)", table, erased[table], erased)
		}
		var left int
		pgtest.Scan(t, `SELECT count(*) FROM `+table+` WHERE tenant_id = $1`, []any{e.Tenant.ID}, &left)
		if left != 0 {
			t.Errorf("%s left: got %d rows, want 0", table, left)
		}
	}
}
