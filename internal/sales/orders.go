package sales

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The statuses of a sales order: a draft when created, confirmed once
// (ADR-0067 §5), and cancelled once, with nothing delivered (T78d).
const (
	Draft     = "draft"
	Confirmed = "confirmed"
	Cancelled = "cancelled"
)

// OrderRange is the document type sales orders draw their numbers from
// (configuration number_ranges).
const OrderRange = "sales_order"

func init() {
	// The handler checks under the quotation's row lock; the index is the
	// database's rule and answers alike.
	problem.RegisterConstraint("sales_order_one_per_quotation", quotationOrdered)
}

func quotationOrdered() *problem.Problem {
	return problem.Conflict("sales.quotation_ordered", "The quotation already has a sales order; one accepted quotation gives one order.")
}

// OrderItem is an item of a sales order: a sales item with the quantities
// delivered and billed of it so far and the quantity the returns orders
// for its billing documents take (T85a), decimal strings in the item's
// unit.
// Deliveries are the item's deliveries by date (T78c) and Billings its
// posted billings by posting date (T79b); Orders.Order reads them, the
// API's reads of an order do not and leave them nil. RemovedInChange is
// the change that removed the item (T78e), nil while it stands: a removed
// item keeps its values and is out of the order's net value, delivery and
// billing.
type OrderItem struct {
	Item
	Delivered string `json:"delivered_quantity"`
	// InDelivery is what outbound deliveries not yet issued hold of it
	// (ADR-0083 §4).
	InDelivery string `json:"in_delivery_quantity"`
	// Confirmed is what the availability check confirmed of an item of a
	// material kept in stock of an order with a plant (S2j), what its
	// outbound deliveries take at most; nil for any other item, and for
	// one of an order not yet confirmed.
	Confirmed *string `json:"confirmed_quantity"`
	// LeadTime is the part of Confirmed that rests on the material's
	// replenishment lead time at the plant (S2j2), nil for none.
	LeadTime *LeadPart `json:"lead_time"`
	// Requested is the day the item itself is asked to be delivered on
	// (V253), nil when it takes its order's (Order.requestedOf).
	Requested       *time.Time `json:"requested_delivery_date"`
	Billed          string     `json:"billed_quantity"`
	Returned        string     `json:"returned_quantity"`
	RemovedInChange *int32     `json:"removed_in_change"`
	// RejectedInChange is the change that rejected the item's undelivered
	// rest (T78f), RejectedQuantity that rest in its unit, RejectionReasonCode
	// its reason's code and RejectionReason the reason's description then,
	// all nil while nothing of it is rejected: its Quantity is then what
	// was delivered of it, and its Net the value of that, while the
	// rejection stands.
	RejectedInChange    *int32  `json:"rejected_in_change"`
	RejectedQuantity    *string `json:"rejected_quantity"`
	RejectionReasonCode *string `json:"rejection_reason_code"`
	RejectionReason     *string `json:"rejection_reason"`
	// RejectionWithdrawal is the withdrawal of that rejection (T78g), nil
	// while none: the item has its quantity and net value of before the
	// rejection again, and the rejection's fields stay as it made them.
	RejectionWithdrawal *RejectionWithdrawal `json:"rejection_withdrawal"`
	Deliveries          []ItemDelivery       `json:"deliveries"`
	Billings            []ItemBilling        `json:"billings"`
	Credits             []ItemCredit         `json:"credits"`
}

// requestedOf is the day the item is asked to be delivered on (V253):
// its own, else the order's, nil when neither asks for one. What the
// availability check confirms of it, its schedule lines and what its
// deliveries take of a later line are judged on this day.
func (o Order) requestedOf(it OrderItem) *time.Time {
	if it.Requested != nil {
		return it.Requested
	}
	return o.DeliveryDate
}

// Standing are the order's items that are not removed (T78e): those its
// net value, its credit check, its delivery and its revenue contract
// take.
func (o Order) Standing() []OrderItem { return standing(o.Items) }

// standing are the items that are not removed (T78e).
func standing(items []OrderItem) []OrderItem {
	out := make([]OrderItem, 0, len(items))
	for _, it := range items {
		if it.RemovedInChange == nil {
			out = append(out, it)
		}
	}
	return out
}

