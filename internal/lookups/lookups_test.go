package lookups_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/lookups"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

// shown is a page's entries as a test compares them: code=name each.
func shown(t *testing.T, page map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range apitest.List(t, page, "items") {
		e, _ := it.(map[string]any)
		out = append(out, fmt.Sprintf("%v=%v", e["code"], e["name"]))
		for k := range e {
			if k != "code" && k != "name" {
				t.Errorf("entry %v: got the field %s, want code and name alone", e["code"], k)
			}
		}
	}
	return strings.Join(out, "; ")
}

// TestLookupEntries (ADR-0087): a holder of lookup.code.read alone reads
// a company's tax codes and the tenant's payment terms with their names,
// searches them by the start of code or name and pages through them.
func TestLookupEntries(t *testing.T) {
	e := fixture.New(t, lookups.CodeRead)
	us := "legal_entity_id=" + e.US.String()
	for _, c := range []struct{ name, path, want string }{
		{"a company's tax codes", "tax_code?" + us, "V0=Input tax exempt; V1=Input tax, standard rate"},
		{"its input codes", "input_tax_code?" + us, "V0=Input tax exempt; V1=Input tax, standard rate"},
		{"its output codes", "output_tax_code?" + us, ""},
		{"by the start of the code", "tax_code?q=v1&" + us, "V1=Input tax, standard rate"},
		{"by the start of the name", "tax_code?q=Input+tax+ex&" + us, "V0=Input tax exempt"},
		{"nothing found", "tax_code?q=zz&" + us, ""},
		{"the tenant's payment terms", "payment_term?q=NT3", "NT30=Net 30 days"},
		{"the tenant's payment terms, a company named", "payment_term?q=NT3&" + us, "NT30=Net 30 days"},
		{"a UAE credit note's reasons", "credit_note_reason?q=DL8.61.1.A", "DL8.61.1.A=DL8.61.1.A"},
		{"the permission catalog", "permission?q=lookup.code",
			"lookup.code.read=Read the pick lists of codes and non-personal master data, by code and name only"},
	} {
		t.Run(c.name, func(t *testing.T) {
			page, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/"+c.path, "", "")
			if got := shown(t, page); got != c.want {
				t.Errorf("entries: got %q, want %q", got, c.want)
			}
			if _, more := page["next_page_token"]; more {
				t.Errorf("next page: got a token, want none after the last entry")
			}
		})
	}
	t.Run("paged", func(t *testing.T) {
		c := e.In(t)
		first, _ := c.Must(http.StatusOK, "GET", "/v1/lookups/tax_code?page_size=1&"+us, "", "")
		if got := shown(t, first); got != "V0=Input tax exempt" {
			t.Fatalf("first page: got %q, want V0 alone", got)
		}
		token := url.QueryEscape(apitest.String(t, first, "next_page_token"))
		second, _ := c.Must(http.StatusOK, "GET", "/v1/lookups/tax_code?page_size=1&"+us+"&page_token="+token, "", "")
		if got := shown(t, second); got != "V1=Input tax, standard rate" {
			t.Errorf("second page: got %q, want V1 alone", got)
		}
		if _, more := second["next_page_token"]; more {
			t.Error("second page: got a token, want none after the last entry")
		}
		for name, other := range map[string]string{
			"another search":  "tax_code?q=v&" + us,
			"another kind":    "input_tax_code?" + us,
			"another company": "tax_code?legal_entity_id=" + e.DE.String(),
		} {
			t.Run("the token with "+name, func(t *testing.T) {
				c.In(t).Problem(http.StatusBadRequest, "request.invalid_page_token", "GET", "/v1/lookups/"+other+"&page_token="+token, "", "")
			})
		}
	})
	t.Run("as an agent and a service", func(t *testing.T) {
		for _, a := range []pgtest.Actor{e.Tenant.Agent, e.Tenant.Service} {
			page, _ := e.As(a).In(t).Must(http.StatusOK, "GET", "/v1/lookups/payment_term?q=NT14", "", "")
			if got := shown(t, page); got != "NT14=Net 14 days" {
				t.Errorf("%s: got %q, want NT14", a.Kind, got)
			}
		}
	})
}

