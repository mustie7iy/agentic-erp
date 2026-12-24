package sales

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The statuses of a billing document: created, then posted once as a
// customer invoice (T79b; ADR-0067 §9); either is Cancelled once (T79c).
const (
	Created = "created"
	Posted  = "posted"
)

func init() {
	// CancelOrder refuses it first under the order's row lock (taken); the
	// database's answer should one pass it (migration 000642).
	problem.RegisterConstraint("sales_order_cancelled_unbilled", func() *problem.Problem {
		return problem.Conflict("sales.order_delivered", "A sales order with something billed is not cancelled.")
	})
}

// BillingRange is the document type billing documents draw their numbers
// from (configuration number_ranges).
const BillingRange = "billing_document"

// BillingItem is an item of a billing document: the quantity billed of
// the order item OrderItemNo and its amount, with what the order item
// names and its price, account and tax code.
type BillingItem struct {
	Item
	OrderItemNo int32 `json:"order_item_no"`
	// Credited is the net amount the posted credit memo requests credited
	// of the item (T85d); a debit memo request (V302) credits nothing.
	Credited money.Minor `json:"credited_amount"`
}

// BillingDocument is a row of sales.billing_document with its items: what
// is billed of one sales order (ADR-0067 §9). Amounts are minor units of
// Currency, whose minor-unit digits are Exponent; Net is the sum of the
// items' amounts. OrderNumber and PaymentTermCode are the order's. Once
// posted it names the date it posted on, the customer invoice it posted
// as, by id and number, and the journal entry that invoice posted (T79b);
// they are nil until then.
type BillingDocument struct {
	ID             uuid.UUID
	DocumentNumber string
	LegalEntityID  uuid.UUID
	CustomerID     uuid.UUID
	// BillTo is the party the document is addressed to and Payer the one
	// its customer invoice, the open item, is posted to: its order's
	// (V251 billing; ADR-0067 As built V251 billing), the customer for a
	// document stored without them.
	BillTo, Payer   uuid.UUID
	OrderID         uuid.UUID
	OrderNumber     string
	PaymentTermCode string
	BillingDate     time.Time
	// TaxDate is the date of supply the company's tax date rule gave when
	// the document was created, which its customer invoice takes (V294);
	// SupplyDate the first goods issue or delivery of what it bills, nil
	// when it bills nothing delivered; TaxDateWarnings what the rule
	// warned of. A document created before V294 has its billing date, no
	// supply date and no warning.
	TaxDate         time.Time
	SupplyDate      *time.Time
	TaxDateWarnings []TaxDateWarning
	Currency        string
	Exponent        int
	Net             money.Minor
	Status          string
	PostingDate     *time.Time
	InvoiceID       *uuid.UUID
	InvoiceNumber   *string
	EntryYear       *int16
	EntryID         *uuid.UUID
	// Cancellation is the document's cancellation, nil unless it is
	// Cancelled (T79c).
	Cancellation *BillingCancellation
	Items        []BillingItem
	Version      int32
	CreatedAt    time.Time
	CreatedBy    uuid.UUID
	UpdatedAt    time.Time
	UpdatedBy    uuid.UUID
}

// BillingInput is a billing document as a client sends it: the order to
// bill and, optionally, the billing date.
type BillingInput struct {
	OrderID uuid.UUID
	Date    *time.Time
}

