package sales

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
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
	_, err := m.Endpoints.SetUpSalesData(ctx, legalEntity, customer, group, nil, nil)
	return err
}

// TakeOverFunctions gives a customer's sales data in a company the
// partner functions SAP names (V230; ADR-0067 As built V230): its ship-to
// parties, the first the default, and its bill-to party and payer, nil
// for the customer itself. It sets them only on sales data whose partner
// functions were never set, so that a later run never overwrites what was
// kept on the platform since, an emptied set included. The sales data is
// locked first (ADR-0008), so that a change kept meanwhile is seen; then
// it changes through ChangeSalesData, the API's own rules, audit record
// and event. Sales data not found is the API's 404.
func (m SalesDataMigration) TakeOverFunctions(ctx context.Context, legalEntity, customer uuid.UUID, shipTo []uuid.UUID, billTo, payer *uuid.UUID) error {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	var id uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM sales.customer_sales_data WHERE legal_entity_id = $1 AND customer_id = $2 FOR UPDATE`,
		legalEntity, customer).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem.NotFoundOf("customer sales data")
	}
	if err != nil {
		return fmt.Errorf("sales: lock the sales data of customer %s in company %s: %w", customer, legalEntity, err)
	}
	// A statement of its own, so that its snapshot, taken once the lock
	// is held, sees the functions a change that held the lock before kept;
	// the locking statement's own snapshot predates them.
	var held bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM sales.customer_partner_function WHERE sales_data_id = $1)`, id).Scan(&held)
	if err != nil {
		return fmt.Errorf("sales: the partner functions of sales data %s: %w", id, err)
	}
	fs := takenOver(shipTo, billTo, payer)
	if held || len(fs) == 0 {
		return nil
	}
	_, err = m.Endpoints.ChangeSalesData(ctx, id, func(int32) error { return nil }, SalesDataChange{Functions: &fs})
	return err
}

// takenOver is the set TakeOverFunctions names.
func takenOver(shipTo []uuid.UUID, billTo, payer *uuid.UUID) []PartnerFunction {
	var fs []PartnerFunction
	for i, id := range shipTo {
		fs = append(fs, PartnerFunction{Function: FunctionShipTo, PartnerID: id, Default: i == 0})
	}
	for _, f := range []struct {
		function string
		id       *uuid.UUID
	}{{FunctionBillTo, billTo}, {FunctionPayer, payer}} {
		if f.id != nil {
			fs = append(fs, PartnerFunction{Function: f.function, PartnerID: *f.id, Default: true})
		}
	}
	return fs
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
