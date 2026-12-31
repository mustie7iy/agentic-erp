// Package lookups serves the pick lists of the forms (ADR-0087): the one
// operation GET /v1/lookups/{kind}, which answers a kind's entries by code
// and name and nothing else of the records behind them, and the registry
// of the kinds, each read by the provider its own context publishes
// (internal/platform/lookup) and wired in at start-up by the composition
// root. It holds no data of its own and imports no context: tenant
// isolation is the providers' transaction (row-level security, ADR-0003)
// and company access is checked here before a provider is asked.
package lookups

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// The two permissions of the operation (ADR-0087 §3, migration 000691):
// CodeRead is the operation's own (x-permission), asked of every kind;
// PartyRead is asked besides of a party kind.
const (
	CodeRead  = "lookup.code.read"
	PartyRead = "lookup.party.read"
)

// Kind is one pick list: who reads it and how it is asked for.
type Kind struct {
	// Provider reads the kind's entries in the request's unit of work.
	Provider lookup.Provider
	// Party: the entries name persons or trading partners, so the caller
	// holds PartyRead besides CodeRead.
	Party bool
	// NeedsCompany: the list is kept per company, so the request names
	// one. A kind without it is given the company when the request names
	// one and may narrow by it or answer the tenant's list.
	NeedsCompany bool
	// NeedsGroup: the list is a consolidation group's, so the request
	// names one (group_code); the provider answers for a group the
	// caller may not see as for one that does not exist.
	NeedsGroup bool
}

// partyKinds are the kinds the contract names as party kinds. They are
// declared here, not only where a provider is registered, so that the
// one place deciding who needs PartyRead is this list: registering one
// of them without the flag, or a party kind the list does not name,
// fails the start, and a party kind no provider serves yet refuses a
// caller without PartyRead before it says so.
var partyKinds = []string{"business_partner", "customer", "employee", "supplier", "user"}

// PartyKinds are the kinds whose entries name persons or trading
// partners (a new slice), served or not.
func PartyKinds() []string { return slices.Clone(partyKinds) }

// Registry is the kinds the operation serves, filled at start-up and
// only read afterwards.
type Registry struct{ kinds map[string]Kind }

// NewRegistry is a registry holding the party kinds, each without a
// provider until one is registered.
func NewRegistry() *Registry {
	r := &Registry{kinds: map[string]Kind{}}
	for _, name := range partyKinds {
		r.kinds[name] = Kind{Party: true}
	}
	return r
}

// Register gives the kind its provider. It refuses a kind without a
// provider, one registered before, and one whose Party flag differs from
// the declaration of the party kinds (partyKinds): the start fails rather
// than serve persons' names under the permission for codes.
func (r *Registry) Register(name string, k Kind) error {
	if k.Provider == nil {
		return fmt.Errorf("lookups: kind %s: no provider", name)
	}
	prior, known := r.kinds[name]
	if prior.Provider != nil {
		return fmt.Errorf("lookups: kind %s: registered twice", name)
	}
	if k.Party != known {
		return fmt.Errorf("lookups: kind %s: party flag %t, but the party kinds are %v (ADR-0087 §3)", name, k.Party, partyKinds)
	}
	r.kinds[name] = k
	return nil
}

// RegisterAll registers each kind of the set, in the order of their
// names, and returns the first refusal.
func (r *Registry) RegisterAll(kinds map[string]Kind) error {
	for _, name := range slices.Sorted(maps.Keys(kinds)) {
		if err := r.Register(name, kinds[name]); err != nil {
			return err
		}
	}
	return nil
}