// TestLookupRefusals (ADR-0087 §3, §5): a party kind is refused without
// lookup.party.read, whatever else the caller holds; every kind without
// lookup.code.read; a kind kept per company without one; a company the
// tenant does not have, another tenant's or one the caller may not act
// in, all three alike; a kind nobody serves; a tenant without a
// configuration.
func TestLookupRefusals(t *testing.T) {
	e := fixture.New(t, lookups.CodeRead, "partner.supplier.read", "config.version.read")
	t.Run("a party kind without lookup.party.read", func(t *testing.T) {
		for _, kind := range []string{"business_partner", "customer", "employee", "supplier", "user"} {
			p := e.In(t).Problem(http.StatusForbidden, "identity.permission_missing", "GET", "/v1/lookups/"+kind+"?legal_entity_id="+e.US.String(), "", "")
			if d, _ := p["detail"].(string); !strings.Contains(d, lookups.PartyRead) {
				t.Errorf("%s: detail got %q, want it to name %s", kind, d, lookups.PartyRead)
			}
		}
	})
	t.Run("a kind kept per company without one", func(t *testing.T) {
		p := e.In(t).Problem(http.StatusUnprocessableEntity, "lookup.company_required", "GET", "/v1/lookups/tax_code", "", "")
		errs, _ := p["errors"].([]any)
		if len(errs) != 1 || errs[0].(map[string]any)["field"] != "legal_entity_id" {
			t.Errorf("errors: got %v, want legal_entity_id named", p["errors"])
		}
	})
	t.Run("a company that cannot be read", func(t *testing.T) {
		other := fixture.New(t, lookups.CodeRead)
		german := e.Reader(t, "German clerk", e.DE)
		for name, c := range map[string]struct {
			as apitest.Client
			id uuid.UUID
		}{
			"one the tenant does not have":    {e.Client, uuid.New()},
			"another tenant's":                {e.Client, other.US},
			"one the caller may not act in":   {e.As(german), e.US},
			"the same for a tenant-wide kind": {e.As(german), e.US},
		} {
			kind := "tax_code"
			if strings.Contains(name, "tenant-wide") {
				kind = "payment_term"
			}
			p := c.as.In(t).Problem(http.StatusUnprocessableEntity, "request.reference_not_found", "GET", "/v1/lookups/"+kind+"?legal_entity_id="+c.id.String(), "", "")
			if d, _ := p["detail"].(string); d == "" || strings.Contains(d, "Acme") {
				t.Errorf("%s: detail got %q, want the refusal without the company's name", name, d)
			}
		}
		page, _ := e.As(german).In(t).Must(http.StatusOK, "GET", "/v1/lookups/tax_code?q=V0&legal_entity_id="+e.DE.String(), "", "")
		if got := shown(t, page); !strings.HasPrefix(got, "V0=") {
			t.Errorf("the caller's own company: got %q, want its V0", got)
		}
	})
	t.Run("a kind nobody serves", func(t *testing.T) {
		e.In(t).Problem(http.StatusNotFound, "lookup.unknown_kind", "GET", "/v1/lookups/nothing_of_the_kind", "", "")
	})
	t.Run("a tenant without a configuration", func(t *testing.T) {
		ten := pgtest.NewTenant(t, lookups.CodeRead)
		bare := apitest.Client{T: t, API: e.API, Tenant: ten, As: ten.Human}
		bare.Problem(http.StatusConflict, "config.not_bootstrapped", "GET", "/v1/lookups/payment_term", "", "")
	})
	t.Run("without lookup.code.read", func(t *testing.T) {
		e.Tenant.Grant(t, lookups.PartyRead, e.Tenant.Human)
		e.Tenant.Revoke(t, lookups.CodeRead, e.Tenant.Human)
		for _, path := range []string{"tax_code?legal_entity_id=" + e.US.String(), "payment_term", "customer", "nothing_of_the_kind"} {
			p := e.In(t).Problem(http.StatusForbidden, "identity.permission_missing", "GET", "/v1/lookups/"+path, "", "")
			if d, _ := p["detail"].(string); !strings.Contains(d, lookups.CodeRead) {
				t.Errorf("%s: detail got %q, want it to name %s", path, d, lookups.CodeRead)
			}
		}
	})
}

// fake is a provider answering fixed entries and keeping the query it
// was asked.
type fake struct {
	entries []lookup.Entry
	err     error
	asked   []lookup.Query
}

func (f *fake) provide(_ context.Context, q lookup.Query) ([]lookup.Entry, error) {
	f.asked = append(f.asked, q)
	return lookup.Page(f.entries, q), f.err
}

