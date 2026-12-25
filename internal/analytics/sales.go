package analytics

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The sales lines (dataset sales_lines v1, T91a; ADR-0044 As built T91a):
// one fact per item of a confirmed sales order, dated the order's date,
// and per item of a posted billing document, dated its billing date, at
// the item's net amount in the document's currency. A draft order and a
// billing document not posted are not facts: order intake is what
// customers ordered for certain, billed value what was invoiced to them.
// An item removed from its order (T78e) is in neither.

const salesLines = "sales_lines"

// The values of the sales_document dimension, which the metrics filter
// on: an order's item or a billing document's.
const (
	salesOrderLine   = "order"
	salesBillingLine = "billing"
)

// salesDocument is a sales order or a billing document as the API lists
// it: the fields both share, and each one's date.
type salesDocument struct {
	ID          string
	CustomerID  string `json:"customer_id"`
	OrderDate   string `json:"order_date"`
	BillingDate string `json:"billing_date"`
	// RequestedDeliveryDate is an order's, "" when it asks for none.
	RequestedDeliveryDate string `json:"requested_delivery_date"`
	Items                 []salesItem
}

// salesItem is an item of a sales order or a billing document; an order's
// item has what is delivered of it and, once removed from the order, the
// change that removed it.
type salesItem struct {
	ItemKey         string `json:"item_key"`
	Net             amount `json:"net_amount"`
	Quantity        struct{ Value string }
	Delivered       struct{ Value string } `json:"delivered_quantity"`
	RemovedInChange *int32                 `json:"removed_in_change"`
	// RequestedDeliveryDate is the item's own day (V253), "" for its order's.
	RequestedDeliveryDate string `json:"requested_delivery_date"`
}

// addSales adds the legal entity's confirmed sales orders' items and its
// posted billing documents' items to sales_lines, and what is open of the
// orders' items to open_orders, those of the two it builds. The API's
// lists select the status, so a draft or cancelled order and a billing
// document not posted are never read; the confirmed orders are read once
// for both.
func (s Source) addSales(ctx context.Context, b *factBuilder, le legalEntity) error {
	if !s.builds(salesLines) && !s.builds(openOrders) {
		return nil
	}
	orders, err := apitools.List[salesDocument](ctx, s.API, "/v1/sales-orders", url.Values{"legal_entity_id": {le.ID}, "status": {"confirmed"}})
	if err != nil {
		return err
	}
	if s.builds(salesLines) {
		if err := s.addSalesLines(ctx, b, le, orders); err != nil {
			return err
		}
	}
	if s.builds(openOrders) {
		return s.addOpenOrders(ctx, b, le, orders)
	}
	return nil
}

// addSalesLines adds the orders' items and then the legal entity's posted
// billing documents' items to sales_lines.
func (s Source) addSalesLines(ctx context.Context, b *factBuilder, le legalEntity, orders []salesDocument) error {
	for _, d := range orders {
		if err := b.addSalesDocument(le, salesOrderLine, d.OrderDate, d); err != nil {
			return err
		}
	}
	billed, err := apitools.List[salesDocument](ctx, s.API, "/v1/billing-documents", url.Values{"legal_entity_id": {le.ID}, "status": {"posted"}})
	if err != nil {
		return err
	}
	for _, d := range billed {
		if err := b.addSalesDocument(le, salesBillingLine, d.BillingDate, d); err != nil {
			return err
		}
	}
	return nil
}

// addSalesDocument adds one fact per item of the document that stands,
// dated date.
func (b *factBuilder) addSalesDocument(le legalEntity, kind, date string, d salesDocument) error {
	c := b.vendors[d.CustomerID]
	for _, it := range d.Items {
		if it.RemovedInChange != nil {
			continue // out of the order's value, as the store's extract leaves it out
		}
		dims := map[string]string{"company": le.Code, "sales_document": kind, "currency": it.Net.Currency,
			"customer": c.Number, "customer_name": c.Name, "item_key": it.ItemKey}
		net, err := b.minor(it.Net)
		if err == nil {
			err = b.calendar(dims, "document_date", date)
		}
		if err != nil {
			return fmt.Errorf("sales %s %s: %w", kind, d.ID, err)
		}
		b.f.Tables[salesLines] = append(b.f.Tables[salesLines], Fact{ID: d.ID, Dims: dims, Amount: net, Currency: it.Net.Currency})
	}
	return nil
}

