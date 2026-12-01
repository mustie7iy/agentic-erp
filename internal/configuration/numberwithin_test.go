package configuration_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/configuration"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestNumberWithin: a number is within a range when it is the range's
// prefix and a number from its first to its last, written without a
// leading zero, as Next writes it (ADR-0064 As built T60q); the check
// draws nothing. A range the configuration lacks is Next's 422
// config.no_number_range, and every database failure is reported.
func TestNumberWithin(t *testing.T) {
	f := fixture.New(t, perms...)
	// Company 2000's 2026 sales order range: SO, 100000 to 999999.
	within := func(t *testing.T, number string) bool {
		t.Helper()
		var got bool
		if err := apitest.InRequest(t, f.Tenant, f.Tenant.Human, func(ctx context.Context) error {
			var err error
			got, err = (configuration.Numbers{}).Within(ctx, f.DE, "sales_order", 2026, number)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	var before int64
	pgtest.Scan(t, `SELECT next_value FROM config.number_range WHERE tenant_id = $1 AND legal_entity_id = $2 AND document_type = 'sales_order'
		AND fiscal_year = 2026`, []any{f.Tenant.ID, f.DE}, &before)
	for _, c := range []struct {
		number string
		want   bool
	}{
		{"SO100000", true},
		{"SO999999", true},
		{"SO543210", true},
		{"SO99999", false},                // below the first
		{"SO1000000", false},              // above the last
		{"SO0100000", false},              // a leading zero
		{"PO100000", false},               // another prefix
		{"100000", false},                 // no prefix
		{"SO", false},                     // no number
		{"SO10000A", false},               // not a number
		{"SO99999999999999999999", false}, // beyond what a number holds
	} {
		t.Run(c.number, func(t *testing.T) {
			if got := within(t, c.number); got != c.want {
				t.Errorf("%s within SO100000-SO999999: got %v, want %v", c.number, got, c.want)
			}
		})
	}
	var after int64
	pgtest.Scan(t, `SELECT next_value FROM config.number_range WHERE tenant_id = $1 AND legal_entity_id = $2 AND document_type = 'sales_order'
		AND fiscal_year = 2026`, []any{f.Tenant.ID, f.DE}, &after)
	if after != before {
		t.Errorf("next number after the checks: got %d, want %d", after, before)
	}
	t.Run("no range", func(t *testing.T) {
		err := apitest.InRequest(t, f.Tenant, f.Tenant.Human, func(ctx context.Context) error {
			_, err := (configuration.Numbers{}).Within(ctx, f.DE, "sales_order", 2999, "SO100000")
			return err
		})
		if pr := (*problem.Problem)(nil); !errors.As(err, &pr) || pr.Code != "config.no_number_range" {
			t.Errorf("a range the configuration lacks: got %v, want config.no_number_range", err)
		}
	})
	t.Run("database failures", func(t *testing.T) {
		apitest.EveryFailure(t, f.Tenant, f.Tenant.Human, "the sales_order number range", func(ctx context.Context) error {
			_, err := (configuration.Numbers{}).Within(ctx, f.DE, "sales_order", 2026, "SO100000")
			return err
		})
	})
	t.Run("outside a unit of work", func(t *testing.T) {
		if _, err := (configuration.Numbers{}).Within(context.Background(), uuid.New(), "sales_order", 2026, "SO1"); !errors.Is(err, reqctx.ErrOutsideRequest) {
			t.Errorf("a check outside a unit of work: got %v, want reqctx.ErrOutsideRequest", err)
		}
	})
}
