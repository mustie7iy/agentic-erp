package taxfiling_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/nfr"
)

// TestAuditFileBudget measures the writer's round that builds and writes
// one FTA VAT Audit File (ADR-0061 §14, T65g) of a month of a small UAE
// company: 250 supplier invoices and 250 customer invoices of two lines
// each, a third of the customer invoices in USD, so 1,000 listing rows
// and about 2,250 general ledger lines (the pilot's own volumes are not
// known, ADR-0052 facts). p95 1 s, set from the measured median of 156 ms
// and p95 of 161 ms (30 Nov 2026, load 7) with room for a loaded machine,
// as earlier budgets were; the FTA sets no deadline shorter than a day
// (ADR-0061 §10, C9).
func TestAuditFileBudget(t *testing.T) {
	nfr.Measure(t)
	s := aeSetup(t)
	for i := range 250 {
		day := fmt.Sprintf("2026-03-%02d", 1+i%28)
		s.purchase(t, fmt.Sprintf("INV-%d", i), day, "315.00", "15.00", "100.00 Chairs V5", "200.00 Desks V5")
		currency := "AED"
		if i%3 == 0 {
			currency = "USD"
		}
		s.sale(t, s.customer, "", day, currency, "1000.00 Fit-out S5@AE-DU", "200.00 Export Z0")
	}
	var times []time.Duration
	for range 6 {
		_, id := s.generate(t)
		start := time.Now()
		if _, err := s.writer(t).RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		times = append(times, time.Since(start))
		want(t, "the file", fileStatus(t, id), "ready")
	}
	slices.Sort(times)
	p95 := times[len(times)*95/100]
	t.Logf("an audit file of 1,000 listing rows: median %v, p95 %v", times[len(times)/2], p95)
	if budget := nfr.Budget(time.Second); p95 > budget {
		t.Fatalf("p95 %v exceeds the %v budget (1 s scaled by ERP_BUDGET_SCALE)", p95, budget)
	}
}
