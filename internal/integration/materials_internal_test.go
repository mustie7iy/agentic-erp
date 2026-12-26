package integration

import (
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/uom"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// TestPlantsOfUnknownPlant: a storage location or plant data of a plant
// the extract does not have is refused. A scope's extract has none
// (sap.FilterScope keeps the rows of its plants), so this reads an
// extract as a source might give it unfiltered.
func TestPlantsOfUnknownPlant(t *testing.T) {
	x := &sap.Extract{T001W: []sap.T001W{{WERKS: "P1", NAME1: "One", BUKRS: "2000"}}, T001L: []sap.T001L{{WERKS: "P9", LGORT: "S9", LGOBE: "Nowhere"}},
		MARA: []sap.MARA{{MATNR: "M-1", MTART: "ROH", MATKL: "STEEL", MEINS: "KG"}}, MARC: []sap.MARC{{MATNR: "M-1", WERKS: "P9"}}}
	plants, issues := plantsOf(x)
	_, more := materialsOf(x, target{units: kgOnly()}, plants)
	var got []string
	for _, i := range append(issues, more...) {
		got = append(got, i.Severity+" "+i.Table+" "+i.Key+": "+i.Message)
	}
	for _, want := range []string{"error T001L P9/S9: plant P9 is not in T001W", "error MARC M-1/P9: plant P9 is not in T001W"} {
		if !slices.Contains(got, want) {
			t.Errorf("issues: got %v, want %s", got, want)
		}
	}
}

// TestFactor: a conversion's numerator or denominator is a whole number
// from 1 to 1,000,000, with or without decimals of zero.
func TestFactor(t *testing.T) {
	cases := []struct {
		in   string
		want int32
		ok   bool
	}{{"20", 20, true}, {" 4.000 ", 4, true}, {"1000000", 1_000_000, true}, {"1000001", 0, false}, {"0", 0, false}, {"-2", 0, false},
		{"2.5", 0, false}, {"", 0, false}, {"x", 0, false},
		{"4/2", 0, false}, {"1e3", 0, false}, {"99999999999999999999", 0, false}}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			if got, ok := factor(c.in); got != c.want || ok != c.ok {
				t.Errorf("factor(%q): got %d %t, want %d %t", c.in, got, ok, c.want, c.ok)
			}
		})
	}
}

// TestMaterialTypeAndGroupConfigured: once the configuration lists
// material types and groups, a material whose type or group it does not
// list is held back with the reason, a warning, and one it lists loads;
// without lists every platform type and any group of materials' form
// loads (ADR-0082 As built S1a4).
func TestMaterialTypeAndGroupConfigured(t *testing.T) {
	lists := config.Materials{MaterialTypes: []config.MaterialType{{Code: "raw_material", Name: "Raw materials"}},
		MaterialGroups: []config.MaterialGroup{{Code: "STEEL", Name: "Steel"}}}
	x := &sap.Extract{T001W: []sap.T001W{{WERKS: "P1", NAME1: "One", BUKRS: "2000"}},
		MARA: []sap.MARA{{MATNR: "M-1", MTART: "ROH", MATKL: "STEEL", MEINS: "KG"}, {MATNR: "M-2", MTART: "DIEN", MATKL: "STEEL", MEINS: "KG"},
			{MATNR: "M-3", MTART: "ROH", MATKL: "WOOD", MEINS: "KG"}},
		MAKT: []sap.MAKT{{MATNR: "M-1", SPRAS: "E", MAKTX: "Sheet"}, {MATNR: "M-2", SPRAS: "E", MAKTX: "Cutting"}, {MATNR: "M-3", SPRAS: "E", MAKTX: "Plank"}},
		MARC: []sap.MARC{{MATNR: "M-1", WERKS: "P1"}, {MATNR: "M-2", WERKS: "P1"}, {MATNR: "M-3", WERKS: "P1"}}}
	plants, _ := plantsOf(x)
	for _, c := range []struct {
		name     string
		lists    config.Materials
		loaded   string
		heldBack []string
	}{
		{"configured", lists, "M-1", []string{
			`warning MARA M-2: held back: material type "DIEN" (service) is not one of the configuration's material types`,
			`warning MARA M-3: held back: material group "WOOD" is not one of the configuration's material groups`}},
		{"not configured", config.Materials{}, "M-1 M-2 M-3", nil},
		{"loaded before the lists", lists, "M-1 M-2 M-3", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			tg := target{units: kgOnly(), materials: c.lists}
			if c.name == "loaded before the lists" {
				tg.migrated = map[string]bool{"M-2": true, "M-3": true}
			}
			mats, issues := materialsOf(x, tg, plants)
			var loaded, got []string
			for _, m := range mats {
				loaded = append(loaded, m.number)
			}
			for _, i := range issues {
				got = append(got, i.Severity+" "+i.Table+" "+i.Key+": "+i.Message)
			}
			if strings.Join(loaded, " ") != c.loaded {
				t.Errorf("loaded: got %v, want %s", loaded, c.loaded)
			}
			if !slices.Equal(got, c.heldBack) {
				t.Errorf("issues: got %v, want %v", got, c.heldBack)
			}
		})
	}
}

