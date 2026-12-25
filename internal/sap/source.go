package sap

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// LeadingLedger is SAP's standard leading ledger (ACDOCA RLDNR "0L"), as the
// SAP specialist gave it (PO 2026-11-09, high confidence), to be confirmed
// on the pilot system in FINSC_LEDGER, whose "Leading ledger" flag marks
// it. The other ledgers (local GAAP such as 2L or L1, extension ledgers
// such as E1, which hold delta lines only) are never added to it.
const LeadingLedger = "0L"

// Scope selects what to migrate. Migrating one company code and fiscal year
// at a time is what makes cutover incremental and reversible. Ledger is the
// leading ledger whose journal lines are migrated, LeadingLedger when
// empty: a system whose FINSC_LEDGER flags another sets it.
type Scope struct {
	CompanyCodes []string `json:"companyCodes"`
	FiscalYear   string   `json:"fiscalYear"`
	Ledger       string   `json:"ledger,omitempty"`
}

// Source delivers SAP data for a scope: a file extract, the mock, or live
// OData APIs. Migration code depends only on this interface.
type Source interface {
	Name() string
	Extract(ctx context.Context, scope Scope) (*Extract, error)
}

// FileSource reads a JSON extract from disk.
type FileSource struct{ Path string }

func (f FileSource) Name() string { return "file:" + f.Path }

func (f FileSource) Extract(_ context.Context, scope Scope) (*Extract, error) {
	data, err := os.ReadFile(f.Path)
	if err != nil {
		return nil, fmt.Errorf("sap: read extract %s: %w", f.Path, err)
	}
	var all Extract
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf("sap: parse extract %s: %w", f.Path, err)
	}
	return FilterScope(&all, scope), nil
}

// WriteExtract saves an extract as JSON.
func WriteExtract(path string, e *Extract) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("sap: create directory of extract %s: %w", path, err)
	}
	data, _ := json.MarshalIndent(e, "", "  ") // plain data: cannot fail
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("sap: write extract %s: %w", path, err)
	}
	return nil
}

// FilterScope keeps only rows belonging to the scope's company codes and
// fiscal year, and of ACDOCA only the scope's leading ledger's lines. It
// counts the scope's lines of each other ledger in OtherLedgers, which the
// export should have left out (the SAP specialist: WHERE RLDNR = '0L'), so
// that the migration's quality gate refuses them as a safety net rather
// than the run proceeding as if the extract were whole (review:T56h4),
// moves the leading ledger's noted items (BSTAT S) from ACDOCA to Noted
// (review:batch63), reads the journal at the fiscal year's end and sets
// apart the earlier years' documents its clearings clear (filterLedger),
// keeps every company code's company ID
// (CompanyCodes), the scope's or not, the material master of the
// scope's plants (filterMaterials) with its batches (filterBatches) and
// serial numbers (filterSerials), and the customer master of the scope's
// company codes (filterCustomers) with their credit data (filterCredit)
// and the condition records (filterPrices) and sales documents
// (filterOrders) of their sales organizations.
func FilterScope(all *Extract, scope Scope) *Extract {
	inCC := func(cc string) bool { return slices.Contains(scope.CompanyCodes, cc) }
	out := &Extract{}
	out.T001 = keep(all.T001, func(r T001) bool { return inCC(r.BUKRS) })
	out.CompanyCodes, out.NoTradingPartners = companyCodes(all.T001), all.NoTradingPartners
	out.SKB1 = keep(all.SKB1, func(r SKB1) bool { return inCC(r.BUKRS) })
	out.LFB1 = keep(all.LFB1, func(r LFB1) bool { return inCC(r.BUKRS) })
	vendors := map[string]bool{}
	for _, r := range out.LFB1 {
		vendors[r.LIFNR] = true
	}
	out.LFA1 = keep(all.LFA1, func(r LFA1) bool { return vendors[r.LIFNR] })
	out.LFBK = keep(all.LFBK, func(r LFBK) bool { return vendors[r.LIFNR] })
	addresses := filterCustomers(all, out, inCC)
	filterCredit(all, out, inCC)
	filterPrices(all, out, inCC)
	filterOrders(all, out, inCC)
	for _, r := range out.LFA1 {
		addresses[r.ADRNR] = addresses[r.ADRNR] || r.ADRNR != ""
	}
	out.ADRC = keep(all.ADRC, func(r ADRC) bool { return addresses[r.ADDRNUMBER] })
	out.VendorsWithoutPartner = keep(all.VendorsWithoutPartner, func(lifnr string) bool { return vendors[lifnr] })
	out.EKKO = keep(all.EKKO, func(r EKKO) bool { return inCC(r.BUKRS) })
	pos := map[string]bool{}
	for _, r := range out.EKKO {
		pos[r.EBELN] = true
	}
	out.EKPO = keep(all.EKPO, func(r EKPO) bool { return pos[r.EBELN] })
	out.MSEG = keep(all.MSEG, func(r MSEG) bool { return pos[r.EBELN] })
	out.RBKP = keep(all.RBKP, func(r RBKP) bool { return inCC(r.BUKRS) && r.GJAHR == scope.FiscalYear })
	invs := map[string]bool{}
	for _, r := range out.RBKP {
		invs[r.BELNR+"/"+r.GJAHR] = true
	}
	out.RSEG = keep(all.RSEG, func(r RSEG) bool { return invs[r.BELNR+"/"+r.GJAHR] })
	filterLedger(all, out, scope, inCC)
	out.TKA02 = keep(all.TKA02, func(r TKA02) bool { return inCC(r.BUKRS) })
	filterCenters(all, out, inCC)
	filterMaterials(all, out, inCC)
	filterBatches(all, out)
	filterSerials(all, out)
	filterCustomizing(all, out, inCC)
	return out
}

