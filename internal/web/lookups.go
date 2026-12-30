package web

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The forms' pick lists (product owner 2026-12-27, ADR-0087): one route
// answers every kind of list, code and name, as the options a field's
// list takes (ds.Pick). A kind's entries come from its source
// (lookups_sources.go): the API's pick list of the kind, read as the
// signed-in person under the lookup's permissions, or a list the
// workspace ships (countries, languages). A person who may not read a
// kind's list is answered 403 and nothing, and a form draws that field
// typed (ui.Lookup.Unread): the lookup never widens what a person reads.

// lookupMatches is how many matches a search is answered; lookupLongest
// the longest text a search matches by (what is typed beyond it is cut).
const (
	lookupMatches = 20
	lookupLongest = 64
)

// lookupRoutes routes the lookup; routes.go's laterScreenRoutes calls it.
func (s *Server) lookupRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.LookupsPath+"/{kind}", s.signedIn(s.lookup))
}

// lookupScreens are the operations the lookup calls: the person, and
// the API's pick list of the kind asked for, once.
var lookupScreens = map[string][]Operation{"GET " + ui.LookupsPath + "/{kind}": {opMe, opPickList}}

// lookupQuery is what a lookup is asked: the company whose list it is
// (none: uuid.Nil), the consolidation group a group's list is of (its
// code; "" for none), the country a list is narrowed to ("" for none),
// the start of a code or a name, and whether every
// entry is wanted (a drop-down's options) and not a search's matches;
// form is a form's search (ds.PickForm), whose matches leave out the
// entries no longer chosen anew, which a filter's keep.
type lookupQuery struct {
	company uuid.UUID
	group   string
	country string
	prefix  string
	all     bool
	form    bool
}

// groupCode is a consolidation group's code as the API takes one.
var groupCode = regexp.MustCompile(`^[A-Z0-9_]{1,30}$`)

// lookupAsked reads the question: the company under ui.FieldCompany and
// the consolidation group under ui.FieldGroup, as a form's own field
// sends them; what was typed under the name
// ds.PickQuery gives (the field's own, as htmx sends it), cut at
// lookupLongest; and a drop-down's empty choice under ds.PickChoose,
// with which what the field holds is its value, not a search. valid is
// false for a company that is no id and for a group or a country that is
// no code.
func lookupAsked(q url.Values) (asked lookupQuery, value string, empty string, valid bool) {
	if c := q.Get(ui.FieldCompany); c != "" {
		id, err := uuid.Parse(c)
		if err != nil {
			return lookupQuery{}, "", "", false
		}
		asked.company = id
	}
	if asked.group = q.Get(ui.FieldGroup); asked.group != "" && !groupCode.MatchString(asked.group) {
		return lookupQuery{}, "", "", false
	}
	if asked.country = q.Get(ui.FieldSupplierTaxCountry); asked.country != "" && !countryCode.MatchString(asked.country) {
		return lookupQuery{}, "", "", false
	}
	value = strings.TrimSpace(q.Get(q.Get(ds.PickQuery)))
	if empty = q.Get(ds.PickChoose); empty != "" {
		asked.all = true
		return asked, value, empty, true
	}
	if utf8.RuneCountInString(value) > lookupLongest {
		value = string([]rune(value)[:lookupLongest])
	}
	asked.prefix, asked.form = value, q.Get(ds.PickForm) != ""
	return asked, value, "", true
}

// lookup answers a kind's options: a search's matches, or a drop-down's
// choices. An unknown kind is no page (404); a person who may not read
// the kind's list is answered 403, a company that is no id 400 and a
// list that could not be read 502, each with nothing, which htmx leaves
// out of the field's list.
func (s *Server) lookup(w http.ResponseWriter, r *http.Request, p *person) {
	src, known := lookupSources[r.PathValue("kind")]
	if !known {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	asked, value, empty, valid := lookupAsked(r.URL.Query())
	status, options := http.StatusOK, []ds.Option(nil)
	switch {
	case !src.readable(m):
		status = http.StatusForbidden
	case !valid:
		status = http.StatusBadRequest
	default:
		entries, read := s.lookupEntries(r.Context(), src, asked)
		switch {
		case !read:
			status = http.StatusBadGateway
		case empty != "":
			options = ds.Choose(entries, cmp.Or(held(entries, value), firstOf(asked, entries)), empty == ds.PickOptional)
		case asked.form:
			options = ds.Matches(ds.Current(entries, ""))
		default:
			options = ds.Matches(entries)
		}
	}
	s.render(w, r, status, ds.MatchList(options))
}

// held is the value a drop-down asked for again keeps: the one it
// holds when the list answered holds it too, none for another company's.
func held(entries []ds.Entry, value string) string {
	if slices.ContainsFunc(entries, func(e ds.Entry) bool { return e.Code == value }) {
		return value
	}
	return ""
}

// firstOf is the entry a list narrowed to a country offers first, its
// default; none for a list that is not.
func firstOf(asked lookupQuery, entries []ds.Entry) string {
	if asked.country == "" {
		return ""
	}
	return defaultOf(entries)
}

// lookupEntries are the source's entries for what is asked, by code: a
// search's first lookupMatches, or every entry a drop-down shows. A
// company's list asked without a company is empty, as is a group's
// without a group. The API searches its
// own lists; one the workspace ships is searched here. read is false
// when the list could not be read (logged by lookupRead).
func (s *Server) lookupEntries(ctx context.Context, src lookupSource, asked lookupQuery) (entries []ds.Entry, read bool) {
	if src.company && asked.company == uuid.Nil || src.group && asked.group == "" {
		return nil, true
	}
	if src.shipped == nil {
		return s.lookupRead(ctx, src, asked)
	}
	entries = src.shipped(ctx)
	limit := lookupMatches
	if asked.all {
		limit = len(entries)
	}
	return matching(entries, asked.prefix, limit), true
}

// matching are the entries whose code or name begins with prefix,
// whatever the case, by code, limit at most.
func matching(entries []ds.Entry, prefix string, limit int) []ds.Entry {
	prefix = strings.ToLower(prefix)
	out := make([]ds.Entry, 0, min(limit, len(entries)))
	for _, e := range entries {
		if strings.HasPrefix(strings.ToLower(e.Code), prefix) || strings.HasPrefix(strings.ToLower(e.Name), prefix) {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b ds.Entry) int { return strings.Compare(a.Code, b.Code) })
	return out[:min(limit, len(out))]
}

// lookupOf is a kind's list as a form's field takes it, nothing read: a
// search picker asks the lookup as the person types. A kind the table
// does not hold yet is not listed, and its field stays typed.
func (s *Server) lookupOf(m me, kind string) ui.Lookup {
	src, listed := lookupSources[kind]
	return ui.Lookup{Kind: kind, Listed: listed, Unread: listed && !src.readable(m)}
}

// lookupList is lookupOf with the kind's entries read for a drop-down,
// the company's (uuid.Nil: none chosen yet, or a list of the whole
// tenant). A list that could not be read leaves the field typed.
func (s *Server) lookupList(ctx context.Context, m me, kind string, company uuid.UUID) ui.Lookup {
	l := s.lookupOf(m, kind)
	if !l.Listed || l.Unread {
		return l
	}
	entries, read := s.lookupEntries(ctx, lookupSources[kind], lookupQuery{company: company, all: true})
	l.Entries, l.Unread = entries, !read
	return l
}
