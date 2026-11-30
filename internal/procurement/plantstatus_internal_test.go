package procurement

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// failingSettings fails every read of the configuration.
type failingSettings struct{ err error }

func (s failingSettings) Document(context.Context) (*config.Config, int32, error) {
	return nil, 0, s.err
}

// TestPlantStatusUnread (ADR-0082 As built S1a5): a new stock item of a
// material with a status at its plant fails when the company's day cannot
// be read, rather than ordering it; one without a status reads nothing.
func TestPlantStatusUnread(t *testing.T) {
	failed := errors.New("failed")
	e := &Endpoints{Settings: failingSettings{err: failed}}
	plant := uuid.New()
	h := orderHeader{le: tenancy.Entity{Code: "2000"}}
	with := materials.Material{Number: "MA1", Plants: []materials.Plant{{PlantID: plant, Status: "NP"}}}
	if err := e.plantStatus(context.Background(), h, "items[0]", with, plant); !errors.Is(err, failed) {
		t.Errorf("a status at the plant, the configuration failing: got %v, want the failure", err)
	}
	without := materials.Material{Number: "MA2", Plants: []materials.Plant{{PlantID: plant}}}
	if err := e.plantStatus(context.Background(), h, "items[0]", without, plant); err != nil {
		t.Errorf("no status at the plant: got %v, want nothing read and no error", err)
	}
}
