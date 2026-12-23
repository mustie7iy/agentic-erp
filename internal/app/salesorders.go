package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/integration"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// orderMigration is sales' OrderMigration as a migration run takes SAP's
// open sales orders over through it (V258): sales is not imported by
// integration, so an order is given in integration's own terms here.
type orderMigration struct{ sales.OrderMigration }

// TakeOver creates the order confirmed, at the prices given, and answers
// its id.
func (m orderMigration) TakeOver(ctx context.Context, o integration.MigratedOrder) (uuid.UUID, error) {
	plant := o.PlantID
	in := sales.MigratedOrder{LegalEntityID: o.LegalEntityID, CustomerID: o.CustomerID, Currency: o.Currency, PaymentTermCode: o.PaymentTermCode,
		DeliveryDate: o.DeliveryDate, PlantID: &plant, SourceNumber: o.SourceNumber, Items: make([]sales.ItemInput, len(o.Items))}
	for i, it := range o.Items {
		material, key, tax := it.MaterialID, it.ItemKey, it.TaxCode
		in.Items[i] = sales.ItemInput{ItemKey: &key, MaterialID: &material, Description: it.Description, Quantity: it.Quantity, Unit: it.Unit,
			UnitPrice: &sales.Amount{Value: it.UnitPrice, Currency: o.Currency}, PriceUnit: it.PriceUnit, AccountID: it.AccountID, TaxCode: &tax}
	}
	order, err := m.OrderMigration.TakeOver(ctx, in)
	return order.ID, err
}

// Orders reads the orders back in integration's terms: the items standing,
// each unit price a plain amount of the order's currency.
func (m orderMigration) Orders(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]integration.MigratedOrder, error) {
	orders, err := m.OrderMigration.Orders(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]integration.MigratedOrder, len(orders))
	for id, o := range orders {
		term := o.PaymentTermCode
		read := integration.MigratedOrder{LegalEntityID: o.LegalEntityID, CustomerID: o.CustomerID, Currency: o.Currency, PaymentTermCode: &term,
			DeliveryDate: o.DeliveryDate, SourceNumber: deref(o.SourceNumber)}
		if o.PlantID != nil {
			read.PlantID = *o.PlantID
		}
		for _, it := range o.Standing() {
			item := integration.MigratedOrderItem{ItemKey: deref(it.ItemKey), Description: it.Description, Quantity: it.Quantity, Unit: it.Unit,
				UnitPrice: it.UnitPrice.Plain(o.Exponent), PriceUnit: it.PriceUnit, AccountID: it.AccountID, TaxCode: deref(it.TaxCode)}
			if it.MaterialID != nil {
				item.MaterialID = *it.MaterialID
			}
			read.Items = append(read.Items, item)
		}
		out[id] = read
	}
	return out, nil
}

// Exposure is the customer's credit exposure in the company as credit
// computes it now (ExposureOf with no amount to check), read again after
// a run took the customer's open sales orders over.
func (m creditMigration) Exposure(ctx context.Context, legalEntity, customer uuid.UUID) (integration.MigratedExposure, error) {
	x, err := m.Endpoints.ExposureOf(ctx, legalEntity, customer, nil)
	if err != nil {
		return integration.MigratedExposure{}, err
	}
	out := integration.MigratedExposure{Total: x.Total, Within: x.Within}
	if x.Limit != nil {
		limit := x.Limit.Amount
		out.Limit = &limit
	}
	return out, nil
}
