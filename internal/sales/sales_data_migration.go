package sales

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// SalesDataMigration is customers' sales data as the integration context's
// migration runs set it up from SAP's sales area data and read it back for
// their reconciliation (V235; ADR-0063 As built V235). It sets up through
// SetUpSalesData, the API's own rules, audit record and event.
type SalesDataMigration struct{ Endpoints *Endpoints }

// SetUp sets up a customer's sales data in a company with its price group,
// nil for none (SetUpSalesData), its partial delivery rule allowed: SAP's
// rule is not migrated (V260).
func (m SalesDataMigration) SetUp(ctx context.Context, legalEntity, customer uuid.UUID, group *string) error {
	_, err := m.Endpoints.SetUpSalesData(ctx, legalEntity, customer, group, nil)
	return err
}

// Groups is the sales data of the customers in the company, by customer:
// its price group, "" for none. A customer without sales data there is
// absent.
func (SalesDataMigration) Groups(ctx context.Context, legalEntity uuid.UUID, customers []uuid.UUID) (map[uuid.UUID]string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT customer_id, coalesce(price_group, '') FROM sales.customer_sales_data
		WHERE legal_entity_id = $1 AND customer_id = ANY($2)`, legalEntity, customers)
	out := map[uuid.UUID]string{}
	var id uuid.UUID
	var group string
	if _, err := pgx.ForEachRow(rows, []any{&id, &group}, func() error { out[id] = group; return nil }); err != nil {
		return nil, fmt.Errorf("sales: read the sales data of %d customers in company %s: %w", len(customers), legalEntity, err)
	}
	return out, nil
}