// Served are the names of the kinds that have a provider, sorted.
func (r *Registry) Served() []string {
	var out []string
	for name, k := range r.kinds {
		if k.Provider != nil {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// Endpoints implements the lookup operation.
type Endpoints struct {
	Pages *pagination.Codec
	// Kinds is the registry the composition root filled.
	Kinds *Registry
	// CompanyCode is the tenancy context's port: the company code of a
	// legal entity of the tenant, ok = false for an id the tenant has
	// none of (tenancy.CompanyCode).
	CompanyCode func(ctx context.Context, id uuid.UUID) (code string, ok bool, err error)
}

// cursor is a page token's content: the last code of the page before.
type cursor struct {
	After string `json:"after"`
}

// ListLookupEntries implements GET /v1/lookups/{kind}. The contract's
// permission, CodeRead, was checked before it is called; a party kind's
// PartyRead is checked here, before anything about the kind or the
// company is said.
func (e *Endpoints) ListLookupEntries(ctx context.Context, params gen.ListLookupEntriesParams) (gen.ListLookupEntriesRes, error) {
	kind, known := e.Kinds.kinds[params.Kind]
	if kind.Party {
		if err := authz.Require(ctx, PartyRead); err != nil {
			return nil, err
		}
	}
	if !known || kind.Provider == nil {
		return nil, problem.New(http.StatusNotFound, "lookup.unknown_kind", "Not found", "No pick list of the kind "+params.Kind+" is served.")
	}
	company, err := e.company(ctx, kind, params.LegalEntityID)
	if err != nil {
		return nil, err
	}
	if kind.NeedsGroup && !params.GroupCode.Set {
		return nil, lookup.NeedsGroup()
	}
	size, err := pagination.Size(params.PageSize.Value, params.PageSize.Set)
	if err != nil {
		return nil, err
	}
	// The group's code holds no "|" (the contract's pattern), so the
	// scope of a page token stays unambiguous with it at the end; the
	// country's code is two capital letters, or empty, before the text.
	scope := "listLookupEntries|" + params.Kind + "|" + company + "|" + params.CountryCode.Value + "|" + params.Q.Value
	if kind.NeedsGroup {
		scope += "|" + params.GroupCode.Value
	}
	var c cursor
	if params.PageToken.Set {
		if err := e.Pages.Decode(scope, params.PageToken.Value, &c); err != nil {
			return nil, err
		}
	}
	// One entry past the page says whether another page follows.
	entries, err := kind.Provider(ctx, lookup.Query{Company: company, Group: params.GroupCode.Value, Country: params.CountryCode.Value, Prefix: params.Q.Value, After: c.After, Limit: size + 1})
	if err != nil {
		return nil, fmt.Errorf("lookups: kind %s: %w", params.Kind, err)
	}
	return e.page(scope, params.Kind, entries, size)
}

// company is the legal entity the request names, as the providers take
// it (its id as text, "" for none): checked to be one of the tenant's
// that the caller may act in, and required by a kind kept per company.
func (e *Endpoints) company(ctx context.Context, kind Kind, given gen.OptUUID) (string, error) {
	if !given.Set {
		if kind.NeedsCompany {
			return "", lookup.NeedsCompany()
		}
		return "", nil
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return "", err
	}
	_, ok, err := e.CompanyCode(ctx, given.Value)
	if err != nil {
		return "", fmt.Errorf("lookups: read legal entity %s: %w", given.Value, err)
	}
	if !ok || !access.Allows(given.Value) {
		return "", lookup.NoCompany()
	}
	return given.Value.String(), nil
}

// page shows the entries, at most size of them, with the token of the
// page after them when the provider returned one more.
func (e *Endpoints) page(scope, kind string, entries []lookup.Entry, size int) (*gen.LookupEntryPage, error) {
	out := &gen.LookupEntryPage{Items: []gen.LookupEntry{}}
	if len(entries) > size {
		entries = entries[:size]
		token, _ := e.Pages.Encode(scope, cursor{After: entries[size-1].Code}) // a cursor of one string always encodes
		out.NextPageToken.SetTo(token)
	}
	for _, en := range entries {
		// A code is what the form sends and the cursor, so it is never
		// cut: a provider answering one outside the contract's bound
		// fails here and not in the consumer's validation.
		if n := utf8.RuneCountInString(en.Code); n == 0 || n > codeMax {
			return nil, fmt.Errorf("lookups: kind %s: an entry's code has %d characters, want 1 to %d", kind, n, codeMax)
		}
		item := gen.LookupEntry{Code: en.Code, Name: shownName(en), CountryCode: apitypes.OptText(en.Country), Region: apitypes.OptText(en.Region)}
		if en.ID != "" {
			id, err := uuid.Parse(en.ID)
			if err != nil {
				return nil, fmt.Errorf("lookups: kind %s: entry %s has an id that is no uuid: %w", kind, en.Code, err)
			}
			item.ID.SetTo(id)
		}
		if en.Inactive {
			item.Inactive.SetTo(true)
		}
		if en.Default {
			item.IsDefault.SetTo(true)
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// codeMax is the contract's bound on an entry's code (LookupEntry.code),
// in characters.
const codeMax = 100

// nameMax is the contract's bound on an entry's name (LookupEntry.name),
// in characters.
const nameMax = 500

// shownName is an entry's name as the contract promises it: the code for
// an entry whose source holds no name, and at most nameMax characters.
// The sources do not all promise either: a tax code's or a payment
// term's description in the configuration may be absent and has no
// maximum, and a page that broke its own schema would be refused whole
// by a client that validates what it reads.
func shownName(en lookup.Entry) string {
	name := en.Name
	if strings.TrimSpace(name) == "" {
		return en.Code
	}
	if r := []rune(name); len(r) > nameMax {
		return string(r[:nameMax])
	}
	return name
}