// endpoints is the operation over a registry of the test's own kinds.
func endpoints(t *testing.T, kinds map[string]lookups.Kind) *lookups.Endpoints {
	t.Helper()
	pages, err := pagination.NewCodec([]byte(strings.Repeat("k", 32)))
	if err != nil {
		t.Fatal(err)
	}
	r := lookups.NewRegistry()
	if err := r.RegisterAll(kinds); err != nil {
		t.Fatal(err)
	}
	return &lookups.Endpoints{Pages: pages, Kinds: r, CompanyCode: tenancy.CompanyCode(tenancy.Directory{})}
}

// TestPartyKinds (ADR-0087 §3): a party kind answers a holder of both
// permissions, an entry's id and its inactive flag shown; one that no
// provider serves yet says so only to a holder of lookup.party.read.
func TestPartyKinds(t *testing.T) {
	e := fixture.New(t, lookups.CodeRead, lookups.PartyRead)
	id := uuid.NewString()
	customers := &fake{entries: []lookup.Entry{{ID: id, Code: "C2", Name: "Borealis Ltd", Inactive: true}, {Code: "C1", Name: "Aurora Inc"}, {Code: "C3", Name: "Cascade Co"}}}
	ep := endpoints(t, map[string]lookups.Kind{"customer": {Provider: customers.provide, Party: true, NeedsCompany: true}})
	call := func(as pgtest.Actor, params gen.ListLookupEntriesParams) (*gen.LookupEntryPage, error) {
		var page *gen.LookupEntryPage
		err := apitest.InRequest(t, e.Tenant, as, func(ctx context.Context) error {
			res, err := ep.ListLookupEntries(ctx, params)
			if err == nil {
				page = res.(*gen.LookupEntryPage)
			}
			return err
		})
		return page, err
	}
	company := gen.NewOptUUID(e.US)
	page, err := call(e.Tenant.Human, gen.ListLookupEntriesParams{Kind: "customer", LegalEntityID: company, Q: gen.NewOptString("b"), PageSize: gen.NewOptInt32(2)})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("entries: got %d, want Borealis alone", len(page.Items))
	}
	if got := page.Items[0]; got.Code != "C2" || got.Name != "Borealis Ltd" || got.ID.Value.String() != id || !got.ID.Set || !got.Inactive.Value || !got.Inactive.Set {
		t.Errorf("entry: got %+v, want C2 Borealis Ltd with its id, inactive", got)
	}
	if want := (lookup.Query{Company: e.US.String(), Prefix: "b", Limit: 3}); len(customers.asked) != 1 || customers.asked[0] != want {
		t.Errorf("the provider's query: got %+v, want %+v (one entry past the page)", customers.asked, want)
	}
	page, err = call(e.Tenant.Human, gen.ListLookupEntriesParams{Kind: "customer", LegalEntityID: company, PageSize: gen.NewOptInt32(2)})
	if err != nil {
		t.Fatal(err)
	}
	if got := page.Items; len(got) != 2 || got[0].Code != "C1" || got[1].Code != "C2" || got[0].ID.Set || got[0].Inactive.Set {
		t.Errorf("first page: got %+v, want C1 without id or flag, then C2", got)
	}
	page, err = call(e.Tenant.Human, gen.ListLookupEntriesParams{Kind: "customer", LegalEntityID: company, PageSize: gen.NewOptInt32(2), PageToken: page.NextPageToken})
	if err != nil {
		t.Fatal(err)
	}
	if got := page.Items; len(got) != 1 || got[0].Code != "C3" || page.NextPageToken.Set {
		t.Errorf("second page: got %+v and a token %t, want C3 and none", got, page.NextPageToken.Set)
	}
	if got := customers.asked[len(customers.asked)-1].After; got != "C2" {
		t.Errorf("the second page's query: after got %q, want the first page's last code C2", got)
	}
	_, err = call(e.Tenant.Human, gen.ListLookupEntriesParams{Kind: "supplier"})
	if p := problem.From(err); err == nil || p.Status != http.StatusNotFound || p.Code != "lookup.unknown_kind" {
		t.Errorf("a party kind nobody serves, asked by a holder: got %v, want 404 lookup.unknown_kind", err)
	}
	e.Tenant.Revoke(t, lookups.PartyRead, e.Tenant.Human)
	for _, kind := range []string{"customer", "supplier"} {
		_, err = call(e.Tenant.Human, gen.ListLookupEntriesParams{Kind: kind, LegalEntityID: company})
		if p := problem.From(err); err == nil || p.Status != http.StatusForbidden || p.Code != "identity.permission_missing" {
			t.Errorf("%s without lookup.party.read: got %v, want 403 identity.permission_missing", kind, err)
		}
	}
	if len(customers.asked) != 3 {
		t.Errorf("the provider: asked %d times, want it not asked for a caller refused", len(customers.asked))
	}
}

