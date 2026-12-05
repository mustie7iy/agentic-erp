package config

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// inactive is the active flag of a retired shortfall reason.
var inactive = new(bool)

// withShortfallReasons is the fixture with three shortfall reasons, one
// of them retired (S2b8).
func withShortfallReasons(t *testing.T) *Config {
	t.Helper()
	c := fixture(t)
	c.Shipping = Shipping{ShortfallReasons: []ShortfallReason{{Code: "DAMAGED", Description: "Damaged in the warehouse"},
		{Code: "NOSTOCK", Description: "Not in stock"}, {Code: "OLD", Description: "No longer used", Active: inactive}}}
	return c
}

// TestShortfallReasonsValid: shortfall reasons, each code once with a
// description and at least one active, validate, as does a document
// without the section; each rule refuses the setting's own path (S2b8).
func TestShortfallReasonsValid(t *testing.T) {
	if fs := Validate(withShortfallReasons(t), currency.Seeded()); HasErrors(fs) {
		t.Fatalf("three reasons: got %v, want no errors", fs)
	}
	many := make([]ShortfallReason, MaxShortfallReasons+1)
	for i := range many {
		many[i] = ShortfallReason{Code: fmt.Sprintf("R%03d", i), Description: "Reason"}
	}
	cases := []struct {
		name          string
		change        func(*Shipping)
		path, message string
	}{
		{"none", func(s *Shipping) { *s = Shipping{} }, "", ""},
		{"too many reasons", func(s *Shipping) { s.ShortfallReasons = many }, "shipping.shortfall_reasons", "at most 100 reasons"},
		{"a code in small letters", func(s *Shipping) { s.ShortfallReasons[1].Code = "nostock" }, "shipping.shortfall_reasons[1].code",
			"1-10 capital letters"},
		{"a code twice", func(s *Shipping) { s.ShortfallReasons[1].Code = "DAMAGED" }, "shipping.shortfall_reasons[DAMAGED]", "duplicate reason code"},
		{"no description", func(s *Shipping) { s.ShortfallReasons[0].Description = "" }, "shipping.shortfall_reasons[DAMAGED].description",
			"1 to 80 characters"},
		{"a description of 81", func(s *Shipping) { s.ShortfallReasons[0].Description = strings.Repeat("d", 81) },
			"shipping.shortfall_reasons[DAMAGED].description", "1 to 80 characters"},
		{"every reason retired", func(s *Shipping) { s.ShortfallReasons[0].Active, s.ShortfallReasons[1].Active = inactive, inactive },
			"shipping.shortfall_reasons", "at least one reason is active"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := withShortfallReasons(t)
			tc.change(&c.Shipping)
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

// TestShortfallReasonRead: a reason by code, retired or not; nothing for
// a code not configured.
func TestShortfallReasonRead(t *testing.T) {
	s := withShortfallReasons(t).Shipping
	active := true
	s.ShortfallReasons[1].Active = &active
	for _, tc := range []struct {
		code, description string
		found, retired    bool
	}{
		{"DAMAGED", "Damaged in the warehouse", true, false},
		{"NOSTOCK", "Not in stock", true, false},
		{"OLD", "No longer used", true, true},
		{"OTHER", "", false, false},
	} {
		t.Run(tc.code, func(t *testing.T) {
			r, ok := s.ShortfallReason(tc.code)
			if r.Description != tc.description || ok != tc.found || r.Retired() != tc.retired {
				t.Errorf("reason: got %q found %v retired %v, want %q found %v retired %v", r.Description, ok, r.Retired(), tc.description,
					tc.found, tc.retired)
			}
		})
	}
}

// TestShortfallReasonTransitions: a reason is never removed once
// activated; it is retired instead and may be made active again; its
// description may change and reasons may be added (S2b8).
func TestShortfallReasonTransitions(t *testing.T) {
	active := true
	for name, c := range map[string]struct {
		base   bool
		change func(*Shipping)
		path   string // of the expected error; "" when none
	}{
		"first version": {false, func(s *Shipping) { *s = Shipping{} }, ""},
		"unchanged":     {true, func(*Shipping) {}, ""},
		"described":     {true, func(s *Shipping) { s.ShortfallReasons[0].Description = "Broken" }, ""},
		"retired":       {true, func(s *Shipping) { s.ShortfallReasons[1].Active = inactive }, ""},
		"made active":   {true, func(s *Shipping) { s.ShortfallReasons[2].Active = &active }, ""},
		"added": {true, func(s *Shipping) {
			s.ShortfallReasons = append(s.ShortfallReasons, ShortfallReason{Code: "LATE", Description: "Truck left"})
		}, ""},
		"removed":             {true, func(s *Shipping) { s.ShortfallReasons = s.ShortfallReasons[:2] }, "shipping.shortfall_reasons[OLD]"},
		"the section removed": {true, func(s *Shipping) { *s = Shipping{} }, "shipping.shortfall_reasons[DAMAGED]"},
	} {
		t.Run(name, func(t *testing.T) {
			var base *Config
			if c.base {
				base = withShortfallReasons(t)
			}
			proposed := withShortfallReasons(t)
			c.change(&proposed.Shipping)
			fs := ShippingTransitions(base, proposed)
			if c.path == "" && len(fs) != 0 {
				t.Errorf("got %v, want none", fs)
			}
			if c.path != "" && !slices.ContainsFunc(fs, func(f Finding) bool { return f.Severity == SevError && f.Path == c.path }) {
				t.Errorf("got %v, want an error at %s", fs, c.path)
			}
		})
	}
}

// TestShortfallReasonTier: shortfall reasons post nothing, so their
// changes are tier 2, operational, listed by code, and a reason's
// description is cosmetic.
func TestShortfallReasonTier(t *testing.T) {
	described := withShortfallReasons(t)
	described.Shipping.ShortfallReasons[0].Description = "Broken"
	retired := withShortfallReasons(t)
	retired.Shipping.ShortfallReasons[0].Active = inactive
	for _, tc := range []struct {
		name      string
		old, new  *Config
		tier      Tier
		wantPaths string
	}{
		{"set", fixture(t), withShortfallReasons(t), TierOperational,
			"shipping.shortfall_reasons[DAMAGED] shipping.shortfall_reasons[NOSTOCK] shipping.shortfall_reasons[OLD]"},
		{"retired", withShortfallReasons(t), retired, TierOperational, "shipping.shortfall_reasons[DAMAGED].active"},
		{"a description", withShortfallReasons(t), described, TierCosmetic, "shipping.shortfall_reasons[DAMAGED].description"},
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
