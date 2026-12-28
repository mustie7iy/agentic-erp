package apitest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// LookupFixture is what a pick list's test set up, for Lookup to hold the
// kind's provider against (ADR-0087).
type LookupFixture struct {
	// As reads the list: a person who may act in Company. The tenant's
	// human when left out.
	As pgtest.Actor
	// Company is the legal entity the entries are read for, "" for a
	// kind that reads none. Required says the kind refuses a query
	// without one.
	Company  string
	Required bool
	// Want is every entry of the kind for Company, in code order. An
	// entry's ID is compared when it is given.
	Want []lookup.Entry
	// Elsewhere is another company of the tenant and WantElsewhere its
	// entries; "" for a kind no company narrows.
	Elsewhere     string
	WantElsewhere []lookup.Entry
	// Outsider is a person of the tenant who may not act in Company; the
	// list is empty for them. Left out for a kind no company narrows.
	Outsider pgtest.Actor
	// Local is a person who may act in Company alone (or, for a kind
	// read without a company, in the tenant's first company alone): they
	// read Want for Company, WantLocalElsewhere for Elsewhere (nothing,
	// but for a kind another company's record can cover) and, without a
	// company, WantLocal. Left out for a kind no company narrows.
	Local              pgtest.Actor
	WantLocal          []lookup.Entry
	WantLocalElsewhere []lookup.Entry
	// Shared are the entries of Want every tenant has (the standard
	// units of measure); another tenant sees these and nothing else of
	// Want.
	Shared []lookup.Entry
}

// Lookup checks a pick list provider against the fixture: the whole list
// in code order, a prefix of each code and of each name in either case,
// wildcards taken as text, pages by After, the limit, the company
// filter, the caller's company access, another tenant's view
// (row-level security) and every database failure.
func Lookup(t *testing.T, ten pgtest.Tenant, p lookup.Provider, f LookupFixture) {
	t.Helper()
	if f.As == (pgtest.Actor{}) {
		f.As = ten.Human
	}
	if len(f.Want) < 3 {
		t.Fatalf("lookup fixture: %d entries, want at least 3 so that pages and prefixes are judged", len(f.Want))
	}
	read := func(t *testing.T, ten pgtest.Tenant, as pgtest.Actor, q lookup.Query) []lookup.Entry {
		t.Helper()
		var got []lookup.Entry
		if err := InRequest(t, ten, as, func(ctx context.Context) (err error) {
			got, err = p(ctx, q)
			return err
		}); err != nil {
			t.Fatalf("lookup %+v: %v", q, err)
		}
		return got
	}
	all := lookup.Query{Company: f.Company, Limit: len(f.Want) + 5}
	t.Run("whole list", func(t *testing.T) { sameEntries(t, "whole list", read(t, ten, f.As, all), f.Want) })
	t.Run("prefixes", func(t *testing.T) {
		for _, prefix := range lookupPrefixes(f.Want) {
			q := all
			q.Prefix = prefix
			sameEntries(t, "prefix "+prefix, read(t, ten, f.As, q), prefixed(f.Want, prefix))
		}
	})
	t.Run("pages", func(t *testing.T) {
		lookupPages(t, f, func(q lookup.Query) []lookup.Entry { return read(t, ten, f.As, q) })
	})
	t.Run("companies", func(t *testing.T) { lookupCompanies(t, ten, p, f, read) })
	t.Run("another tenant", func(t *testing.T) {
		other := pgtest.NewTenant(t)
		other.AllCompanies(t, other.Human)
		lookupForeign(t, f, read(t, other, other.Human, all))
	})
	t.Run("database failures", func(t *testing.T) {
		EveryFailure(t, ten, f.As, "lookup", func(ctx context.Context) error {
			_, err := p(ctx, all)
			return err
		})
	})
}

// lookupPages reads the list two entries at a time, each page after the
// last code of the one before, and checks the pages make the whole list;
// then that a limit of zero answers nothing.
func lookupPages(t *testing.T, f LookupFixture, read func(lookup.Query) []lookup.Entry) {
	t.Helper()
	var got []lookup.Entry
	q := lookup.Query{Company: f.Company, Limit: 2}
	for range len(f.Want) + 1 {
		page := read(q)
		if len(page) == 0 {
			break
		}
		if len(page) > 2 {
			t.Fatalf("page after %q: got %d entries, want at most 2", q.After, len(page))
		}
		got = append(got, page...)
		q.After = page[len(page)-1].Code
	}
	sameEntries(t, "pages of two", got, f.Want)
	q.Limit, q.After = 0, ""
	if got := read(q); len(got) != 0 {
		t.Errorf("limit 0: got %d entries, want none", len(got))
	}
}

