package config

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// off is the active flag of a retired contact outcome.
var off = new(bool)

// withContactOutcomes is the fixture with three contact outcomes, one
// retired (T76k).
func withContactOutcomes(t *testing.T) *Config {
	t.Helper()
	c := fixture(t)
	on := true
	c.Collections = Collections{ContactOutcomes: []ContactOutcome{{Code: "callback", Name: "Call back requested"},
		{Code: "promised", Name: "Promised to pay", Active: &on}, {Code: "emailed", Name: "Emailed", Active: off}}}
	return c
}

// TestContactOutcomesValid: contact outcomes, each code of the form once
// with a name and one at least active, validate, as does a document
// without the section; each rule refuses the setting's own path (T76k).
func TestContactOutcomesValid(t *testing.T) {
	if fs := Validate(withContactOutcomes(t), currency.Seeded()); HasErrors(fs) {
		t.Fatalf("three outcomes: got %v, want no errors", fs)
	}
	many := make([]ContactOutcome, MaxContactOutcomes+1)
	for i := range many {
		many[i] = ContactOutcome{Code: fmt.Sprintf("o%03d", i), Name: "Outcome"}
	}
	cases := []struct {
		name          string
		change        func(*Collections)
		path, message string
	}{
		{"none", func(c *Collections) { *c = Collections{} }, "", ""},
		{"too many outcomes", func(c *Collections) { c.ContactOutcomes = many }, "collections.contact_outcomes", "at most 100 outcomes"},
		{"a code in capitals", func(c *Collections) { c.ContactOutcomes[1].Code = "PROMISED" }, "collections.contact_outcomes[1].code", "lower case"},
		{"a code of 41", func(c *Collections) { c.ContactOutcomes[1].Code = strings.Repeat("p", 41) }, "collections.contact_outcomes[1].code", "up to 40"},
		{"a code twice", func(c *Collections) { c.ContactOutcomes[1].Code = "callback" }, "collections.contact_outcomes[callback]", "duplicate outcome code"},
		{"no name", func(c *Collections) { c.ContactOutcomes[0].Name = " " }, "collections.contact_outcomes[callback].name", "is required"},
		{"a name of 61", func(c *Collections) { c.ContactOutcomes[0].Name = strings.Repeat("n", 61) }, "collections.contact_outcomes[callback].name",
			"at most 60"},
		{"every outcome retired", func(c *Collections) {
			for i := range c.ContactOutcomes {
				c.ContactOutcomes[i].Active = off
			}
		}, "collections.contact_outcomes", "at least one outcome is active"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := withContactOutcomes(t)
			tc.change(&c.Collections)
			fs := Validate(c, currency.Seeded())
			if tc.path == "" {
				if HasErrors(fs) {
					t.Errorf("findings: got %v, want no errors", fs)
				}
				return
			}
			if !slices.ContainsFunc(fs, func(f Finding) bool {
				return f.Severity == SevError && f.Path == tc.path && strings.Contains(f.Message, tc.message)
			}) {
				t.Errorf("findings: got %v, want an error at %s saying %q", fs, tc.path, tc.message)
			}
		})
	}
}

// TestContactOutcomeRead: the configured outcomes by code, retired or
// not; without any configured, T76g's three by their fixed names, which
// DefaultContactOutcome gives whatever the configuration.
func TestContactOutcomeRead(t *testing.T) {
	configured, none := withContactOutcomes(t).Collections, Collections{}
	for _, c := range []struct {
		name    string
		from    Collections
		code    string
		want    string
		retired bool
	}{
		{"configured", configured, "callback", "Call back requested", false},
		{"configured active", configured, "promised", "Promised to pay", false},
		{"configured retired", configured, "emailed", "Emailed", true},
		{"a fixed outcome once configured", configured, "reached", "", false},
		{"a fixed outcome", none, "reached", "Reached", false},
		{"a fixed outcome not reached", none, "not_reached", "Not reached", false},
		{"a fixed message left", none, "left_message", "Message left", false},
		{"a configured outcome when none is", none, "callback", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, ok := c.from.Outcome(c.code)
			if o.Name != c.want || ok != (c.want != "") || o.Retired() != c.retired {
				t.Errorf("outcome: got %q %v retired %v, want %q %v retired %v", o.Name, ok, o.Retired(), c.want, c.want != "", c.retired)
			}
		})
	}
	for code, want := range map[string]string{"reached": "Reached", "left_message": "Message left", "callback": ""} {
		t.Run("default "+code, func(t *testing.T) {
			if o, ok := DefaultContactOutcome(code); o.Name != want || ok != (want != "") {
				t.Errorf("default outcome: got %q %v, want %q", o.Name, ok, want)
			}
		})
	}
}

