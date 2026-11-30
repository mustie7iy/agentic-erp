package controlling

import (
	"errors"
	"math"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// TestBudgetFiguresYearBeyondAnAmount: a year's returns that together no
// amount can hold are an error, never a wrong figure, also when the
// overall budget's were entered anew since.
func TestBudgetFiguresYearBeyondAnAmount(t *testing.T) {
	most := money.Minor(math.MaxInt64)
	year := int16(2026)
	f := budgetFigures{overall: budgetFigure{value: 1}, years: map[int16]budgetFigure{year: {value: most, returns: most}}}
	_, err := f.applied(figureChange{Version: 2, Kind: changeReturn, Before: &most, After: 1, Year: &year, supplementary: true},
		[]annualBudget{{Year: year, Amount: 0}})
	if !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a year's returns beyond an amount: got %v, want %v", err, money.ErrOverflow)
	}
}
