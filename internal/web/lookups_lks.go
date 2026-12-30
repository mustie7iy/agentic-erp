package web

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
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

// languageTags are the language tags a material's description is chosen
// from: the locales of the Unicode CLDR that a description takes (a
// language with an optional script and region, materialLanguage), by
// their code, each with its name in the request's language. The list is
// the workspace's own, as its languages and countries are
// (lookups_static.go): the API takes any well-formed tag, which no list
// of its own can hold, and its kind language_tag lists the tags in use
// alone, which could never name a tenant's first description in a
// language (ADR-0087 As built, batch 155).
func languageTags(ctx context.Context) []ds.Entry {
	names := display.Tags(tagOf(ctx))
	var out []ds.Entry
	for _, tag := range display.Values.Tags() {
		if code := tag.String(); materialLanguage.MatchString(code) {
			out = append(out, ds.Entry{Code: code, Name: cmp.Or(names.Name(tag), code)})
		}
	}
	slices.SortFunc(out, func(a, b ds.Entry) int { return strings.Compare(a.Code, b.Code) })
	return out
}

// languagesPicked holds a material's language tags to the picker's
// rule: the description's own and each further description's must be an
// entry of the list (pickedCode), unless the field is empty or wrong
// already. A tag the material holds already (held: its descriptions',
// some written through the API in a tag CLDR does not list) is sent
// back as it is: a change of another field must not be refused for it.
func (s *Server) languagesPicked(ctx context.Context, m me, t *materialTyped, held ...string) {
	wrong := func(lang string) i18n.Key {
		if lang == "" || slices.Contains(held, lang) {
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

// keysSuggested is keysPicked for a form whose document may name a key
// that is not in use yet: a request for quotation and a purchasing
// contract ask for or agree on something that may be no material, no
// catalog item and no priced key so far, and the API requires their key
// and takes any. The key is searched among the keys in use and sent as
// the list spells it when it is one, else as typed, with nothing said
// (ADR-0087 As built, batch 155, review). A key that differs in case
// alone from one in use is sent as that one is spelled: a key typed
// small names the key in use, so these two forms bring no chair-01 into
// being beside CHAIR-01. A key the list refuses (no longer chosen anew)
// and one typed while the list cannot be read go as typed too: the API
// takes any key and judges it, so a key that differs in case alone from
// a blocked material's number can come into being beside it.
func keysSuggested(picked func(string) (string, i18n.Key)) func(string) string {
	return func(key string) string {
		if spelled, why := picked(key); why == "" {
			return spelled
		}
		return key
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

// numbersOf is a list of period numbers, each once and unnamed
// (lookupSource.numbers), by number: the lists of several groups are
// merged by code, which puts 10 before 2.
func numbersOf(l ui.Lookup) ui.Lookup {
	slices.SortFunc(l.Entries, func(a, b ds.Entry) int {
		return cmp.Or(cmp.Compare(len(a.Code), len(b.Code)), strings.Compare(a.Code, b.Code))
	})
	return listedOrTyped(l)
}