// TestContactOutcomeTransitions: an outcome is never removed once
// activated; it is retired, made active again or renamed, and outcomes
// are added (T76k).
func TestContactOutcomeTransitions(t *testing.T) {
	for name, c := range map[string]struct {
		base   bool
		change func(*Collections)
		path   string // of the expected error; "" when none
	}{
		"first version": {false, func(c *Collections) { *c = Collections{} }, ""},
		"unchanged":     {true, func(*Collections) {}, ""},
		"renamed":       {true, func(c *Collections) { c.ContactOutcomes[0].Name = "Asked to call back" }, ""},
		"retired":       {true, func(c *Collections) { c.ContactOutcomes[0].Active = off }, ""},
		"active again":  {true, func(c *Collections) { c.ContactOutcomes[2].Active = nil }, ""},
		"added": {true, func(c *Collections) {
			c.ContactOutcomes = append(c.ContactOutcomes, ContactOutcome{Code: "disputed", Name: "Disputes the invoice"})
		}, ""},
		"removed":             {true, func(c *Collections) { c.ContactOutcomes = c.ContactOutcomes[:2] }, "collections.contact_outcomes[emailed]"},
		"the section removed": {true, func(c *Collections) { *c = Collections{} }, "collections.contact_outcomes[callback]"},
	} {
		t.Run(name, func(t *testing.T) {
			var base *Config
			if c.base {
				base = withContactOutcomes(t)
			}
			proposed := withContactOutcomes(t)
			c.change(&proposed.Collections)
			fs := CollectionsTransitions(base, proposed)
			if c.path == "" && len(fs) != 0 {
				t.Errorf("got %v, want none", fs)
			}
			if c.path != "" && !slices.ContainsFunc(fs, func(f Finding) bool { return f.Severity == SevError && f.Path == c.path }) {
				t.Errorf("got %v, want an error at %s", fs, c.path)
			}
		})
	}
}

// TestContactOutcomeTier: contact outcomes post nothing, so their changes
// are tier 2, operational, listed by code, and an outcome's name is
// cosmetic (T76k).
func TestContactOutcomeTier(t *testing.T) {
	renamed := withContactOutcomes(t)
	renamed.Collections.ContactOutcomes[0].Name = "Asked to call back"
	retiredOne := withContactOutcomes(t)
	retiredOne.Collections.ContactOutcomes[0].Active = off
	for _, tc := range []struct {
		name      string
		old, new  *Config
		tier      Tier
		wantPaths string
	}{
		{"set", fixture(t), withContactOutcomes(t), TierOperational,
			"collections.contact_outcomes[callback] collections.contact_outcomes[emailed] collections.contact_outcomes[promised]"},
		{"retired", withContactOutcomes(t), retiredOne, TierOperational, "collections.contact_outcomes[callback].active"},
		{"a name", withContactOutcomes(t), renamed, TierCosmetic, "collections.contact_outcomes[callback].name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diffs, _ := Diff(tc.old, tc.new) // Diff never fails
			var paths []string
			for _, d := range diffs {
				paths = append(paths, d.Path)
				if d.Tier != tc.tier {
					t.Errorf("tier of %s: got %v, want %v", d.Path, d.Tier, tc.tier)
				}
			}
			slices.Sort(paths)
			if got := strings.Join(paths, " "); got != tc.wantPaths {
				t.Errorf("changes: got %s, want %s", got, tc.wantPaths)
			}
		})
	}
}
