package sap

import (
	"slices"
	"testing"
)

// TestFilterScopeKeepsTheScopesPrices (V277): a scope keeps the condition
// records of its sales organizations and of those TVKO does not assign,
// with their items and scales, in every access table; not another
// company's.
func TestFilterScopeKeepsTheScopesPrices(t *testing.T) {
	all := &Extract{
		T001: []T001{{BUKRS: "2000"}, {BUKRS: "1000"}},
		TVKO: []TVKO{{VKORG: "2000", BUKRS: "2000"}, {VKORG: "1000", BUKRS: "1000"}},
		A004: []A004{{VKORG: "2000", KNUMH: "1"}, {VKORG: "1000", KNUMH: "2"}},
		A005: []A005{{VKORG: "9000", KUNNR: "C", KNUMH: "3"}, {VKORG: "1000", KNUMH: "4"}},
		A305: []A305{{VKORG: "2000", KUNNR: "C", KFRST: "A", KNUMH: "5"}},
		KONP: []KONP{{KNUMH: "1"}, {KNUMH: "2"}, {KNUMH: "3"}, {KNUMH: "5"}},
		KONM: []KONM{{KNUMH: "1"}, {KNUMH: "2"}},
		KONW: []KONW{{KNUMH: "4"}, {KNUMH: "5"}},
	}
	got := FilterScope(all, Scope{CompanyCodes: []string{"2000"}, FiscalYear: "2026"})
	var keys []string
	for _, k := range ConditionKeys(got) {
		keys = append(keys, k.Table+"/"+k.KNUMH+"/"+k.KUNNR+"/"+k.KFRST)
	}
	if want := []string{"A004/1//", "A005/3/C/", "A305/5/C/A"}; !slices.Equal(keys, want) {
		t.Errorf("records: got %v, want %v", keys, want)
	}
	c := got.Counts()
	for table, want := range map[string]int{"A004": 1, "A005": 1, "A305": 1, "KONP": 3, "KONM": 1, "KONW": 1} {
		if c[table] != want {
			t.Errorf("count of %s: got %d, want %d", table, c[table], want)
		}
	}
}
