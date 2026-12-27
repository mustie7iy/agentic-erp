package web

import (
	"context"
	"slices"
	"strings"
	"sync"

	"golang.org/x/text/currency"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists the workspace ships (ADR-0087; lane lk0): the
// currencies, countries and languages of the Unicode CLDR as
// golang.org/x/text holds them, the module the workspace's locales are
// built on. They are what a person may choose, not what the API takes:
// the API checks a code against its own reference data (ref.currency,
// the country packs) and refuses one it does not hold. The layout rules
// keep internal/platform's own tables (currency, iso3166, langtag) out
// of the workspace (internal/layout's webPlatform), and those hold no
// names.

// tender are the ISO 4217 codes in use as legal tender in a region
// today, by code. x/text names no currency, so an entry is its code
// alone.
var tender = sync.OnceValue(func() []ds.Entry {
	seen := map[string]bool{}
	var out []ds.Entry
	for it := currency.Query(); it.Next(); {
		if code := it.Unit().String(); !seen[code] {
			seen[code] = true
			out = append(out, ds.Entry{Code: code})
		}
	}
	slices.SortFunc(out, func(a, b ds.Entry) int { return strings.Compare(a.Code, b.Code) })
	return out
})

// currencies are the currencies a field offers.
func currencies(context.Context) []ds.Entry { return tender() }

// tagOf is the language a request's lists are named in: its locale's,
// or English where CLDR has no names in it (a pseudo-locale).
func tagOf(ctx context.Context) language.Tag {
	if loc, ok := i18n.From(ctx); ok && display.Regions(loc.Tag) != nil {
		return loc.Tag
	}
	return language.English
}

// countries are the countries of ISO 3166-1 by their alpha-2 code, each
// with its name in the request's language.
func countries(ctx context.Context) []ds.Entry {
	names := display.Regions(tagOf(ctx))
	var out []ds.Entry
	for _, r := range display.Values.Regions() {
		if r.IsCountry() {
			out = append(out, ds.Entry{Code: r.String(), Name: names.Name(r)})
		}
	}
	slices.SortFunc(out, func(a, b ds.Entry) int { return strings.Compare(a.Code, b.Code) })
	return out
}

// languages are the languages CLDR names, by their ISO 639 code, each
// with its name in the request's language.
func languages(ctx context.Context) []ds.Entry {
	names := display.Languages(tagOf(ctx))
	var out []ds.Entry
	for _, b := range display.Values.BaseLanguages() {
		out = append(out, ds.Entry{Code: b.String(), Name: names.Name(b)})
	}
	slices.SortFunc(out, func(a, b ds.Entry) int { return strings.Compare(a.Code, b.Code) })
	return out
}
