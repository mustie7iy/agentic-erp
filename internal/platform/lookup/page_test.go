package lookup_test

import (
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