// The open orders (dataset open_orders v1; ADR-0044 As built, open
// orders): one fact per item of a confirmed sales order not delivered in
// full, of the value of what is not yet delivered of it: its net value
// less the share of its delivered quantity, the share a billing document
// bills (money.Remainder), in the order's currency, never converted. An
// item is due on its own requested delivery date (V253), else its
// order's, else on its order date, and past due, the order backlog, when that day is before the
// company's date at the facts' as_of.

const openOrders = "open_orders"

// addOpenOrders adds what is open of the orders' items to open_orders,
// judged against the legal entity's date at the facts' as_of in its
// company's time zone, which the API tells (getLegalEntityToday). The date
// is asked once, and only of a company with an order, as the extract reads
// it only for an open item.
func (s Source) addOpenOrders(ctx context.Context, b *factBuilder, le legalEntity, orders []salesDocument) error {
	if len(orders) == 0 {
		return nil
	}
	today, err := apitools.Days{API: s.API, Now: func() time.Time { return b.f.AsOf }}.Of(ctx, le.ID)
	if err != nil {
		return err
	}
	for _, d := range orders {
		if err := b.addOpenOrder(le, today, d); err != nil {
			return fmt.Errorf("open sales order %s: %w", d.ID, err)
		}
	}
	return nil
}

// addOpenOrder adds a fact for each item of the order that stands and is
// not delivered in full. A due date says nothing of how far the data
// reaches, so it does not advance DataThrough, as a plan's period does
// not.
func (b *factBuilder) addOpenOrder(le legalEntity, today string, d salesDocument) error {
	c := b.vendors[d.CustomerID]
	for _, it := range d.Items {
		if it.RemovedInChange != nil {
			continue // out of the order's value
		}
		open, ok, err := b.openValue(it)
		if err != nil {
			return err
		}
		if !ok {
			continue // delivered in full: nothing of it is open
		}
		due := cmp.Or(it.RequestedDeliveryDate, d.RequestedDeliveryDate, d.OrderDate)
		dims := map[string]string{"company": le.Code, "currency": it.Net.Currency, "customer": c.Number, "customer_name": c.Name,
			"item_key": it.ItemKey, "due_date": due, "past_due": strconv.FormatBool(due < today)}
		if err := b.fiscalDims(dims, due); err != nil {
			return err
		}
		b.f.Tables[openOrders] = append(b.f.Tables[openOrders], Fact{ID: d.ID, Dims: dims, Amount: open, Currency: it.Net.Currency})
	}
	return nil
}

// openValue is the value of what is not yet delivered of an order's item
// (money.Remainder of its delivered quantity in its quantity); ok is false
// for an item delivered in full. The quantities are the API's exact
// decimals.
func (b *factBuilder) openValue(it salesItem) (open money.Minor, ok bool, err error) {
	quantity, err := money.ParseDecimalRat(it.Quantity.Value)
	if err != nil {
		return 0, false, fmt.Errorf("quantity %q: %w", it.Quantity.Value, err)
	}
	delivered, err := money.ParseDecimalRat(it.Delivered.Value)
	if err != nil {
		return 0, false, fmt.Errorf("delivered quantity %q: %w", it.Delivered.Value, err)
	}
	if delivered.Cmp(quantity) >= 0 {
		return 0, false, nil
	}
	net, err := b.minor(it.Net)
	if err != nil {
		return 0, false, err
	}
	// The API keeps what is delivered at most what is ordered, and an
	// ordered quantity above zero: the remainder is in range.
	open, err = money.Remainder(net, delivered, quantity)
	return open, err == nil, err
}
