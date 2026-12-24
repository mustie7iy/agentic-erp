package collections

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
)

// openResiduals answers every item as an open debit of 1.00 EUR.
type openResiduals struct{ OpenItems }

func (openResiduals) ReceivableItem(_ context.Context, _ uuid.UUID, ref ledger.ItemRef) (ledger.ReceivableItem, bool, error) {
	return ledger.ReceivableItem{ItemRef: ref, Currency: "EUR", Exponent: 2, Amount: 100}, true, nil
}

// TestTooManyShortItems: a payment that left its customer more open
// residual items than a case holds is refused naming the payment, before
// anything is read of resolved cases.
func TestTooManyShortItems(t *testing.T) {
	line := int32(0)
	v := receivables.IncomingPayment{DocumentNumber: "IP1", CustomerID: uuid.New(), EntryID: uuid.New(), EntryYear: 2026}
	for range MaxCaseItems + 1 {
		line++
		no := line
		v.Items = append(v.Items, receivables.PaymentItem{CustomerID: v.CustomerID, ResidualLineNo: &no})
	}
	_, err := (&Endpoints{OpenItems: openResiduals{}}).residualItems(context.Background(), nil, v)
	if got := problem.From(err).Code; got != "collections.too_many_short_items" {
		t.Errorf("51 open residuals: got %v, want collections.too_many_short_items", err)
	}
}
