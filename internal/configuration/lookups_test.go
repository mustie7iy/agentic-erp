package configuration_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/configuration"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// codes are the entries' codes with their names, as a test compares them.
func codes(entries []lookup.Entry) string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Code + "=" + e.Name
	}
	return strings.Join(out, "; ")
}

// TestCodeListProviders: a kind's provider reads the tenant's active
// configuration in the request's transaction: a company's list by the
// legal entity's id, searched and paged as the query says; a tenant-wide
// list whatever company the query names; nothing for a legal entity the
// configuration has no company for; and a refusal, never a list, without
// a configuration, a company's id or the company's code.
func TestCodeListProviders(t *testing.T) {
	e := setup(t, false)
	lists := configuration.CodeLists{CompanyCode: tenancy.CompanyCode(tenancy.Directory{})}.Kinds()
	other := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO tenancy.legal_entity (tenant_id, id, code, name, country_code, local_currency, fiscal_calendar_id, status, created_by, updated_by)
		VALUES ($1, $2, '9000', 'Not configured', 'US', 'USD', gen_random_uuid(), 'active', $3, $3)`, e.ten.ID, other, e.ten.Human.ID)
	for _, c := range []struct {
		name, kind string
		q          lookup.Query
		want       string
	}{
		{"a company's tax codes by code", "tax_code", lookup.Query{Company: e.le.String(), Limit: 10}, "V0=Input tax exempt; V1=Input tax, standard rate"},
		{"searched by the start of the name", "tax_code", lookup.Query{Company: e.le.String(), Prefix: "INPUT TAX,", Limit: 10}, "V1=Input tax, standard rate"},
		{"after the page before", "tax_code", lookup.Query{Company: e.le.String(), After: "V0", Limit: 10}, "V1=Input tax, standard rate"},
		{"cut to the limit", "tax_code", lookup.Query{Company: e.le.String(), Limit: 1}, "V0=Input tax exempt"},
		{"a legal entity the configuration does not name", "tax_code", lookup.Query{Company: other.String(), Limit: 10}, ""},
		{"a legal entity the tenant does not have", "tax_code", lookup.Query{Company: uuid.NewString(), Limit: 10}, ""},
		{"the tenant's payment terms", "payment_term", lookup.Query{Prefix: "NT3", Limit: 10}, "NT30=Net 30 days"},
		{"the tenant's payment terms, a company named", "payment_term", lookup.Query{Company: e.le.String(), Prefix: "nt3", Limit: 10}, "NT30=Net 30 days"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []lookup.Entry
			if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) (err error) {
				got, err = lists[c.kind].Provider(ctx, c.q)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if codes(got) != c.want {
				t.Errorf("entries: got %q, want %q", codes(got), c.want)
			}
			if got == nil {
				t.Error("entries: got nil, want a list, empty when nothing matches")
			}
		})
	}
	t.Run("a company's list without a company", func(t *testing.T) {
		err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
			_, err := lists["tax_code"].Provider(ctx, lookup.Query{Limit: 10})
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "configuration: pick list tax_code: company") {
			t.Errorf("got %v, want the missing company refused", err)
		}
	})
	t.Run("the company's code unread", func(t *testing.T) {
		unread := errors.New("no directory")
		broken := configuration.CodeLists{CompanyCode: func(context.Context, uuid.UUID) (string, bool, error) { return "", false, unread }}.Kinds()
		err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
			_, err := broken["expense_type"].Provider(ctx, lookup.Query{Company: e.le.String(), Limit: 10})
			return err
		})
		if !errors.Is(err, unread) {
			t.Errorf("got %v, want the directory's error", err)
		}
	})
	t.Run("without a configuration", func(t *testing.T) {
		bare := setup(t, true)
		for _, q := range []struct {
			kind string
			q    lookup.Query
		}{{"payment_term", lookup.Query{Limit: 10}}, {"tax_code", lookup.Query{Company: bare.le.String(), Limit: 10}}} {
			err := apitest.InRequest(t, bare.ten, bare.ten.Human, func(ctx context.Context) error {
				_, err := lists[q.kind].Provider(ctx, q.q)
				return err
			})
			if p := problem.From(err); err == nil || p.Status != http.StatusConflict || p.Code != "config.not_bootstrapped" {
				t.Errorf("%s: got %v, want 409 config.not_bootstrapped", q.kind, err)
			}
		}
	})
	t.Run("outside a unit of work", func(t *testing.T) {
		if _, err := lists["payment_term"].Provider(context.Background(), lookup.Query{Limit: 10}); err == nil {
			t.Error("got a list, want the missing transaction refused")
		}
	})
	apitest.EveryFailure(t, e.ten, e.ten.Human, "a company's pick list", func(ctx context.Context) error {
		_, err := lists["tax_code"].Provider(ctx, lookup.Query{Company: e.le.String(), Limit: 10})
		return err
	})
	apitest.EveryFailure(t, e.ten, e.ten.Human, "a tenant's pick list", func(ctx context.Context) error {
		_, err := lists["payment_term"].Provider(ctx, lookup.Query{Limit: 10})
		return err
	})
}

// TestLookupNumberRangeTypes: the document types number ranges exist
// for, each once across the fiscal years and the companies, of the
// company asked for or of the companies the caller may act in; a type
// the ranges' filter cannot name (a digit) or longer than an entry's
// code is left out.
func TestLookupNumberRangeTypes(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	pgtest.Exec(t, `INSERT INTO config.number_range (tenant_id, id, legal_entity_id, document_type, fiscal_year, first_value, last_value, next_value, is_gapless, created_by)
		SELECT $1, gen_random_uuid(), r.company, r.type, r.year, 1, 999, 1, false, $2
		FROM unnest($3::uuid[], $4::text[], $5::smallint[]) AS r(company, type, year)`, ten.ID, ten.Human.ID,
		[]uuid.UUID{ten.First, ten.First, ten.First, ten.First, ten.First, ten.First, ten.Second, ten.Second},
		[]string{"journal_sa", "journal_sa", "payment_run", "supplier_invoice", "order9", strings.Repeat("a", 101), "journal_sa", "asset"},
		[]int16{2026, 2027, 2026, 2026, 2026, 2026, 2026, 2026})
	named := func(codes ...string) []lookup.Entry {
		out := make([]lookup.Entry, len(codes))
		for i, c := range codes {
			out[i] = lookup.Entry{Code: c, Name: c}
		}
		return out
	}
	first := named("journal_sa", "payment_run", "supplier_invoice")
	t.Run("the companies the caller may act in", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, configuration.LookupNumberRangeTypes, apitest.LookupFixture{Local: ten.Local, WantLocal: first,
			Want: named("asset", "journal_sa", "payment_run", "supplier_invoice")})
	})
	t.Run("a company's", func(t *testing.T) {
		apitest.Lookup(t, ten.Tenant, configuration.LookupNumberRangeTypes, apitest.LookupFixture{Company: ten.First.String(), Outsider: ten.Agent,
			Local: ten.Local, Want: first, Elsewhere: ten.Second.String(), WantElsewhere: named("asset", "journal_sa")})
	})
	t.Run("a person who may act in no company", func(t *testing.T) {
		apitest.LookupEmpty(t, ten.Tenant, ten.Agent, configuration.LookupNumberRangeTypes, lookup.Query{Limit: 10})
	})
}