// billingSelect names the order by subqueries, not a join, for the
// reason orderSelect names the quotation by one. An item reads what it
// names, its account and tax code from the order's item, which nothing
// changes, and its price, the price's source and the conditions applied
// to it as they were when it was billed (migration 000356), since an
// order item's price changes once nothing of it is billed (T78d): the
// conditions are the order item's, for its whole quantity, and add up to
// its net value then, of which this item's amount is the share billed.
const billingSelect = `SELECT b.id, b.document_number, b.legal_entity_id, b.customer_id, coalesce(b.bill_to_id, b.customer_id),
		coalesce(b.payer_id, b.customer_id), b.sales_order_id,
		(SELECT o.document_number FROM sales.sales_order o WHERE o.tenant_id = b.tenant_id AND o.id = b.sales_order_id),
		(SELECT o.payment_term_code FROM sales.sales_order o WHERE o.tenant_id = b.tenant_id AND o.id = b.sales_order_id),
		b.billing_date, coalesce(b.tax_date, b.billing_date), b.supply_date, b.tax_date_warnings, b.currency, c.exponent, b.net_amount, b.status, b.posting_date, b.customer_invoice_id, b.customer_invoice_number,
		b.journal_entry_year, b.journal_entry_id,
		(SELECT json_agg(json_build_object('item_no', i.item_no, 'item_key', t.item_key, 'material_id', t.material_id, 'description', t.description,
			'quantity', trim_scale(i.quantity)::text, 'unit', t.uom_code, 'unit_price', i.unit_price, 'price_unit', i.price_unit,
			'price_source', i.price_source, 'conditions', i.conditions, 'net_amount', i.net_amount, 'account_id', t.account_id, 'tax_code', t.tax_code,
			'tax_jurisdiction', t.tax_jurisdiction, 'billing_basis', t.billing_basis, 'order_item_no', i.order_item_no,
			'credited_amount', (SELECT coalesce(sum(c.net_amount), 0) FROM sales.credit_memo_request_item c JOIN sales.credit_memo_request r
				ON r.tenant_id = c.tenant_id AND r.id = c.request_id
				WHERE c.tenant_id = i.tenant_id AND c.billing_document_id = i.billing_document_id AND c.billing_item_no = i.item_no AND r.status = 'posted'
					AND r.kind = 'credit_memo')) ORDER BY i.item_no)
		 FROM sales.billing_document_item i JOIN sales.sales_order_item t ON t.tenant_id = i.tenant_id AND t.sales_order_id = i.sales_order_id
			AND t.item_no = i.order_item_no
		 WHERE i.tenant_id = b.tenant_id AND i.billing_document_id = b.id),
		(SELECT json_build_object('id', x.id, 'document_number', x.document_number,
			'cancellation_date', to_char(x.cancellation_date, 'YYYY-MM-DD"T00:00:00Z"'), 'reason', x.reason,
			'customer_invoice_id', x.customer_invoice_id, 'customer_invoice_number', x.customer_invoice_number,
			'journal_entry_year', x.journal_entry_year, 'journal_entry_id', x.journal_entry_id, 'created_at', x.created_at, 'created_by', x.created_by)
		 FROM sales.billing_cancellation x WHERE x.tenant_id = b.tenant_id AND x.billing_document_id = b.id),
		b.version, b.created_at, b.created_by, b.updated_at, b.updated_by
	FROM sales.billing_document b JOIN ref.currency c ON c.code = b.currency`

func scanBilling(row pgx.Row) (BillingDocument, error) {
	var b BillingDocument
	err := row.Scan(&b.ID, &b.DocumentNumber, &b.LegalEntityID, &b.CustomerID, &b.BillTo, &b.Payer, &b.OrderID, &b.OrderNumber, &b.PaymentTermCode, &b.BillingDate,
		&b.TaxDate, &b.SupplyDate, &b.TaxDateWarnings, &b.Currency, &b.Exponent, &b.Net, &b.Status, &b.PostingDate, &b.InvoiceID, &b.InvoiceNumber, &b.EntryYear, &b.EntryID, &b.Items, &b.Cancellation, &b.Version, &b.CreatedAt, &b.CreatedBy, &b.UpdatedAt, &b.UpdatedBy)
	return b, errs.Wrapf(err, "scan billing document")
}

// GetBilling returns a billing document of a legal entity the caller may
// act in; another's is not found, so ids cannot be probed (04 §4.9).
func GetBilling(ctx context.Context, id uuid.UUID) (BillingDocument, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return BillingDocument{}, err
	}
	return billing(ctx, tx, id, false)
}