// companyCodes are the company codes assigned to each company ID
// (T001-RCOMP), by CompanyID: nil when no company code names one.
func companyCodes(companies []T001) map[string][]string {
	var out map[string][]string
	for _, c := range companies {
		id := CompanyID(c.RCOMP)
		if id == "" {
			continue
		}
		if out == nil {
			out = map[string][]string{}
		}
		if !slices.Contains(out[id], c.BUKRS) {
			out[id] = append(out[id], c.BUKRS)
			slices.Sort(out[id])
		}
	}
	return out
}

// filterCustomizing keeps the company-specific customizing of the scope's
// company codes and the client-wide tables (payment terms, payment
// methods per country, currencies' decimals, roles) unchanged.
func filterCustomizing(all, out *Extract, inCC func(string) bool) {
	out.T052 = all.T052
	out.T007A = keep(all.T007A, func(r T007A) bool { return inCC(r.BUKRS) })
	out.T030 = keep(all.T030, func(r T030) bool { return inCC(r.BUKRS) })
	out.T169G = keep(all.T169G, func(r T169G) bool { return inCC(r.BUKRS) })
	out.T012K = keep(all.T012K, func(r T012K) bool { return inCC(r.BUKRS) })
	out.T074 = keep(all.T074, func(r T074) bool { return inCC(r.BUKRS) })
	out.T042Z = all.T042Z // per country, client-wide
	out.TCURX = all.TCURX // client-wide
	out.T042E = keep(all.T042E, func(r T042E) bool { return inCC(r.ZBUKR) })
	out.T042A = keep(all.T042A, func(r T042A) bool { return inCC(r.ZBUKR) })
	out.T042I = keep(all.T042I, func(r T042I) bool { return inCC(r.ZBUKR) })
	out.TKA3A = keep(all.TKA3A, func(r TKA3A) bool { return inCC(r.BUKRS) })
	out.TKA3C = keep(all.TKA3C, func(r TKA3C) bool { return inCC(r.BUKRS) })
	out.TKA3P = keep(all.TKA3P, func(r TKA3P) bool { return inCC(r.BUKRS) })
	out.AGR_DEFINE, out.AGR_TCODES, out.AGR_USERS = all.AGR_DEFINE, all.AGR_TCODES, all.AGR_USERS
}

