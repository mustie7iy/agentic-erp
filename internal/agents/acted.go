package agents

import (
	"context"

	"github.com/google/uuid"
)

// Acting does what accepting a recommendation does beyond recording the
// decision (V466, ADR-0072 As built V466), in the decision's transaction:
// the replenishment agent's order accepted becomes a draft purchase order
// where the purchasing configuration says so (the composition root wires
// it to the procurement context). It returns what it made, or nil when
// the recommendation's acceptance makes nothing; an error fails the
// decision. What the object's own path refuses is not an error: it is
// audited there and the acceptance stands, naming nothing.
type Acting interface {
	Accepted(ctx context.Context, r Recommendation) (*Acted, error)
}

// Acted is the object an accepted recommendation made: its type, as the
// recommendation's object_type names one, and its id.
type Acted struct {
	ObjectType string
	ObjectID   uuid.UUID
}

// acted is what accepting r makes, through act where there is one: an
// open recommendation overridden or ignored makes nothing.
func acted(ctx context.Context, act Acting, r Recommendation, outcome string) (*Acted, error) {
	if outcome != "accepted" || act == nil {
		return nil, nil
	}
	return act.Accepted(ctx, r)
}

// actedDetail is what the decision's audit record says of what the
// acceptance made: its type and id (the RecommendationDecided event is
// unchanged).
func actedDetail(a *Acted) map[string]any {
	return map[string]any{"object_type": a.ObjectType, "object_id": a.ObjectID}
}
