package sap

import "testing"

// TestFilterScopeKeepsTheScopesSerialNumbers (S2g4): a scope keeps the
// equipment of its materials (EQUI) and, of their stock segments (EQBS),
// those at its plants.
func TestFilterScopeKeepsTheScopesSerialNumbers(t *testing.T) {
	all := &Extract{T001W: []T001W{{WERKS: "1100", NAME1: "Chicago plant", BUKRS: "1000"}, {WERKS: "3100", NAME1: "Mississauga", BUKRS: "3000"}},
		MARC: []MARC{{MATNR: "M1", WERKS: "1100"}}, MARA: []MARA{{MATNR: "M1"}, {MATNR: "M2"}},
		EQUI: []EQUI{{EQUNR: "E1", MATNR: "M1", SERNR: "S1"}, {EQUNR: "E2", MATNR: "M1", SERNR: "S2"}, {EQUNR: "E3", MATNR: "M2", SERNR: "S1"}},
		EQBS: []EQBS{{EQUNR: "E1", B_WERK: "1100", B_LAGER: "0001"}, {EQUNR: "E2", B_WERK: "3100", B_LAGER: "0001"}, {EQUNR: "E3", B_WERK: "1100"}}}
	got := FilterScope(all, Scope{CompanyCodes: []string{"1000"}, FiscalYear: "2026"})
	if len(got.EQUI) != 2 {
		t.Errorf("EQUI rows kept: got %d, want material M1's two", len(got.EQUI))
	}
	if len(got.EQBS) != 1 || got.EQBS[0].EQUNR != "E1" {
		t.Errorf("EQBS rows kept: got %+v, want E1's at plant 1100", got.EQBS)
	}
}