// itemsOf are the order items as document items, in their order.
func itemsOf(ois []OrderItem) []Item {
	out := make([]Item, len(ois))
	for i, it := range ois {
		out[i] = it.Item
	}
	return out
}

// Order is a row of sales.sales_order with its items. Amounts are minor
// units of Currency, whose minor-unit digits are Exponent; Net is the sum
// of the items' net values. QuotationID and QuotationNumber name the
// quotation it was created from, nil for an order created directly.
// CreditBlock is NoBlock, Blocked or Released, the last with who released
// the block, their name as it was then, and when (T77b).
// DeliveryDate is the requested delivery date, nil when none is asked
// for; Changes counts the order's changes; a Cancelled order names its
// reason, who cancelled it and when (T78d).
type Order struct {
	ID             uuid.UUID
	DocumentNumber string
	LegalEntityID  uuid.UUID
	CustomerID     uuid.UUID
	// Parties are its ship-to, bill-to and payer parties (V251), each the
	// customer on an order created before.
	Parties         OrderParties
	QuotationID     *uuid.UUID
	QuotationNumber *string
	OrderDate       time.Time
	Currency        string
	Exponent        int
	PaymentTermCode string
	DeliveryDate    *time.Time
	// PlantID is the plant the order delivers from, nil for none: its
	// items of a material kept in stock are checked for availability
	// there when it is confirmed (S2j).
	PlantID              *uuid.UUID
	Net                  money.Minor
	Status               string
	Changes              int32
	CancellationReason   *string
	CancelledAt          *time.Time
	CancelledBy          *uuid.UUID
	CancelledByName      *string
	CreditBlock          string
	CreditReleasedBy     *uuid.UUID
	CreditReleasedByName *string
	CreditReleasedAt     *time.Time
	// DeliveryBlockCode is the order's delivery block (V259), one of the
	// configuration's, and DeliveryBlock its description when it was set,
	// both nil while it has none: it then takes no delivery.
	DeliveryBlockCode *string
	DeliveryBlock     *string
	// Partial is the order's partial delivery rule (V260; PartialAllowed
	// or PartialItem), its customer's when it was created.
	Partial string
	Items   []OrderItem
	// Headers are the header conditions entered on the order or on its
	// quotation (V266).
	Headers []HeaderCondition
	// PricingDate is the day a repricing (V275) priced the order's items
	// on and later changes price them on, nil for the order's date.
	PricingDate *time.Time
	// Capture is what order capture read, nil for an order created by
	// hand (T90a).
	Capture *Captured
	// SourceNumber is the number the order had in the system it was taken
	// over from (SAP's VBAK-VBELN; V258), nil for an order created here.
	SourceNumber *string
	Version      int32
	CreatedAt    time.Time
	CreatedBy    uuid.UUID
	UpdatedAt    time.Time
	UpdatedBy    uuid.UUID
}

// OrderInput is a sales order as a client sends it: QuotationID alone, or
// LegalEntityID, CustomerID, Currency and Items; PaymentTermCode and
// DeliveryDate, the requested delivery date (T78d), with either.
type OrderInput struct {
	QuotationID     *uuid.UUID
	LegalEntityID   *uuid.UUID
	CustomerID      *uuid.UUID
	Currency        *string
	PaymentTermCode *string
	DeliveryDate    *time.Time
	// PlantID is the plant the order delivers from (S2j), with either.
	PlantID *uuid.UUID
	// DeliveryBlockCode is a delivery block it is created with (V259),
	// with either; nil for none.
	DeliveryBlockCode *string
	// ShipTo, BillTo and Payer are the parties the request names, nil
	// for the default (orderParties; V251), with either.
	ShipTo, BillTo, Payer *uuid.UUID
	Items                 []ItemInput
	// Headers are the header conditions entered with the items (V266).
	Headers []HeaderInput
}

