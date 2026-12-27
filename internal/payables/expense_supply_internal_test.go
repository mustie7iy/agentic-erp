package payables

import (
	"math"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tax"
)

// TestReceiptTaxOutOfRange: stated taxes that add up out of range are
// refused as a tax out of range is, never wrapped. The company's
// tolerance, a hundred units at most, keeps a receipt's tax that near a
// calculated one, so the tolerance here is the test's own.
func TestReceiptTaxOutOfRange(t *testing.T) {
	doc := tax.Document{TaxDate: time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC), Currency: "EUR", Inclusive: true,
		Local: &tax.Conversion{Rate: "1", FromExp: 2, ToExp: 2},
		Codes: map[string]tax.Code{"V7": {Code: "V7", Kind: "standard", Components: []tax.Component{{Key: "tax", AccountKey: tax.KeyInput, RecoverablePct: "100",
			Rates: []tax.Rate{{Pct: "7"}}}}}},
		Lines: []tax.Line{{Amount: 10700, Code: "V7"}, {Amount: 10700, Code: "V7"}}}
	res, err := tax.Calculate(doc)
	if err != nil {
		t.Fatal(err)
	}
	code, eur := "V7", "EUR"
	line := ExpenseLine{Amount: 10700, TaxCode: &code, ReceiptTaxCurrency: &eur, ReceiptTaxComponents: []string{"tax"}, ReceiptTaxAmounts: []money.Minor{math.MaxInt64}}
	r := ExpenseReport{Currency: "EUR", Exponent: 2, Lines: []ExpenseLine{line, line}}
	_, err = withReceiptTax(r, expenseGroup{day: doc.TaxDate, currency: "EUR", lines: []int{0, 1}}, doc, res, math.MaxInt)
	if got := problem.From(err); got == nil || got.Code != "payables.amount_too_large" || got.Status != 422 {
		t.Errorf("got %v, want 422 payables.amount_too_large", err)
	}
}
