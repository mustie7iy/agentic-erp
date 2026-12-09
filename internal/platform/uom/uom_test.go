package uom_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/uom"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

// TestLookup: the standard units and the tenant's own, retired ones
// flagged, are found; another tenant's, a removed one and an unknown code
// are not.
func TestLookup(t *testing.T) {
	ten, other := pgtest.NewTenant(t), pgtest.NewTenant(t)
	for _, u := range []struct {
		tenant  any
		code    string
		dim     any
		retired bool
		removed bool
	}{{ten.ID, "CT12", nil, false, false}, {ten.ID, "LB", "mass", true, false}, {ten.ID, "BG", nil, false, true}, {other.ID, "PAL", nil, false, false}} {
		pgtest.Exec(t, `INSERT INTO materials.unit_of_measure (tenant_id, id, code, name, dimension, decimals, created_by, updated_by,
			retired_at, retired_by, removed_at, removed_by)
			VALUES ($1::uuid, gen_random_uuid(), $2, $2, $3, 0, $1::uuid, $1::uuid, CASE WHEN $4 THEN now() END, CASE WHEN $4 THEN $1::uuid END,
				CASE WHEN $5 THEN now() END, CASE WHEN $5 THEN $1::uuid END)`, u.tenant, u.code, u.dim, u.retired, u.removed)
	}
	ctx := context.Background()
	tx, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: ten.ID, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // read-only; nothing to keep
	got, err := uom.Lookup(ctx, tx, []string{"EA", "KG", "CT12", "LB", "BG", "PAL", "XX"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]uom.Unit{"EA": {"EA", "count", false, 6}, "KG": {"KG", "mass", false, 6}, "CT12": {"CT12", "", false, 0}, "LB": {"LB", "mass", true, 0}}
	if len(got) != len(want) {
		t.Errorf("units found: got %v, want %v", got, want)
	}
	for code, w := range want {
		if got[code] != w {
			t.Errorf("%s: got %+v, want %+v", code, got[code], w)
		}
	}
	if _, err := uom.Lookup(ctx, &pgtest.FailingTx{Tx: tx, FailAt: 1}, []string{"EA"}); !errors.Is(err, pgtest.ErrInjected) {
		t.Errorf("a failed read: got %v, want the injected failure", err)
	}
}