// TestGroupKind (ADR-0087 As built, lane lkk): a kind kept per
// consolidation group is asked with the group the request names, refused
// without one before its provider is asked, and its page token is bound
// to the group; a kind of another scope is not given a requirement of a
// group, and is passed the code as it came.
func TestGroupKind(t *testing.T) {
	e := fixture.New(t, lookups.CodeRead)
	years := &fake{entries: []lookup.Entry{{Code: "2024", Name: "2024"}, {Code: "2025", Name: "2025"}, {Code: "2026", Name: "2026"}}}
	plain := &fake{entries: []lookup.Entry{{Code: "A", Name: "A"}}}
	ep := endpoints(t, map[string]lookups.Kind{"group_fiscal_year": {Provider: years.provide, NeedsGroup: true}, "plain": {Provider: plain.provide}})
	call := func(params gen.ListLookupEntriesParams) (*gen.LookupEntryPage, error) {
		var page *gen.LookupEntryPage
		err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			res, err := ep.ListLookupEntries(ctx, params)
			if err == nil {
				page = res.(*gen.LookupEntryPage)
			}
			return err
		})
		return page, err
	}
	_, err := call(gen.ListLookupEntriesParams{Kind: "group_fiscal_year"})
	if p := problem.From(err); err == nil || p.Status != http.StatusUnprocessableEntity || p.Code != "lookup.group_required" || len(p.Errors) != 1 ||
		p.Errors[0].Field != "group_code" {
		t.Errorf("without a group: got %v, want 422 lookup.group_required naming group_code", err)
	}
	if len(years.asked) != 0 {
		t.Errorf("the provider: asked %+v, want it not asked without a group", years.asked)
	}
	acme := gen.NewOptString("ACME")
	first, err := call(gen.ListLookupEntriesParams{Kind: "group_fiscal_year", GroupCode: acme, PageSize: gen.NewOptInt32(2)})
	if err != nil {
		t.Fatal(err)
	}
	if want := (lookup.Query{Group: "ACME", Limit: 3}); len(years.asked) != 1 || years.asked[0] != want {
		t.Errorf("the provider's query: got %+v, want %+v", years.asked, want)
	}
	second, err := call(gen.ListLookupEntriesParams{Kind: "group_fiscal_year", GroupCode: acme, PageSize: gen.NewOptInt32(2), PageToken: first.NextPageToken})
	if err != nil {
		t.Fatal(err)
	}
	if got := second.Items; len(got) != 1 || got[0].Code != "2026" {
		t.Errorf("second page: got %+v, want 2026 alone", got)
	}
	_, err = call(gen.ListLookupEntriesParams{Kind: "group_fiscal_year", GroupCode: gen.NewOptString("EURO"), PageSize: gen.NewOptInt32(2), PageToken: first.NextPageToken})
	if p := problem.From(err); err == nil || p.Code != "request.invalid_page_token" {
		t.Errorf("a group's page token with another group: got %v, want 400 request.invalid_page_token", err)
	}
	if _, err := call(gen.ListLookupEntriesParams{Kind: "plain"}); err != nil {
		t.Errorf("a kind of another scope without a group: got %v, want its list", err)
	}
}