// orderQuery reads orders with their items; extra is further key and
// value pairs of each item, led by a comma. It names the quotation by a
// subquery, not a join: the keyset of the list orders by an unqualified
// id, which a second table with an id would make ambiguous.
func orderQuery(extra string) string {
	return `SELECT o.id, o.document_number, o.legal_entity_id, o.customer_id, COALESCE(o.ship_to_id, o.customer_id),
		COALESCE(o.bill_to_id, o.customer_id), COALESCE(o.payer_id, o.customer_id), o.quotation_id,
		(SELECT q.document_number FROM sales.quotation q WHERE q.tenant_id = o.tenant_id AND q.id = o.quotation_id), o.order_date, o.currency,
		c.exponent, o.payment_term_code, o.requested_delivery_date, o.plant_id, o.net_amount, o.status, o.changes, o.cancellation_reason, o.cancelled_at,
		o.cancelled_by, o.cancelled_by_name, o.credit_block, o.credit_released_by, o.credit_released_by_name, o.credit_released_at, o.delivery_block_code, o.delivery_block,
		o.partial_delivery, ` +
		itemsJSON("sales_order_item", "sales_order_id", "o",
			`, 'delivered_quantity', trim_scale(t.delivered_quantity)::text, 'in_delivery_quantity', trim_scale(t.in_delivery_quantity)::text,
				'confirmed_quantity', trim_scale(t.confirmed_quantity)::text, 'lead_time', CASE WHEN t.lead_time_quantity IS NOT NULL THEN
					json_build_object('quantity', trim_scale(t.lead_time_quantity)::text, 'date', to_char(t.lead_time_date, 'YYYY-MM-DD"T00:00:00Z"'),
					'later', t.lead_time_later) END,
				'requested_delivery_date', to_char(t.requested_delivery_date, 'YYYY-MM-DD"T00:00:00Z"'),
				'billed_quantity', trim_scale(t.billed_quantity)::text,
				'returned_quantity', trim_scale(t.returned_quantity)::text, 'removed_in_change', t.removed_in_change,
				'rejected_in_change', t.rejected_in_change, 'rejected_quantity', trim_scale(t.rejected_quantity)::text,
				'rejection_reason_code', t.rejection_reason_code, 'rejection_reason', t.rejection_reason,
				'rejection_withdrawal', CASE WHEN t.rejection_withdrawn_in_change IS NOT NULL THEN json_build_object('in_change', t.rejection_withdrawn_in_change,
					'at', t.rejection_withdrawn_at, 'by', t.rejection_withdrawn_by, 'by_name', t.rejection_withdrawn_by_name,
					'reason', t.rejection_withdrawal_reason) END`+extra) + `,
		o.header_conditions, o.pricing_date, o.capture, o.source_document_number, o.version, o.created_at, o.created_by, o.updated_at, o.updated_by
	FROM sales.sales_order o JOIN ref.currency c ON c.code = o.currency`
}

// orderSelect is what the API's reads of an order take; publishedSelect
// adds what the other contexts read through Orders: each item's
// deliveries (T78c) and its posted billings (T79b).
var orderSelect, publishedSelect = orderQuery(""), orderQuery(itemDeliveries + itemBillings + itemPostedMemos)

func scanOrder(row pgx.Row) (Order, error) {
	var o Order
	header := []any{&o.ID, &o.DocumentNumber, &o.LegalEntityID, &o.CustomerID, &o.Parties.ShipTo, &o.Parties.BillTo, &o.Parties.Payer,
		&o.QuotationID, &o.QuotationNumber, &o.OrderDate, &o.Currency,
		&o.Exponent, &o.PaymentTermCode, &o.DeliveryDate, &o.PlantID, &o.Net, &o.Status, &o.Changes, &o.CancellationReason, &o.CancelledAt, &o.CancelledBy, &o.CancelledByName,
		&o.CreditBlock, &o.CreditReleasedBy, &o.CreditReleasedByName, &o.CreditReleasedAt, &o.DeliveryBlockCode, &o.DeliveryBlock, &o.Partial}
	err := row.Scan(append(header, &o.Items, &o.Headers, &o.PricingDate, &o.Capture, &o.SourceNumber, &o.Version, &o.CreatedAt, &o.CreatedBy, &o.UpdatedAt, &o.UpdatedBy)...)
	return o, errs.Wrapf(err, "scan sales order")
}

