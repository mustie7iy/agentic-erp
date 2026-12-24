package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// OrderMigration is sales orders as the integration context's migration
// runs take SAP's open sales orders over (V258; ADR-0067 As built V258;
// product owner 2026-12-21): each open order becomes a confirmed order of
// its company for what is open of its items, at the prices SAP agreed,
// and keeps the number it had in SAP.
type OrderMigration struct{ Endpoints *Endpoints }

// Orders are the orders of the ids, whatever their company, by id, for a
// migration run's reconciliation (V258), which reads the orders runs took
// over back; an id of no order is left out. Company access is the
// caller's to check.
func (OrderMigration) Orders(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Order, error) {
	return byIDs(ctx, orderSelect+` WHERE o.id = ANY($1)`, ids, scanOrder, func(o Order) uuid.UUID { return o.ID }, "sales orders")
}

// MigratedOrder is an open order as a run takes it over: its company,
// customer and currency, its payment term (nil: the customer's), its
// requested delivery date (nil: none), the plant it delivers from (nil:
// the company's only plant, as an order created here), the number it had
// in SAP, and its items, each with its open quantity and the unit price
// SAP agreed per its price unit (ItemInput.UnitPrice and PriceUnit),
// its revenue account and output tax code.
type MigratedOrder struct {
	LegalEntityID   uuid.UUID
	CustomerID      uuid.UUID
	Currency        string
	PaymentTermCode *string
	DeliveryDate    *time.Time
	PlantID         *uuid.UUID
	SourceNumber    string
	Items           []ItemInput
}

// TakeOver creates the order and confirms it, as MakeOrder and
// ConfirmOrder do, with two differences the product owner decided: its
// items keep the prices given, the pricing procedure and header
// conditions not applied (no repricing), and the confirmation checks no
// credit (the customers' exposure is read again after the load, which
// the run reports). Each check of MakeOrder refuses it as there, naming
// the field of an order created through the API; an order with a plant
// has its items confirmed as available (S2j). Its audit record,
// sales.sales_order.take_over, names the SAP number, and SalesOrderChanged
// is published as for any new confirmed order. As an order created
// through the API naming none, it takes the default parties of the
// customer's sales data in the company (V251) and the customer's partial
// delivery rule (V260), and no delivery block (V259).
func (m OrderMigration) TakeOver(ctx context.Context, in MigratedOrder) (Order, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Order{}, err
	}
	e := m.Endpoints
	src, term, customer, err := e.takenOver(ctx, tx, in)
	if err != nil {
		return Order{}, err
	}
	// Its parties are the defaults of the customer's sales data in the
	// company, as for an order created through the API naming none (V251):
	// SAP's partners of the order are not taken over.
	parties, err := e.orderParties(ctx, tx, src.doc.le, src.customer, OrderInput{})
	if err != nil {
		return Order{}, err
	}
	o, err := e.insertOrder(ctx, tx, p, newOrder{src: src, term: term, delivery: in.DeliveryDate, parties: parties, source: &in.SourceNumber})
	if err != nil {
		return Order{}, err
	}
	if err := e.plantRequired(ctx, o); err != nil {
		return Order{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE sales.sales_order SET status = $2, version = version + 1, updated_by = $3 WHERE id = $1`,
		o.ID, Confirmed, p.ID); err != nil {
		return Order{}, fmt.Errorf("sales: confirm sales order %s taken over: %w", o.ID, err)
	}
	promises, err := e.availability(ctx, tx, o, src.doc.le, o.Items, func(OrderItem, bool) bool { return true })
	if err != nil {
		return Order{}, err
	}
	confirmed, err := loadOrder(ctx, tx, o.ID, false)
	if err != nil {
		return Order{}, err
	}
	extra := map[string]any{"source_document_number": in.SourceNumber, "plant_id": unitID(src.doc.plant)}
	if checked := promised(promises, o.PlantID); checked != nil {
		extra["availability"] = checked
	}
	return confirmed, recordOrder(ctx, "sales.sales_order.take_over", confirmed, src.doc.le, customer.Number, nil, nil, extra)
}

// takenOver is what a taken-over order is made of, checked as MakeOrder
// checks a direct order's: its company, customer, currency, plant and
// items priced as given, its payment term and requested delivery date.
func (e *Endpoints) takenOver(ctx context.Context, tx pgx.Tx, in MigratedOrder) (ordered, string, partner.Customer, error) {
	company, err := e.company(ctx, in.LegalEntityID)
	if err != nil {
		return ordered{}, "", partner.Customer{}, err
	}
	doc, err := e.document(ctx, tx, company, in.CustomerID, in.Currency)
	if err != nil {
		return ordered{}, "", partner.Customer{}, err
	}
	doc.procedure = nil // agreed prices as they are: no condition applied on top (product owner 2026-12-21)
	if doc.plant, err = e.orderPlant(ctx, in.PlantID, company); err != nil {
		return ordered{}, "", partner.Customer{}, err
	}
	items, net, err := e.items(ctx, tx, doc, in.Items)
	if err != nil {
		return ordered{}, "", partner.Customer{}, err
	}
	src := ordered{doc: doc, customer: in.CustomerID, customerField: "customer_id", items: items, headers: []HeaderCondition{}, net: net}
	customer, err := e.orderCustomer(ctx, src)
	if err != nil {
		return ordered{}, "", partner.Customer{}, err
	}
	term, err := e.paymentTerm(ctx, in.PaymentTermCode, customer)
	if err != nil {
		return ordered{}, "", partner.Customer{}, err
	}
	return src, term, customer, deliveryDateFrom("requested_delivery_date", in.DeliveryDate, doc.date)
}
