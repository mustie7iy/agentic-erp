package inventory

import (
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestReasonMovementTypes: the movement types the configuration gives
// reasons for are the ones a person posts (S1c2) and a count's
// differences post (S2d3), so the configuration neither refuses a type
// Post or a count's entry takes nor accepts one they refuse.
func TestReasonMovementTypes(t *testing.T) {
	var reasoned []string
	for code, mt := range movementTypes {
		if mt.byPerson() || mt.count {
			reasoned = append(reasoned, code)
		}
	}
	slices.Sort(reasoned)
	if !slices.Equal(reasoned, config.ReasonMovementTypes) {
		t.Errorf("got %v, want %v", config.ReasonMovementTypes, reasoned)
	}
}