// loadOrder reads an order whatever its company, forUpdate under its row
// lock (ADR-0008); order applies company access. The lock is taken by a
// statement of its own and the order read by the next: a statement that
// waits for the lock sees the order's row as the other transaction left
// it, but its items as they were when it began (read committed), and
// what is open of an item, to deliver or to bill, must be judged on what
// the other left.
func loadOrder(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (Order, error) {
	if forUpdate {
		if _, err := tx.Exec(ctx, `SELECT FROM sales.sales_order WHERE id = $1 FOR UPDATE`, id); err != nil {
			return Order{}, fmt.Errorf("sales: lock sales order %s: %w", id, err)
		}
	}
	o, err := scanOrder(tx.QueryRow(ctx, orderSelect+` WHERE o.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, problem.NotFoundOf("sales order")
	}
	if err != nil {
		return Order{}, fmt.Errorf("sales: read sales order %s: %w", id, err)
	}
	return o, nil
}

// order reads an order of a legal entity the caller may act in, forUpdate
// under its row lock; another's is not found, so ids cannot be probed
// (04 §4.9).
func order(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (Order, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return Order{}, fmt.Errorf("sales: company access for sales order %s: %w", id, err)
	}
	o, err := loadOrder(ctx, tx, id, forUpdate)
	if err == nil && !access.Allows(o.LegalEntityID) {
		return Order{}, problem.NotFoundOf("sales order")
	}
	return o, err
}

// GetOrder returns a sales order of a legal entity the caller may act in.
func GetOrder(ctx context.Context, id uuid.UUID) (Order, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Order{}, err
	}
	return order(ctx, tx, id, false)
}

// Orders is the sales context's published read of sales orders (ADR-0067
// §5), in the request's transaction, as procurement.Orders is for
// payables: what revenue recognition reads (T81a).
type Orders struct{}

// Order returns the sales order with its items, each with its deliveries
// by date (T78c) and its posted billings by posting date (T79b), or
// ok = false when there is none. Company access is not
// applied: callers apply it where it matters.
func (Orders) Order(ctx context.Context, id uuid.UUID) (Order, bool, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Order{}, false, err
	}
	o, err := scanOrder(tx.QueryRow(ctx, publishedSelect+` WHERE o.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, false, nil
	}
	if err != nil {
		return Order{}, false, fmt.Errorf("sales: read sales order %s: %w", id, err)
	}
	return o, true, nil
}

// Shared is Order under a share lock on the order's row (ADR-0008),
// which the revenue context reads an order with before it makes or
// follows the order's contract (ADR-0068, As built T81e): a change or
// cancellation of the order, which holds the row FOR UPDATE, waits for
// the contract's transaction, and the contract's reading waits for the
// change and reads the order as it was left, whose event the contract
// then follows. The lock is taken by a statement of its own, for the
// reason loadOrder takes its own.
func (o Orders) Shared(ctx context.Context, id uuid.UUID) (Order, bool, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Order{}, false, err
	}
	if _, err := tx.Exec(ctx, `SELECT FROM sales.sales_order WHERE id = $1 FOR SHARE`, id); err != nil {
		return Order{}, false, fmt.Errorf("sales: share lock on sales order %s: %w", id, err)
	}
	return o.Order(ctx, id)
}

// ordered is what a new order is made of, from its quotation or from the
// request: its company, its customer, its currency and date, its items
// with their sum, and the request's field that names the customer.
type ordered struct {
	doc           document
	customer      uuid.UUID
	customerField string
	quotation     *uuid.UUID
	items         []Item
	headers       []HeaderCondition
	net           money.Minor
}

// MakeOrder creates a sales order (ADR-0067 §5): from an accepted
// quotation, whose company, customer, currency and items it copies as
// they were offered, or directly from items checked and priced as a
// quotation's. The customer has its data in the company; the order's
// payment term is the one given, else the customer's. It is a draft,
// dated the company's date today, numbered from the company's sales_order
// range of that date's fiscal year, and blocked for delivery with the
// block given, a configured one (V259; 422 sales.unknown_delivery_block).
// It takes the partial delivery rule of the customer's sales data in the
// company, allowed without sales data (V260). It publishes SalesOrderChanged with its audit record. Nothing is
// posted.
func (e *Endpoints) MakeOrder(ctx context.Context, in OrderInput) (Order, error) {
	block, err := e.deliveryBlock(ctx, in.DeliveryBlockCode)
	if err != nil {
		return Order{}, err
	}
	return e.makeOrder(ctx, in, nil, block)
}

// makeOrder is MakeOrder, for an order capture read with what it read
// (nil: an order created by hand), blocked for delivery with block (none:
// a captured order, which names no block).
func (e *Endpoints) makeOrder(ctx context.Context, in OrderInput, captured *Captured, block heldBlock) (Order, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Order{}, err
	}
	src, err := e.source(ctx, tx, in)
	if err != nil {
		return Order{}, err
	}
	customer, err := e.orderCustomer(ctx, src)
	if err != nil {
		return Order{}, err
	}
	term, err := e.paymentTerm(ctx, in.PaymentTermCode, customer)
	if err != nil {
		return Order{}, err
	}
	parties, err := e.orderParties(ctx, tx, src.doc.le, src.customer, in)
	if err != nil {
		return Order{}, err
	}
	if err := deliveryDateFrom("requested_delivery_date", in.DeliveryDate, src.doc.date); err != nil {
		return Order{}, err
	}
	dates, err := itemDates("items", in.Items, src.doc.date)
	if err != nil {
		return Order{}, err
	}
	o, err := e.insertOrder(ctx, tx, p, newOrder{src: src, term: term, delivery: in.DeliveryDate, captured: captured, block: block, parties: parties, dates: dates})
	if err != nil {
		return Order{}, err
	}
	return o, recordOrder(ctx, "sales.sales_order.create", o, src.doc.le, customer.Number, nil, nil, created(in, src))
}

