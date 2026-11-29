package inventory

import (
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestReasonMovementTypes: the movement types the configuration gives
// reasons for are the ones a person posts (S1c2), so the configuration
// neither refuses a type Post takes nor accepts one it refuses.
func TestReasonMovementTypes(t *testing.T) {
	var person []string
	for code, mt := range movementTypes {
		if mt.byPerson() {
			person = append(person, code)
		}
	}
	slices.Sort(person)
	if !slices.Equal(person, config.ReasonMovementTypes) {
		t.Errorf("got %v, want %v", config.ReasonMovementTypes, person)
	}
}
