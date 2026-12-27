package lookup_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

// companies is a pick list over the tenant's legal entities, standing in
// for a context's kind.
const companies = `SELECT id::text, code, name, status <> 'active' FROM tenancy.legal_entity
	WHERE ($3::uuid IS NULL OR id = $3) AND ($1 OR id = ANY($2)) AND (lower(code) LIKE lower($4) OR lower(name) LIKE lower($4))
		AND code > $6 ORDER BY code LIMIT $7`

type fixture struct {
	ten    pgtest.Tenant
	us, de uuid.UUID
}

func setup(t *testing.T) fixture {
	t.Helper()
	f := fixture{ten: pgtest.NewTenant(t), us: uuid.Must(uuid.NewV7()), de: uuid.Must(uuid.NewV7())}
	pgtest.Exec(t, `INSERT INTO tenancy.legal_entity (tenant_id, id, code, name, country_code, local_currency, fiscal_calendar_id, status, created_by, updated_by)
		VALUES ($1, $2, '1000', 'Acme 100%', 'US', 'USD', gen_random_uuid(), 'active', $4, $4), ($1, $3, '2000', 'acme GmbH', 'DE', 'EUR', gen_random_uuid(), 'blocked', $4, $4)`,
		f.ten.ID, f.us, f.de, f.ten.Human.ID)
	return f
}

// in runs fn as the tenant's human in a transaction of the application's
// role, failing its failAt-th statement when that is above zero.
func (f fixture) in(t *testing.T, failAt int, fn func(ctx context.Context) error) error {
	t.Helper()
	ctx := context.Background()
	tx, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: f.ten.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // the test's reads are over; nothing is kept
	used := tx
	if failAt > 0 {
		used = &pgtest.FailingTx{Tx: tx, FailAt: failAt}
	}
	return fn(reqctx.WithPrincipal(reqctx.WithTx(ctx, used), reqctx.Principal{ID: f.ten.Human.ID, Kind: "human", TenantID: f.ten.ID}))
}

func (f fixture) codes(t *testing.T, q lookup.Query, s lookup.Select) []string {
	t.Helper()
	var got []string
	if err := f.in(t, 0, func(ctx context.Context) error {
		entries, err := lookup.Rows(ctx, q, s)
		for _, e := range entries {
			got = append(got, e.Code)
		}
		return err
	}); err != nil {
		t.Fatalf("lookup %+v: %v", q, err)
	}
	return got
}

func TestRows(t *testing.T) {
	f := setup(t)
	optional := lookup.Select{Kind: "companies", Company: lookup.CompanyOptional, SQL: companies}
	if got := f.codes(t, lookup.Query{Limit: 10}, optional); len(got) != 0 {
		t.Errorf("a person with no company: got %v, want none", got)
	}
	f.ten.AllCompanies(t, f.ten.Human)
	for _, c := range []struct {
		name string
		q    lookup.Query
		s    lookup.Select
		want []string
	}{
		{"every entry", lookup.Query{Limit: 10}, optional, []string{"1000", "2000"}},
		{"a company", lookup.Query{Company: f.de.String(), Limit: 10}, optional, []string{"2000"}},
		{"a name in another case", lookup.Query{Prefix: "ACME g", Limit: 10}, optional, []string{"2000"}},
		{"a wildcard is text", lookup.Query{Prefix: "acme 100%", Limit: 10}, optional, []string{"1000"}},
		{"a wildcard alone", lookup.Query{Prefix: "_", Limit: 10}, optional, nil},
		{"after a code", lookup.Query{After: "1000", Limit: 10}, optional, []string{"2000"}},
		{"the limit", lookup.Query{Limit: 1}, optional, []string{"1000"}},
		{"a limit below zero", lookup.Query{Limit: -1}, optional, nil},
		{"a tenant-wide kind reads no company", lookup.Query{Company: "not read", Limit: 10},
			lookup.Select{Kind: "companies", SQL: `SELECT '', code, name, false FROM tenancy.legal_entity WHERE code > $6 AND code <> $8 ORDER BY code LIMIT $7`, Args: []any{"1000"}},
			[]string{"2000"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := f.codes(t, c.q, c.s); !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
	t.Run("an entry", func(t *testing.T) {
		var got []lookup.Entry
		if err := f.in(t, 0, func(ctx context.Context) (err error) {
			got, err = lookup.Rows(ctx, lookup.Query{Prefix: "2", Limit: 10}, optional)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if want := []lookup.Entry{{ID: f.de.String(), Code: "2000", Name: "acme GmbH", Inactive: true}}; !slices.Equal(got, want) {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})
}

func TestRowsRefusals(t *testing.T) {
	f := setup(t)
	required := lookup.Select{Kind: "companies", Company: lookup.CompanyRequired, SQL: companies}
	for name, q := range map[string]lookup.Query{"no company where one is required": {Limit: 10}, "a company that is no id": {Company: "1000", Limit: 10}} {
		t.Run(name, func(t *testing.T) {
			err := f.in(t, 0, func(ctx context.Context) error {
				_, err := lookup.Rows(ctx, q, required)
				return err
			})
			if p := problem.From(err); err == nil || p.Status != 400 || p.Code != "request.invalid_parameter" || len(p.Errors) != 1 || p.Errors[0].Field != "company" {
				t.Errorf("got %v, want 400 request.invalid_parameter on company", err)
			}
		})
	}
	t.Run("outside a request", func(t *testing.T) {
		if _, err := lookup.Rows(context.Background(), lookup.Query{}, required); err == nil {
			t.Error("got no error, want one: there is no transaction")
		}
	})
	for at, name := range map[int]string{1: "the company access fails", 2: "the query fails"} {
		t.Run(name, func(t *testing.T) {
			err := f.in(t, at, func(ctx context.Context) error {
				_, err := lookup.Rows(ctx, lookup.Query{Company: f.us.String(), Limit: 10}, required)
				return err
			})
			if !errors.Is(err, pgtest.ErrInjected) {
				t.Errorf("got %v, want the injected failure", err)
			}
		})
	}
}

func TestFilter(t *testing.T) {
	entries := []lookup.Entry{{Code: "B2", Name: "beta"}, {Code: "A1", Name: "Alpha"}, {Code: "a3", Name: "Gamma", Inactive: true}, {Code: "C4", Name: "b_%"}}
	for _, c := range []struct {
		name string
		q    lookup.Query
		want []string
	}{
		{"code order", lookup.Query{Limit: 10}, []string{"A1", "B2", "C4", "a3"}},
		{"a code in another case", lookup.Query{Prefix: "a", Limit: 10}, []string{"A1", "a3"}},
		{"a name in another case", lookup.Query{Prefix: "B", Limit: 10}, []string{"B2", "C4"}},
		{"after a code", lookup.Query{After: "B2", Limit: 10}, []string{"C4", "a3"}},
		{"the limit", lookup.Query{Limit: 1}, []string{"A1"}},
		{"a limit below zero", lookup.Query{Limit: -1}, []string{}},
		{"no match", lookup.Query{Prefix: "%", Limit: 10}, []string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := []string{}
			for _, e := range lookup.Filter(entries, c.q) {
				got = append(got, e.Code)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
	if entries[0].Code != "B2" {
		t.Errorf("the entries given were reordered: first is %s", entries[0].Code)
	}
}

func TestPattern(t *testing.T) {
	if got, want := lookup.Pattern(`50%_a\b`), `50\%\_a\\b%`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