// TestProviderFailures: a provider's error, an entry whose id is no uuid
// and a page size or token the contract's validation did not stop are
// refused, never answered as a list; every database failure surfaces.
func TestProviderFailures(t *testing.T) {
	e := fixture.New(t, lookups.CodeRead, lookups.PartyRead)
	broken := errors.New("the list is unread")
	failing, odd := &fake{err: broken}, &fake{entries: []lookup.Entry{{ID: "seven", Code: "X", Name: "X"}}}
	good := &fake{entries: []lookup.Entry{{Code: "A", Name: "A"}}}
	long := &fake{entries: []lookup.Entry{{Code: strings.Repeat("é", 101), Name: "Long"}}}
	blank := func(context.Context, lookup.Query) ([]lookup.Entry, error) {
		return []lookup.Entry{{Name: "Blank"}}, nil
	}
	ep := endpoints(t, map[string]lookups.Kind{"failing": {Provider: failing.provide}, "odd": {Provider: odd.provide}, "good": {Provider: good.provide},
		"long": {Provider: long.provide}, "blank": {Provider: blank},
		"user": {Provider: good.provide, Party: true}})
	call := func(params gen.ListLookupEntriesParams) error {
		return apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			_, err := ep.ListLookupEntries(ctx, params)
			return err
		})
	}
	if err := call(gen.ListLookupEntriesParams{Kind: "failing"}); !errors.Is(err, broken) || !strings.Contains(err.Error(), "lookups: kind failing") {
		t.Errorf("a provider's error: got %v, want it wrapped naming the kind", err)
	}
	if err := call(gen.ListLookupEntriesParams{Kind: "odd"}); err == nil || !strings.Contains(err.Error(), "entry X has an id that is no uuid") {
		t.Errorf("an id that is no uuid: got %v, want it refused", err)
	}
	for name, kind := range map[string]string{"a code past the contract's bound": "long", "a code of nothing": "blank"} {
		t.Run(name, func(t *testing.T) {
			if err := call(gen.ListLookupEntriesParams{Kind: kind}); err == nil || !strings.Contains(err.Error(), "want 1 to 100") {
				t.Errorf("got %v, want the entry refused", err)
			}
		})
	}
	for name, c := range map[string]struct {
		params gen.ListLookupEntriesParams
		code   string
	}{
		"a page size of none": {gen.ListLookupEntriesParams{Kind: "good", PageSize: gen.NewOptInt32(0)}, "request.invalid_page_size"},
		"a token not issued":  {gen.ListLookupEntriesParams{Kind: "good", PageToken: gen.NewOptString("x.y")}, "request.invalid_page_token"},
	} {
		if p := problem.From(call(c.params)); p.Status != http.StatusBadRequest || p.Code != c.code {
			t.Errorf("%s: got %d %s, want 400 %s", name, p.Status, p.Code, c.code)
		}
	}
	if _, err := ep.ListLookupEntries(context.Background(), gen.ListLookupEntriesParams{Kind: "user"}); err == nil {
		t.Error("a party kind outside a unit of work: got no error, want one")
	}
	if _, err := ep.ListLookupEntries(context.Background(), gen.ListLookupEntriesParams{Kind: "good", LegalEntityID: gen.NewOptUUID(e.US)}); err == nil {
		t.Error("a company outside a unit of work: got no error, want one")
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "a party kind's list of a company", func(ctx context.Context) error {
		_, err := ep.ListLookupEntries(ctx, gen.ListLookupEntriesParams{Kind: "user", LegalEntityID: gen.NewOptUUID(e.US)})
		return err
	})
}

// TestEntryNames holds the page to what the contract promises of a name
// (review round 1): the configuration requires no description of a tax
// code or a payment term and bounds none, so a blank name is answered as
// the code and a name past the contract's 500 characters is cut to them,
// by character and not by byte.
func TestEntryNames(t *testing.T) {
	e := fixture.New(t, lookups.CodeRead)
	long := strings.Repeat("é", 501)
	names := &fake{entries: []lookup.Entry{
		{Code: "A", Name: ""}, {Code: "B", Name: "  "}, {Code: "C", Name: long},
		{Code: "D", Name: strings.Repeat("é", 500)}, {Code: "E", Name: "Named"},
	}}
	ep := endpoints(t, map[string]lookups.Kind{"names": {Provider: names.provide}})
	var page *gen.LookupEntryPage
	err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		res, err := ep.ListLookupEntries(ctx, gen.ListLookupEntriesParams{Kind: "names"})
		page, _ = res.(*gen.LookupEntryPage) // nil on a refusal, which err reports
		return err
	})
	if err != nil {
		t.Fatalf("the list: %v", err)
	}
	if err := page.Validate(); err != nil {
		t.Errorf("the page against its own schema: %v", err)
	}
	want := []string{"A", "B", strings.Repeat("é", 500), strings.Repeat("é", 500), "Named"}
	if len(page.Items) != len(want) {
		t.Fatalf("entries: got %d, want %d", len(page.Items), len(want))
	}
	for i, item := range page.Items {
		t.Run(item.Code, func(t *testing.T) {
			if item.Name != want[i] {
				t.Errorf("name: got %q (%d bytes), want %q", item.Name, len(item.Name), want[i])
			}
		})
	}
}

