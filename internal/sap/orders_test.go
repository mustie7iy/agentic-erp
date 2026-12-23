package sap

import "testing"

// TestFilterScopeKeepsTheScopesOrders (V258): a scope keeps the sales
// documents of its company codes' sales organizations and of those TVKO
// does not assign (which the quality gate refuses), with their items,
// business data, schedule lines, pricing elements, delivery items and
// the statuses of both; another company code's are dropped.
func TestFilterScopeKeepsTheScopesOrders(t *testing.T) {
	all := &Extract{
		T001: []T001{{BUKRS: "2000"}, {BUKRS: "1000"}},
		TVKO: []TVKO{{VKORG: "2000", BUKRS: "2000"}, {VKORG: "1000", BUKRS: "1000"}},
		VBAK: []VBAK{{VBELN: "1", VKORG: "2000", KNUMV: "K1"}, {VBELN: "2", VKORG: "1000", KNUMV: "K2"}, {VBELN: "3", VKORG: "9000"}},
		VBAP: []VBAP{{VBELN: "1", POSNR: "10"}, {VBELN: "2", POSNR: "10"}, {VBELN: "3", POSNR: "10"}},
		VBKD: []VBKD{{VBELN: "1", POSNR: HeaderItem}, {VBELN: "2", POSNR: HeaderItem}},
		VBEP: []VBEP{{VBELN: "1", POSNR: "10", ETENR: "1"}, {VBELN: "2", POSNR: "10", ETENR: "1"}},
		KONV: []KONV{{KNUMV: "K1", KPOSN: "10"}, {KNUMV: "K2", KPOSN: "10"}, {KNUMV: "", KPOSN: "10"}},
		LIPS: []LIPS{{VBELN: "D1", POSNR: "10", VGBEL: "1", VGPOS: "10"}, {VBELN: "D2", POSNR: "10", VGBEL: "2", VGPOS: "10"}},
		VBUP: []VBUP{{VBELN: "1", POSNR: "10"}, {VBELN: "2", POSNR: "10"}, {VBELN: "D1", POSNR: "10"}, {VBELN: "D2", POSNR: "10"}},
	}
	c := FilterScope(all, Scope{CompanyCodes: []string{"2000"}, FiscalYear: "2026"}).Counts()
	for table, want := range map[string]int{"VBAK": 2, "VBAP": 2, "VBKD": 1, "VBEP": 1, "KONV": 1, "LIPS": 1, "VBUP": 2} {
		if c[table] != want {
			t.Errorf("count of %s: got %d, want %d", table, c[table], want)
		}
	}
}
