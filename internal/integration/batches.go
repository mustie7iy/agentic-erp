package integration

import (
	"cmp"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// Batches at the cutover (S2f5; ADR-0082 As built S2f5): a material SAP
// manages in batches (MARA or MARC XCHPF) loads batch-managed, and its
// stock is taken over by batch: each batch of its unrestricted stock at a
// storage location (MCHB CLABS) is an item of the initial entry naming the
// batch, created with SAP's dates (MCHA at the plant, else MCH1). What the
// platform cannot hold of a material's batches holds the material back,
// a warning with its reasons, and the rest loads (the brief's rule for a
// count that does not match: that material refused, the others loaded):
// the batches at a storage location not adding up to its unrestricted
// stock, a batch with no master, a number that is not one of the
// platform's, no date of manufacture, an expiry before it, a restricted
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

// sapLot is the stock of one batch at a storage location, or of a
// serial-managed material not managed in batches the stock there (batch
// ""): an item of the initial entry, its share of a moving price's value
// and its units' serial numbers (S2g4).
type sapLot struct {
	batch, quantity string
	amount          money.Minor
	serials         []string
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
		q := money.ParseRat(cmp.Or(strings.TrimSpace(b.CLABS), "0"))
		return q != nil && q.Sign() == 0 || !slices.ContainsFunc(m.plants, func(p sapMaterialPlant) bool { return p.werks == b.WERKS })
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

// lot plans one batch stock row: a plain quantity, of a batch the
// platform can hold with the same dates wherever the material has it.
func (mp *materialPlan) lot(b sap.MCHB, m *sapMaterial) []string {
	where := b.WERKS + "/" + b.LGORT
	q := strings.TrimSpace(b.CLABS)
	if money.QuantityOrZero(q) != nil {
		return []string{fmt.Sprintf("the stock %q of batch %s at %s (MCHB CLABS) is not a plain quantity", b.CLABS, b.CHARG, where)}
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
	m.lots[where] = append(m.lots[where], sapLot{batch: b.CHARG, quantity: money.PlainQuantity(money.ParseRat(q))})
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
// storage locations do not add up to the location's unrestricted stock
// (MARD LABST): every one of its stock is taken over by batch.
func (mp *materialPlan) lotSums(matnr string, m *sapMaterial) []string {
	held, at := map[string]*big.Rat{}, map[string]bool{}
	for _, p := range m.plants {
		for _, d := range mp.mard[matnr+"/"+p.werks] {
			if q := money.ParseRat(cmp.Or(strings.TrimSpace(d.LABST), "0")); q != nil {
				held[p.werks+"/"+d.LGORT], at[p.werks+"/"+d.LGORT] = q, true
			}
		}
	}
	for where := range m.lots {
		at[where] = true
	}
	var reasons []string
	for _, where := range sortedKeys(at) {
		sum := new(big.Rat)
		for _, l := range m.lots[where] {
			sum.Add(sum, money.ParseRat(l.quantity))
		}
		if stock := cmp.Or(held[where], new(big.Rat)); sum.Cmp(stock) != 0 {
			reasons = append(reasons, fmt.Sprintf("its batches' stock at %s (MCHB CLABS) is %s, not the storage location's unrestricted stock %s "+
				"(MARD LABST)", where, money.PlainQuantity(sum), money.PlainQuantity(stock)))
		}
	}
	return reasons
}
