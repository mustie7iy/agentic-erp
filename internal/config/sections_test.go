package config

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// TestSectionsApart (batch 100S integration): the materials section
// (S1a4, with S1a5's plant statuses, batch 103S integration, and
// S1b2's duplicate check, batch 104S integration), the
// inventory section (S1c2, with S1c3's transfer types and S2d3's count
// differences), a company's availability (S2j3, batch 102S integration)
// and its under-delivery tolerance (S1e3) are changed apart. A change of
// one on a document that holds the others is that section's paths only,
// tier 2, passes the sections' transitions, and the document stored as
// JSON and parsed again keeps the sections it did not name, as the
// walkthrough's steps 122, 125, 130, 141 and 150 change them in turn.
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
	counted := func(c *Config) *Config {
		c.Inventory.MovementTypes = append(c.Inventory.MovementTypes, MovementTypeReasons{MovementType: "702", ReasonRequired: true,
			Reasons: []MovementReason{{Code: "MISS", Description: "Missing"}}})
		return c
	}
	tolerant := func(c *Config) *Config {
		c.Company("2000").UnderDeliveryPercent = 5
		return c
	}
	statuses := func(c *Config) *Config {
		c.Materials.PlantStatuses = []PlantStatus{{Code: "NP", Description: "Not purchased here", Purchasing: BlockRefuse}}
		return c
	}
	checked := func(c *Config) *Config {
		c.Materials.DuplicateCheck.SimilarityThreshold = 80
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
		{"count reasons after later confirmation", later(both(t)), counted(later(both(t))), "inventory."},
		{"an under-delivery tolerance after the count reasons", counted(later(both(t))), tolerant(counted(later(both(t)))), "companies["},
		{"plant statuses after the tolerance", tolerant(counted(later(both(t)))), statuses(tolerant(counted(later(both(t))))), "materials."},
		{"the duplicate check after the plant statuses", statuses(tolerant(counted(later(both(t))))), checked(statuses(tolerant(counted(later(both(t)))))),
			"materials.duplicate_check."},
		{"a plant status after the duplicate check", checked(statuses(tolerant(counted(later(both(t)))))), func() *Config {
			c := checked(statuses(tolerant(counted(later(both(t))))))
			c.Materials.PlantStatuses = append(c.Materials.PlantStatuses, PlantStatus{Code: "NM", Description: "Not planned here", Planning: BlockRefuse})
			return c
		}(), "materials.plant_statuses"},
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
			if got, want := stored.Company("2000").UnderDeliveryPercent, tc.new.Company("2000").UnderDeliveryPercent; got != want {
				t.Errorf("under-delivery tolerance stored: got %v, want %v", got, want)
			}
			if got, want := len(stored.Materials.PlantStatuses), len(tc.new.Materials.PlantStatuses); got != want {
				t.Errorf("plant statuses stored: got %d, want %d", got, want)
			}
			if got, want := stored.Materials.DuplicateCheck, tc.new.Materials.DuplicateCheck; got != want {
				t.Errorf("duplicate check stored: got %v, want %v", got, want)
			}
		})
	}
}