// TestMaterialUnitsOfTheTenant: a material's base and alternative units
// may be the tenant's own (ADR-0082 As built V336), a unit of none
// included; one the tenant retired holds back a material no earlier run
// loaded, as the materials context refuses a retired unit given anew, and
// not one an earlier run loaded, which keeps its units.
func TestMaterialUnitsOfTheTenant(t *testing.T) {
	units := map[string]uom.Unit{"KG": {Code: "KG", Dimension: "mass"}, "CT12": {Code: "CT12"}, "OLD": {Code: "OLD", Retired: true}}
	x := &sap.Extract{T001W: []sap.T001W{{WERKS: "P1", NAME1: "One", BUKRS: "2000"}},
		MARA: []sap.MARA{{MATNR: "M-1", MTART: "ROH", MATKL: "STEEL", MEINS: "CT12"}, {MATNR: "M-2", MTART: "ROH", MATKL: "STEEL", MEINS: "OLD"},
			{MATNR: "M-3", MTART: "ROH", MATKL: "STEEL", MEINS: "KG"}},
		MARM: []sap.MARM{{MATNR: "M-3", MEINH: "OLD", UMREZ: "12", UMREN: "1"}},
		MAKT: []sap.MAKT{{MATNR: "M-1", SPRAS: "E", MAKTX: "Box"}, {MATNR: "M-2", SPRAS: "E", MAKTX: "Old"}, {MATNR: "M-3", SPRAS: "E", MAKTX: "Sheet"}},
		MARC: []sap.MARC{{MATNR: "M-1", WERKS: "P1"}, {MATNR: "M-2", WERKS: "P1"}, {MATNR: "M-3", WERKS: "P1"}}}
	plants, _ := plantsOf(x)
	for _, c := range []struct {
		name     string
		migrated map[string]bool
		loaded   string
		heldBack []string
	}{
		{"new materials", nil, "M-1", []string{
			`warning MARA M-2: held back: base unit "OLD" is retired by the tenant`,
			`warning MARA M-3: held back: alternative unit "OLD" is retired by the tenant`}},
		{"loaded by an earlier run", map[string]bool{"M-2": true, "M-3": true}, "M-1 M-2 M-3", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			mats, issues := materialsOf(x, target{units: units, migrated: c.migrated}, plants)
			var loaded, got []string
			for _, m := range mats {
				loaded = append(loaded, m.number)
			}
			for _, i := range issues {
				got = append(got, i.Severity+" "+i.Table+" "+i.Key+": "+i.Message)
			}
			if strings.Join(loaded, " ") != c.loaded {
				t.Errorf("loaded: got %v, want %s", loaded, c.loaded)
			}
			if !slices.Equal(got, c.heldBack) {
				t.Errorf("issues: got %v, want %v", got, c.heldBack)
			}
		})
	}
}

// TestPlantStatusOfSAP (V335): MARC's MMSTA and MMSTD as the plant's
// status and its valid-from day: a status the configuration lists, with
// its day or with none (empty or SAP's zeros), and, left out with a
// warning naming the material and plant, one it does not list or one
// whose day is no date.
func TestPlantStatusOfSAP(t *testing.T) {
	mp := &materialPlan{lists: config.Materials{PlantStatuses: []config.PlantStatus{{Code: "PH", Description: "Phased out"}}}}
	for _, c := range []struct {
		name, mmsta, mmstd, status, day, warning string
	}{
		{"none", " ", "20270101", "", "", ""},
		{"with its day", "PH", "20270101", "PH", "2027-01-01", ""},
		{"without a day", "PH", "", "PH", "", ""},
		{"zeros for a day", "PH", sap.NoDate, "PH", "", ""},
		{"not configured", "ZZ", "", "", "", `plant status "ZZ" (MMSTA) is not one of the configuration's`},
		{"no date", "PH", "2027-01-01", "", "", `plant status PH's valid-from day "2027-01-01" (MMSTD) is no date`},
	} {
		t.Run(c.name, func(t *testing.T) {
			mp.issues = nil
			status, day := mp.plantStatus("M-1", sap.MARC{MATNR: "M-1", WERKS: "P1", MMSTA: c.mmsta, MMSTD: c.mmstd})
			if status != c.status {
				t.Errorf("status: got %q, want %q", status, c.status)
			}
			if day != c.day {
				t.Errorf("valid from: got %q, want %q", day, c.day)
			}
			if c.warning == "" {
				if len(mp.issues) > 0 {
					t.Errorf("issues: got %v, want none", mp.issues)
				}
				return
			}
			if len(mp.issues) != 1 {
				t.Fatalf("issues: got %d (%v), want 1", len(mp.issues), mp.issues)
			}
			if got := mp.issues[0].Key; got != "M-1/P1" {
				t.Errorf("issue's key: got %s, want M-1/P1", got)
			}
			if got := mp.issues[0].Message; !strings.Contains(got, c.warning) {
				t.Errorf("issue's message: got %q, want it to hold %q", got, c.warning)
			}
		})
	}
}

