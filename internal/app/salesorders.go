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
