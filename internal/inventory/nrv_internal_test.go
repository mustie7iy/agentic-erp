package inventory

import (
	"errors"
	"math"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// TestNRVTotalBeyondRange: lines whose carrying values add up beyond the
// range of an amount are refused as such, never wrapped round.
func TestNRVTotalBeyondRange(t *testing.T) {
	id := uuid.New()
	lines := []NRVLine{{CarryingValue: math.MaxInt64, ValueID: &id}, {CarryingValue: 1}}
	var run NRVRun
	err := totalNRV(&run, lines)
	var p *problem.Problem
	if !errors.As(err, &p) || p.Code != "inventory.amount_too_large" {
		t.Errorf("got %v, want 422 inventory.amount_too_large", err)
	}
	if run.WithoutValue != 1 {
		t.Errorf("without a value: got %d, want 1", run.WithoutValue)
	}
	if err := totalNRV(&run, []NRVLine{{CarryingValue: money.Minor(7), WriteDown: 2, ValueID: &id}}); err != nil || run.WriteDown != 2 {
		t.Errorf("got %v and %d, want no error and 2", err, run.WriteDown)
	}
}
