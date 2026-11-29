package config

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// TestSectionsApart (batch 100S integration): the materials section
// (S1a4), the inventory section (S1c2, with S1c3's transfer types) and a
// company's availability (S2j3, batch 102S integration) are changed
// apart. A change of one on a document that holds the others is that
// section's paths only, tier 2, passes the sections' transitions, and the
// document stored as JSON and parsed again keeps the sections it did not
// name, as the walkthrough's steps 122, 125 and 150 change them in turn.
func TestSectionsApart(t *testing.T) {
	both := func(t *testing.T) *Config {
		t.Helper()
		c := withMaterialLists(t)
		c.Inventory = withMovementReasons(t).Inventory
		return c
	}
	later := func(c *Config) *Config {
		c.Company("2000").Availability.LaterConfirmation = true
		return c
	}
	for _, tc := range []struct {
		name     string
		old, new *Config
		prefix   string
	}{
		{"reasons after the lists", withMaterialLists(t), both(t), "inventory."},
		{"a group after the reasons", both(t), func() *Config {
			c := both(t)
			c.Materials.MaterialGroups = append(c.Materials.MaterialGroups, MaterialGroup{Code: "NUTS", Name: "Nuts"})
			return c
		}(), "materials."},
		{"later confirmation after both", both(t), later(both(t)), "companies["},
		{"a transfer type's reasons after later confirmation", later(both(t)), func() *Config {
			c := later(both(t))
			c.Inventory.MovementTypes = append(c.Inventory.MovementTypes, MovementTypeReasons{MovementType: "322", ReasonRequired: true,
				Reasons: []MovementReason{{Code: "QI01", Description: "Sample failed"}}})
			return c
		}(), "inventory."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if fs := Validate(tc.new, currency.Seeded()); HasErrors(fs) {
				t.Fatalf("the proposed document: got %v, want no errors", fs)
			}
			if fs := append(MaterialsTransitions(tc.old, tc.new), MovementReasonTransitions(tc.old, tc.new)...); len(fs) != 0 {
				t.Errorf("transitions: got %v, want none", fs)
			}
			diffs, _ := Diff(tc.old, tc.new) // Diff never fails
			if len(diffs) == 0 {
				t.Fatal("changes: got none, want the section's")
			}
			for _, d := range diffs {
				if !strings.HasPrefix(d.Path, tc.prefix) || d.Tier != TierOperational {
					t.Errorf("change %s: got tier %v, want a path under %s at tier %v", d.Path, d.Tier, tc.prefix, TierOperational)
				}
			}
			b, err := json.Marshal(tc.new)
			if err != nil {
				t.Fatal(err)
			}
			stored, err := Parse(b)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(stored.Materials.MaterialGroups, tc.new.Materials.MaterialGroups) ||
				!slices.Equal(stored.Materials.MaterialTypes, tc.new.Materials.MaterialTypes) {
				t.Errorf("materials stored: got %v, want %v", stored.Materials, tc.new.Materials)
			}
			if got, want := len(stored.Inventory.MovementTypes), len(tc.new.Inventory.MovementTypes); got != want {
				t.Errorf("movement types stored: got %d, want %d", got, want)
			}
			if got, want := stored.Company("2000").ConfirmsLater(), tc.new.Company("2000").ConfirmsLater(); got != want {
				t.Errorf("later confirmation stored: got %v, want %v", got, want)
			}
		})
	}
}
