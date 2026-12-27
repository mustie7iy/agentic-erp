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
	WHERE ($3::uuid IS NULL OR id = $3) AND ($1 OR id = ANY($2)) AND (lower(code) LIKE lower($4) OR lower(name) LIKE lower($4))`

// mixed is a kind whose codes the database's collation (en_US) and the
// byte order put differently: a1, B2, RE_2, RET in the first, B2, RET,
// RE_2, a1 in bytes.
const mixed = `SELECT '', v.code, v.code, false FROM (VALUES ('RE_2'), ('a1'), ('RET'), ('B2')) AS v (code)`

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
	defer func() { _ = tx.Rollback(ctx) }() // the test's reads are over; nothing is kept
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
			lookup.Select{Kind: "companies", SQL: `SELECT '', code, name, false FROM tenancy.legal_entity WHERE code <> $8`, Args: []any{"1000"}},
			[]string{"2000"}},
		{"in the byte order of the codes", lookup.Query{Limit: 10}, lookup.Select{Kind: "mixed", SQL: mixed}, []string{"B2", "RET", "RE_2", "a1"}},
		{"after a code, by bytes", lookup.Query{After: "RET", Limit: 10}, lookup.Select{Kind: "mixed", SQL: mixed}, []string{"RE_2", "a1"}},
		{"a page, by bytes", lookup.Query{After: "B2", Limit: 2}, lookup.Select{Kind: "mixed", SQL: mixed}, []string{"RET", "RE_2"}},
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
	for _, c := range []struct {
		name string
		q    lookup.Query
		code string
	}{
		{"no company where one is required", lookup.Query{Limit: 10}, "lookup.company_required"},
		{"a company that is no id", lookup.Query{Company: "1000", Limit: 10}, "request.reference_not_found"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := f.in(t, 0, func(ctx context.Context) error {
				_, err := lookup.Rows(ctx, c.q, required)
				return err
			})
			if err == nil {
				t.Fatalf("got no refusal, want 422 %s on legal_entity_id", c.code)
			}
			if p := problem.From(err); p.Status != 422 || p.Code != c.code || len(p.Errors) != 1 || p.Errors[0].Field != "legal_entity_id" {
				t.Errorf("got %d %s %+v, want 422 %s on legal_entity_id", p.Status, p.Code, p.Errors, c.code)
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

func TestPattern(t *testing.T) {
	if got, want := lookup.Pattern(`50%_a\b`), `50\%\_a\\b%`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
