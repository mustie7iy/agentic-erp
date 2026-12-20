package integration

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// stockStates are the stock's two sides (S2p): SAP's valuations of the
// materials that load, planned from the extract as the load plans them
// (stocksOf), and what runs took over, read back once by SAP key, with
// the journal entries of the initial entries they posted.
type stockStates struct {
	stocks  []sapStock
	held    map[string]inventory.HeldStock // by BWKEY/MATNR
	entries []uuid.UUID
}

// readStock reads the material master's two sides (readMaterials) and
// then plans the stock's SAP side, refusing what the quality gate refuses
// (a reconciliation run extracts again without it), and reads what runs
// of the system took over: once per reconciliation, before any company's
// checks, which use rc.materials and rc.stock.
func (rc *reconciler) readStock(ctx context.Context) (*stockStates, error) {
	st, err := rc.readMaterials(ctx)
	if err != nil {
		return nil, err
	}
	out := &stockStates{held: map[string]inventory.HeldStock{}}
	var issues []Issue
	out.stocks, issues = stocksOf(rc.ext, rc.t, st.plants, st.materials)
	for _, i := range issues {
		if i.Severity == SevError {
			rc.rec.Issues = append(rc.rec.Issues, i)
		}
	}
	keyOf := map[uuid.UUID]string{}
	var valuations, documents []uuid.UUID
	for _, ref := range sortedKeys(rc.r) {
		object, key, _ := strings.Cut(ref, "/")
		switch object {
		case "MBEW":
			keyOf[rc.r[ref]], valuations = key, append(valuations, rc.r[ref])
		case "MKPF":
			documents = append(documents, rc.r[ref])
		}
	}
	held, entries, err := rc.e.Stock.TakenOver(ctx, valuations, documents)
	if err != nil {
		return nil, err
	}
	for id, h := range held {
		out.held[keyOf[id]] = h
	}
	for _, id := range entries {
		out.entries = append(out.entries, id)
	}
	slices.SortFunc(out.entries, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	rc.stock = out
	return out, nil
}

// withoutTakeOver takes the stock take-over's initial entries off the
// platform's totals: SAP's journal has no document of them, and the
// stock controls reconcile them (stockControls). What is left is what the
// run loaded of SAP's journal.
func (rc *reconciler) withoutTakeOver(ctx context.Context, s companyScope, totals ledger.Totals) (ledger.Totals, error) {
	st := rc.stock
	if len(st.entries) == 0 {
		return totals, nil
	}
	off, err := rc.e.Reports.EntryTotals(ctx, s.le, int16(rc.t.year), st.entries)
	if err != nil {
		return totals, err
	}
	for _, a := range sortedKeys(off.ByAccount) {
		if totals.ByAccount[a], err = money.Diff(totals.ByAccount[a], off.ByAccount[a]); err != nil {
			return totals, fmt.Errorf("integration: the trial balance of account %s without the stock take-over: %w", a, err)
		}
	}
	if totals.Debits, err = money.Diff(totals.Debits, off.Debits); err != nil {
		return totals, fmt.Errorf("integration: the debits without the stock take-over: %w", err)
	}
	return totals, nil
}

// stockControls compares the company's stock (S2p) where either side has
// any: each material's valuation at a plant by its SAP key, its stock at
// each storage location, its value and valuation class ("Stock"), the
// total value, and each stock account the valuations' classes post to,
// SAP's values on it against the account's balance on the platform, so a
// stock account that holds SAP's G/L balance beside the take-over shows
// twice its value.
func (rc *reconciler) stockControls(ctx context.Context, s companyScope) error {
	st, ms := rc.stock, rc.materials
	sapSide, platform := map[string]string{}, map[string]string{}
	var sapValues, platformValues []money.Minor
	accounts := map[string][]money.Minor{}
	for _, v := range st.stocks {
		if v.company != s.cc {
			continue
		}
		sapSide[v.key()] = sapStockText(v, s.format)
		sapValues = append(sapValues, v.value)
		account := rc.t.classes[s.cc][v.class].Stock
		accounts[account] = append(accounts[account], v.value)
	}
	for key, h := range st.held {
		if h.Valuation.LegalEntityID != s.le {
			continue
		}
		platform[key] = heldStockText(h, ms, s.format)
		platformValues = append(platformValues, h.Valuation.Value)
		// A class the active configuration no longer has posts to no stock
		// account it names; the valuation's own comparison shows it.
		account := rc.t.classes[s.cc][h.Valuation.ValuationClass].Stock
		if _, ok := accounts[account]; !ok && account != "" {
			accounts[account] = nil
		}
	}
	if len(sapSide) == 0 && len(platform) == 0 {
		return nil
	}
	rc.compareKeyed(s.cc, "Stock", "valuations", "stock ", sapSide, platform)
	rc.batchStock(s)
	rc.serialNumbers(s)
	sapTotal := rc.total("MBEW", s.cc, "the stock values of company "+s.cc, sapValues)
	platformTotal := rc.total("MBEW", s.cc, "the platform's stock values of company "+s.cc, platformValues)
	rc.add(s.cc, "Stock value total", s.format(sapTotal), s.format(platformTotal), sapTotal == platformTotal)
	return rc.stockAccounts(ctx, s, rc.totals("MBEW", s.cc, accounts, func(a string) string { return "the stock values on account " + a }))
}

// stockAccounts compares SAP's stock values per stock account with the
// account's balance on the platform in the run's fiscal year.
func (rc *reconciler) stockAccounts(ctx context.Context, s companyScope, sapAccounts map[string]money.Minor) error {
	totals, err := rc.e.Reports.Totals(ctx, s.le, int16(rc.t.year))
	if err != nil {
		return err
	}
	platform := map[string]money.Minor{}
	for a := range sapAccounts {
		platform[a] = totals.ByAccount[a]
	}
	d := diffs(s.cc, sapAccounts, platform, s.format)
	for i := range d {
		d[i].Key = "stock account " + d[i].Key
	}
	rc.rec.Diffs = append(rc.rec.Diffs, d...)
	rc.add(s.cc, "Stock accounts: accounts with differences", "0", strconv.Itoa(len(d)), len(d) == 0)
	return nil
}

// batchStock compares the company's batch stock (S2f5) where either side
// has any: each batch's stock of a type at a storage location of a
// valuation's plant, by <BWKEY>/<MATNR>/<LGORT>/<CHARG> and the type
// after it unless unrestricted ("B1 blocked", V358), with the batch's
// dates.
func (rc *reconciler) batchStock(s companyScope) {
	sapSide, platform := map[string]string{}, map[string]string{}
	rc.eachLot(s.cc, func(v sapStock, lgort string, l sapLot) {
		if b, ok := v.batches[l.batch]; ok {
			sapSide[v.key()+"/"+lgort+"/"+l.batch+typeText(l.stockType)] = batchText(l.quantity, b.made, b.expires)
		}
	})
	rc.eachHeld(s.le, func(key string, h inventory.HeldStock, code func(uuid.UUID) string) {
		for id, bs := range h.Batches {
			for _, b := range bs {
				platform[key+"/"+code(id)+"/"+b.Number+typeText(b.StockType)] = batchText(b.Quantity, b.ManufactureDate, b.ExpiryDate)
			}
		}
	})
	rc.compareKeyed(s.cc, "Batch stock", "batches", "batch ", sapSide, platform)
}

// serialNumbers compares the company's serial numbers in stock (S2g4)
// where either side has any: each unit of a valuation's material by
// <BWKEY>/<MATNR>/<SERNR>, with the storage location it is at.
func (rc *reconciler) serialNumbers(s companyScope) {
	sapSide, platform := map[string]string{}, map[string]string{}
	rc.eachLot(s.cc, func(v sapStock, lgort string, l sapLot) {
		for _, n := range l.serials {
			sapSide[v.key()+"/"+n] = "at " + lgort
		}
	})
	rc.eachHeld(s.le, func(key string, h inventory.HeldStock, code func(uuid.UUID) string) {
		for id, ns := range h.Serials {
			for _, n := range ns {
				platform[key+"/"+n] = "at " + code(id)
			}
		}
	})
	rc.compareKeyed(s.cc, "Serial numbers", "serial numbers", "serial number ", sapSide, platform)
}

// eachLot calls each with every lot of SAP's stocks of the company code
// (its batches' and units' stock at a storage location).
func (rc *reconciler) eachLot(cc string, each func(v sapStock, lgort string, l sapLot)) {
	for _, v := range rc.stock.stocks {
		if v.company != cc {
			continue
		}
		for _, at := range v.locations {
			for _, l := range at.lots {
				each(v, at.lgort, l)
			}
		}
	}
}

// eachHeld calls each with every valuation runs took over in the legal
// entity, by SAP key, and the code of a storage location by its id
// (materialStates.code).
func (rc *reconciler) eachHeld(le uuid.UUID, each func(key string, h inventory.HeldStock, code func(uuid.UUID) string)) {
	for key, h := range rc.stock.held {
		if h.Valuation.LegalEntityID == le {
			each(key, h, rc.materials.code)
		}
	}
}

// batchText is a batch's stock at a storage location as a difference
// shows it: its quantity and the batch's dates.
func batchText(quantity string, made time.Time, expires *time.Time) string {
	until := "none"
	if expires != nil {
		until = expires.Format(time.DateOnly)
	}
	return fmt.Sprintf("%s, made %s, expires %s", quantity, made.Format(time.DateOnly), until)
}

// sapStockText is a valuation as a difference shows it: its class, price
// control, stock, value and stock of each type at each storage location
// ("0001 40", "0001 5 in quality inspection", V358), in text order, as
// heldStockText orders the platform's.
func sapStockText(v sapStock, format func(money.Minor) string) string {
	at := make([]string, len(v.locations))
	for i, l := range v.locations {
		at[i] = l.lgort + " " + l.quantity + typeText(l.stockType)
	}
	slices.Sort(at)
	return stockText(v.class, v.control, money.PlainQuantity(v.quantity), format(v.value), at)
}

// heldStockText is a valuation taken over as sapStockText shows SAP's, its
// storage locations by code, those holding no stock of a type left out.
func heldStockText(h inventory.HeldStock, ms *materialStates, format func(money.Minor) string) string {
	var at []string
	for t, byLocation := range map[string]map[uuid.UUID]string{inventory.Unrestricted: h.Locations,
		inventory.QualityInspection: h.QualityInspection, inventory.Blocked: h.Blocked} {
		for id, q := range byLocation {
			if money.ParseRat(q).Sign() != 0 {
				at = append(at, ms.code(id)+" "+q+typeText(t))
			}
		}
	}
	slices.Sort(at)
	return stockText(h.Valuation.ValuationClass, h.Valuation.PriceControl, money.PlainQuantity(money.ParseRat(h.Valuation.Quantity)),
		format(h.Valuation.Value), at)
}

func stockText(class, control, quantity, value string, at []string) string {
	return fmt.Sprintf("class %s, %s, stock %s worth %s (%s)", class, control, quantity, value, strings.Join(at, ", "))
}

// code is an org unit's code by its id, or the id itself for one no run
// loaded.
func (ms *materialStates) code(id uuid.UUID) string {
	code := id.String()
	if u, ok := ms.units[id]; ok {
		code = u.Code
	}
	return code
}
