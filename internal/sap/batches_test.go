package sap

import "testing"

// TestFilterScopeKeepsTheScopesBatches (S2f5): a scope keeps the batches
// of its materials (MCH1) and, of the batches at plant level (MCHA) and
// the batch stock (MCHB), its plants' only.
func TestFilterScopeKeepsTheScopesBatches(t *testing.T) {
	all := &Extract{T001W: []T001W{{WERKS: "1100", NAME1: "Chicago plant", BUKRS: "1000"}, {WERKS: "3100", NAME1: "Mississauga", BUKRS: "3000"}},
		MARC: []MARC{{MATNR: "M1", WERKS: "1100"}}, MARA: []MARA{{MATNR: "M1"}, {MATNR: "M2"}},
		MCH1: []MCH1{{MATNR: "M1", CHARG: "B1"}, {MATNR: "M2", CHARG: "B1"}},
		MCHA: []MCHA{{MATNR: "M1", WERKS: "1100", CHARG: "B1"}, {MATNR: "M1", WERKS: "3100", CHARG: "B1"}},
		MCHB: []MCHB{{MATNR: "M1", WERKS: "1100", LGORT: "0001", CHARG: "B1"}, {MATNR: "M1", WERKS: "3100", LGORT: "0001", CHARG: "B1"},
			{MATNR: "M2", WERKS: "1100", LGORT: "0001", CHARG: "B1"}}}
	got := FilterScope(all, Scope{CompanyCodes: []string{"1000"}, FiscalYear: "2026"})
	cases := []struct {
		name string
		got  int
	}{{"MCH1", len(got.MCH1)}, {"MCHA", len(got.MCHA)}, {"MCHB", len(got.MCHB)}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.got != 1 {
				t.Errorf("%s rows kept: got %d, want 1 (material M1's at plant 1100)", c.name, c.got)
			}
		})
	}
	if got.MCHB[0].WERKS != "1100" || got.MCHA[0].WERKS != "1100" {
		t.Errorf("batch rows kept: got %+v and %+v, want plant 1100's", got.MCHA, got.MCHB)
	}
}
