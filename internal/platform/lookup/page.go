package lookup

import (
	"cmp"
	"context"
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

// Merged answers a kind several contexts hold entries of (an item key:
// a material's number, a catalog item's key, a price record's), each
// through its own provider: every source is asked the same query, a code
// more than one answers is shown as the first of them names it, and the
// page is cut from the union. Every source must answer as Rows and Page
// do: the entries after After in the byte order of the code, Limit at
// most. Then the first Limit entries of the union are
// among the sources' first Limit each, so no entry is lost between
// pages. The entries of several sources share no record, so none
// carries an id.
func Merged(sources ...Provider) Provider {
	return func(ctx context.Context, q Query) ([]Entry, error) {
		all := []Entry{}
		seen := map[string]bool{}
		for _, source := range sources {
			entries, err := source(ctx, q)
			if err != nil {
				return nil, err
			}
			for _, e := range entries {
				if !seen[e.Code] {
					seen[e.Code] = true
					e.ID = ""
					all = append(all, e)
				}
			}
		}
		slices.SortFunc(all, func(a, b Entry) int { return cmp.Compare(a.Code, b.Code) })
		if len(all) > q.Limit {
			all = all[:max(q.Limit, 0)]
		}
		return all, nil
	}
}