// lookupForeign checks what another tenant read: none of the fixture's
// entries but those every tenant has.
func lookupForeign(t *testing.T, f LookupFixture, got []lookup.Entry) {
	t.Helper()
	for _, e := range got {
		same := func(w lookup.Entry) bool { return sameEntry(e, w) }
		if slices.ContainsFunc(f.Want, same) && !slices.ContainsFunc(f.Shared, same) {
			t.Errorf("another tenant reads %+v", e)
		}
	}
}

// lookupCompanies checks what a kind makes of the company: another
// company's entries, a person who may not act in it, one that is no id
// and none where one is required.
func lookupCompanies(t *testing.T, ten pgtest.Tenant, p lookup.Provider, f LookupFixture,
	read func(*testing.T, pgtest.Tenant, pgtest.Actor, lookup.Query) []lookup.Entry) {
	t.Helper()
	if f.Elsewhere != "" {
		sameEntries(t, "another company", read(t, ten, f.As, lookup.Query{Company: f.Elsewhere, Limit: 100}), f.WantElsewhere)
	}
	if f.Outsider != (pgtest.Actor{}) {
		if got := read(t, ten, f.Outsider, lookup.Query{Company: f.Company, Limit: 100}); len(got) != 0 {
			t.Errorf("a person who may not act in the company: got %d entries, want none", len(got))
		}
	}
	if f.Local != (pgtest.Actor{}) {
		if f.Company != "" {
			sameEntries(t, "a person of this company alone", read(t, ten, f.Local, lookup.Query{Company: f.Company, Limit: 100}), f.Want)
		} else {
			sameEntries(t, "a person of one company, no company asked", read(t, ten, f.Local, lookup.Query{Limit: 100}), f.WantLocal)
		}
		if f.Elsewhere != "" {
			sameEntries(t, "a person of this company alone, another company", read(t, ten, f.Local, lookup.Query{Company: f.Elsewhere, Limit: 100}),
				f.WantLocalElsewhere)
		}
	}
	refused := func(name string, q lookup.Query, code string) {
		err := InRequest(t, ten, f.As, func(ctx context.Context) error {
			_, err := p(ctx, q)
			return err
		})
		if got := problem.From(err); err == nil || got.Code != code {
			t.Errorf("%s: got %v, want %s", name, err, code)
		}
	}
	if f.Company != "" {
		refused("a company that is no id", lookup.Query{Company: "1000", Limit: 10}, "request.reference_not_found")
	}
	if f.Required {
		refused("no company", lookup.Query{Limit: 10}, "lookup.company_required")
	}
}

