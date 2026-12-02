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

// TestBudgetFiguresTransfersBeyondAnAmount: what raised a budget
// (supplements and transfers in) and what lowered it (returns and
// transfers out) each stay an amount, so the original can be read back;
// beyond that the figures are an error, never a wrong figure (T60r).
func TestBudgetFiguresTransfersBeyondAnAmount(t *testing.T) {
	most := money.Minor(math.MaxInt64)
	for name, c := range map[string]struct {
		f    budgetFigure
		kind string
	}{
		"a transfer in beside the supplements": {budgetFigure{supplements: most}, changeTransferIn},
		"a supplement beside the transfers in": {budgetFigure{transfersIn: most}, changeSupplement},
		"a transfer out beside the returns":    {budgetFigure{returns: most}, changeTransferOut},
		"a return beside the transfers out":    {budgetFigure{transfersOut: most}, changeReturn},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := c.f.moved(c.kind, 1); !errors.Is(err, money.ErrOverflow) {
				t.Errorf("got %v, want %v", err, money.ErrOverflow)
			}
		})
	}
	f, err := budgetFigure{value: 100}.moved(changeTransferIn, 30)
	if err != nil {
		t.Fatal(err)
	}
	if f, err = f.moved(changeTransferOut, 50); err != nil {
		t.Fatal(err)
	}
	f.value = 80
	if got := f.original(); got != 100 {
		t.Errorf("the original of 100 + 30 - 50: got %d, want 100", got)
	}
}
