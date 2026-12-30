package lookup_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// TestPage: a list held whole is searched by the start of the code or of
// the name, case aside, ordered by code, continued after the last code of
// the page before and cut to the limit.
func TestPage(t *testing.T) {
	all := []lookup.Entry{
		{Code: "V1", Name: "GST 5%"}, {Code: "A1", Name: "Output GST"}, {Code: "g9", Name: "Exempt", Inactive: true}, {Code: "V0", Name: "Zero rated"},
	}
	before := slices.Clone(all)
	for _, c := range []struct {
		name string
		q    lookup.Query
		want []string
	}{
		{"all by code", lookup.Query{Limit: 10}, []string{"A1", "V0", "V1", "g9"}},
		{"prefix of the code", lookup.Query{Prefix: "v", Limit: 10}, []string{"V0", "V1"}},
		{"prefix of the name, case aside", lookup.Query{Prefix: "gst", Limit: 10}, []string{"V1"}},
		{"prefix of either", lookup.Query{Prefix: "G", Limit: 10}, []string{"V1", "g9"}},
		{"prefix of neither", lookup.Query{Prefix: "x", Limit: 10}, []string{}},
		{"after a code", lookup.Query{After: "V0", Limit: 10}, []string{"V1", "g9"}},
		{"after the last code", lookup.Query{After: "g9", Limit: 10}, []string{}},
		{"cut to the limit", lookup.Query{Limit: 2}, []string{"A1", "V0"}},
		{"limit of none", lookup.Query{Limit: 0}, []string{}},
		{"limit and after", lookup.Query{After: "A1", Limit: 1}, []string{"V0"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := []string{}
			for _, e := range lookup.Page(all, c.q) {
				got = append(got, e.Code)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("codes: got %v, want %v", got, c.want)
			}
		})
	}
	if !slices.Equal(all, before) {
		t.Errorf("the list given: got %v, want it left as it was %v", all, before)
	}
	if got := lookup.Page(all, lookup.Query{Prefix: "g9", Limit: 1}); len(got) != 1 || !got[0].Inactive || got[0].Name != "Exempt" {
		t.Errorf("an inactive entry: got %+v, want g9 Exempt flagged inactive", got)
	}
}

// TestMerged: a kind several sources hold entries of is answered each
// code once, named as the first source that has it names it, without an
// id, by code and a page at a time; the pages make the whole list; and a
// source's error is the answer.
func TestMerged(t *testing.T) {
	held := func(all ...lookup.Entry) lookup.Provider {
		return func(_ context.Context, q lookup.Query) ([]lookup.Entry, error) { return lookup.Page(all, q), nil }
	}
	materials := held(lookup.Entry{ID: "m1", Code: "FG-100", Name: "Widget"}, lookup.Entry{ID: "m2", Code: "RAW1", Name: "Steel", Inactive: true})
	catalog := held(lookup.Entry{Code: "SUP-7", Name: "SUP-7"}, lookup.Entry{Code: "FG-100", Name: "FG-100"})
	prices := held(lookup.Entry{Code: "SERVICE", Name: "SERVICE"}, lookup.Entry{Code: "RAW1", Name: "RAW1"}, lookup.Entry{Code: "widget-x", Name: "widget-x"})
	merged := lookup.Merged(materials, catalog, prices)
	shown := func(t *testing.T, q lookup.Query) []string {
		t.Helper()
		entries, err := merged(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		if entries == nil {
			t.Error("entries: got nil, want a list, empty when nothing matches")
		}
		out := []string{}
		for _, e := range entries {
			if e.ID != "" {
				t.Errorf("%s: got the id %s, want none: the sources share no record", e.Code, e.ID)
			}
			s := e.Code + "=" + e.Name
			if e.Inactive {
				s += " (inactive)"
			}
			out = append(out, s)
		}
		return out
	}
	for _, c := range []struct {
		name string
		q    lookup.Query
		want []string
	}{
		{"each code once, named by the first source", lookup.Query{Limit: 10},
			[]string{"FG-100=Widget", "RAW1=Steel (inactive)", "SERVICE=SERVICE", "SUP-7=SUP-7", "widget-x=widget-x"}},
		{"searched by a name one source has", lookup.Query{Prefix: "wid", Limit: 10}, []string{"FG-100=Widget", "widget-x=widget-x"}},
		{"cut to the limit", lookup.Query{Limit: 2}, []string{"FG-100=Widget", "RAW1=Steel (inactive)"}},
		{"after a code", lookup.Query{After: "RAW1", Limit: 2}, []string{"SERVICE=SERVICE", "SUP-7=SUP-7"}},
		{"limit of none", lookup.Query{Limit: 0}, []string{}},
		{"nothing matches", lookup.Query{Prefix: "zz", Limit: 10}, []string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := shown(t, c.q); !slices.Equal(got, c.want) {
				t.Errorf("entries: got %v, want %v", got, c.want)
			}
		})
	}
	t.Run("pages of one make the list", func(t *testing.T) {
		var got []string
		q := lookup.Query{Limit: 1}
		for range 10 {
			entries, err := merged(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) == 0 {
				break
			}
			got = append(got, entries[0].Code)
			q.After = entries[0].Code
		}
		if want := []string{"FG-100", "RAW1", "SERVICE", "SUP-7", "widget-x"}; !slices.Equal(got, want) {
			t.Errorf("pages: got %v, want %v", got, want)
		}
	})
	t.Run("a source's error", func(t *testing.T) {
		unread := errors.New("unread")
		broken := lookup.Merged(materials, func(context.Context, lookup.Query) ([]lookup.Entry, error) { return nil, unread })
		if _, err := broken(t.Context(), lookup.Query{Limit: 10}); !errors.Is(err, unread) {
			t.Errorf("got %v, want the source's error", err)
		}
	})
}
