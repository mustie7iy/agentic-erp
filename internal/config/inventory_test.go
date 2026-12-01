package config

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// withMovementReasons is the fixture with movement reasons (S1c2): a scrapping
// requires one of 0001 and 0002, a transfer may name MOVE.
func withMovementReasons(t *testing.T) *Config {
	t.Helper()
	c := fixture(t)
	c.Inventory = Inventory{MovementTypes: []MovementTypeReasons{
		{MovementType: "551", ReasonRequired: true, Reasons: []MovementReason{{Code: "0001", Description: "Damaged"}, {Code: "0002", Description: "Expired"}}},
		{MovementType: "311", Reasons: []MovementReason{{Code: "MOVE", Description: "Store reorganised"}}},
	}}
	return c
}

// TestMovementReasonsValid: reasons of movement types a person posts or a
// count's differences post (S2d3), each type once and each code once in
// it, with a description, validate, as does a document without the
// section; each rule refuses the setting's own path (S1c2).
func TestMovementReasonsValid(t *testing.T) {
	if fs := Validate(withMovementReasons(t), currency.Seeded()); HasErrors(fs) {
		t.Fatalf("two types' reasons: got %v, want no errors", fs)
	}
	many := make([]MovementReason, MaxMovementReasons+1)
	for i := range many {
		many[i] = MovementReason{Code: fmt.Sprintf("R%03d", i), Description: "Reason"}
	}
	cases := []struct {
		name          string
		change        func(*Inventory)
		path, message string
	}{
		{"a type with reasons it does not require", func(i *Inventory) { i.MovementTypes[0].ReasonRequired = false }, "", ""},
		{"a count's loss (S2d3)", func(i *Inventory) { i.MovementTypes[1].MovementType = "702" }, "", ""},
		{"a count's gain (S2d3)", func(i *Inventory) { i.MovementTypes[1].MovementType = "701" }, "", ""},
		{"a reversal type (S1c5)", func(i *Inventory) { i.MovementTypes[1].MovementType = "312" }, "", ""},
		{"a delivery's reversal", func(i *Inventory) { i.MovementTypes[1].MovementType = "602" }, "inventory.movement_types[1].movement_type", "a person posts"},
		{"a goods receipt", func(i *Inventory) { i.MovementTypes[0].MovementType = "101" }, "inventory.movement_types[0].movement_type", "a person posts"},
		{"a type twice", func(i *Inventory) { i.MovementTypes[1].MovementType = "551" }, "inventory.movement_types[551]", "duplicate movement type"},
		{"required without reasons", func(i *Inventory) { i.MovementTypes[0].Reasons = nil }, "inventory.movement_types[551].reason_required", "at least one"},
		{"too many reasons", func(i *Inventory) { i.MovementTypes[1].Reasons = many }, "inventory.movement_types[311].reasons", "at most 100 reasons"},
		{"a code in small letters", func(i *Inventory) { i.MovementTypes[0].Reasons[1].Code = "expired" }, "inventory.movement_types[551].reasons[1].code",
			"1-10 capital letters"},
		{"a code of eleven", func(i *Inventory) { i.MovementTypes[0].Reasons[1].Code = "00000000002" }, "inventory.movement_types[551].reasons[1].code",
			"1-10 capital letters"},
		{"a code twice", func(i *Inventory) { i.MovementTypes[0].Reasons[1].Code = "0001" }, "inventory.movement_types[551].reasons[0001]", "duplicate reason code"},
		{"no description", func(i *Inventory) { i.MovementTypes[0].Reasons[0].Description = "" }, "inventory.movement_types[551].reasons[0001].description",
			"1 to 80 characters"},
		{"a description of 81", func(i *Inventory) { i.MovementTypes[0].Reasons[0].Description = strings.Repeat("d", 81) },
			"inventory.movement_types[551].reasons[0001].description", "1 to 80 characters"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := withMovementReasons(t)
			tc.change(&c.Inventory)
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

// TestMovementReasonReads: a type's reason by code, and whether the type
// requires one; nothing for a type or code not configured.
func TestMovementReasonReads(t *testing.T) {
	inv := withMovementReasons(t).Inventory
	for _, c := range []struct {
		movementType, code, want string
		required                 bool
	}{
		{"551", "0002", "Expired", true},
		{"311", "MOVE", "Store reorganised", false},
		{"551", "MOVE", "", true},
		{"201", "0001", "", false},
	} {
		t.Run(c.movementType+" "+c.code, func(t *testing.T) {
			r, ok := inv.MovementReason(c.movementType, c.code)
			if got := r.Description; got != c.want || ok != (c.want != "") {
				t.Errorf("reason: got %q %v, want %q", got, ok, c.want)
			}
			if got := inv.ReasonRequired(c.movementType); got != c.required {
				t.Errorf("required: got %v, want %v", got, c.required)
			}
		})
	}
}

// TestMovementReasonTransitions: a reason is never removed once
// activated; its description may change, reasons may be added and a type
// may stop or start requiring one (S1c2).
func TestMovementReasonTransitions(t *testing.T) {
	for name, c := range map[string]struct {
		base   bool
		change func(*Inventory)
		path   string // of the expected error; "" when none
	}{
		"first version": {false, func(i *Inventory) { *i = Inventory{} }, ""},
		"unchanged":     {true, func(*Inventory) {}, ""},
		"described":     {true, func(i *Inventory) { i.MovementTypes[0].Reasons[0].Description = "Broken" }, ""},
		"added": {true, func(i *Inventory) {
			i.MovementTypes[1].Reasons = append(i.MovementTypes[1].Reasons, MovementReason{Code: "SPACE", Description: "Space"})
		}, ""},
		"no longer required":  {true, func(i *Inventory) { i.MovementTypes[0].ReasonRequired = false }, ""},
		"removed":             {true, func(i *Inventory) { i.MovementTypes[0].Reasons = i.MovementTypes[0].Reasons[:1] }, "inventory.movement_types[551].reasons[0002]"},
		"the type removed":    {true, func(i *Inventory) { i.MovementTypes = i.MovementTypes[:1] }, "inventory.movement_types[311].reasons[MOVE]"},
		"the section removed": {true, func(i *Inventory) { *i = Inventory{} }, "inventory.movement_types[551].reasons[0001]"},
	} {
		t.Run(name, func(t *testing.T) {
			var base *Config
			if c.base {
				base = withMovementReasons(t)
			}
			proposed := withMovementReasons(t)
			c.change(&proposed.Inventory)
			fs := MovementReasonTransitions(base, proposed)
			if c.path == "" && len(fs) != 0 {
				t.Errorf("got %v, want none", fs)
			}
			if c.path != "" && !slices.ContainsFunc(fs, func(f Finding) bool { return f.Severity == SevError && f.Path == c.path }) {
				t.Errorf("got %v, want an error at %s", fs, c.path)
			}
		})
	}
}

// TestMovementReasonTier: movement reasons post nothing, so their changes
// are tier 2, operational, and a reason's description is cosmetic.
func TestMovementReasonTier(t *testing.T) {
	described := withMovementReasons(t)
	described.Inventory.MovementTypes[0].Reasons[0].Description = "Broken"
	optional := withMovementReasons(t)
	optional.Inventory.MovementTypes[0].ReasonRequired = false
	for _, tc := range []struct {
		name      string
		old, new  *Config
		tier      Tier
		wantPaths string
	}{
		{"set", fixture(t), withMovementReasons(t), TierOperational, "inventory.movement_types[311] inventory.movement_types[551]"},
		{"a description", withMovementReasons(t), described, TierCosmetic, "inventory.movement_types[551].reasons[0001].description"},
		{"no longer required", withMovementReasons(t), optional, TierOperational, "inventory.movement_types[551].reason_required"},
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
