package web

import (
	"context"
	"iter"
	"maps"
	"unicode/utf8"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Where each kind of pick list comes from (ADR-0087; lane lk0). Today a
// kind is one of the API's own lists, read under that list's permission
// and searched here (the lists filter by a whole code only), or a list
// the workspace ships (lookups_static.go). The API's lookup operation
// (GET /v1/lookups/{kind}: code and name only, searched by the start of
// either, under lookup.code.read or lookup.party.read) replaces a row's
// source when it is there: lookupSources is the one table to change,
// each row to the lookup's reader and its permission, and the kinds the
// forms already name without a row (ui.LookupTaxCode,
// ui.LookupExpenseType) get theirs.

// lookupPageSize is a page of one of the API's lists (its largest);
// lookupPages how many of them a search reads at most: a longer list is
// searched in its first lookupPages*lookupPageSize entries, and says so
// in the log.
const (
	lookupPageSize = 500
	lookupPages    = 4
)

// lookupSource is a kind's source: the permission the person reads it by
// and the API operation read ("" both: a list the workspace ships),
// whether the list is a company's, and its reader, whose read is false
// when the list could not be read.
type lookupSource struct {
	permission string
	operation  string
	company    bool
	read       func(s *Server, ctx context.Context, asked lookupQuery) (entries []ds.Entry, read bool)
}

// readable reports whether the person may read the source.
func (l lookupSource) readable(m me) bool { return l.permission == "" || m.may(l.permission) }

// lookupSources are the kinds' sources.
var lookupSources = map[string]lookupSource{
	ui.LookupCostCenter:      {permission: permReadCenters, operation: "listCostCenters", company: true, read: lookupCostCenters},
	ui.LookupProfitCenter:    {permission: permReadCenters, operation: "listProfitCenters", company: true, read: lookupProfitCenters},
	ui.LookupAccount:         {permission: permReadAccounts, operation: "listAccounts", company: true, read: lookupAccounts},
	ui.LookupSupplier:        {permission: permReadSuppliers, operation: "listBusinessPartners", read: lookupPartners("supplier")},
	ui.LookupCustomer:        {permission: permReadSuppliers, operation: "listBusinessPartners", read: lookupPartners("customer")},
	ui.LookupEmployee:        {permission: permReadSuppliers, operation: "listBusinessPartners", read: lookupPartners("supplier")},
	ui.LookupMaterial:        {permission: permReadMaterials, operation: "listMaterials", read: lookupMaterials},
	ui.LookupUnit:            {permission: permReadMaterials, operation: "listUnitsOfMeasure", read: lookupUnits},
	ui.LookupPlant:           {permission: permReadCompanies, operation: "listOrgUnits", company: true, read: lookupOrgUnits("plant")},
	ui.LookupStorageLocation: {permission: permReadCompanies, operation: "listOrgUnits", company: true, read: lookupOrgUnits("storage_location")},
	ui.LookupCurrency:        {read: shipped(currencies)},
	ui.LookupCountry:         {read: shipped(countries)},
	ui.LookupLanguage:        {read: shipped(languages)},
}

// lookupKinds are the kinds the table holds.
func lookupKinds() iter.Seq[string] { return maps.Keys(lookupSources) }

// listPage is one page of an API list as a search reads it: its items
// and the token of the page after it.
type listPage[T any] struct {
	items []T
	next  gen.OptString
}

// searched is the reader of one of the API's lists: call asks for a page
// (of lookupPageSize, after token), page reads the answer that is one,
// and entry is an item's code and name. A search reads up to lookupPages
// pages, since the lists do not search by the start of a code or a name;
// with nothing typed the first page is enough for the first matches.
func searched[P any, T any](operation string, call func(s *Server, ctx context.Context, asked lookupQuery, token gen.OptString) (any, error),
	page func(P) listPage[T], entry func(T) ds.Entry) func(*Server, context.Context, lookupQuery) ([]ds.Entry, bool) {
	return func(s *Server, ctx context.Context, asked lookupQuery) ([]ds.Entry, bool) {
		pages := lookupPages
		if asked.prefix == "" && !asked.all {
			pages = 1
		}
		var out []ds.Entry
		var token gen.OptString
		for n := 0; n < pages; n++ {
			res, err := call(s, ctx, asked, token)
			got, ok := res.(P)
			if !ok {
				s.warnUnread(ctx, "web: a pick list could not be read", operation, res, err)
				return nil, false
			}
			p := page(got)
			for _, item := range p.items {
				out = append(out, entry(item))
			}
			if token = p.next; !token.Set {
				return out, true
			}
		}
		if pages > 1 {
			s.Log.WarnContext(ctx, "web: a pick list is longer than a search reads", "operation", operation, "read", len(out))
		}
		return out, true
	}
}

// size is a page's size as the lists take it.
func size() gen.OptInt32 { return gen.NewOptInt32(lookupPageSize) }

// lookupCostCenters, lookupProfitCenters and lookupAccounts read a
// company's cost centers, profit centers and accounts.
var (
	lookupCostCenters = searched("listCostCenters", func(s *Server, ctx context.Context, asked lookupQuery, token gen.OptString) (any, error) {
		return s.API.ListCostCenters(ctx, gen.ListCostCentersParams{LegalEntityID: gen.NewOptUUID(asked.company), PageSize: size(), PageToken: token})
	}, func(p *gen.CostCenterPage) listPage[gen.CostCenter] {
		return listPage[gen.CostCenter]{p.Items, p.NextPageToken}
	},
		func(c gen.CostCenter) ds.Entry { return ds.Entry{Code: c.Code, Name: c.Name} })
	lookupProfitCenters = searched("listProfitCenters", func(s *Server, ctx context.Context, asked lookupQuery, token gen.OptString) (any, error) {
		return s.API.ListProfitCenters(ctx, gen.ListProfitCentersParams{LegalEntityID: gen.NewOptUUID(asked.company), PageSize: size(), PageToken: token})
	}, func(p *gen.ProfitCenterPage) listPage[gen.ProfitCenter] {
		return listPage[gen.ProfitCenter]{p.Items, p.NextPageToken}
	},
		func(c gen.ProfitCenter) ds.Entry { return ds.Entry{Code: c.Code, Name: c.Name} })
	lookupAccounts = searched("listAccounts", func(s *Server, ctx context.Context, asked lookupQuery, token gen.OptString) (any, error) {
		return s.API.ListAccounts(ctx, gen.ListAccountsParams{LegalEntityID: gen.NewOptUUID(asked.company), PageSize: size(), PageToken: token})
	}, func(p *gen.AccountPage) listPage[gen.Account] { return listPage[gen.Account]{p.Items, p.NextPageToken} },
		func(a gen.Account) ds.Entry { return ds.Entry{Code: a.Number, Name: a.Name} })
)

// lookupMaterials reads the tenant's materials, and lookupUnits its
// units of measure, which the API lists whole.
var (
	lookupMaterials = searched("listMaterials", func(s *Server, ctx context.Context, _ lookupQuery, token gen.OptString) (any, error) {
		return s.API.ListMaterials(ctx, gen.ListMaterialsParams{PageSize: size(), PageToken: token})
	}, func(p *gen.MaterialPage) listPage[gen.Material] {
		return listPage[gen.Material]{p.Items, p.NextPageToken}
	},
		func(m gen.Material) ds.Entry { return ds.Entry{Code: m.Number, Name: m.Description} })
	lookupUnits = searched("listUnitsOfMeasure", func(s *Server, ctx context.Context, _ lookupQuery, _ gen.OptString) (any, error) {
		return s.API.ListUnitsOfMeasure(ctx)
	}, func(p *gen.UnitOfMeasureList) listPage[gen.UnitOfMeasure] {
		return listPage[gen.UnitOfMeasure]{items: p.Items}
	},
		func(u gen.UnitOfMeasure) ds.Entry { return ds.Entry{Code: u.Code, Name: u.Name} })
)

// lookupOrgUnits reads a company's org units of a kind: its plants, its
// storage locations.
func lookupOrgUnits(kind string) func(*Server, context.Context, lookupQuery) ([]ds.Entry, bool) {
	return searched("listOrgUnits", func(s *Server, ctx context.Context, asked lookupQuery, token gen.OptString) (any, error) {
		return s.API.ListOrgUnits(ctx, gen.ListOrgUnitsParams{LegalEntityID: gen.NewOptUUID(asked.company), Kind: gen.NewOptString(kind), PageSize: size(),
			PageToken: token})
	}, func(p *gen.OrgUnitPage) listPage[gen.OrgUnit] { return listPage[gen.OrgUnit]{p.Items, p.NextPageToken} },
		func(u gen.OrgUnit) ds.Entry { return ds.Entry{Code: u.Code, Name: u.Name} })
}

// lookupPartners reads the business partners in a role. The API searches
// them itself, by the start of a name or by a whole number: a search is
// those two reads (a number is found once typed whole, a name from its
// second character), and nothing typed the list's first page.
func lookupPartners(role string) func(*Server, context.Context, lookupQuery) ([]ds.Entry, bool) {
	list := func(by func(*gen.ListBusinessPartnersParams, string)) func(*Server, context.Context, lookupQuery) ([]ds.Entry, bool) {
		return searched("listBusinessPartners", func(s *Server, ctx context.Context, asked lookupQuery, token gen.OptString) (any, error) {
			params := gen.ListBusinessPartnersParams{Role: gen.NewOptString(role), PageSize: size(), PageToken: token}
			if asked.prefix != "" {
				by(&params, asked.prefix)
			}
			return s.API.ListBusinessPartners(ctx, params)
		}, func(p *gen.BusinessPartnerPage) listPage[gen.BusinessPartner] {
			return listPage[gen.BusinessPartner]{p.Items, p.NextPageToken}
		},
			func(b gen.BusinessPartner) ds.Entry { return ds.Entry{Code: b.Number, Name: b.Name} })
	}
	byName := list(func(p *gen.ListBusinessPartnersParams, typed string) { p.NamePrefix = gen.NewOptString(typed) })
	byNumber := list(func(p *gen.ListBusinessPartnersParams, typed string) { p.Number = gen.NewOptString(typed) })
	return func(s *Server, ctx context.Context, asked lookupQuery) ([]ds.Entry, bool) {
		if asked.prefix == "" {
			return byName(s, ctx, asked)
		}
		// The API refuses a name shorter, and a number longer, than its
		// filters take (suppliers.go): such a text is not asked for.
		var out []ds.Entry
		typed := utf8.RuneCountInString(asked.prefix)
		for _, by := range []struct {
			asks bool
			read func(*Server, context.Context, lookupQuery) ([]ds.Entry, bool)
		}{{typed <= maxSupplierNumber, byNumber}, {typed >= minNamePrefix, byName}} {
			if !by.asks {
				continue
			}
			found, read := by.read(s, ctx, asked)
			if !read {
				return nil, false
			}
			out = append(out, found...)
		}
		return out, true
	}
}

// shipped is the reader of a list the workspace ships.
func shipped(list func(context.Context) []ds.Entry) func(*Server, context.Context, lookupQuery) ([]ds.Entry, bool) {
	return func(_ *Server, ctx context.Context, _ lookupQuery) ([]ds.Entry, bool) { return list(ctx), true }
}