// newOrder is a new draft order's row: what it is made of, its payment
// term and requested delivery date, what capture read (nil: an order
// not captured), its delivery block (V259), its parties (V251) and the
// number it had in the system it was taken over from (nil: an order
// created here; V258) and its items' own requested delivery dates by
// place (V253; nil: none, as for an order taken over).
type newOrder struct {
	src      ordered
	term     string
	delivery *time.Time
	captured *Captured
	block    heldBlock
	parties  OrderParties
	source   *string
	dates    []*time.Time
}

// insertOrder writes a new draft order with its items, numbered from the
// company's sales_order range of the order date's fiscal year, and reads
// it back.
func (e *Endpoints) insertOrder(ctx context.Context, tx pgx.Tx, p reqctx.Principal, n newOrder) (Order, error) {
	src := n.src
	number, err := e.number(ctx, src.doc.le.ID, OrderRange, src.doc.date)
	if err != nil {
		return Order{}, err
	}
	id := uuid.Must(uuid.NewV7())
	var upload *uuid.UUID
	if n.captured != nil {
		upload = &n.captured.UploadID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_id, order_date,
			currency, payment_term_code, net_amount, status, capture_upload_id, capture, created_by, updated_by, requested_delivery_date, plant_id,
			header_conditions, delivery_block_code, delivery_block, partial_delivery, ship_to_id, bill_to_id, payer_id, source_document_number)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $14, $15, $16, $17, $18, $19,
			coalesce((SELECT d.partial_delivery FROM sales.customer_sales_data d WHERE d.legal_entity_id = $4 AND d.customer_id = $5), 'allowed'),
			$20, $21, $22, $23)`,
		p.TenantID, id, number, src.doc.le.ID, src.customer, src.quotation, src.doc.date, src.doc.currency, n.term, src.net, Draft, upload, n.captured,
		p.ID, n.delivery, unitID(src.doc.plant), src.headers, n.block.code, n.block.description, n.parties.ShipTo, n.parties.BillTo, n.parties.Payer,
		n.source); err != nil {
		return Order{}, fmt.Errorf("sales: insert sales order %s: %w", id, err)
	}
	if err := insertItems(ctx, tx, "sales_order_item", "sales_order_id", p.TenantID, id, src.items, n.dates); err != nil {
		return Order{}, err
	}
	return loadOrder(ctx, tx, id, false)
}

// created is the audit detail an order's creation adds: the plant it
// delivers from and whether it defaulted to the company's only plant, and
// its items' default jurisdictions (jurisdictionDefaults).
func created(in OrderInput, src ordered) map[string]any {
	extra := map[string]any{"plant_id": unitID(src.doc.plant), "plant_defaulted": in.PlantID == nil && src.doc.plant != nil}
	if defaults := jurisdictionDefaults(src.items); defaults != nil {
		extra["tax_jurisdiction_defaults"] = defaults
	}
	return extra
}

// source resolves what the order is made of: its quotation's, or the
// request's own company, customer, currency and items, never a mix (422
// sales.quotation_or_items naming the field given or missing); header
// conditions (V266) are the quotation's, or those the request enters with
// its items.
func (e *Endpoints) source(ctx context.Context, tx pgx.Tx, in OrderInput) (ordered, error) {
	given := []struct {
		field string
		set   bool
	}{{"legal_entity_id", in.LegalEntityID != nil}, {"customer_id", in.CustomerID != nil}, {"currency", in.Currency != nil}, {"items", in.Items != nil}}
	for _, g := range given {
		switch {
		case in.QuotationID != nil && g.set:
			return ordered{}, problem.Invalid("sales.quotation_or_items", g.field,
				"An order from a quotation takes its company, customer, currency and items from the quotation; the request names none of them.")
		case in.QuotationID == nil && !g.set:
			return ordered{}, problem.Invalid("sales.quotation_or_items", g.field,
				"An order is created from a quotation (quotation_id) or directly, with legal_entity_id, customer_id, currency and items.")
		}
	}
	if in.QuotationID != nil {
		if len(in.Headers) > 0 {
			return ordered{}, problem.Invalid("sales.quotation_or_items", "header_conditions",
				"An order from a quotation takes its header conditions from the quotation; the request names none.")
		}
		src, err := e.fromQuotation(ctx, tx, *in.QuotationID)
		if err != nil {
			return ordered{}, err
		}
		if src.doc.plant, err = e.orderPlant(ctx, in.PlantID, src.doc.le); err != nil {
			return ordered{}, err
		}
		return src, e.quotedPlantStatus(ctx, src)
	}
	le, err := e.company(ctx, *in.LegalEntityID)
	if err != nil {
		return ordered{}, err
	}
	doc, err := e.document(ctx, tx, le, *in.CustomerID, *in.Currency)
	if err != nil {
		return ordered{}, err
	}
	if doc.plant, err = e.orderPlant(ctx, in.PlantID, le); err != nil {
		return ordered{}, err
	}
	items, headers, net, err := e.headedItems(ctx, tx, doc, in.Items, in.Headers)
	if err != nil {
		return ordered{}, err
	}
	return ordered{doc: doc, customer: *in.CustomerID, customerField: "customer_id", items: items, headers: headers, net: net}, nil
}

// fromQuotation is the order an accepted quotation gives: its company,
// customer, currency and items as they were offered and stand after its
// last revision, numbered from 1 (renumbered; T78a2), dated the company's
// date today, each item checked again on that date (orderableOn). The
// quotation is read under its row lock, so two requests for the same
// quotation's order wait for one another and the second finds the
// first's (409 sales.quotation_ordered); one that the customer did not
// accept gives none (409 sales.quotation_not_accepted). A quotation the
// caller cannot read is a wrong reference (422 naming quotation_id).
func (e *Endpoints) fromQuotation(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ordered, error) {
	q, err := quotation(ctx, tx, id, true)
	if err != nil {
		return ordered{}, problem.Reference(err, "quotation_id", "quotation", "no quotation with this id that you can access")
	}
	if q.Status != Accepted {
		return ordered{}, problem.Conflict("sales.quotation_not_accepted",
			"Quotation "+q.DocumentNumber+" is "+q.Status+"; an order is created from a quotation the customer accepted.")
	}
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM sales.sales_order WHERE quotation_id = $1)`, id).Scan(&taken); err != nil {
		return ordered{}, fmt.Errorf("sales: find the order of quotation %s: %w", id, err)
	}
	if taken {
		return ordered{}, quotationOrdered()
	}
	le, _, err := e.LegalEntities.Entity(ctx, q.LegalEntityID) // a stored quotation's legal entity exists
	if err != nil {
		return ordered{}, fmt.Errorf("sales: company of quotation %s: %w", id, err)
	}
	day, err := e.today(ctx, le.Code)
	if err != nil {
		return ordered{}, err
	}
	if err := e.orderableOn(ctx, q, day.Date); err != nil {
		return ordered{}, err
	}
	return ordered{doc: document{le: le, customer: q.CustomerID, currency: q.Currency, exp: q.Exponent, date: day.Date, zone: day.Zone}, customer: q.CustomerID, customerField: "quotation_id",
		quotation: &q.ID, items: renumbered(q.Items), headers: q.Headers, net: q.Net}, nil
}

