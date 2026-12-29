package endpoint_test

import (
	"context"
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/analytics/endpoint"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/configuration"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// metricsRead are the metrics the tenant's human is listed, by name, and
// the label of each.
func metricsRead(t *testing.T, e fixture.Env, q lookup.Query) ([]string, map[string]string) {
	t.Helper()
	metrics := (&endpoint.Endpoints{Configs: configuration.Settings{}}).LookupMetrics
	var got []lookup.Entry
	if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) (err error) {
		got, err = metrics(ctx, q)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Error("entries: got nil, want a list, empty when the caller reads no metric")
	}
	names, labels := []string{}, map[string]string{}
	for _, m := range got {
		names = append(names, m.Code)
		labels[m.Code] = m.Name
	}
	return names, labels
}

// TestLookupMetrics (ADR-0087 As built, lane lkk): the pick list of the
// governed model's metrics names a metric only to a caller who may read
// its data, as a query of it is refused otherwise: by the permissions of
// its datasets, of the organization and of the names it shows, a
// permission barred by a segregation-of-duties rule counting as not
// held; a derived metric by those of the metrics it is computed from.
func TestLookupMetrics(t *testing.T) {
	journal := []string{"ledger.entry.read", "ledger.account.read", "partner.supplier.read", "tenancy.org.read"}
	for _, c := range []struct {
		name        string
		permissions []string
		bar         string // a permission a segregation-of-duties rule bars against audit.chain.verify, which the caller holds too
		listed      []string
		not         []string
	}{
		{"the journal's reader", journal, "", []string{"revenue", "income", "expenses", "operating_profit", "operating_margin", "open_payables"},
			[]string{"purchase_order_value", "invoice_value", "spend", "actual", "plan_amount", "order_intake"}},
		{"the orders' reader too", append(slices.Clone(journal), "procurement.order.read"), "", []string{"revenue", "purchase_order_value", "purchase_order_count"},
			[]string{"invoice_value", "spend", "actual"}},
		{"the cash forecast's reader, who reads no partner or account", []string{"cash.forecast.read", "tenancy.org.read"}, "",
			[]string{"actual", "forecast_lag_0", "accuracy_lag_0"}, []string{"revenue", "purchase_order_value"}},
		{"without the organization's read", []string{"ledger.entry.read", "ledger.account.read", "partner.supplier.read"}, "", nil, []string{"revenue", "actual"}},
		{"a holder of the lookup's permission alone", []string{"lookup.code.read"}, "", nil, []string{"revenue", "actual"}},
		{"the journal's read barred by a segregation-of-duties rule", append(slices.Clone(journal), "audit.chain.verify", "cash.forecast.read"), "ledger.entry.read",
			[]string{"actual"}, []string{"revenue", "operating_margin"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := fixture.New(t, c.permissions...)
			if c.bar != "" {
				pgtest.Exec(t, `INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
					VALUES ($1, gen_random_uuid(), 'audit.chain.verify', $3, 'Read or verify', current_date, $2)`, e.Tenant.ID, e.Tenant.Human.ID, c.bar)
			}
			names, _ := metricsRead(t, e, lookup.Query{Limit: 500})
			for _, m := range c.listed {
				if !slices.Contains(names, m) {
					t.Errorf("%s: not listed, want it: the caller may read its data (listed: %v)", m, names)
				}
			}
			for _, m := range c.not {
				if slices.Contains(names, m) {
					t.Errorf("%s: listed, want it left out: the caller may not read its data", m)
				}
			}
			if c.listed == nil && len(names) != 0 {
				t.Errorf("metrics: got %v, want none", names)
			}
			if !slices.IsSorted(names) {
				t.Errorf("metrics: got %v, want them by name", names)
			}
		})
	}
	t.Run("named by its label, searched and paged", func(t *testing.T) {
		e := fixture.New(t, journal...)
		names, labels := metricsRead(t, e, lookup.Query{Prefix: "OPERATING", Limit: 10})
		if want := []string{"expenses", "operating_margin", "operating_profit"}; !slices.Equal(names, want) {
			t.Errorf("searched by the start of a name or a label: got %v, want %v", names, want)
		}
		if labels["expenses"] != "Operating expenses" || labels["operating_margin"] != "Operating margin" {
			t.Errorf("labels: got %v, want each metric's label as its name", labels)
		}
		if names, _ := metricsRead(t, e, lookup.Query{Prefix: "operating", After: "expenses", Limit: 1}); !slices.Equal(names, []string{"operating_margin"}) {
			t.Errorf("the page after expenses: got %v, want operating_margin alone", names)
		}
	})
	t.Run("without a configuration", func(t *testing.T) {
		bare := pgtest.NewTenant(t, journal...)
		err := apitest.InRequest(t, bare, bare.Human, func(ctx context.Context) error {
			_, err := (&endpoint.Endpoints{Configs: configuration.Settings{}}).LookupMetrics(ctx, lookup.Query{Limit: 10})
			return err
		})
		if err == nil {
			t.Error("got a list, want the missing configuration refused")
		}
	})
	e := fixture.New(t, journal...)
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "the metrics' pick list", func(ctx context.Context) error {
		_, err := (&endpoint.Endpoints{Configs: configuration.Settings{}}).LookupMetrics(ctx, lookup.Query{Limit: 10})
		return err
	})
}
