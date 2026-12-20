package integration

import (
	"cmp"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// Serial numbers at the cutover (S2g4; ADR-0082 As built S2g4): a
// material with a serial number profile at its plants (MARC SERNP) loads
// serial-managed, and its stock is taken over unit by unit: each item of
// the initial entry names the serial numbers SAP holds in stock at its
// storage location (EQUI SERNR, EQBS B_WERK, B_LAGER), and of its batch
// for a material managed in batches too (B_CHARGE), one for each unit, so
// the units' history starts with the take-over. What the platform cannot
// hold holds the material back, a warning with its reasons, and the rest
// loads: a count of units that is not the stock there (the brief's
// mismatch), a serial number that is not one of the platform's, a unit of
// a batch that holds no stock there, a profile at some of its plants only,
// and serial numbers in stock of a material without a profile. Units in
// special stock (EQBS SOBKZ) are not the plant's own and are left out,
// a warning.

// serialNumber is inventory.serial's number (serial_number_check).
var serialNumber = regexp.MustCompile(`^[A-Z0-9_-]{1,18}$`)

// sapUnit is a unit in stock: its serial number where its stock segment
// says it is.
type sapUnit struct {
	sernr, werks, lgort, charg, sobkz string
}

// serialIndex is the extract's units in stock by MATNR, in serial number
// order.
type serialIndex struct {
	units map[string][]sapUnit
}

// indexSerials indexes the units in stock, refusing equipment or a
// serial number listed twice, a stock segment listed twice or of
// equipment EQUI does not have, and a unit at a plant where its material
// has no plant data, as MARD's rows are refused (plantData).
func (mp *materialPlan) indexSerials(e *sap.Extract, marc map[string]bool) {
	mp.serials = serialIndex{units: map[string][]sapUnit{}}
	equi, numbers := map[string]sap.EQUI{}, map[string]bool{}
	for _, r := range e.EQUI {
		switch key := r.MATNR + "/" + r.SERNR; {
		case equi[r.EQUNR] != (sap.EQUI{}):
			mp.add(SevError, "EQUI", r.EQUNR, "the equipment is listed twice")
		case numbers[key]:
			mp.add(SevError, "EQUI", key, "the serial number is listed twice")
		default:
			equi[r.EQUNR], numbers[key] = r, true
		}
	}
	seen := map[string]bool{}
	for _, r := range e.EQBS {
		u, ok := equi[r.EQUNR]
		switch {
		case seen[r.EQUNR]:
			mp.add(SevError, "EQBS", r.EQUNR, "the stock segment is listed twice")
		case !ok:
			mp.add(SevError, "EQBS", r.EQUNR, "equipment %s is not in EQUI", r.EQUNR)
		case !marc[u.MATNR+"/"+r.B_WERK]:
			mp.add(SevError, "EQBS", r.EQUNR, "material %s has no plant data (MARC) at plant %s", u.MATNR, r.B_WERK)
		default:
			mp.serials.units[u.MATNR] = append(mp.serials.units[u.MATNR], sapUnit{sernr: u.SERNR, werks: r.B_WERK, lgort: r.B_LAGER,
				charg: r.B_CHARGE, sobkz: r.SOBKZ})
		}
		seen[r.EQUNR] = true
	}
	for matnr := range mp.serials.units {
		slices.SortFunc(mp.serials.units[matnr], func(a, b sapUnit) int { return cmp.Compare(a.sernr, b.sernr) })
	}
}

// serialReasons decides whether the material has a serial number profile
// and, if it has, gives its stock at each storage location (and batch)
// its units' serial numbers in m.lots; it answers the reasons the
// material is held back for its serial numbers.
func (mp *materialPlan) serialReasons(r sap.MARA, m *sapMaterial) []string {
	managed, reasons := mp.serialProfile(r.MATNR, m)
	var units []sapUnit
	special := 0
	for _, u := range mp.serials.units[r.MATNR] {
		switch {
		case !slices.ContainsFunc(m.plants, func(p sapMaterialPlant) bool { return p.werks == u.werks }):
		case u.sobkz != "":
			special++
		default:
			units = append(units, u)
		}
	}
	if special > 0 {
		mp.add(SevWarning, "EQBS", r.MATNR, "%d units of material %s in special stock (EQBS SOBKZ) are not taken over: they are not the plant's own", special, r.MATNR)
	}
	switch {
	case len(reasons) > 0:
		return reasons
	case !managed && len(units) > 0:
		return []string{"SAP holds serial numbers of it in stock (EQBS) but it has no serial number profile (MARC SERNP)"}
	case !managed:
		return nil
	case m.mtype != "" && !stocked(m.mtype):
		return []string{fmt.Sprintf("it has a serial number profile (MARC SERNP) but its type %s keeps no stock", m.mtype)}
	}
	m.serial = true
	if where := mp.typedStockAt(r.MATNR, m); len(where) > 0 {
		return []string{fmt.Sprintf("it holds stock in quality inspection or blocked stock at %s (MARD INSME, SPEME); the platform holds a "+
			"serial-managed material's units in unrestricted stock alone (V358)", strings.Join(where, ", "))}
	}
	for _, u := range units {
		if !serialNumber.MatchString(u.sernr) {
			reasons = append(reasons, fmt.Sprintf("serial number %q is not 1 to 18 capitals, digits, - or _, as the platform's is", u.sernr))
		}
	}
	if len(reasons) > 0 {
		return reasons
	}
	if m.batched {
		return unitsOfBatches(m, units)
	}
	return mp.unitsAtLocations(r.MATNR, m, units)
}

// serialProfile reads the material's serial number profile at its plants
// (MARC SERNP); the platform's flag is the material's, so plants that
// differ hold it back.
func (mp *materialPlan) serialProfile(matnr string, m *sapMaterial) (bool, []string) {
	var in, out []string
	for _, c := range mp.marc[matnr] {
		switch {
		case !slices.ContainsFunc(m.plants, func(p sapMaterialPlant) bool { return p.werks == c.WERKS }):
		case strings.TrimSpace(c.SERNP) != "":
			in = append(in, c.WERKS)
		default:
			out = append(out, c.WERKS)
		}
	}
	if len(in) > 0 && len(out) > 0 {
		slices.Sort(in)
		slices.Sort(out)
		return true, []string{fmt.Sprintf("it has a serial number profile at plant %s but not at plant %s (MARC SERNP); the platform gives a "+
			"material serial numbers at every plant or none", strings.Join(in, ", "), strings.Join(out, ", "))}
	}
	return len(in) > 0, nil
}

// unitsOfBatches gives each batch's stock at a storage location the
// units of that batch there, one for each piece of its stock.
func unitsOfBatches(m *sapMaterial, units []sapUnit) []string {
	var reasons []string
	for _, u := range units {
		where := u.werks + "/" + u.lgort
		i := slices.IndexFunc(m.lots[where], func(l sapLot) bool { return l.batch == u.charg })
		if i < 0 {
			reasons = append(reasons, fmt.Sprintf("serial number %s is in stock at %s of batch %q (EQBS B_CHARGE), which holds no stock there (MCHB)",
				u.sernr, where, u.charg))
			continue
		}
		m.lots[where][i].serials = append(m.lots[where][i].serials, u.sernr)
	}
	for _, where := range sortedKeys(m.lots) {
		for _, l := range m.lots[where] {
			if !countIs(len(l.serials), money.ParseRat(l.quantity)) {
				reasons = append(reasons, fmt.Sprintf("its %d serial numbers in stock at %s of batch %s (EQBS) are not its stock %s there (MCHB CLABS)",
					len(l.serials), where, l.batch, l.quantity))
			}
		}
	}
	return reasons
}

// unitsAtLocations gives the stock at each storage location of the
// material's plants (MARD LABST) the units there, one for each piece.
func (mp *materialPlan) unitsAtLocations(matnr string, m *sapMaterial, units []sapUnit) []string {
	at := map[string][]string{}
	var reasons []string
	for _, u := range units {
		if u.charg != "" {
			reasons = append(reasons, fmt.Sprintf("serial number %s names batch %s (EQBS B_CHARGE) but the material is not managed in batches", u.sernr, u.charg))
		}
		at[u.werks+"/"+u.lgort] = append(at[u.werks+"/"+u.lgort], u.sernr)
	}
	stock := map[string]*big.Rat{}
	for _, p := range m.plants {
		for _, d := range mp.mard[matnr+"/"+p.werks] {
			if q := money.ParseRat(cmp.Or(strings.TrimSpace(d.LABST), "0")); q != nil && q.Sign() != 0 {
				stock[p.werks+"/"+d.LGORT] = q
			}
		}
	}
	for where := range at {
		stock[where] = cmp.Or(stock[where], new(big.Rat))
	}
	m.lots = map[string][]sapLot{}
	for _, where := range sortedKeys(stock) {
		if !countIs(len(at[where]), stock[where]) {
			reasons = append(reasons, fmt.Sprintf("its %d serial numbers in stock at %s (EQBS) are not its unrestricted stock %s there (MARD LABST)",
				len(at[where]), where, money.PlainQuantity(stock[where])))
			continue
		}
		m.lots[where] = []sapLot{{stockType: inventory.Unrestricted, quantity: money.PlainQuantity(stock[where]), serials: at[where]}}
	}
	return reasons
}

// typedStockAt are the storage locations (WERKS/LGORT) of the material's
// plants holding stock of it in quality inspection or blocked stock
// (holdsTyped), in that order.
func (mp *materialPlan) typedStockAt(matnr string, m *sapMaterial) []string {
	var out []string
	for _, p := range m.plants {
		for _, d := range mp.mard[matnr+"/"+p.werks] {
			if holdsTyped(d) {
				out = append(out, p.werks+"/"+d.LGORT)
			}
		}
	}
	slices.Sort(out)
	return out
}

// countIs says whether a count of units is the quantity.
func countIs(n int, quantity *big.Rat) bool {
	return quantity != nil && quantity.Cmp(new(big.Rat).SetInt64(int64(n))) == 0
}