// orderableOn refuses an order from the quotation dated date one of
// whose items can no longer be ordered on that date (422
// sales.quotation_item_not_orderable naming quotation_id, with the item in
// the message): recheck's rules, as an item entered directly is checked on
// the order's date (itemCheck; ADR-0067 §4). The quotation's items were
// checked on its own date, and the configuration may have changed since.
// Their prices and emirates stay as offered (ADR-0067 As built, the
// emirate on a sales item).
func (e *Endpoints) orderableOn(ctx context.Context, q Quotation, date time.Time) error {
	c := e.newRecheck(q.LegalEntityID, date, "quotation "+q.ID.String())
	for _, it := range q.Items {
		why, err := c.item(ctx, it.ItemNo, it)
		if err != nil {
			return err
		}
		if why != "" {
			return problem.Invalid("sales.quotation_item_not_orderable", "quotation_id", fmt.Sprintf(
				"Item %d of quotation %s cannot be ordered on %s: %s.", it.ItemNo, q.DocumentNumber, date.Format(time.DateOnly), why))
		}
	}
	return nil
}

// orderCustomer is the order's customer with its data in the company,
// which a sales order requires as a receivables document does (ADR-0067
// §4; ADR-0063 §3): one that is unknown is a wrong reference, and one that
// is not active, no longer a customer, without company data there or
// blocked for posting is refused, 422 sales.customer_not_usable, naming
// the request's field that named the customer.
func (e *Endpoints) orderCustomer(ctx context.Context, src ordered) (partner.Customer, error) {
	c, ok, err := e.CustomerData.Customer(ctx, src.customer, src.doc.le.ID)
	if err != nil {
		return partner.Customer{}, fmt.Errorf("sales: customer %s of a sales order: %w", src.customer, err)
	}
	if !ok {
		return partner.Customer{}, problem.ReferenceNotFound(src.customerField, "business partner", "no business partner with this id")
	}
	if why := c.Usable(); why != "" {
		return partner.Customer{}, problem.Invalid("sales.customer_not_usable", src.customerField, "The customer cannot be sold to: "+why+".")
	}
	return c, nil
}

