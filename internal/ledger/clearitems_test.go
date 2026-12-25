package ledger_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
)

// TestClearItemsUnguarded: a posting port wired without a clearing guard
// refuses to clear rather than clearing unguarded (V307b).
func TestClearItemsUnguarded(t *testing.T) {
	_, err := ledger.Postings{}.ClearItems(context.Background(), uuid.New(), time.Now(), nil)
	if err == nil || !strings.Contains(err.Error(), "without a clearing guard") {
		t.Errorf("got %v, want the clearing refused for want of a guard", err)
	}
}

// TestTaxItemReportsOutsideARequest: whether a return reports an entry's
// tax is read in a unit of work alone (V307b).
func TestTaxItemReportsOutsideARequest(t *testing.T) {
	if _, err := (ledger.TaxItemReports{}).Reported(context.Background(), 2026, uuid.New()); err == nil {
		t.Error("got nil error, want one outside a unit of work")
	}
}
