package inventory

import (
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestReasonMovementTypes: the movement types the configuration gives
// reasons for are the ones a person posts (S1c2), a count's differences
// post (S2d3) and the reversals of the former, which a person posts by
// reversing one (S1c5), so the configuration neither refuses a type Post,
// a count's entry or Reverse takes nor accepts one they refuse.
func TestReasonMovementTypes(t *testing.T) {
	var reasoned []string
	for code, mt := range movementTypes {
		if mt.byPerson() || mt.count || (mt.reverses != "" && movementTypes[mt.reverses].byPerson()) {
			reasoned = append(reasoned, code)
		}
	}
	slices.Sort(reasoned)
	if !slices.Equal(reasoned, config.ReasonMovementTypes) {
		t.Errorf("got %v, want %v", config.ReasonMovementTypes, reasoned)
	}
}
