package integration

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// priceStates are the sales prices' two sides (V277): SAP's condition
// records as the load plans them (pricesOf), and the price records runs
// took them over as (KONP/<KNUMH> references), read once.
type priceStates struct {
	planned []sapPrice
	loaded  map[string]MigratedPrice // KNUMH -> record
	// materialOf is the MATNR each migrated material's number was taken
	// over from, by number.
	materialOf map[string]string
}

// readPrices plans the SAP side, refusing what the quality gate refuses,
// and reads the price records runs took over, after the materials and
// customers are read (readStock, readCustomers).
func (rc *reconciler) readPrices(ctx context.Context) error {
	st := &priceStates{loaded: map[string]MigratedPrice{}, materialOf: map[string]string{}}
	var issues []Issue
	st.planned, issues = pricesOf(rc.ext, rc.t, rc.materials.materials, rc.customers.planned)
	for _, i := range issues {
		if i.Severity == SevError {
			rc.rec.Issues = append(rc.rec.Issues, i)
		}
	}
	for matnr, m := range rc.materials.loaded {
		st.materialOf[m.Number] = matnr
	}
	knumhOf := map[uuid.UUID]string{}
	var ids []uuid.UUID
	for _, ref := range sortedKeys(rc.r) {
		if knumh, ok := strings.CutPrefix(ref, "KONP/"); ok {
			knumhOf[rc.r[ref]], ids = knumh, append(ids, rc.r[ref])
		}
	}
	prices, err := rc.e.Prices.Prices(ctx, ids)
	if err != nil {
		return fmt.Errorf("integration: reconcile the prices taken over: %w", err)
	}
	for id, p := range prices {
		st.loaded[knumhOf[id]] = p
	}
	rc.prices = st
	return nil
}

// priceControls compares the company's prices by SAP condition record
// number where either side has any: SAP's records taken over (held-back
// and left-out ones not) against the records runs took over in the
// legal entity, each by its material, customer, condition type, rate and
// validity (V277).
func (rc *reconciler) priceControls(s companyScope) {
	st := rc.prices
	sapSide, platform := map[string]string{}, map[string]string{}
	for _, p := range st.planned {
		if p.company == s.cc {
			sapSide[p.knumh] = priceText(sap.Alpha(p.matnr), sap.Alpha(p.kunnr), p.kschl, rc.sapRate(p), p.validFrom, p.validTo)
		}
	}
	for knumh, p := range st.loaded {
		if p.LegalEntityID != s.le {
			continue
		}
		material := cmp.Or(st.materialOf[p.ItemKey], "of item key "+p.ItemKey)
		kunnr := ""
		if p.CustomerID != nil {
			kunnr = cmp.Or(rc.customerOf[*p.CustomerID], "of partner "+p.CustomerID.String())
		}
		platform[knumh] = priceText(sap.Alpha(material), kunnr, p.ConditionType, rateText(p), p.ValidFrom, p.ValidTo)
	}
	rc.compareKeyed(s.cc, "Prices", "records", "condition record ", sapSide, platform)
}

// sapRate is a planned record's rate as the comparison shows it.
func (rc *reconciler) sapRate(p sapPrice) string {
	return rateText(MigratedPrice{Kind: p.kind, Unit: p.unit, PriceUnit: p.priceUnit, Currency: p.currency, UnitPrice: rc.t.plainRate(p),
		Amount: rc.t.plainRate(p), Percent: p.percent})
}

// plainRate is a planned record's amount in its currency's digits.
func (t target) plainRate(p sapPrice) string {
	return p.rate.Plain(t.exponents[p.currency])
}

// rateText is a rate by its kind: a price per its pricing unit and unit,
// a percentage, or a fixed amount (any other kind), each in its currency;
// the condition type beside it says whether a fixed amount is taken off
// or added.
func rateText(p MigratedPrice) string {
	switch p.Kind {
	case config.ConditionPrice:
		return fmt.Sprintf("%s %s per %d %s", p.UnitPrice, p.Currency, p.PriceUnit, p.Unit)
	case config.ConditionDiscountPercent:
		return p.Percent + " percent"
	}
	return "amount " + p.Amount + " " + p.Currency
}
