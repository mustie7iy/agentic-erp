package config

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// withPlantStatuses is the fixture with four plant statuses (ADR-0082
// As built S1a5, V330): one refusing purchasing, one refusing every
// document, one refusing nothing, one refusing goods movements.
func withPlantStatuses(t *testing.T) *Config {
	t.Helper()
	c := fixture(t)
	c.Materials.PlantStatuses = []PlantStatus{
		{Code: "NP", Description: "Not purchased here", Purchasing: BlockRefuse},
		{Code: "BL", Description: "Blocked at the plant", Purchasing: BlockRefuse, Sales: BlockRefuse, Planning: BlockRefuse},
		{Code: "IN", Description: "Being introduced"},
		{Code: "NM", Description: "Not moved here", GoodsMovements: BlockRefuse},
	}
	return c
}

// TestPlantStatusesValid: statuses of a material group's code form, each
// once with a description, refusing a function or leaving it alone,
// validate; each rule refuses the setting's own path, and a warning is
// not yet a value (Later).
func TestPlantStatusesValid(t *testing.T) {
	if fs := Validate(withPlantStatuses(t), currency.Seeded()); HasErrors(fs) {
		t.Fatalf("four statuses: got %v, want no errors", fs)
	}
	many := make([]PlantStatus, MaxPlantStatuses+1)
	for i := range many {
		many[i] = PlantStatus{Code: fmt.Sprintf("S%03d", i), Description: "Status"}
	}
	cases := []struct {
		name          string
		change        func(*Materials)
		path, message string
	}{
		{"every status the bound allows", func(m *Materials) { m.PlantStatuses = many[:MaxPlantStatuses] }, "", ""},
		{"a code in small letters", func(m *Materials) { m.PlantStatuses[0].Code = "np" }, "materials.plant_statuses[0].code", "1-9 capital letters"},
		{"no code", func(m *Materials) { m.PlantStatuses[1].Code = "" }, "materials.plant_statuses[1].code", "1-9 capital letters"},
		{"a code twice", func(m *Materials) { m.PlantStatuses[2].Code = "NP" }, "materials.plant_statuses[NP]", "duplicate plant status code"},
		{"no description", func(m *Materials) { m.PlantStatuses[0].Description = " " }, "materials.plant_statuses[NP].description", "is required"},
		{"a description of 61 characters", func(m *Materials) { m.PlantStatuses[0].Description = strings.Repeat("d", 61) },
			"materials.plant_statuses[NP].description", "at most 60"},
		{"purchasing warned", func(m *Materials) { m.PlantStatuses[0].Purchasing = "warn" }, "materials.plant_statuses[NP].purchasing", "must be refuse or absent"},
		{"sales warned", func(m *Materials) { m.PlantStatuses[1].Sales = "warn" }, "materials.plant_statuses[BL].sales", "must be refuse or absent"},
		{"planning blocked", func(m *Materials) { m.PlantStatuses[2].Planning = "block" }, "materials.plant_statuses[IN].planning", "must be refuse or absent"},
		{"goods movements warned", func(m *Materials) { m.PlantStatuses[3].GoodsMovements = "warn" }, "materials.plant_statuses[NM].goods_movements",
			"must be refuse or absent"},
		{"too many statuses", func(m *Materials) { m.PlantStatuses = many }, "materials.plant_statuses", "at most 100 plant statuses"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := withPlantStatuses(t)
			tc.change(&c.Materials)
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

// TestPlantStatusBlocks: a status refuses the functions it names refuse,
// lists them in the functions' order, and blocks no other function; a
// status is found by code.
func TestPlantStatusBlocks(t *testing.T) {
	m := withPlantStatuses(t).Materials
	cases := []struct {
		code, function string
		want           bool
	}{
		{"NP", FunctionPurchasing, true},
		{"NP", FunctionSales, false},
		{"NP", FunctionPlanning, false},
		{"BL", FunctionSales, true},
		{"BL", FunctionPlanning, true},
		{"BL", FunctionGoodsMovements, false},
		{"NM", FunctionGoodsMovements, true},
		{"NM", FunctionPurchasing, false},
		{"BL", "transport", false},
		{"IN", FunctionPurchasing, false},
	}
	for _, tc := range cases {
		t.Run(tc.code+" "+tc.function, func(t *testing.T) {
			s, ok := m.PlantStatus(tc.code)
			if !ok {
				t.Fatalf("status %s: got none, want it", tc.code)
			}
			if got := s.Blocks(tc.function); got != tc.want {
				t.Errorf("blocks: got %v, want %v", got, tc.want)
			}
		})
	}
	for code, want := range map[string]string{"NP": "purchasing", "BL": "purchasing,sales,planning", "IN": "",
		"NM": "goods_movements"} {
		s, _ := m.PlantStatus(code) // found above
		if got := strings.Join(s.Blocked(), ","); got != want {
			t.Errorf("%s blocked: got %q, want %q", code, got, want)
		}
	}
	if _, ok := m.PlantStatus("XX"); ok {
		t.Error("status XX: got one, want none")
	}
}

// TestPlantStatusesTransitions: a plant status is never removed once
// activated; what it refuses and its description may change, and
// statuses be added.
func TestPlantStatusesTransitions(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Materials)
		path   string // of the expected error; "" when none
	}{
		"unchanged":       {func(*Materials) {}, ""},
		"what it refuses": {func(m *Materials) { m.PlantStatuses[0].Sales, m.PlantStatuses[1].Planning = BlockRefuse, "" }, ""},
		"described anew":  {func(m *Materials) { m.PlantStatuses[2].Description = "Phase-in" }, ""},
		"added": {func(m *Materials) {
			m.PlantStatuses = append(m.PlantStatuses, PlantStatus{Code: "OUT", Description: "Phase-out"})
		}, ""},
		"a status removed":       {func(m *Materials) { m.PlantStatuses = m.PlantStatuses[:3] }, "materials.plant_statuses[NM]"},
		"the statuses emptied":   {func(m *Materials) { m.PlantStatuses = nil }, "materials.plant_statuses[NP]"},
		"the material lists set": {func(m *Materials) { m.MaterialGroups = []MaterialGroup{{Code: "W", Name: "Wire"}} }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			proposed := withPlantStatuses(t)
			c.change(&proposed.Materials)
			fs := MaterialsTransitions(withPlantStatuses(t), proposed)
			if c.path == "" && len(fs) != 0 {
				t.Errorf("got %v, want none", fs)
			}
			if c.path != "" && !slices.ContainsFunc(fs, func(f Finding) bool { return f.Severity == SevError && f.Path == c.path }) {
				t.Errorf("got %v, want an error at %s", fs, c.path)
			}
		})
	}
}

// TestPlantStatusesTier: what a status refuses is tier 2, operational, as
// the material lists are; its description is cosmetic; a status is
// compared by its code.
func TestPlantStatusesTier(t *testing.T) {
	described := withPlantStatuses(t)
	described.Materials.PlantStatuses[0].Description = "Bought elsewhere"
	refused := withPlantStatuses(t)
	refused.Materials.PlantStatuses[2].Sales = BlockRefuse
	moved := withPlantStatuses(t)
	moved.Materials.PlantStatuses[3].GoodsMovements = ""
	cases := []struct {
		name      string
		old, new  *Config
		tier      Tier
		wantPaths string
	}{
		{"set", fixture(t), withPlantStatuses(t), TierOperational, "materials.plant_statuses[BL] materials.plant_statuses[IN] materials.plant_statuses[NM] " +
			"materials.plant_statuses[NP]"},
		{"a description", withPlantStatuses(t), described, TierCosmetic, "materials.plant_statuses[NP].description"},
		{"what it refuses", withPlantStatuses(t), refused, TierOperational, "materials.plant_statuses[IN].sales"},
		{"goods movements let through", withPlantStatuses(t), moved, TierOperational, "materials.plant_statuses[NM].goods_movements"},
	}
	for _, tc := range cases {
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
