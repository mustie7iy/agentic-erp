package web

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the fields that waited for a kind (product owner
// 2026-12-29: "for the 30 remaining fix it and create list"; ADR-0087,
// lane lks). Everything is read from the API's pick lists
// (lookups_sources.go), as the signed-in person, under the lookup's
// permissions, and a search picker's value goes through pickedEntry.

// languageTagName is a language tag's name in the request's language,
// as the lists the workspace ships name a language (tagOf): the API's
// list names a tag by its code, since the name depends on the reader.
// A tag CLDR cannot name keeps its code.
func languageTagName(ctx context.Context, code string) string {
	tag, err := language.Parse(code)
	if err != nil {
		return code
	}
	return cmp.Or(display.Tags(tagOf(ctx)).Name(tag), code)
}

// languageTags are the language tags the workspace ships beside those
// the API lists (the languages it ships in and the tags the tenant's
// materials carry): the locales of the Unicode CLDR that a material's
// description takes (a language with an optional script and region),
// each with its name in the request's language. The API takes any
// well-formed tag, which no list of its own can hold, and a list of the
// tags in use alone could never name a tenant's first description in a
// language.
func languageTags(ctx context.Context) []ds.Entry {
	names := display.Tags(tagOf(ctx))
	var out []ds.Entry
	for _, tag := range display.Values.Tags() {
		if code := tag.String(); materialLanguage.MatchString(code) {
			out = append(out, ds.Entry{Code: code, Name: cmp.Or(names.Name(tag), code)})
		}
	}
	return out
}

// withShipped are a list's entries as the API answered them with those
// the workspace ships besides (shipped) that match what was asked, each
// code once, the API's first, by code, as many as the question is
// answered.
func withShipped(entries, shipped []ds.Entry, asked lookupQuery) []ds.Entry {
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Code] = true
	}
	for _, e := range matching(shipped, asked.prefix, len(shipped)) {
		if !seen[e.Code] {
			entries = append(entries, e)
		}
	}
	slices.SortStableFunc(entries, func(a, b ds.Entry) int { return strings.Compare(a.Code, b.Code) })
	return entries[:min(len(entries), asked.limit(len(entries)))]
}

// languagesPicked holds a material's language tags to the picker's
// rule: the description's own and each further description's must be an
// entry of the list (pickedCode), unless the field is empty or wrong
// already; nothing is asked of a person who may not read the list.
func (s *Server) languagesPicked(ctx context.Context, m me, t *materialTyped) {
	wrong := func(lang string) i18n.Key {
		if lang == "" {
			return ""
		}
		return s.pickedCode(ctx, m, ui.LookupLanguageTag, uuid.Nil, lang, false)
	}
	if _, said := t.errs[ui.FieldMaterialFormLanguage]; !said {
		if why := wrong(t.v[ui.FieldMaterialFormLanguage]); why != "" {
			t.fail(ui.FieldMaterialFormLanguage, why)
		}
	}
	for i := range t.texts {
		l := &t.texts[i]
		if l.errs[ui.FieldMaterialFormTextLang] != "" {
			continue
		}
		if why := wrong(l.v[ui.FieldMaterialFormTextLang]); why != "" {
			l.fail(ui.FieldMaterialFormTextLang, why)
		}
	}
}

// keysPicked holds the item keys a form's lines send to the picker's
// rule (pickedEntry), each key read once in the company's list (uuid.Nil:
// the tenant's): the key as the list spells it, since the API compares
// a key exactly, and why it is no entry of the list, "" for one that is.
// A key the document the form changes already holds (held) is sent back
// as it is, whatever the list says of it today: a document's keys are
// what was entered, some before the list was, and a change of another
// field must not be refused for them. Within left lookups; past them,
// and for a person who may not read the list, the API judges the key as
// before.
func (s *Server) keysPicked(ctx context.Context, m me, company uuid.UUID, left *int, held ...string) func(key string) (string, i18n.Key) {
	type judged struct {
		key string
		why i18n.Key
	}
	read := map[string]judged{}
	return func(key string) (string, i18n.Key) {
		if key == "" || slices.Contains(held, key) {
			return key, ""
		}
		if j, done := read[key]; done {
			return j.key, j.why
		}
		if *left <= 0 {
			return key, ""
		}
		*left--
		e, picks, why := s.pickedEntry(ctx, m, ui.LookupItemKey, company, key, false)
		j := judged{key: key, why: why}
		if picks && why == "" {
			j.key = e.Code
		}
		read[key] = j
		return j.key, j.why
	}
}

// groupList is a kind's list of a consolidation group, read for a
// drop-down; without a group it holds nothing.
func (s *Server) groupList(ctx context.Context, m me, kind, group string) ui.Lookup {
	l := s.lookupOf(m, kind)
	if l.Unread {
		return l
	}
	entries, read := s.lookupEntries(ctx, lookupSources[kind], lookupQuery{group: group, all: true})
	l.Entries, l.Unread = entries, !read
	return l
}

// groupPicks are the lists a consolidation's fiscal year and period are
// chosen from: the group's years and the numbers of its regular periods
// or, with no group chosen (a filter of every group), those of the
// groups offered, each year and number once, the years by their number
// alone since a year's days are a group's (fiscalYears' rule for a
// filter of every company: with too many groups, or none that has
// periods, the fields stay typed).
func (s *Server) groupPicks(ctx context.Context, m me, group string, groups []ui.Option) ui.GroupPicks {
	return ui.GroupPicks{Years: s.groupYears(ctx, m, group, groups), Periods: numbersOf(s.groupScoped(ctx, m, ui.LookupGroupPeriod, group, groups))}
}

// groupYears are the fiscal years of groupPicks alone.
func (s *Server) groupYears(ctx context.Context, m me, group string, groups []ui.Option) ui.Lookup {
	return listedOrTyped(s.groupScoped(ctx, m, ui.LookupGroupYear, group, groups))
}

// groupScoped is a kind's list of the group, or of the groups offered
// when none is chosen.
func (s *Server) groupScoped(ctx context.Context, m me, kind, group string, groups []ui.Option) ui.Lookup {
	if group != "" {
		return s.groupList(ctx, m, kind, group)
	}
	return s.groupsList(ctx, m, kind, groups)
}

// groupsList is a kind's list over the groups offered, each code once,
// unnamed, by code; typed with more groups than maxYearCompanies.
func (s *Server) groupsList(ctx context.Context, m me, kind string, groups []ui.Option) ui.Lookup {
	l := s.lookupOf(m, kind)
	if l.Unread {
		return l
	}
	if len(groups) > maxYearCompanies {
		return ui.Lookup{Kind: kind}
	}
	seen := map[string]bool{}
	for _, g := range groups {
		one := s.groupList(ctx, m, kind, g.Value)
		if one.Unread {
			return one
		}
		for _, e := range one.Entries {
			if !seen[e.Code] {
				seen[e.Code] = true
				l.Entries = append(l.Entries, ds.Entry{Code: e.Code})
			}
		}
	}
	slices.SortFunc(l.Entries, func(a, b ds.Entry) int { return strings.Compare(a.Code, b.Code) })
	return l
}

// numbersOf is a list of periods (2026-03) as the numbers a period's
// field holds, each once and unnamed, by number (periodNumbers).
func numbersOf(l ui.Lookup) ui.Lookup {
	l.Entries = periodNumbers(l.Entries, "")
	return listedOrTyped(l)
}
