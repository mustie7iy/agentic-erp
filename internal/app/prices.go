package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/integration"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// priceMigration is sales' PriceMigration as a migration run takes SAP's
// condition records over through it and reads them back (V277): sales
// is not imported by integration, so its records are given in
// integration's own terms here.
type priceMigration struct{ sales.PriceMigration }

// TakeOver records the company's records in batches.
func (m priceMigration) TakeOver(ctx context.Context, legalEntity uuid.UUID, reason string, records []integration.MigratedPrice) ([]integration.TakenOverBatch, error) {
	ins, refs := make([]sales.PriceInput, len(records)), make([]string, len(records))
	for i, r := range records {
		ins[i], refs[i] = priceInput(r), r.Ref
	}
	batches, err := m.PriceMigration.TakeOver(ctx, legalEntity, reason, ins, refs)
	out := make([]integration.TakenOverBatch, len(batches))
	for i, b := range batches {
		out[i] = integration.TakenOverBatch{ID: b.ID, Records: b.RecordIDs}
	}
	return out, err
}

// priceInput is a record taken over as sales records one, by its kind.
func priceInput(r integration.MigratedPrice) sales.PriceInput {
	ct := r.ConditionType
	in := sales.PriceInput{LegalEntityID: r.LegalEntityID, ItemKey: r.ItemKey, CustomerID: r.CustomerID, ConditionType: &ct, ValidFrom: r.ValidFrom,
		ValidTo: r.ValidTo}
	switch r.Kind {
	case config.ConditionPrice:
		unit, priceUnit := r.Unit, r.PriceUnit
		in.Unit, in.PriceUnit, in.UnitPrice = &unit, &priceUnit, &sales.Amount{Value: r.UnitPrice, Currency: r.Currency}
	case config.ConditionDiscountPercent:
		percent := r.Percent
		in.Percent = &percent
	default:
		in.Amount = &sales.Amount{Value: r.Amount, Currency: r.Currency}
	}
	return in
}

// Prices are the records by id, read back by their kind: a price, a
// discount, or a fixed amount.
func (m priceMigration) Prices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]integration.MigratedPrice, error) {
	prices, err := m.PriceMigration.Prices(ctx, ids)
	out := make(map[uuid.UUID]integration.MigratedPrice, len(prices))
	for id, p := range prices {
		r := integration.MigratedPrice{LegalEntityID: p.LegalEntityID, ItemKey: p.ItemKey, CustomerID: p.CustomerID, ConditionType: text(p.ConditionType),
			Currency: text(p.Currency), ValidFrom: p.ValidFrom, ValidTo: p.ValidTo}
		switch {
		case p.UnitPrice != nil:
			r.Kind, r.Unit, r.PriceUnit, r.UnitPrice = config.ConditionPrice, text(p.Unit), *p.PriceUnit, p.UnitPrice.Plain(*p.Exponent)
		case p.Percent != nil:
			r.Kind, r.Percent = config.ConditionDiscountPercent, *p.Percent
		default:
			r.Amount = p.Amount.Plain(*p.Exponent)
		}
		out[id] = r
	}
	return out, err
}

// text is the string p points to, "" for nil.
func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