// TestPlannedDeliveryOfSAP (V474): MARC's PLIFZ (from memory) as the
// plant's planned delivery time in days: a whole number from 1 to 999 as an extract
// writes one, none for SAP's empty field or its zero, and, left out with
// a warning naming the material and plant, a value that is no whole
// number or is more than 999 days.
func TestPlannedDeliveryOfSAP(t *testing.T) {
	mp := &materialPlan{}
	for _, c := range []struct {
		name, plifz string
		days        int32
		warning     string
	}{
		{"none", "", 0, ""},
		{"blank", "   ", 0, ""},
		{"zero", "0", 0, ""},
		{"zeros", "000", 0, ""},
		{"one day", "1", 1, ""},
		{"padded", " 14 ", 14, ""},
		{"leading zeros", "014", 14, ""},
		{"written with decimals", "14.000", 14, ""},
		{"the longest", "999", 999, ""},
		{"too long", "1000", 0, `planned delivery time "1000" (PLIFZ) is no whole number of days up to 999`},
		{"beyond an int32", "99999999999", 0, `planned delivery time "99999999999" (PLIFZ) is no whole number of days up to 999`},
		{"a fraction", "1.5", 0, `planned delivery time "1.5" (PLIFZ) is no whole number of days up to 999`},
		{"negative", "-3", 0, `planned delivery time "-3" (PLIFZ) is no whole number of days up to 999`},
		{"no number", "two", 0, `planned delivery time "two" (PLIFZ) is no whole number of days up to 999`},
	} {
		t.Run(c.name, func(t *testing.T) {
			mp.issues = nil
			if got := mp.plannedDelivery("M-1", sap.MARC{MATNR: "M-1", WERKS: "P1", PLIFZ: c.plifz}); got != c.days {
				t.Errorf("days: got %d, want %d", got, c.days)
			}
			if c.warning == "" {
				if len(mp.issues) > 0 {
					t.Errorf("issues: got %v, want none", mp.issues)
				}
				return
			}
			if len(mp.issues) != 1 {
				t.Fatalf("issues: got %d (%v), want 1", len(mp.issues), mp.issues)
			}
			if got := mp.issues[0].Severity + " " + mp.issues[0].Table + " " + mp.issues[0].Key; got != SevWarning+" MARC M-1/P1" {
				t.Errorf("issue: got %s, want a warning of MARC M-1/P1", got)
			}
			if got, want := mp.issues[0].Message, c.warning+"; the material is extended to the plant without it"; got != want {
				t.Errorf("issue's message: got %q, want %q", got, want)
			}
		})
	}
}

// TestPlantStatusText (V335; a planned delivery time V474): a plant as a difference shows it, with its
// status and day when it has them.
func TestPlantStatusText(t *testing.T) {
	for _, c := range []struct {
		name string
		p    materialPlantText
		want string
	}{
		{"no status", materialPlantText{code: "P1"}, "plant P1 ()"},
		{"a status without a day", materialPlantText{code: "P1", status: "PH"}, "plant P1 () status PH"},
		{"a status with its day", materialPlantText{code: "P1", status: "PH", validFrom: "2027-01-01"}, "plant P1 () status PH from 2027-01-01"},
		{"a planned delivery time", materialPlantText{code: "P1", locations: []string{"S1"}, delivery: 14}, "plant P1 (S1) planned delivery 14 days"},
		{"a status and a planned delivery time", materialPlantText{code: "P1", status: "PH", delivery: 1}, "plant P1 () status PH planned delivery 1 days"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.p.text(); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