// TestRegistry (ADR-0087 §3): the registry refuses a kind without a
// provider, one registered twice, a party kind registered without its
// flag and a kind flagged that the party kinds do not name; it lists
// what it serves.
func TestRegistry(t *testing.T) {
	p := (&fake{}).provide
	r := lookups.NewRegistry()
	if got := r.Served(); len(got) != 0 {
		t.Errorf("a new registry: got %v served, want none until a provider is registered", got)
	}
	for _, c := range []struct {
		name, kind string
		k          lookups.Kind
		want       string
	}{
		{"a code kind", "tax_code", lookups.Kind{Provider: p, NeedsCompany: true}, ""},
		{"a party kind", "customer", lookups.Kind{Provider: p, Party: true}, ""},
		{"no provider", "payment_term", lookups.Kind{}, "no provider"},
		{"registered twice", "tax_code", lookups.Kind{Provider: p}, "registered twice"},
		{"a party kind registered twice", "customer", lookups.Kind{Provider: p, Party: true}, "registered twice"},
		{"a party kind without its flag", "supplier", lookups.Kind{Provider: p}, "party flag false"},
		{"a flag on a kind the party kinds do not name", "contact_person", lookups.Kind{Provider: p, Party: true}, "party flag true"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := r.Register(c.kind, c.k)
			if c.want == "" && err != nil {
				t.Errorf("got %v, want it registered", err)
			}
			if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("got %v, want it refused: %s", err, c.want)
			}
		})
	}
	if got, want := r.Served(), []string{"customer", "tax_code"}; !slices.Equal(got, want) {
		t.Errorf("served: got %v, want %v", got, want)
	}
	if err := r.RegisterAll(map[string]lookups.Kind{"expense_type": {Provider: p}, "supplier": {Provider: p}}); err == nil || !strings.Contains(err.Error(), "kind supplier") {
		t.Errorf("a set with a refused kind: got %v, want the supplier's refusal", err)
	}
}

// TestCountryKind: a kind kept per country is given the request's country,
// shows what an entry says of it, and its page token holds for that
// country alone.
func TestCountryKind(t *testing.T) {
	e := fixture.New(t, lookups.CodeRead)
	schemes := &fake{entries: []lookup.Entry{{Code: "CA_GST_HST", Name: "GST/HST number", Country: "CA", Default: true},
		{Code: "CA_QST", Name: "QST number", Country: "CA", Region: "QC"}}}
	ep := endpoints(t, map[string]lookups.Kind{"tax_number_scheme": {Provider: schemes.provide}})
	call := func(params gen.ListLookupEntriesParams) (page *gen.LookupEntryPage, err error) {
		err = apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			res, err := ep.ListLookupEntries(ctx, params)
			page, _ = res.(*gen.LookupEntryPage)
			return err
		})
		return page, err
	}
	canada, one := gen.NewOptString("CA"), gen.NewOptInt32(1)
	first, err := call(gen.ListLookupEntriesParams{Kind: "tax_number_scheme", CountryCode: canada, PageSize: one})
	if err != nil {
		t.Fatal(err)
	}
	if want := (lookup.Query{Country: "CA", Limit: 2}); len(schemes.asked) != 1 || schemes.asked[0] != want {
		t.Errorf("the provider's query: got %+v, want %+v", schemes.asked, want)
	}
	want := gen.LookupEntry{Code: "CA_GST_HST", Name: "GST/HST number", CountryCode: canada, IsDefault: gen.NewOptBool(true)}
	if len(first.Items) != 1 || first.Items[0] != want {
		t.Errorf("first page: got %+v, want %+v", first.Items, want)
	}
	second, err := call(gen.ListLookupEntriesParams{Kind: "tax_number_scheme", CountryCode: canada, PageSize: one, PageToken: first.NextPageToken})
	if err != nil {
		t.Fatal(err)
	}
	want = gen.LookupEntry{Code: "CA_QST", Name: "QST number", CountryCode: canada, Region: gen.NewOptString("QC")}
	if len(second.Items) != 1 || second.Items[0] != want {
		t.Errorf("second page: got %+v, want %+v", second.Items, want)
	}
	_, err = call(gen.ListLookupEntriesParams{Kind: "tax_number_scheme", CountryCode: gen.NewOptString("AE"), PageSize: one, PageToken: first.NextPageToken})
	if p := problem.From(err); err == nil || p.Code != "request.invalid_page_token" {
		t.Errorf("a country's page token with another country: got %v, want 400 request.invalid_page_token", err)
	}
}
