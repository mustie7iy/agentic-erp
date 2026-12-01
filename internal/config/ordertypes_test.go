package config

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// withOrderTypes is the fixture with company 1000's internal order types
// (ADR-0064 As built T60q): FAIR numbered internally from range
// internal_order, CAPX externally within internal_order_capex, both
// ranges in 2026.
func withOrderTypes(t *testing.T) *Config {
	t.Helper()
	c := fixture(t)
	c.Company("1000").InternalOrderTypes = []InternalOrderType{{Code: "FAIR", Name: "Trade fairs", NumberRange: "internal_order"},
		{Code: "CAPX", Name: "Investments", NumberRange: "internal_order_capex", ExternalNumbering: true}}
	c.NumberRanges = append(c.NumberRanges, NumberRange{Company: "1000", DocumentType: "internal_order", FiscalYear: 2026, Prefix: "IO", First: 100000, Last: 999999},
		NumberRange{Company: "1000", DocumentType: "internal_order_capex", FiscalYear: 2026, Prefix: "CX", First: 1, Last: 9999})
	return c
}

// TestInternalOrderTypesValid: types with codes of their own, names and
// ranges of internal orders the company has validate, and so does a
// company without any; each rule refuses the type's own field.
func TestInternalOrderTypesValid(t *testing.T) {
	if fs := Validate(withOrderTypes(t), currency.Seeded()); HasErrors(fs) {
		t.Fatalf("two order types: got %v, want no errors", fs)
	}
	co := withOrderTypes(t).Company("1000")
	if got, ok := co.InternalOrderType("CAPX"); !ok || !got.ExternalNumbering {
		t.Errorf("order type CAPX: got %v %v, want it numbered externally", got, ok)
	}
	if _, ok := co.InternalOrderType("NONE"); ok {
		t.Errorf("order type NONE: got found, want not configured")
	}
	if _, ok := (*Company)(nil).InternalOrderType("FAIR"); ok {
		t.Errorf("order type of a company the document lacks: got found, want none")
	}
	if got := co.InternalOrderTypesNumbered(); len(got) != 1 || got[0].Code != "FAIR" {
		t.Errorf("internally numbered types: got %v, want FAIR", got)
	}
	if got := (*Company)(nil).InternalOrderTypesNumbered(); got != nil {
		t.Errorf("internally numbered types of a company the document lacks: got %v, want none", got)
	}
	if IsOrderRange("internal_orders") || !IsOrderRange("internal_order_capex") {
		t.Errorf("order ranges: internal_orders and internal_order_capex misjudged")
	}
	const types = "companies[1000].internal_order_types"
	many := make([]InternalOrderType, MaxInternalOrderTypes+1)
	for i := range many {
		many[i] = InternalOrderType{Code: fmt.Sprintf("T%d", i), Name: "Type", NumberRange: "internal_order"}
	}
	fair := InternalOrderType{Code: "FAIR", Name: "Trade fairs", NumberRange: "internal_order"}
	cases := []struct {
		name          string
		types         []InternalOrderType
		path, message string
	}{
		{"a code in lower case", []InternalOrderType{{Code: "fair", Name: "Fairs", NumberRange: "internal_order"}}, types + "[0].code", "capital letters"},
		{"a code too long", []InternalOrderType{{Code: strings.Repeat("A", 11), Name: "Fairs", NumberRange: "internal_order"}}, types + "[0].code", "1-10"},
		{"a code twice", []InternalOrderType{fair, fair}, types + "[FAIR]", "duplicate internal order type code"},
		{"no name", []InternalOrderType{{Code: "FAIR", Name: " ", NumberRange: "internal_order"}}, types + "[FAIR].name", "is required"},
		{"a name too long", []InternalOrderType{{Code: "FAIR", Name: strings.Repeat("n", 61), NumberRange: "internal_order"}}, types + "[FAIR].name",
			"at most 60"},
		{"a name of sixty-one letters", []InternalOrderType{{Code: "FAIR", Name: strings.Repeat("é", 61), NumberRange: "internal_order"}},
			types + "[FAIR].name", "at most 60"},
		{"another document's range", []InternalOrderType{{Code: "FAIR", Name: "Fairs", NumberRange: "sales_order"}}, types + "[FAIR].number_range",
			"a document type of internal orders alone"},
		{"no range", []InternalOrderType{{Code: "FAIR", Name: "Fairs"}}, types + "[FAIR].number_range", "a document type of internal orders alone"},
		{"a range the company lacks", []InternalOrderType{{Code: "FAIR", Name: "Fairs", NumberRange: "internal_order_fair"}}, types + "[FAIR].number_range",
			"company 1000 has no internal_order_fair number range"},
		{"a range numbered both ways", []InternalOrderType{fair, {Code: "FAIR2", Name: "Fairs", NumberRange: "internal_order", ExternalNumbering: true}},
			types + "[FAIR2].external_numbering", "another type numbers range internal_order the other way"},
		{"too many", many, types, "at most 100 internal order types"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := withOrderTypes(t)
			c.Company("1000").InternalOrderTypes = tc.types
			wantFinding(t, Validate(c, currency.Seeded()), tc.path, tc.message)
		})
	}
	t.Run("a range whose codes do not fit an order's", func(t *testing.T) {
		c := withOrderTypes(t)
		c.NumberRanges = append(c.NumberRanges, NumberRange{Company: "1000", DocumentType: "internal_order", FiscalYear: 2027, Prefix: "ORDER-", First: 1,
			Last: 9999999})
		wantFinding(t, Validate(c, currency.Seeded()), "number_ranges[1000/internal_order/2027].last", "at most 12 characters")
	})
	t.Run("a name of sixty letters", func(t *testing.T) {
		c := withOrderTypes(t)
		c.Company("1000").InternalOrderTypes[0].Name = strings.Repeat("é", 60)
		if fs := Validate(c, currency.Seeded()); HasErrors(fs) {
			t.Errorf("a name of sixty two-byte letters: got %v, want no errors", fs)
		}
	})
	t.Run("another company's range", func(t *testing.T) {
		c := withOrderTypes(t)
		c.Company("2000").InternalOrderTypes = []InternalOrderType{fair}
		wantFinding(t, Validate(c, currency.Seeded()), "companies[2000].internal_order_types[FAIR].number_range", "company 2000 has no internal_order")
	})
}

