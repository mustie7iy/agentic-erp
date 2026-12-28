package lookup

import (
	"cmp"
	"slices"
	"strings"
)

// Page answers a Query from a list held whole, as a provider reading a
// configuration document or a fixed code list holds it (ADR-0087 §4): the
// entries whose code or name starts with the prefix, case aside, by code,
// those after q.After, at most q.Limit of them. A provider reading a table
// pages in its statement instead. all is left as it was; codes are taken
// as unique, as every list a kind serves holds each code once.
func Page(all []Entry, q Query) []Entry {
	prefix := strings.ToLower(q.Prefix)
	out := make([]Entry, 0, len(all))
	for _, e := range all {
		if e.Code > q.After && (strings.HasPrefix(strings.ToLower(e.Code), prefix) || strings.HasPrefix(strings.ToLower(e.Name), prefix)) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b Entry) int { return cmp.Compare(a.Code, b.Code) })
	if len(out) > q.Limit {
		out = out[:max(q.Limit, 0)]
	}
	return out
}