// billing reads a billing document of a legal entity the caller may act
// in, forUpdate under its row lock (stored).
func billing(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (BillingDocument, error) {
	return stored[BillingDocument]{what: "billing document", table: "billing_document", query: billingSelect + ` WHERE b.id = $1`, scan: scanBilling,
		company: func(b BillingDocument) uuid.UUID { return b.LegalEntityID }}.read(ctx, tx, id, forUpdate)
}

// CreateBilling creates a billing document for a sales order (ADR-0067
// §9): each of its items bills what is delivered of an order item, or
// what is ordered of one billed as ordered (V287), and not yet billed, at
// the order's price (billable). The order's row is
// read FOR UPDATE (ADR-0008), so two requests for one order, or one and
// a delivery, wait for one another and no quantity is billed twice. An
// order the caller cannot read is a wrong reference (422 naming
// sales_order_id); one with nothing to bill is refused (422
// sales.nothing_to_bill), as is one whose item can no longer be billed
// (billableOn). The document is created `created`, dated the billing
// date given, else the company's date today, numbered from the company's
// billing_document range of that date's fiscal year, addressed to the
// order's bill-to party and to be posted to its payer (V251 billing),
// which the database holds to the order's. The database adds
// each quantity to the order item's billed quantity and moves the
// order's version (migration 000293). The audit record and
// BillingDocumentChanged are written in the request's transaction.
// Nothing is posted: PostBilling posts it.
func (e *Endpoints) CreateBilling(ctx context.Context, in BillingInput) (BillingDocument, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return BillingDocument{}, err
	}
	o, err := order(ctx, tx, in.OrderID, true)
	if err != nil {
		return BillingDocument{}, problem.Reference(err, "sales_order_id", "sales order", "no sales order with this id that you can access")
	}
	le, _, err := e.LegalEntities.Entity(ctx, o.LegalEntityID) // a stored order's legal entity exists
	if err != nil {
		return BillingDocument{}, fmt.Errorf("sales: company of sales order %s: %w", o.ID, err)
	}
	date, err := e.billingDate(ctx, le.Code, in.Date)
	if err != nil {
		return BillingDocument{}, err
	}
	items, err := billable(ctx, tx, o)
	if err != nil {
		return BillingDocument{}, err
	}
	dating, err := e.dateTax(ctx, tx, le.Code, o, items, date)
	if err != nil {
		return BillingDocument{}, err
	}
	if err := e.billableBy(ctx, o, items, date, dating.date); err != nil {
		return BillingDocument{}, err
	}
	number, err := e.number(ctx, le.ID, BillingRange, date)
	if err != nil {
		return BillingDocument{}, err
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{o.CustomerID, o.Parties.BillTo, o.Parties.Payer})
	if err != nil {
		return BillingDocument{}, fmt.Errorf("sales: customer and parties of sales order %s: %w", o.ID, err)
	}
	b, err := insertBilling(ctx, tx, p, o, number, date, dating, items)
	if err != nil {
		return BillingDocument{}, err
	}
	return b, recordBilling(ctx, b, le, names)
}

// billingDate is the billing date given, else the company's date today
// in its time zone (product owner 2026-10-31).
func (e *Endpoints) billingDate(ctx context.Context, company string, given *time.Time) (time.Time, error) {
	if given != nil {
		return *given, nil
	}
	day, err := e.today(ctx, company)
	if err != nil {
		return time.Time{}, err
	}
	return day.Date, nil
}

// billable are the items a billing document of the order takes now, by
// the order's item number, numbered from 1: for each order item, what it
// can be billed up to (billableUpTo) less the quantity earlier documents
// billed, when there is some: what is delivered of it, or what is ordered
// for an item billed as ordered (V287). An item's amount is the order
// item's net value × the quantity billed so far, this document included,
// ÷ the quantity ordered, rounded half away from zero, less what earlier
// documents billed of it: the documents of a fully billed item add up to
// its net value to the minor unit, the last taking the remainder. A
// quantity whose amount rounds to zero is left for a later document, so
// every item of a document has an amount. An order with nothing to bill
// is refused (422 sales.nothing_to_bill naming sales_order_id), or, when
// its credit block holds back an item billed as ordered, 409
// sales.order_credit_blocked, as its delivery would be. The order is read
// under its row lock.
func billable(ctx context.Context, tx pgx.Tx, o Order) ([]BillingItem, error) {
	earlier, err := billedAmounts(ctx, tx, o.ID)
	if err != nil {
		return nil, err
	}
	var items []BillingItem
	blocked := false
	for _, it := range o.Standing() {
		upTo, held := it.billableUpTo(o)
		billed := money.ParseRat(it.Billed)
		blocked = blocked || held && money.ParseRat(it.Quantity).Cmp(billed) > 0
		open := new(big.Rat).Sub(upTo, billed)
		amount := it.valueOf(upTo) - earlier[it.ItemNo]
		if open.Sign() <= 0 || amount <= 0 {
			continue
		}
		item := it.Item
		item.ItemNo, item.Quantity, item.Net = int32(len(items)+1), money.PlainQuantity(open), amount
		items = append(items, BillingItem{Item: item, OrderItemNo: it.ItemNo})
	}
	switch {
	case len(items) > 0:
		return items, nil
	case blocked:
		return nil, problem.Conflict("sales.order_credit_blocked", "Sales order "+o.DocumentNumber+
			" is blocked for credit; its items billed as ordered are billed once its credit block is released.")
	}
	return nil, problem.Invalid("sales.nothing_to_bill", "sales_order_id", "Sales order "+o.DocumentNumber+
		" has nothing to bill: a billing document bills what is delivered of its items, or ordered of those billed as ordered, and not yet billed.")
}