// paymentTerm is the order's payment term: the one given, which must be
// configured (422 sales.unknown_payment_term naming payment_term_code),
// else the customer's in the company.
func (e *Endpoints) paymentTerm(ctx context.Context, given *string, customer partner.Customer) (string, error) {
	if given == nil {
		return customer.PaymentTermCode, nil
	}
	_, ok, err := e.Terms.PaymentTerm(ctx, *given)
	if err != nil {
		return "", fmt.Errorf("sales: payment term %s: %w", *given, err)
	}
	if !ok {
		return "", problem.Invalid("sales.unknown_payment_term", "payment_term_code", "Payment term "+*given+" is not configured.")
	}
	return *given, nil
}

// ConfirmOrder confirms a draft order, once (ADR-0067 §5). The order's
// row is read FOR UPDATE and only a draft is confirmed (ADR-0008): a
// second confirmation waits for the first and is then refused, 409
// sales.invalid_status. The order's gross value is checked against the
// customer's credit limit (creditCheck; ADR-0066, As built T77b): an
// order over it is confirmed all the same, with a credit block. An order
// with a plant has its items of a material kept in stock confirmed as far
// as the plant has them available (availability; S2j), after the credit
// check, whose lock on the customer comes before the check's locks. The new
// status with the block, its audit record, SalesOrderChanged and, for a
// blocked order, SalesOrderCreditBlocked are written in the request's
// transaction.
func (e *Endpoints) ConfirmOrder(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (Order, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Order{}, err
	}
	o, err := order(ctx, tx, id, true)
	if err != nil {
		return Order{}, err
	}
	if err := ifMatch(o.Version); err != nil {
		return Order{}, err
	}
	if o.Status != Draft {
		return Order{}, problem.Conflict("sales.invalid_status", "Sales order "+o.DocumentNumber+" is "+o.Status+"; only a draft is confirmed.")
	}
	if err := e.plantRequired(ctx, o); err != nil {
		return Order{}, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, o.LegalEntityID) // a stored order's legal entity exists
	if err != nil {
		return Order{}, fmt.Errorf("sales: company of sales order %s: %w", id, err)
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{o.CustomerID})
	if err != nil {
		return Order{}, fmt.Errorf("sales: customer of sales order %s: %w", id, err)
	}
	check, err := e.creditCheck(ctx, tx, o, le)
	if err != nil {
		return Order{}, err
	}
	block := check.record(clock.Now(e.Now)) // a blocked order records its block (As built T77e)
	if _, err := tx.Exec(ctx, `UPDATE sales.sales_order SET status = $2, credit_block = $4, credit_blocked_at = $5, credit_block_gross = $6,
			credit_block_gross_local = $7, version = version + 1, updated_by = $3 WHERE id = $1`,
		id, Confirmed, p.ID, check.block, block.at, block.gross, block.local); err != nil {
		return Order{}, fmt.Errorf("sales: mark sales order %s confirmed: %w", id, err)
	}
	promises, err := e.availability(ctx, tx, o, le, o.Items, func(OrderItem, bool) bool { return true })
	if err != nil {
		return Order{}, err
	}
	confirmed, err := loadOrder(ctx, tx, id, false)
	if err != nil {
		return Order{}, err
	}
	before := Draft
	var extra map[string]any
	if checked := promised(promises, o.PlantID); checked != nil {
		extra = map[string]any{"availability": checked}
	}
	return confirmed, recordOrder(ctx, "sales.sales_order.confirm", confirmed, le, names[o.CustomerID].Number, &before, &check, extra)
}

