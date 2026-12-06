package sales_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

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
