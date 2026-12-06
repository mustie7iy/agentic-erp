package sap

import (
	"fmt"
	"slices"
	"testing"
)

// TestFilterScopeKeepsTheScopesCredit (A008): a scope keeps every company
// code's credit control area (CreditAreas, the codes of each, sorted
// once), the areas of its company codes with their currency, and its
// customers' credit data there and in areas no company code names; not
// another area's, nor another customer's.
func TestFilterScopeKeepsTheScopesCredit(t *testing.T) {
	all := &Extract{
		T001: []T001{{BUKRS: "2000", KKBER: "EU"}, {BUKRS: "1000", KKBER: "EU"}, {BUKRS: "3000", KKBER: "CA"}, {BUKRS: "4000"}, {BUKRS: "2000", KKBER: "EU"}},
		KNB1: []KNB1{{KUNNR: "A", BUKRS: "3000"}, {KUNNR: "B", BUKRS: "2000"}},
		KNA1: []KNA1{{KUNNR: "A"}, {KUNNR: "B"}},
		T014: []T014{{KKBER: "EU", WAERS: "EUR"}, {KKBER: "CA", WAERS: "CAD"}},
		KNKK: []KNKK{{KUNNR: "A", KKBER: "CA"}, {KUNNR: "A", KKBER: "EU"}, {KUNNR: "A", KKBER: "XX"}, {KUNNR: "B", KKBER: "CA"}},
	}
	got := FilterScope(all, Scope{CompanyCodes: []string{"3000"}, FiscalYear: "2026"})
	if g, w := fmt.Sprint(got.CreditAreas), "map[CA:[3000] EU:[1000 2000]]"; g != w {
		t.Errorf("credit areas: got %s, want %s", g, w)
	}
	if g, w := fmt.Sprint(got.T014), "[{CA CAD}]"; g != w {
		t.Errorf("T014: got %s, want %s", g, w)
	}
	var knkk []string
	for _, r := range got.KNKK {
		knkk = append(knkk, r.KUNNR+"/"+r.KKBER)
	}
	if !slices.Equal(knkk, []string{"A/CA", "A/XX"}) {
		t.Errorf("KNKK: got %v, want A/CA and A/XX", knkk)
	}
	if c := got.Counts(); c["KNKK"] != 2 || c["T014"] != 1 {
		t.Errorf("counts: got KNKK %d, T014 %d, want 2 and 1", c["KNKK"], c["T014"])
	}
	if none := FilterScope(&Extract{T001: []T001{{BUKRS: "3000"}}}, Scope{CompanyCodes: []string{"3000"}}); none.CreditAreas != nil {
		t.Errorf("credit areas of no area: got %v, want nil", none.CreditAreas)
	}
}
