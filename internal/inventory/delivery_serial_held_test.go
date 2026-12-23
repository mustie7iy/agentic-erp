package inventory_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestHeldSerials (V415; ADR-0083 As built V415): which of a material's
// serial numbers named are in stock at a storage location, sorted: one in
// stock elsewhere and one never received are left out, and the read fails
// outside a unit of work and on every database error.
func TestHeldSerials(t *testing.T) {
	e := serialSetup(t)
	h := endpoints(t)
	e.post(t, "561", e.of(nil, "G2", "G1"), e.of(map[string]any{"storage_location_id": e.s2}, "G3"))
	material := uuid.MustParse(e.gauge)
	var held []string
	if err := e.inRequest(t, func(ctx context.Context) error {
		var err error
		held, err = h.HeldSerials(ctx, material, e.p1, e.s1, []string{"G3", "G2", "G9", "G1"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"G1", "G2"}; !slices.Equal(held, want) {
		t.Errorf("the serial numbers held at S1: got %v, want %v", held, want)
	}
	read := func(ctx context.Context) error {
		_, err := h.HeldSerials(ctx, material, e.p1, e.s1, []string{"G1"})
		return err
	}
	if err := read(context.Background()); !errors.Is(err, reqctx.ErrOutsideRequest) {
		t.Errorf("outside a unit of work: got %v, want %v", err, reqctx.ErrOutsideRequest)
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "serial numbers held", read)
}
