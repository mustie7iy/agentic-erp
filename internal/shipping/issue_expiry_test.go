package shipping_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// An expired batch's check at goods issue (S2f3; ADR-0082 As built S2f3),
// through the API: inventory refuses it (inventory.batch_expired), and
// shipping names the request's entry.

// TestGoodsIssueBatchExpiry: where company 2000 checks batch expiry, a
// delivery's partial goods issue and its goods issue naming a batch
// expired before today are refused naming the entry's batch_number, its
// batch and expiry date, and change neither the delivery nor the stock;
// the same quantities issue from a batch that has not expired. A delivery
// made by anyone, an agent's proposal included, reaches stock only
// through these two calls, so the same refusal holds for it.
func TestGoodsIssueBatchExpiry(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Company("2000").Batches.ExpiryCheck = true
	})
	sealant := e.trackedMaterial(t, "Thread sealant", true, false)
	today := time.Now().UTC() // a month either side, so no company's time zone moves a date across its day
	day := func(months int) string { return today.AddDate(0, months, 0).Format(time.DateOnly) }
	for number, expires := range map[string]string{"OLD": day(-1), "GOOD": day(12)} {
		b, _ := e.Must(201, "POST", "/v1/batches", mustJSON(t, map[string]any{"material_id": sealant, "number": number, "manufacture_date": day(-3),
			"expiry_date": expires}), "")
		e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": "561", "items": []any{
			e.stockItem(sealant, "10", map[string]any{"batch_id": b["id"]})}}), "")
	}
	id, tag := e.picked(t, e.order(t, false, e.ofMaterial(sealant, "7 EA")), "1 7 EA")
	for _, c := range []struct{ name, action, good string }{{"a partial goods issue", ":postPartialGoodsIssue", "1 2 EA"},
		{"the goods issue", ":postGoodsIssue", "1 3 EA"}} {
		t.Run(c.name, func(t *testing.T) {
			m := e.Problem(422, "inventory.batch_expired", "POST", deliveries+"/"+id+c.action, issueBody(t, part(c.good, "GOOD"), part("1 4 EA", "OLD")), tag)
			if f := field(m); f != "items[1].batch_number" {
				t.Errorf("the field: got %v, want items[1].batch_number", f)
			}
			if d, _ := m["detail"].(string); !strings.Contains(d, "Batch OLD") || !strings.Contains(d, "expired on "+day(-1)) {
				t.Errorf("the detail: got %q, want batch OLD and its expiry date", d)
			}
		})
	}
	if got := e.stockByBatch(t, sealant); got != "GOOD 10, OLD 10" {
		t.Errorf("stock by batch after the refusals: got %q, want nothing issued", got)
	}
	_, tag = e.partly(t, id, tag, part("1 2 EA", "GOOD"))
	e.Must(200, "POST", deliveries+"/"+id+":postGoodsIssue", issueBody(t, part("1 5 EA", "GOOD")), tag)
	if got := e.stockByBatch(t, sealant); got != "GOOD 3, OLD 10" {
		t.Errorf("stock by batch after both issues: got %q, want GOOD's 7 issued", got)
	}
}