// billableUpTo is the quantity of the item billed once a billing document
// bills what it can of it now: what is delivered of it, or, for an item
// billed as ordered (V287) of a confirmed order, what is ordered, with no
// delivery. An order blocked for credit bills such an item only as far
// as it is delivered, as nothing more of it is delivered until the block
// is released (ADR-0066, As built T77b): held reports that.
func (it OrderItem) billableUpTo(o Order) (upTo *big.Rat, held bool) {
	delivered := money.ParseRat(it.Delivered)
	switch {
	case it.BillingBasis != ByOrder || o.Status != Confirmed:
		return delivered, false
	case o.CreditBlock == Blocked:
		return delivered, true
	}
	return money.ParseRat(it.Quantity), false
}

// valueOf is what q of the item is worth: its net value × q ÷ its
// quantity, rounded half away from zero. It is how a billing document
// values the quantity delivered (billable) and what an item keeps of its
// value when its rest is rejected (T78f). q is at most the item's
// quantity (sales_order_item_quantities), so the value is at most its net
// value, which is in range.
func (it OrderItem) valueOf(q *big.Rat) money.Minor {
	value, _ := money.Share(it.Net, q, money.ParseRat(it.Quantity)) // in range, and the quantity positive (sales_order_item_quantities): see above
	return value
}

// billedAmounts are the amounts earlier billing documents that are not
// cancelled billed of each of the order's items, by the order's item
// number (T79c: a cancelled document's quantities are billable again).
func billedAmounts(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) (map[int32]money.Minor, error) {
	rows, _ := tx.Query(ctx, `SELECT i.order_item_no, sum(i.net_amount)::bigint FROM sales.billing_document_item i
		JOIN sales.billing_document b ON b.tenant_id = i.tenant_id AND b.id = i.billing_document_id
		WHERE i.sales_order_id = $1 AND b.status <> $2 GROUP BY i.order_item_no ORDER BY i.order_item_no`, orderID, Cancelled)
	out := map[int32]money.Minor{}
	var no int32
	var amount money.Minor
	_, err := pgx.ForEachRow(rows, []any{&no, &amount}, func() error { out[no] = amount; return nil })
	if err != nil {
		return nil, fmt.Errorf("sales: read what is billed of sales order %s: %w", orderID, err)
	}
	return out, nil
}

// billableBy refuses a billing document of the order dated date whose
// items cannot be billed on that date or, when it is earlier, on its tax
// date (billableOn): their codes' rates are the tax date's (V294).
func (e *Endpoints) billableBy(ctx context.Context, o Order, items []BillingItem, date, taxDate time.Time) error {
	if err := e.billableOn(ctx, o, items, date); err != nil || taxDate.Equal(date) {
		return err
	}
	return e.billableOn(ctx, o, items, taxDate)
}

// billableOn refuses a billing document of the order one of whose items
// can no longer be billed on date, its billing or its tax date (422
// sales.order_item_not_billable naming sales_order_id, with the order
// item in the message): recheck's rules. An order's items were checked when they were
// entered, on the order's or the quotation's date, and are not changed in
// the first version, so such an order cannot be billed on that date; the
// document is refused here rather than created and never posted.
func (e *Endpoints) billableOn(ctx context.Context, o Order, items []BillingItem, date time.Time) error {
	c := e.newRecheck(o.LegalEntityID, date, "sales order "+o.ID.String())
	for _, it := range items {
		why, err := c.item(ctx, it.OrderItemNo, it.Item)
		if err != nil {
			return err
		}
		if why != "" {
			return problem.Invalid("sales.order_item_not_billable", "sales_order_id", fmt.Sprintf(
				"Item %d of sales order %s cannot be billed on %s: %s.", it.OrderItemNo, o.DocumentNumber, date.Format(time.DateOnly), why))
		}
	}
	return nil
}

