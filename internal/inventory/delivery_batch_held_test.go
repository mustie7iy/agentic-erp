package inventory_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestHeldBatches (V400; ADR-0083 As built V400): what a storage location
// holds of a material's batches named by number, unrestricted: a batch
// held elsewhere holds "0" here, a number the material has no batch of is
// left out, and the read fails outside a unit of work and on every
// database error.
func TestHeldBatches(t *testing.T) {
	e := batchSetup(t)
	h := endpoints(t)
	e.post(t, "561", e.of(e.l1, "10", nil), e.of(e.l2, "4", map[string]any{"storage_location_id": e.s2}))
	material := uuid.MustParse(e.sealant)
	var held map[string]inventory.BatchOnHand
	if err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		held, err = h.HeldBatches(ctx, material, e.p1, e.s1, []string{"L1", "L2", "L9"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ number, want, id string }{{"L1", "10", e.l1}, {"L2", "0", e.l2}} {
		t.Run(c.number, func(t *testing.T) {
			if b := held[c.number]; b.Quantity != c.want || b.ID.String() != c.id || b.Number != c.number {
				t.Errorf("got %+v, want %s %s at S1", b, c.id, c.want)
			}
		})
	}
	if _, ok := held["L9"]; ok || len(held) != 2 {
		t.Errorf("the batches found: got %v, want L1 and L2 alone", held)
	}
	read := func(ctx context.Context) error {
		_, err := h.HeldBatches(ctx, material, e.p1, e.s1, []string{"L1"})
		return err
	}
	if err := read(context.Background()); !errors.Is(err, reqctx.ErrOutsideRequest) {
		t.Errorf("outside a unit of work: got %v, want %v", err, reqctx.ErrOutsideRequest)
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "batches held", read)
}
