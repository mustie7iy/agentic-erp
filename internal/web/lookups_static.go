package web

import (
	"context"
	"slices"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists the workspace ships (ADR-0087): the countries and
// languages of the Unicode CLDR as golang.org/x/text holds them, the
// module the workspace's locales are built on, named in the person's
// language. They are what a person may choose, not what the API takes:
// the API checks a code against its own reference data and refuses one
// it does not hold. The currencies are not among them: the API's pick
// list serves the ones the system posts in, with their names.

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