// recordOrder adds the audit record of an order's change and publishes
// SalesOrderChanged in the same transaction (ADR-0007, ADR-0011); before
// is its status before, nil when it had none. The event names the
// customer by id and number, never by name (product owner, 2026-11-05),
// and carries the net value, not the items. check is the credit check of
// a confirmation, of a change or at a delivery, nil otherwise: the audit
// record says what was checked, and an order it blocked that was not
// blocked is published as SalesOrderCreditBlocked too. extra is more the
// audit record says (a change's number, a cancellation's reason), nil
// for nothing more.
func recordOrder(ctx context.Context, action string, o Order, le tenancy.Entity, customerNumber string, before *string, check *checked,
	extra map[string]any) error {
	net := money.EventAmount(o.Net, o.Currency, o.Exponent)
	var delivery *string
	if o.DeliveryDate != nil {
		day := o.DeliveryDate.Format(time.DateOnly)
		delivery = &day
	}
	payload := map[string]any{"sales_order_id": o.ID, "document_number": o.DocumentNumber, "legal_entity_id": o.LegalEntityID,
		"legal_entity_code": le.Code, "customer_id": o.CustomerID, "customer_number": customerNumber, "quotation_id": o.QuotationID,
		"order_date": o.OrderDate.Format(time.DateOnly), "payment_term_code": o.PaymentTermCode, "net_amount": net,
		"status": o.Status, "status_before": before, "credit_block": o.CreditBlock, "version": o.Version, "changes": o.Changes,
		"requested_delivery_date": delivery, "delivery_block_code": o.DeliveryBlockCode, "ship_to_id": o.Parties.ShipTo, "bill_to_id": o.Parties.BillTo,
		"payer_id": o.Parties.Payer}
	detail := map[string]any{"document_number": o.DocumentNumber, "customer_id": o.CustomerID, "quotation_id": o.QuotationID, "status": o.Status,
		"status_before": before, "payment_term_code": o.PaymentTermCode, "net_amount": net, "items": len(standing(o.Items)), "credit_block": o.CreditBlock,
		"requested_delivery_date": delivery, "delivery_block_code": o.DeliveryBlockCode, "ship_to_id": o.Parties.ShipTo, "bill_to_id": o.Parties.BillTo,
		"payer_id": o.Parties.Payer}
	for k, v := range extra {
		detail[k] = v
	}
	if o.Capture != nil {
		detail["capture_upload_id"] = o.Capture.UploadID
	}
	events := []outbox.Event{{Context: "sales", Name: "sales_order_changed", AggregateType: "sales.sales_order", AggregateID: o.ID, Payload: payload}}
	if check != nil {
		detail["credit_check"] = check.detail(le)
		if check.blocks() {
			events = append(events, check.blockedEvent(o, le, customerNumber))
		}
	}
	if err := audit.Record(ctx, action, "sales.sales_order", o.ID, detail, events...); err != nil {
		return fmt.Errorf("sales: record %s of sales order %s: %w", action, o.ID, err)
	}
	return nil
}