// lookupPrefixes are the prefixes a fixture is searched by: each code
// whole and its first character, each name's first word, in capitals and
// in small letters, and the two LIKE wildcards.
func lookupPrefixes(want []lookup.Entry) []string {
	out := []string{"%", "_", "no such entry"}
	for _, e := range want {
		word, _, _ := strings.Cut(e.Name, " ")
		for _, p := range []string{e.Code, e.Code[:1], word} {
			if p != "" {
				out = append(out, strings.ToUpper(p), strings.ToLower(p))
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func prefixed(want []lookup.Entry, prefix string) []lookup.Entry {
	prefix = strings.ToLower(prefix)
	out := []lookup.Entry{}
	for _, e := range want {
		if strings.HasPrefix(strings.ToLower(e.Code), prefix) || strings.HasPrefix(strings.ToLower(e.Name), prefix) {
			out = append(out, e)
		}
	}
	return out
}

// sameEntry compares the ids only where the fixture gives one.
func sameEntry(got, want lookup.Entry) bool {
	if want.ID == "" {
		got.ID = ""
	}
	return got == want
}

// A list is in the byte order of its codes, each code once, whatever the
// order the fixture names its entries in: the page after a code is read
// by that order (ADR-0087 §4), so another would skip or repeat entries.
func sameEntries(t *testing.T, what string, got, want []lookup.Entry) {
	t.Helper()
	want = slices.Clone(want)
	slices.SortFunc(want, func(a, b lookup.Entry) int { return cmp.Compare(a.Code, b.Code) })
	if !slices.EqualFunc(got, want, sameEntry) {
		t.Errorf("%s:\n got  %+v\n want %+v", what, got, want)
	}
}

// LookupTenant is a tenant for a pick list's test: two companies, 1000
// and 2000, that its human may act in. Its agent may act in neither (the
// fixture's Outsider); Local, its service, in the first alone.
type LookupTenant struct {
	pgtest.Tenant
	First, Second uuid.UUID
	Local         pgtest.Actor
}

// NewLookupTenant creates a LookupTenant.
func NewLookupTenant(tb testing.TB) LookupTenant {
	tb.Helper()
	ten := LookupTenant{Tenant: pgtest.NewTenant(tb), First: uuid.Must(uuid.NewV7()), Second: uuid.Must(uuid.NewV7())}
	ten.AllCompanies(tb, ten.Human)
	pgtest.Exec(tb, `INSERT INTO tenancy.legal_entity (tenant_id, id, code, name, country_code, local_currency, fiscal_calendar_id, status, created_by, updated_by)
		VALUES ($1, $2, '1000', 'Acme Corp US', 'US', 'USD', gen_random_uuid(), 'active', $4, $4), ($1, $3, '2000', 'Acme GmbH', 'DE', 'EUR', gen_random_uuid(), 'active', $4, $4)`,
		ten.ID, ten.First, ten.Second, ten.Human.ID)
	ten.Local = ten.Service
	pgtest.Exec(tb, `INSERT INTO identity.company_access (tenant_id, id, principal_id, legal_entity_id, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, current_date - 1, $4)`, ten.ID, ten.Local.ID, ten.First, ten.Human.ID)
	return ten
}

// IDs are n new ids as text, for a fixture's rows and the entries
// expected of them.
func IDs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = uuid.Must(uuid.NewV7()).String()
	}
	return out
}

// LookupIs checks one query's answer.
func LookupIs(t *testing.T, ten pgtest.Tenant, as pgtest.Actor, p lookup.Provider, q lookup.Query, want []lookup.Entry) {
	t.Helper()
	var got []lookup.Entry
	if err := InRequest(t, ten, as, func(ctx context.Context) (err error) {
		got, err = p(ctx, q)
		return err
	}); err != nil {
		t.Fatalf("lookup %+v: %v", q, err)
	}
	sameEntries(t, "lookup", got, want)
}

// LookupEmpty checks that a query answers nothing: a person who may act
// in no company asking a kind without naming one.
func LookupEmpty(t *testing.T, ten pgtest.Tenant, as pgtest.Actor, p lookup.Provider, q lookup.Query) {
	t.Helper()
	LookupIs(t, ten, as, p, q, nil)
}

// LookupReadsAtMost checks that a query finds entries by reading at most
// most rows of table (schema.name), heap rows and the entries of its
// indexes together: an index answers its prefix, not a walk through the
// tenant's rows. The query runs six times before it is measured, as the
// listings' plan tests run theirs (pgtest.ReadsAPage).
func LookupReadsAtMost(t *testing.T, ten pgtest.Tenant, as pgtest.Actor, p lookup.Provider, q lookup.Query, table string, most int) {
	t.Helper()
	const read = `SELECT coalesce(sum(pg_stat_get_xact_tuples_returned(c.oid) + pg_stat_get_xact_tuples_fetched(c.oid)), 0) FROM pg_class c
		WHERE c.oid = $1::regclass OR c.oid IN (SELECT indexrelid FROM pg_index WHERE indrelid = $1::regclass)`
	if err := InRequest(t, ten, as, func(ctx context.Context) error {
		tx, _ := reqctx.TxFrom(ctx) // InRequest set it
		for range 6 {
			if _, err := p(ctx, q); err != nil {
				return err
			}
		}
		var before, after int
		if err := tx.QueryRow(ctx, read, table).Scan(&before); err != nil {
			return fmt.Errorf("rows read before: %w", err)
		}
		got, err := p(ctx, q)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, read, table).Scan(&after); err != nil {
			return fmt.Errorf("rows read after: %w", err)
		}
		if len(got) == 0 {
			t.Errorf("lookup %+v: no entry found, so nothing was measured", q)
		}
		if n := after - before; n > most || n == 0 {
			t.Errorf("rows and index entries of %s read for %+v (%d entries): got %d, want 1 to %d", table, q, len(got), n, most)
		}
		return nil
	}); err != nil {
		t.Fatalf("lookup %+v: %v", q, err)
	}
}

// LookupKinds are the pick lists the contract's listLookupEntries names
// (the open enumeration of its kind).
func LookupKinds(tb testing.TB) []string {
	tb.Helper()
	var spec struct {
		Paths map[string]struct {
			Get struct {
				Parameters []struct {
					Name   string `json:"name"`
					Schema struct {
						Kinds []string `json:"x-extensible-enum"`
					} `json:"schema"`
				} `json:"parameters"`
			} `json:"get"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(api.SpecJSON(), &spec); err != nil {
		tb.Fatal(err)
	}
	for _, p := range spec.Paths["/v1/lookups/{kind}"].Get.Parameters {
		if p.Name == "kind" && len(p.Schema.Kinds) > 0 {
			return p.Schema.Kinds
		}
	}
	tb.Fatal("the contract's listLookupEntries names no kinds")
	return nil
}
