package config

import (
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// TestDuplicateCheckValid: the similarity threshold is absent (the check
// off) or a whole percent from 30 to 100 (ADR-0082 As built S1b2).
func TestDuplicateCheckValid(t *testing.T) {
	for name, tc := range map[string]struct {
		threshold int
		on, valid bool
	}{
		"absent":         {0, false, true},
		"the lowest":     {MinSimilarityThreshold, true, true},
		"the highest":    {MaxSimilarityThreshold, true, true},
		"below":          {MinSimilarityThreshold - 1, true, false},
		"above":          {MaxSimilarityThreshold + 1, true, false},
		"below zero too": {-5, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			c := fixture(t)
			c.Materials.DuplicateCheck.SimilarityThreshold = tc.threshold
			if got := c.Materials.DuplicateCheck.On(); got != tc.on {
				t.Errorf("on: got %v, want %v", got, tc.on)
			}
			fs := Validate(c, currency.Seeded())
			refused := slices.ContainsFunc(fs, func(f Finding) bool {
				return f.Severity == SevError && f.Path == "materials.duplicate_check.similarity_threshold"
			})
			if refused == tc.valid {
				t.Errorf("findings: got %v, want the threshold refused %v", fs, !tc.valid)
			}
		})
	}
}

// TestDuplicateCheckTier: setting the threshold posts nothing, so it is
// tier 2, operational, as the material lists beside it.
func TestDuplicateCheckTier(t *testing.T) {
	on := fixture(t)
	on.Materials.DuplicateCheck.SimilarityThreshold = 80
	diffs, _ := Diff(fixture(t), on) // Diff never fails
	if len(diffs) != 1 || diffs[0].Path != "materials.duplicate_check.similarity_threshold" || diffs[0].Tier != TierOperational {
		t.Errorf("changes: got %v, want the threshold at tier 2", diffs)
	}
}