// insertBilling writes the billing document with its items and returns
// it as it reads. Its net value is the sum of its items' amounts, at most
// the order's.
func insertBilling(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o Order, number string, date time.Time, dating taxDating,
	items []BillingItem) (BillingDocument, error) {
	id := uuid.Must(uuid.NewV7())
	n := len(items)
	nos, orderNos, quantities, amounts := make([]int32, n), make([]int32, n), make([]string, n), make([]money.Minor, n)
	for i, it := range items {
		nos[i], orderNos[i], quantities[i], amounts[i] = it.ItemNo, it.OrderItemNo, it.Quantity, it.Net
	}
	net, _ := money.Sum(amounts...) // at most the order's net value, which is in range
	if _, err := tx.Exec(ctx, `INSERT INTO sales.billing_document (tenant_id, id, document_number, legal_entity_id, customer_id, sales_order_id,
			billing_date, currency, net_amount, status, created_by, updated_by, tax_date, supply_date, tax_date_warnings, bill_to_id, payer_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11, $12, $13, $14, $15, $16)`,
		p.TenantID, id, number, o.LegalEntityID, o.CustomerID, o.ID, date, o.Currency, net, Created, p.ID, dating.date, dating.supply, dating.warnings,
		o.Parties.BillTo, o.Parties.Payer); err != nil {
		return BillingDocument{}, fmt.Errorf("sales: insert billing document %s: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales.billing_document_item (tenant_id, billing_document_id, item_no, sales_order_id, order_item_no, quantity, net_amount)
		SELECT $1, $2, n, $3, o, q::numeric, a FROM unnest($4::int[], $5::int[], $6::text[], $7::bigint[]) AS x(n, o, q, a)`,
		p.TenantID, id, o.ID, nos, orderNos, quantities, amounts); err != nil {
		return BillingDocument{}, fmt.Errorf("sales: write items of billing document %s: %w", id, err)
	}
	b, err := scanBilling(tx.QueryRow(ctx, billingSelect+` WHERE b.id = $1`, id))
	if err != nil {
		return BillingDocument{}, fmt.Errorf("sales: read billing document %s: %w", id, err)
	}
	return b, nil
}

// recordBilling adds the audit record of a billing document's creation
// and publishes BillingDocumentChanged in the same transaction (ADR-0007,
// ADR-0011). The event names the customer, the bill-to party and the
// payer by id and number, never by name (product owner, 2026-11-05;
// names gives the numbers), and carries the net value, not the items; a
// created document had no status before.
func recordBilling(ctx context.Context, b BillingDocument, le tenancy.Entity, names map[uuid.UUID]partner.Named) error {
	net := money.EventAmount(b.Net, b.Currency, b.Exponent)
	date := b.BillingDate.Format(time.DateOnly)
	payload := b.parties(names, map[string]any{"billing_document_id": b.ID, "document_number": b.DocumentNumber, "legal_entity_id": b.LegalEntityID,
		"legal_entity_code": le.Code, "sales_order_id": b.OrderID, "sales_order_number": b.OrderNumber, "billing_date": date, "net_amount": net,
		"status": b.Status, "status_before": nil, "version": b.Version})
	detail := map[string]any{"document_number": b.DocumentNumber, "customer_id": b.CustomerID, "bill_to_id": b.BillTo, "payer_id": b.Payer,
		"sales_order_id": b.OrderID, "sales_order_number": b.OrderNumber, "billing_date": date, "tax_date": b.TaxDate.Format(time.DateOnly),
		"tax_date_warnings": len(b.TaxDateWarnings), "status": b.Status, "net_amount": net, "items": len(b.Items)}
	return record(ctx, "sales.billing_document.create", "billing_document", "billing_document_changed", b.ID, detail, payload)
}

// parties adds to an event's payload the document's customer, bill-to
// party and payer, each by id and number (names; V251 billing), and
// returns it.
func (b BillingDocument) parties(names map[uuid.UUID]partner.Named, payload map[string]any) map[string]any {
	payload["customer_id"], payload["customer_number"] = b.CustomerID, names[b.CustomerID].Number
	payload["bill_to_id"], payload["bill_to_number"] = b.BillTo, names[b.BillTo].Number
	payload["payer_id"], payload["payer_number"] = b.Payer, names[b.Payer].Number
	return payload
}

// partyIDs are the document's customer, bill-to party and payer, whose
// numbers its events carry.
func (b BillingDocument) partyIDs() []uuid.UUID { return []uuid.UUID{b.CustomerID, b.BillTo, b.Payer} }
