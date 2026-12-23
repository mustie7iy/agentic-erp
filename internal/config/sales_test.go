package config

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// withRejectionReasons is the fixture with two rejection reasons (T78f)
// and two delivery blocks (V259).
func withRejectionReasons(t *testing.T) *Config {
	t.Helper()
	c := fixture(t)
	c.Sales = Sales{RejectionReasons: []RejectionReason{{Code: "PRICE", Description: "Price too high"}, {Code: "LATE", Description: "Delivery too late"}},
		DeliveryBlocks: []DeliveryBlock{{Code: "PREPAY", Description: "Awaiting prepayment"}, {Code: "WAIT", Description: "Customer asked to wait"}}}
	return c
}

// TestRejectionReasonsValid: rejection reasons, each code once with a
// description, validate, as does a document without the section; each
// rule refuses the setting's own path (T78f).
func TestRejectionReasonsValid(t *testing.T) {
	if fs := Validate(withRejectionReasons(t), currency.Seeded()); HasErrors(fs) {
		t.Fatalf("two reasons: got %v, want no errors", fs)
	}
	many := make([]RejectionReason, MaxRejectionReasons+1)
	blocks := make([]DeliveryBlock, MaxRejectionReasons+1)
	for i := range many {
		many[i] = RejectionReason{Code: fmt.Sprintf("R%03d", i), Description: "Reason"}
		blocks[i] = DeliveryBlock{Code: fmt.Sprintf("B%03d", i), Description: "Block"}
	}
	cases := []struct {
		name          string
		change        func(*Sales)
		path, message string
	}{
		{"none", func(s *Sales) { *s = Sales{} }, "", ""},
		{"too many reasons", func(s *Sales) { s.RejectionReasons = many }, "sales.rejection_reasons", "at most 100 reasons"},
		{"a code in small letters", func(s *Sales) { s.RejectionReasons[1].Code = "late" }, "sales.rejection_reasons[1].code", "1-10 capital letters"},
		{"a code twice", func(s *Sales) { s.RejectionReasons[1].Code = "PRICE" }, "sales.rejection_reasons[PRICE]", "duplicate reason code"},
		{"no description", func(s *Sales) { s.RejectionReasons[0].Description = "" }, "sales.rejection_reasons[PRICE].description", "1 to 80 characters"},
		{"a description of 81", func(s *Sales) { s.RejectionReasons[0].Description = strings.Repeat("d", 81) }, "sales.rejection_reasons[PRICE].description",
			"1 to 80 characters"},
		{"too many delivery blocks", func(s *Sales) { s.DeliveryBlocks = blocks }, "sales.delivery_blocks", "at most 100 delivery blocks"},
		{"a block code in small letters", func(s *Sales) { s.DeliveryBlocks[1].Code = "wait" }, "sales.delivery_blocks[1].code", "1-10 capital letters"},
		{"a block code twice", func(s *Sales) { s.DeliveryBlocks[1].Code = "PREPAY" }, "sales.delivery_blocks[PREPAY]", "duplicate reason code"},
		{"a block without description", func(s *Sales) { s.DeliveryBlocks[0].Description = "" }, "sales.delivery_blocks[PREPAY].description",
			"1 to 80 characters"},
		{"a rejection reason's code as a block's", func(s *Sales) { s.DeliveryBlocks[0].Code = "PRICE" }, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := withRejectionReasons(t)
			tc.change(&c.Sales)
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

// TestRejectionReasonRead: a reason by code; nothing for a code not
// configured.
func TestRejectionReasonRead(t *testing.T) {
	s := withRejectionReasons(t).Sales
	for code, want := range map[string]string{"LATE": "Delivery too late", "PRICE": "Price too high", "OTHER": ""} {
		t.Run(code, func(t *testing.T) {
			r, ok := s.RejectionReason(code)
			if r.Description != want || ok != (want != "") {
				t.Errorf("reason: got %q %v, want %q", r.Description, ok, want)
			}
		})
	}
}

// TestDeliveryBlockRead: a delivery block by code; nothing for a code not
// configured, a rejection reason's among them (V259).
func TestDeliveryBlockRead(t *testing.T) {
	s := withRejectionReasons(t).Sales
	for code, want := range map[string]string{"PREPAY": "Awaiting prepayment", "WAIT": "Customer asked to wait", "PRICE": ""} {
		t.Run(code, func(t *testing.T) {
			b, ok := s.DeliveryBlock(code)
			if b.Description != want || ok != (want != "") {
				t.Errorf("block: got %q %v, want %q", b.Description, ok, want)
			}
		})
	}
}

// TestRejectionReasonTransitions: a reason or a delivery block is never
// removed once activated; a description may change and codes may be
// added (T78f, V259).
func TestRejectionReasonTransitions(t *testing.T) {
	for name, c := range map[string]struct {
		base   bool
		change func(*Sales)
		path   string // of the expected error; "" when none
	}{
		"first version": {false, func(s *Sales) { *s = Sales{} }, ""},
		"unchanged":     {true, func(*Sales) {}, ""},
		"described":     {true, func(s *Sales) { s.RejectionReasons[0].Description = "Too dear" }, ""},
		"added": {true, func(s *Sales) {
			s.RejectionReasons = append(s.RejectionReasons, RejectionReason{Code: "DUP", Description: "Ordered twice"})
		}, ""},
		"removed":             {true, func(s *Sales) { s.RejectionReasons = s.RejectionReasons[:1] }, "sales.rejection_reasons[LATE]"},
		"the section removed": {true, func(s *Sales) { *s = Sales{} }, "sales.rejection_reasons[PRICE]"},
		"a block described":   {true, func(s *Sales) { s.DeliveryBlocks[0].Description = "Prepayment not in" }, ""},
		"a block added": {true, func(s *Sales) {
			s.DeliveryBlocks = append(s.DeliveryBlocks, DeliveryBlock{Code: "EXPORT", Description: "Export papers missing"})
		}, ""},
		"a block removed":    {true, func(s *Sales) { s.DeliveryBlocks = s.DeliveryBlocks[:1] }, "sales.delivery_blocks[WAIT]"},
		"the blocks removed": {true, func(s *Sales) { s.DeliveryBlocks = nil }, "sales.delivery_blocks[PREPAY]"},
	} {
		t.Run(name, func(t *testing.T) {
			var base *Config
			if c.base {
				base = withRejectionReasons(t)
			}
			proposed := withRejectionReasons(t)
			c.change(&proposed.Sales)
			fs := SalesTransitions(base, proposed)
			if c.path == "" && len(fs) != 0 {
				t.Errorf("got %v, want none", fs)
			}
			if c.path != "" && !slices.ContainsFunc(fs, func(f Finding) bool { return f.Severity == SevError && f.Path == c.path }) {
				t.Errorf("got %v, want an error at %s", fs, c.path)
			}
		})
	}
}

// TestRejectionReasonTier: rejection reasons and delivery blocks post
// nothing, so their changes are tier 2, operational, listed by code, and
// a description is cosmetic.
func TestRejectionReasonTier(t *testing.T) {
	described := withRejectionReasons(t)
	described.Sales.RejectionReasons[0].Description = "Too dear"
	added := withRejectionReasons(t)
	added.Sales.RejectionReasons = append(added.Sales.RejectionReasons, RejectionReason{Code: "DUP", Description: "Ordered twice"})
	blockDescribed := withRejectionReasons(t)
	blockDescribed.Sales.DeliveryBlocks[1].Description = "Customer asks to wait"
	blockAdded := withRejectionReasons(t)
	blockAdded.Sales.DeliveryBlocks = append(blockAdded.Sales.DeliveryBlocks, DeliveryBlock{Code: "EXPORT", Description: "Export papers missing"})
	for _, tc := range []struct {
		name      string
		old, new  *Config
		tier      Tier
		wantPaths string
	}{
		{"set", fixture(t), withRejectionReasons(t), TierOperational,
			"sales.delivery_blocks[PREPAY] sales.delivery_blocks[WAIT] sales.rejection_reasons[LATE] sales.rejection_reasons[PRICE]"},
		{"a block added", withRejectionReasons(t), blockAdded, TierOperational, "sales.delivery_blocks[EXPORT]"},
		{"a block's description", withRejectionReasons(t), blockDescribed, TierCosmetic, "sales.delivery_blocks[WAIT].description"},
		{"added", withRejectionReasons(t), added, TierOperational, "sales.rejection_reasons[DUP]"},
		{"a description", withRejectionReasons(t), described, TierCosmetic, "sales.rejection_reasons[PRICE].description"},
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
