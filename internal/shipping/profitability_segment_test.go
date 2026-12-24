package shipping_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// Profitability segments of the cost of goods sold (V158, ADR-0075 As
// built V158): a delivery's goods issue gives its cost of goods sold line
// the delivery's customer and the order item's key; its reversal posts
// the same segment; a customer's return into stock gives the returns
// order's customer and item's key.

// segmentsOn is setup with the cost of goods sold account 519000 and the
// revenue account 400000 carrying a profitability segment.
func segmentsOn(c *config.Config) {
	valued(c)
	c.Controlling.ProfitabilitySegments = []config.SegmentChart{{Chart: "2000", SegmentAccounts: []config.AccountRange{{From: "400000"}, {From: "519000"}}}}
}

// segmentLines are the entry's lines carrying a segment, in line order,
// as "account amount customer item_key".
func (e env) segmentLines(t *testing.T, id string) string {
	t.Helper()
	entry, _ := e.Must(200, "GET", "/v1/journal-entries/"+id, "", "")
	var out []string
	for _, l := range rows(t, entry, "lines") {
		if s, ok := l["profitability_segment"].(map[string]any); ok {
			out = append(out, fmt.Sprintf("%v %s %v %v", l["account_id"], money(l["amount"]), s["customer_id"], s["item_key"]))
		}
	}
	return strings.Join(out, ", ")
}

func TestCostOfGoodsSoldSegments(t *testing.T) {
	e := setupWith(t, segmentsOn)
	order := e.order(t, false, e.ofMaterial(e.bracket, "5 BOX"), e.freeText())
	o, _ := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	key := rows(t, o, "items")[0]["item_key"]
	if key == nil {
		t.Fatal("the bracket's order item has no item key")
	}
	cogs := e.Account(t, "2000", "519000")
	d, _ := e.shipped(t, order, "1 5 BOX")
	doc, _ := e.Must(200, "GET", "/v1/material-documents/"+d["material_document_id"].(string), "", "")
	t.Run("the goods issue's cost of goods sold", func(t *testing.T) {
		if got, want := e.segmentLines(t, doc["journal_entry_id"].(string)), fmt.Sprintf("%s 200.00 EUR %s %v", cogs, e.customer, key); got != want {
			t.Errorf("lines carrying a segment: got %q, want %q", got, want)
		}
	})
	t.Run("its reversal takes back the same segment's", func(t *testing.T) {
		other := e.order(t, false, e.ofMaterial(e.bracket, "1 BOX"))
		od, otag := e.shipped(t, other, "1 1 BOX")
		r, _ := e.reverse(t, od["id"].(string), otag)
		rdoc, _ := e.Must(200, "GET", "/v1/material-documents/"+r["reversal_material_document_id"].(string), "", "")
		if got, want := e.segmentLines(t, rdoc["journal_entry_id"].(string)), fmt.Sprintf("%s -40.00 EUR %s %v", cogs, e.customer, key); got != want {
			t.Errorf("lines carrying a segment: got %q, want %q", got, want)
		}
	})
	t.Run("a customer's return takes back the returns order's", func(t *testing.T) {
		day := d["goods_issue_date"].(string)
		e.Must(201, "POST", "/v1/sales-orders/"+order+"/deliveries", `{"delivery_date": "2026-01-02", "items": [{"item_no": 2, "quantity": {"value": "1", "unit": "EA"}}]}`, "")
		ret, _ := e.returning(t, e.posted(t, order), "1 2 BOX")
		got, _ := e.Must(201, "POST", returnsOrders+"/"+ret+"/receipts", receipt(t, day, received("1 2 BOX", at(e.s1))), "")
		rdoc, _ := e.Must(200, "GET", "/v1/material-documents/"+got["material_document_id"].(string), "", "")
		if got, want := e.segmentLines(t, rdoc["journal_entry_id"].(string)), fmt.Sprintf("%s -80.00 EUR %s %v", cogs, e.customer, key); got != want {
			t.Errorf("lines carrying a segment: got %q, want %q", got, want)
		}
	})
}