// wantFinding fails the test unless the findings hold an error at the
// path saying the message.
func wantFinding(t *testing.T, fs []Finding, path, message string) {
	t.Helper()
	if !slices.ContainsFunc(fs, func(f Finding) bool {
		return f.Severity == SevError && f.Path == path && strings.Contains(f.Message, message)
	}) {
		t.Errorf("findings: got %v, want an error at %s saying %q", fs, path, message)
	}
}

// TestInternalOrderTypesTier: a type's name is cosmetic; a type added, its
// range and its numbering are operational, since they decide how a new
// order is numbered and post nothing (ADR-0064 As built T60q). Each
// change is named by the type's code.
func TestInternalOrderTypesTier(t *testing.T) {
	renamed := withOrderTypes(t)
	renamed.Company("1000").InternalOrderTypes[0].Name = "Fairs and shows"
	external := withOrderTypes(t)
	external.Company("1000").InternalOrderTypes[0].ExternalNumbering = true
	added := withOrderTypes(t)
	added.Company("1000").InternalOrderTypes = append(added.Company("1000").InternalOrderTypes,
		InternalOrderType{Code: "MAINT", Name: "Maintenance", NumberRange: "internal_order"})
	cases := []struct {
		name string
		next *Config
		path string
		tier Tier
	}{
		{"a name", renamed, "companies[1000].internal_order_types[FAIR].name", TierCosmetic},
		{"the numbering", external, "companies[1000].internal_order_types[FAIR].external_numbering", TierOperational},
		{"a type added", added, "companies[1000].internal_order_types[MAINT]", TierOperational},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changes, _ := Diff(withOrderTypes(t), tc.next)
			if len(changes) != 1 {
				t.Fatalf("changes: got %v, want one", changes)
			}
			if changes[0].Path != tc.path {
				t.Errorf("path: got %s, want %s", changes[0].Path, tc.path)
			}
			if changes[0].Tier != tc.tier {
				t.Errorf("tier: got %v, want %v", changes[0].Tier, tc.tier)
			}
		})
	}
}
