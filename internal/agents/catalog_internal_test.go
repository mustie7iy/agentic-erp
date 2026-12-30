package agents

import (
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// TestNewCatalog: what asking for an agent requires is every permission
// of the operations it reads (x-permission, x-also-permissions and each
// x-entity-permissions), once each, sorted; reads naming an operation the
// contract lacks or a write, a name of another form and a name given
// twice are refused.
func TestNewCatalog(t *testing.T) {
	ops := map[string]api.Operation{
		"getA":  {ID: "getA", Method: "GET", Permission: "a.read", AlsoPermissions: []string{"c.read"}},
		"getB":  {ID: "getB", Method: "GET", EntityPermissions: map[string]string{"x": "b.read", "y": "a.read"}},
		"query": {ID: "query", Method: "POST", Permission: "q.run", Reads: true},
		"post":  {ID: "post", Method: "POST", Permission: "w.write"},
	}
	c, err := NewCatalog(ops, Askable{Name: "first", Reads: []string{"getA", "getB", "query"}}, Askable{Name: "none"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c["first"].Requires(), " "); got != "a.read b.read c.read q.run" {
		t.Errorf("requires: got %s, want a.read b.read c.read q.run", got)
	}
	if got := len(c["none"].Requires()); got != 0 {
		t.Errorf("requires of an agent reading nothing: got %d, want 0", got)
	}
	if got := strings.Join(c.Names(), " "); got != "first none" {
		t.Errorf("names: got %s, want first none", got)
	}
	for name, agents := range map[string][]Askable{
		"an unknown read":    {{Name: "x", Reads: []string{"getZ"}}},
		"a write":            {{Name: "x", Reads: []string{"post"}}},
		"a name in capitals": {{Name: "X"}},
		"a name twice":       {{Name: "x"}, {Name: "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := NewCatalog(ops, agents...); err == nil {
				t.Error("got no error, want one")
			}
		})
	}
}

// TestParamKinds: each kind of parameter takes its values and refuses
// others.
func TestParamKinds(t *testing.T) {
	cases := []struct {
		kind  ParamKind
		value string
		ok    bool
	}{
		{Code, "3000", true}, {Code, "Z_PURCH-MGR.1", true}, {Code, "30 00", false}, {Code, strings.Repeat("c", 41), false},
		{ID, "01929a1e-4c2b-7a10-9b3e-1f2a3b4c5d71", true}, {ID, "01929a1e4c2b7a109b3e1f2a3b4c5d71", false}, {ID, "x", false},
		{HeldInvoice, "01929a1e-4c2b-7a10-9b3e-1f2a3b4c5d72", true}, {HeldInvoice, "5100000001", false},
		{Date, "2026-12-17", true}, {Date, "2026-02-30", false},
		{Period, "2026-01-01..2026-12-31", true}, {Period, "2026-01-01..2026-01-01", true}, {Period, "2026-12-31..2026-01-01", false},
		{Period, "2026-01-01", false}, {Period, "2026-01-01..x", false},
		{Year, "2026", true}, {Year, "1899", false}, {Year, "+2026", false}, {Year, "20 26", false},
		{Count, "1", true}, {Count, "100", true}, {Count, "0", false}, {Count, "101", false}, {Count, "-1", false},
		{Codes, "a.b,c_d", true}, {Codes, "a,,b", false}, {Codes, strings.Repeat("a,", 50) + "a", false},
		{Text, "Purchase to pay", true}, {Text, " ", false}, {Text, "line\nbreak", false}, {Text, strings.Repeat("é", 201), false},
	}
	for _, c := range cases {
		t.Run(c.value, func(t *testing.T) {
			if msg := c.kind.invalid(c.value); (msg == "") != c.ok {
				t.Errorf("kind %d, %q: got %q, want ok %v", c.kind, c.value, msg, c.ok)
			}
		})
	}
}

// TestCatalogRefusals: an agent off the list is 422 naming the field
// agent; parameters are checked all at once.
func TestCatalogRefusals(t *testing.T) {
	c, err := NewCatalog(nil, Askable{Name: "plan", Params: []Param{{Name: "year", Kind: Year, Required: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.agent("other"); problem.From(err).Code != "agents.agent_not_askable" || problem.From(err).Errors[0].Field != "agent" {
		t.Errorf("unknown agent: got %v, want agents.agent_not_askable naming agent", err)
	}
	if err := c["plan"].check(map[string]string{"year": "2026"}); err != nil {
		t.Errorf("valid parameters: got %v, want none", err)
	}
	if p := problem.From(c["plan"].check(map[string]string{"year": "26", "x": "1"})); p.Code != "agents.invalid_parameters" || len(p.Errors) != 2 {
		t.Errorf("parameters: got %s %v, want two field errors", p.Code, p.Errors)
	}
}

// TestClip: a run's reason is kept within the 1,000 characters the
// database holds, by characters rather than bytes, a longer one cut with
// an ellipsis.
func TestClip(t *testing.T) {
	for name, c := range map[string]struct {
		in   string
		want int
	}{
		"short":           {"why", 3},
		"1,000":           {strings.Repeat("é", 1000), 1000},
		"1,001, clipped":  {strings.Repeat("é", 1001), 1000},
		"5,000, clipped.": {strings.Repeat("x", 5000), 1000},
	} {
		t.Run(name, func(t *testing.T) {
			got := clip(c.in)
			if n := len([]rune(got)); n != c.want {
				t.Errorf("characters: got %d, want %d", n, c.want)
			}
			if clipped := len([]rune(c.in)) > 1000; clipped != strings.HasSuffix(got, "…") {
				t.Errorf("ellipsis: got %q at the end, want one only when clipped", got[len(got)-3:])
			}
		})
	}
}
