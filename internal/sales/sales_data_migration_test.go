package sales_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// TestSalesDataMigrationOutsideAUnitOfWork: the migration's read of
// customers' sales data needs the request's transaction (V235); its
// set-up and its reads within one are the integration context's
// migration tests'.
func TestSalesDataMigrationOutsideAUnitOfWork(t *testing.T) {
	if _, err := (sales.SalesDataMigration{}).Groups(context.Background(), uuid.New(), nil); err == nil {
		t.Error("Groups outside a unit of work: got nil error, want an error")
	}
}

// TestTakeOverFunctions (V230): a migration run gives sales data whose
// partner functions were never set the ship-to parties, the first the
// default, the bill-to party and the payer SAP names, through the API's
// own rules; sales data whose functions were set before, emptied or not,
// keep them; a set naming nobody changes nothing; sales data not found
// is the API's 404.
func TestTakeOverFunctions(t *testing.T) {
	e := setupGroups(t)
	m := sales.SalesDataMigration{Endpoints: endpoints(t, time.Now())}
	other := e.partner(t, "BP70000011", "Northwind Halifax", "active", "customer")
	id := e.inGroup(t, e.customer, "")
	take := func(t *testing.T, customer uuid.UUID, shipTo []uuid.UUID, payer *uuid.UUID) error {
		t.Helper()
		return apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			return m.TakeOverFunctions(ctx, e.DE, customer, shipTo, nil, payer)
		})
	}
	functions := func(t *testing.T, id string) (string, any) {
		t.Helper()
		got, _ := e.In(t).Must(200, "GET", "/v1/customer-sales-data/"+id, "", "")
		return functionsOf(t, got), got["version"]
	}
	t.Run("a set naming nobody", func(t *testing.T) {
		if err := take(t, e.customer, nil, nil); err != nil {
			t.Fatalf("got %v, want no error", err)
		}
		got, version := functions(t, id)
		if got != "" {
			t.Errorf("functions: got %q, want none", got)
		}
		if version != float64(1) {
			t.Errorf("version: got %v, want 1, unchanged", version)
		}
	})
	t.Run("taken over", func(t *testing.T) {
		if err := take(t, e.customer, []uuid.UUID{e.customer, other}, &e.customer); err != nil {
			t.Fatalf("got %v, want no error", err)
		}
		want := "ship_to BP70000001 Northwind Traders true, ship_to BP70000011 Northwind Halifax false, payer BP70000001 Northwind Traders true"
		if got, _ := functions(t, id); got != want {
			t.Errorf("functions: got %s, want %s", got, want)
		}
	})
	t.Run("kept once set", func(t *testing.T) {
		e.In(t).Must(200, "PATCH", "/v1/customer-sales-data/"+id, `{"partner_functions": []}`, `"2"`)
		if err := take(t, e.customer, []uuid.UUID{other}, nil); err != nil {
			t.Fatalf("got %v, want no error", err)
		}
		if got, _ := functions(t, id); got != "" {
			t.Errorf("functions: got %q, want none, as kept", got)
		}
	})
	t.Run("waits for a change kept meanwhile", func(t *testing.T) {
		waiting := e.partner(t, "BP70000013", "Contoso", "active", "customer")
		did := e.inGroup(t, waiting, "")
		change, takeErr := apitest.Serialized(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			fs := []sales.PartnerFunction{{Function: sales.FunctionShipTo, PartnerID: other, Default: true}}
			_, err := m.Endpoints.ChangeSalesData(ctx, uuid.MustParse(did), func(int32) error { return nil }, sales.SalesDataChanges{Functions: &fs})
			return err
		}, func(ctx context.Context) error {
			return m.TakeOverFunctions(ctx, e.DE, waiting, []uuid.UUID{waiting}, nil, nil)
		})
		if change != nil {
			t.Fatalf("the change: got %v, want it kept", change)
		}
		if takeErr != nil {
			t.Fatalf("the takeover: got %v, want no error", takeErr)
		}
		if got, _ := functions(t, did); got != "ship_to BP70000011 Northwind Halifax true" {
			t.Errorf("functions: got %q, want the change kept meanwhile's", got)
		}
	})
	t.Run("sales data not found", func(t *testing.T) {
		err := e.inRequest(t, func(ctx context.Context) error {
			return m.TakeOverFunctions(ctx, e.DE, other, []uuid.UUID{other}, nil, nil)
		})
		refusal(t, err, 404, "request.not_found")
	})
	t.Run("database failures", func(t *testing.T) {
		fresh := e.partner(t, "BP70000012", "Fabrikam", "active", "customer")
		e.inGroup(t, fresh, "")
		apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "take over", func(ctx context.Context) error {
			return m.TakeOverFunctions(ctx, e.DE, fresh, []uuid.UUID{other}, nil, nil)
		})
		if err := m.TakeOverFunctions(context.Background(), e.DE, fresh, nil, nil, nil); err == nil {
			t.Error("outside a unit of work: got nil error, want an error")
		}
	})
}
