// Package uom reads the units of measure a tenant may name: the
// platform's standard units and the tenant's own (ADR-0082 As built V336;
// ADR-0003 for the tenant's, read under row-level security through the
// security-invoker view ref.unit_of_measure_all). Every context that
// checks a unit code reads it here, so a tenant's unit is taken alike in
// materials, sales, controlling and the SAP material load.
package uom

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// Querier is what Lookup reads with: a request's transaction.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Unit is a unit of measure the tenant may name.
type Unit struct {
	Code string
	// Dimension is what it measures; "" for a tenant's unit of none.
	Dimension string
	// Retired is a tenant's unit retired from new use: named where it is,
	// given to no material anew.
	Retired bool
	// Decimals are the decimals a material's quantity in it may have: a
	// tenant's unit's own, six for a standard unit (money.QuantityDecimals).
	Decimals int
}

// Lookup reads the units among codes the tenant may name, by code; a code
// it may not name is absent.
func Lookup(ctx context.Context, q Querier, codes []string) (map[string]Unit, error) {
	rows, _ := q.Query(ctx, `SELECT code, coalesce(dimension, ''), retired, coalesce(decimals, $2) FROM ref.unit_of_measure_all WHERE code = ANY($1)`,
		codes, money.QuantityDecimals)
	out := map[string]Unit{}
	var u Unit
	if _, err := pgx.ForEachRow(rows, []any{&u.Code, &u.Dimension, &u.Retired, &u.Decimals}, func() error {
		out[u.Code] = u
		return nil
	}); err != nil {
		return nil, fmt.Errorf("uom: read %d units of measure: %w", len(codes), err)
	}
	return out, nil
}