// filterLedger keeps the scope's journal lines of its leading ledger, as
// they stood at the fiscal year's end (atYearEnd), counts those of the
// others and sets its noted items aside (Extract.Noted): a noted item is
// no journal line, so nothing that reads ACDOCA posts, sums or counts one.
// It also sets apart the earlier years' documents the scope's clearings
// clear (Extract.ClearedEarlier).
func filterLedger(all, out *Extract, scope Scope, inCC func(string) bool) {
	out.Ledger = cmp.Or(scope.Ledger, LeadingLedger)
	out.ClearedEarlier = clearedEarlier(all.ACDOCA, out.Ledger, scope.FiscalYear, inCC)
	for _, r := range all.ACDOCA {
		r = atYearEnd(r, scope.FiscalYear)
		switch {
		case !inCC(r.RBUKRS) || r.GJAHR != scope.FiscalYear:
		case r.RLDNR != out.Ledger:
			if out.OtherLedgers == nil {
				out.OtherLedgers = map[string]int{}
			}
			out.OtherLedgers[r.RLDNR]++
		case r.BSTAT == StatusNoted:
			out.Noted = append(out.Noted, r)
		default:
			out.ACDOCA = append(out.ACDOCA, r)
		}
	}
}

// IsYear reports whether s is a fiscal year as SAP writes one (GJAHR,
// AUGGJ): four digits, other than the initial 0000 of an open item's
// AUGGJ.
func IsYear(s string) bool {
	return len(s) == 4 && s != "0000" && strings.Trim(s, "0123456789") == ""
}

// IsInitialYear reports whether s is the clearing year (AUGGJ) of an open
// item: blank, or SAP's initial 0000.
func IsInitialYear(s string) bool { return s == "" || s == "0000" }

// atYearEnd is a journal line as it stood at the end of fiscal year
// year: one SAP cleared by a clearing document of a later fiscal year
// (AUGGJ) was open then, so its clearing (AUGBL, AUGDT, AUGGJ) is left
// out, as SAP's key-date reading of open items by the clearing date has
// it (the product owner 2026-10-31; po:2026-11-09, A3 [H]): the year's
// run holds it open, and the later year's run clears it
// (ClearedEarlier). A line without AUGGJ, or with one that is no year,
// reads as AUGBL says, as before; the migration's quality gate refuses
// the latter.
func atYearEnd(r ACDOCA, year string) ACDOCA {
	if r.AUGBL != "" && IsYear(r.AUGGJ) && r.AUGGJ > year {
		r.AUGBL, r.AUGDT, r.AUGGJ = "", "", ""
	}
	return r
}

// clearedEarlier are the documents of fiscal years before year of the
// scope's company codes with a line SAP cleared in year (AUGGJ): every
// line of each in the ledger, noted items aside, in extract order.
func clearedEarlier(lines []ACDOCA, ledger, year string, inCC func(string) bool) []ACDOCA {
	earlier := func(r ACDOCA) bool {
		return inCC(r.RBUKRS) && IsYear(r.GJAHR) && r.GJAHR < year && r.RLDNR == ledger && r.BSTAT != StatusNoted
	}
	docs := map[string]bool{}
	for _, r := range lines {
		if earlier(r) && r.AUGBL != "" && r.AUGGJ == year {
			docs[r.RBUKRS+"/"+r.GJAHR+"/"+r.BELNR] = true
		}
	}
	return keep(lines, func(r ACDOCA) bool { return earlier(r) && docs[r.RBUKRS+"/"+r.GJAHR+"/"+r.BELNR] })
}

