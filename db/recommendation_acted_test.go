package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// recommendationRows insert a running session and an open recommendation
// on a requisition in it (migration 000599; ADR-0072 As built V466): $1
// tenant, $2 session, $3 recommendation.
const (
	recommendationSession = `INSERT INTO agents.session (tenant_id, id, agent_id, purpose, model, status, cost_currency)
		VALUES ($1, $2, $1, 'p', 'm', 'running', 'USD')`
	recommendationRow = `INSERT INTO agents.recommendation (tenant_id, id, session_id, object_type, object_id, kind, content)
		VALUES ($1, $3, $2, 'requisition', gen_random_uuid(), 'order', 'Order 1 EA')`
)

// TestRecommendationActedRules: what the database refuses of what a
// recommendation's acceptance did, as the application role: an accepted
// one names a purchase order or nothing; an open, overridden or ignored
// one names none; the object's type and id both or neither, its type a
// code.
func TestRecommendationActedRules(t *testing.T) {
	need(t)
	cases := []struct {
		name, set, want string // want empty: allowed
	}{
		{"accepted, naming its purchase order", `outcome = 'accepted', decided_by = tenant_id, acted_object_type = 'purchase_order',
			acted_object_id = gen_random_uuid()`, ""},
		{"accepted, naming nothing", `outcome = 'accepted', decided_by = tenant_id`, ""},
		{"open, naming a purchase order", `acted_object_type = 'purchase_order', acted_object_id = gen_random_uuid()`, "recommendation_acted"},
		{"ignored, naming a purchase order", `outcome = 'ignored', decided_by = tenant_id, acted_object_type = 'purchase_order',
			acted_object_id = gen_random_uuid()`, "recommendation_acted"},
		{"a type without its object", `outcome = 'accepted', decided_by = tenant_id, acted_object_type = 'purchase_order'`, "recommendation_acted"},
		{"an object without its type", `outcome = 'accepted', decided_by = tenant_id, acted_object_id = gen_random_uuid()`, "recommendation_acted"},
		{"a type that is no code", `outcome = 'accepted', decided_by = tenant_id, acted_object_type = 'Purchase order',
			acted_object_id = gen_random_uuid()`, "recommendation_acted_object_type_check"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tenant, session, rec := id(), id(), id()
			err := asApp(t, tenant, func(tx pgx.Tx) error {
				return all(tx, step(recommendationSession, tenant, session), step(recommendationRow, tenant, session, rec),
					step(`UPDATE agents.recommendation SET `+c.set+`, version = version + 1 WHERE id = $1`, rec))
			})
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}
