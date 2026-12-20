package integration

import (
	"cmp"
	"fmt"
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// Batches at the cutover (S2f5; ADR-0082 As built S2f5): a material SAP
// manages in batches (MARA or MARC XCHPF) loads batch-managed, and its
// stock is taken over by batch: each batch's stock of a type at a
// storage location (MCHB CLABS, and since V358 CINSM and CSPEM) is an
// item of the initial entry naming the batch and the type, the batch
// created with SAP's dates (MCHA at the plant, else MCH1). What the
// platform cannot hold of a material's batches holds the material back,
// a warning with its reasons, and the rest loads (the brief's rule for a
// count that does not match: that material refused, the others loaded):
// the batches at a storage location not adding up to its stock of a type
// (MCHB CLABS, CINSM and CSPEM against MARD LABST, INSME and SPEME), a
// batch with no master, a number that is not one of the platform's, no
// date of manufacture, an expiry before it, a restricted
// batch (ZUSTD; the platform has no batch status), the same batch with
// other dates at another plant, batch management at some of its plants
// only, and batch stock of a material not managed in batches.

// batchNumber is inventory.batch's number (batch_number_check).
var batchNumber = regexp.MustCompile(`^[A-Z0-9_-]{1,10}$`)

// sapBatch is a batch of a material as the load creates it.
type sapBatch struct {
	made    time.Time
	expires *time.Time
}

// sapLot is the stock of one batch of one stock type at a storage
// location (V358), or of a serial-managed material not managed in
// batches the unrestricted stock there (batch ""): an item of the initial
// entry, its share of a moving price's value and its units' serial
// numbers (S2g4).
type sapLot struct {
	batch, stockType, quantity string
	amount                     money.Minor
	serials                    []string
}

// batchIndex is the extract's batch master and stock by key: MCH1 by
// MATNR/CHARG, MCHA by MATNR/WERKS/CHARG and MCHB by MATNR.
type batchIndex struct {
	mch1 map[string]sap.MCH1
	mcha map[string]sap.MCHA
	mchb map[string][]sap.MCHB
}

// indexBatches indexes the batch master and stock, refusing a row listed
// twice and batch stock of a material without plant data at its plant,
// as MARD's is refused (plantData).
func (mp *materialPlan) indexBatches(e *sap.Extract, marc map[string]bool) {
	mp.batches = batchIndex{mch1: map[string]sap.MCH1{}, mcha: map[string]sap.MCHA{}, mchb: map[string][]sap.MCHB{}}
	for _, r := range e.MCH1 {
		key := r.MATNR + "/" + r.CHARG
		if _, twice := mp.batches.mch1[key]; twice {
			mp.add(SevError, "MCH1", key, "the batch is listed twice")
		}
		mp.batches.mch1[key] = r
	}
	for _, r := range e.MCHA {
		key := r.MATNR + "/" + r.WERKS + "/" + r.CHARG
		if _, twice := mp.batches.mcha[key]; twice {
			mp.add(SevError, "MCHA", key, "the batch is listed twice")
		}
		mp.batches.mcha[key] = r
	}
	seen := map[string]bool{}
	for _, r := range e.MCHB {
		key := r.MATNR + "/" + r.WERKS + "/" + r.LGORT + "/" + r.CHARG
		switch {
		case seen[key]:
			mp.add(SevError, "MCHB", key, "the batch stock is listed twice")
		case !marc[r.MATNR+"/"+r.WERKS]:
			mp.add(SevError, "MCHB", key, "material %s has no plant data (MARC) at plant %s", r.MATNR, r.WERKS)
		default:
			mp.batches.mchb[r.MATNR] = append(mp.batches.mchb[r.MATNR], r)
		}
		seen[key] = true
	}
}

// batchReasons decides whether the material is managed in batches and,
// if it is, plans its batches and their stock at its plants into m; it
// answers the reasons the material is held back for its batches.
func (mp *materialPlan) batchReasons(r sap.MARA, m *sapMaterial) []string {
	managed, reasons := mp.batchManaged(r, m)
	stock := slices.DeleteFunc(slices.Clone(mp.batches.mchb[r.MATNR]), func(b sap.MCHB) bool {
		return !holdsBatchStock(b) || !slices.ContainsFunc(m.plants, func(p sapMaterialPlant) bool { return p.werks == b.WERKS })
	})
	switch {
	case len(reasons) > 0:
		return reasons
	case !managed && len(stock) > 0:
		return []string{"SAP holds batch stock of it (MCHB) but does not manage it in batches (XCHPF)"}
	case !managed:
		return nil
	case m.mtype != "" && !stocked(m.mtype):
		return []string{fmt.Sprintf("it is managed in batches (XCHPF) but its type %s keeps no stock", m.mtype)}
	}
	m.batched, m.batches, m.lots = true, map[string]sapBatch{}, map[string][]sapLot{}
	slices.SortFunc(stock, func(a, b sap.MCHB) int {
		return cmp.Or(cmp.Compare(a.WERKS, b.WERKS), cmp.Compare(a.LGORT, b.LGORT), cmp.Compare(a.CHARG, b.CHARG))
	})
	for _, b := range stock {
		reasons = append(reasons, mp.lot(b, m)...)
	}
	if len(reasons) > 0 {
		return reasons
	}
	return mp.lotSums(r.MATNR, m)
}

// batchManaged reads the batch management requirement: at client level
// (MARA XCHPF) or at the material's plants (MARC XCHPF), each "X" or
// blank. The platform manages a material in batches at every plant or
// none, so plants that differ hold it back unless MARA's is set.
func (mp *materialPlan) batchManaged(r sap.MARA, m *sapMaterial) (bool, []string) {
	client, err := sapFlag("MARA XCHPF", r.XCHPF)
	if err != nil {
		return false, []string{err.Error()}
	}
	var in, out, reasons []string
	for _, c := range mp.marc[r.MATNR] {
		if !slices.ContainsFunc(m.plants, func(p sapMaterialPlant) bool { return p.werks == c.WERKS }) {
			continue
		}
		set, err := sapFlag("MARC XCHPF at plant "+c.WERKS, c.XCHPF)
		switch {
		case err != nil:
			reasons = append(reasons, err.Error())
		case set:
			in = append(in, c.WERKS)
		default:
			out = append(out, c.WERKS)
		}
	}
	if len(in) > 0 && len(out) > 0 && !client {
		slices.Sort(in)
		slices.Sort(out)
		reasons = append(reasons, fmt.Sprintf("it is managed in batches at plant %s but not at plant %s (MARC XCHPF); the platform manages a "+
			"material in batches at every plant or none", strings.Join(in, ", "), strings.Join(out, ", ")))
	}
	return client || len(in) > 0, reasons
}

// holdsBatchStock says whether a batch stock row holds stock of a type
// taken over: one that is not zero, or not a quantity at all, which lot
// refuses.
func holdsBatchStock(b sap.MCHB) bool {
	for _, q := range mchbStock(b) {
		if r := money.ParseRat(cmp.Or(strings.TrimSpace(q), "0")); r == nil || r.Sign() != 0 {
			return true
		}
	}
	return false
}

// lot plans one batch stock row: plain quantities, of a batch the
// platform can hold with the same dates wherever the material has it,
// each type's stock a lot of its own (V358).
func (mp *materialPlan) lot(b sap.MCHB, m *sapMaterial) []string {
	where := b.WERKS + "/" + b.LGORT
	stock := mchbStock(b)
	for i, q := range stock {
		if money.QuantityOrZero(cmp.Or(strings.TrimSpace(q), "0")) != nil { // empty is none
			return []string{fmt.Sprintf("the stock %q of batch %s at %s (MCHB %s) is not a plain quantity", q, b.CHARG, where, sapStockTypes[i].mchb)}
		}
	}
	batch, reasons := mp.batchOf(m.number, b.WERKS, b.CHARG)
	if len(reasons) > 0 {
		return reasons
	}
	if had, ok := m.batches[b.CHARG]; ok && !sameBatch(had, batch) {
		return []string{fmt.Sprintf("batch %s has other dates at plant %s than at another of its plants (MCHA); the platform's batch has one "+
			"date of manufacture and expiry", b.CHARG, b.WERKS)}
	}
	m.batches[b.CHARG] = batch
	for i, q := range stock {
		if qty := money.ParseRat(cmp.Or(strings.TrimSpace(q), "0")); qty.Sign() != 0 { // a plain quantity: checked above
			m.lots[where] = append(m.lots[where], sapLot{batch: b.CHARG, stockType: sapStockTypes[i].name, quantity: money.PlainQuantity(qty)})
		}
	}
	return nil
}

// batchOf reads a batch's master, its plant's (MCHA) or else the
// material's (MCH1), as the platform's batch.
func (mp *materialPlan) batchOf(matnr, werks, charg string) (sapBatch, []string) {
	table, made, expires, restricted := "MCHA", "", "", ""
	if r, ok := mp.batches.mcha[matnr+"/"+werks+"/"+charg]; ok {
		made, expires, restricted = r.HSDAT, r.VFDAT, r.ZUSTD
	} else if r, ok := mp.batches.mch1[matnr+"/"+charg]; ok {
		table, made, expires, restricted = "MCH1", r.HSDAT, r.VFDAT, r.ZUSTD
	} else {
		return sapBatch{}, []string{fmt.Sprintf("batch %s at plant %s has no batch master (MCHA, MCH1)", charg, werks)}
	}
	var b sapBatch
	var reasons []string
	why := func(format string, args ...any) { reasons = append(reasons, fmt.Sprintf(format, args...)) }
	if !batchNumber.MatchString(charg) {
		why("batch number %q is not 1 to 10 capitals, digits, - or _, as the platform's batch number is", charg)
	}
	var err error
	if b.made, err = sapDate(made); err != nil {
		why("batch %s has no date of manufacture (%s HSDAT %q); the platform's batch is created with one", charg, table, made)
	}
	if day := strings.TrimSpace(expires); day != "" && day != "00000000" {
		at, err := sapDate(day)
		switch {
		case err != nil:
			why("batch %s's expiry date (%s VFDAT) %q is no date", charg, table, expires)
		case at.Before(b.made):
			why("batch %s expires (%s VFDAT %s) before it was made (HSDAT %s)", charg, table, expires, made)
		default:
			b.expires = &at
		}
	}
	if restricted != "" {
		why("batch %s is restricted (%s ZUSTD %q); the platform holds no batch status, so its stock would be unrestricted", charg, table, restricted)
	}
	return b, reasons
}

// sameBatch says whether two plants' masters of a batch give it the same
// dates.
func sameBatch(a, b sapBatch) bool {
	return a.made.Equal(b.made) && (a.expires == nil) == (b.expires == nil) && (a.expires == nil || a.expires.Equal(*b.expires))
}

// lotSums holds the material back where the batches at one of its
// storage locations do not add up to the location's stock of a type
// (MARD LABST, INSME, SPEME; V358): every one of its stock is taken over
// by batch.
func (mp *materialPlan) lotSums(matnr string, m *sapMaterial) []string {
	type typedAt struct {
		where string
		t     int // index in sapStockTypes
	}
	held, sums := map[typedAt]*big.Rat{}, map[typedAt]*big.Rat{}
	for _, p := range m.plants {
		for _, d := range mp.mard[matnr+"/"+p.werks] {
			for i, stock := range mardStock(d) {
				if q := money.ParseRat(cmp.Or(strings.TrimSpace(stock), "0")); q != nil {
					held[typedAt{p.werks + "/" + d.LGORT, i}] = q
				}
			}
		}
	}
	for where, lots := range m.lots {
		for _, l := range lots {
			k := typedAt{where, typeIndex(l.stockType)}
			sums[k] = new(big.Rat).Add(cmp.Or(sums[k], new(big.Rat)), money.ParseRat(l.quantity))
		}
	}
	keys := slices.Collect(maps.Keys(held))
	for k := range sums {
		if _, ok := held[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b typedAt) int { return cmp.Or(cmp.Compare(a.where, b.where), cmp.Compare(a.t, b.t)) })
	var reasons []string
	for _, k := range keys {
		t, sum, stock := sapStockTypes[k.t], cmp.Or(sums[k], new(big.Rat)), cmp.Or(held[k], new(big.Rat))
		if sum.Cmp(stock) != 0 {
			reasons = append(reasons, fmt.Sprintf("its batches' %s at %s (MCHB %s) is %s, not the storage location's %s %s (MARD %s)",
				batchesText(t), k.where, t.mchb, money.PlainQuantity(sum), t.text, money.PlainQuantity(stock), t.mard))
		}
	}
	return reasons
}

// batchesText is how lotSums names the batches' stock of a type: their
// stock, for unrestricted stock as before V358, or the type's.
func batchesText(t sapStockType) string {
	if t.name == inventory.Unrestricted {
		return "stock"
	}
	return t.text
}