// filterCenters keeps the controlling master data of the scope's company
// codes: their cost centers (CSKS) with every slice of each, also one in
// another company code, which the quality gate refuses rather than load a
// truncated center, the profit centers assigned to them
// (CEPC_BUKRS) with every company assignment of those, so a run sees
// what a profit center shares with other companies, the segments those
// profit centers name, and the texts of all of them.
func filterCenters(all, out *Extract, inCC func(string) bool) {
	costCenters := map[string]bool{}
	for _, r := range all.CSKS {
		if inCC(r.BUKRS) {
			costCenters[r.KOKRS+"/"+r.KOSTL] = true
		}
	}
	out.CSKS = keep(all.CSKS, func(r CSKS) bool { return costCenters[r.KOKRS+"/"+r.KOSTL] })
	out.CSKT = keep(all.CSKT, func(r CSKT) bool { return costCenters[r.KOKRS+"/"+r.KOSTL] })
	profitCenters := map[string]bool{}
	for _, r := range all.CEPC_BUKRS {
		if inCC(r.BUKRS) {
			profitCenters[r.KOKRS+"/"+r.PRCTR] = true
		}
	}
	out.CEPC_BUKRS = keep(all.CEPC_BUKRS, func(r CEPCBukrs) bool { return profitCenters[r.KOKRS+"/"+r.PRCTR] })
	out.CEPC = keep(all.CEPC, func(r CEPC) bool { return profitCenters[r.KOKRS+"/"+r.PRCTR] })
	out.CEPCT = keep(all.CEPCT, func(r CEPCT) bool { return profitCenters[r.KOKRS+"/"+r.PRCTR] })
	segments := map[string]bool{}
	for _, r := range out.CEPC {
		segments[r.SEGMENT] = true
	}
	out.FAGL_SEGM = keep(all.FAGL_SEGM, func(r FAGLSegm) bool { return segments[r.SEGMENT] })
	out.FAGL_SEGMT = keep(all.FAGL_SEGMT, func(r FAGLSegmt) bool { return segments[r.SEGMENT] })
	filterAreas(all, out)
}

// filterAreas keeps what belongs to the controlling areas of the centers
// kept (T56h2): their standard hierarchies (TKA01) and every cost and
// profit center group of theirs (sets 0101 and 0106 with their texts,
// subsets and values), which the load expands against the centers; and
// the cost elements (CSKB) of those areas and of the areas TKA02 assigns
// the scope's company codes to (A8), which the configuration draft reads.
// An extract without TKA02 (an OData one) tells no area of a company code
// without centers, so its scope keeps none of its cost elements.
func filterAreas(all, out *Extract) {
	areas := map[string]bool{}
	for _, r := range out.CSKS {
		areas[r.KOKRS] = true
	}
	for _, r := range out.CEPC {
		areas[r.KOKRS] = true
	}
	group := func(class, area string) bool {
		return (class == SetClassCostCenters || class == SetClassProfitCenters) && areas[area]
	}
	out.TKA01 = keep(all.TKA01, func(r TKA01) bool { return areas[r.KOKRS] })
	out.SETHEADER = keep(all.SETHEADER, func(r SETHEADER) bool { return group(r.SETCLASS, r.SUBCLASS) })
	out.SETHEADERT = keep(all.SETHEADERT, func(r SETHEADERT) bool { return group(r.SETCLASS, r.SUBCLASS) })
	out.SETNODE = keep(all.SETNODE, func(r SETNODE) bool { return group(r.SETCLASS, r.SUBCLASS) })
	out.SETLEAF = keep(all.SETLEAF, func(r SETLEAF) bool { return group(r.SETCLASS, r.SUBCLASS) })
	assigned := map[string]bool{}
	for _, r := range out.TKA02 {
		assigned[r.KOKRS] = true
	}
	out.CSKB = keep(all.CSKB, func(r CSKB) bool { return areas[r.KOKRS] || assigned[r.KOKRS] })
}

// keep returns the rows that match, in order. It returns nil, not an empty
// slice, when none do, so an empty table is written as null in an extract.
func keep[T any](rows []T, match func(T) bool) []T {
	var out []T
	for _, r := range rows {
		if match(r) {
			out = append(out, r)
		}
	}
	return out
}
