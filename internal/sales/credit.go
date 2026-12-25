package sales

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tax"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The credit block of a sales order (ADR-0066 and ADR-0067, As built
// T77b): none for a draft, which is not checked, and for an order
// confirmed within its customer's credit limit or for a customer without
// one; blocked for an order confirmed over the limit, which takes no
// delivery; released once a credit manager released the block; rejected
// once a credit manager rejected the blocked order, which cancelled it
// (As built T77f).
const (
	NoBlock       = "none"
	Blocked       = "blocked"
	Released      = "released"
	BlockRejected = "rejected"
)

// CreditCheck is the credit context's answer about an amount in a
// company's currency: whether the customer has a limit there, the limit,
// the customer's exposure without the amount (its open items and its
// confirmed orders not yet billed), and whether the exposure and the
// amount together are within the limit. Without a limit the amount is
// within it and the other two are zero.
type CreditCheck struct {
	HasLimit bool
	Limit    money.Minor
	Exposure money.Minor
	Within   bool
}

// Credit checks an amount in the company's currency against a customer's
// credit limit there (credit context, ADR-0066). Credit is a leaf, which
// nothing imports: the port is declared here and the composition root
// answers it from credit.Endpoints.Check. The check holds the customer's
// limit until the request's transaction ends, so two orders of one
// customer are checked one after the other.
type Credit interface {
	Check(ctx context.Context, legalEntity, customer uuid.UUID, amount money.Minor) (CreditCheck, error)
}

// People names principals by id (identity context): who released a
// credit block, by the name they have then.
type People interface {
	PersonNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// openLine is what is open of an order item for the customer's credit:
// its net value not yet posted as a customer invoice and the output tax
// code it will be billed with.
type openLine struct {
	ItemNo  int32       `json:"item_no"`
	Net     money.Minor `json:"net_amount"`
	TaxCode *string     `json:"tax_code"`
}

// openOrder is an order as its value is calculated: its number, its
// date, on which its rate into the company's currency is taken, the day
// its tax is taken on (TaxDate: the day its items are priced and their
// tax codes checked, its pricing date, else its date; T77g), its
// currency and its open lines. Kind names another document valued the
// same way, a quotation's items for the tax shown on it (V244); "" is a
// sales order.
type openOrder struct {
	Number   string
	Date     time.Time
	TaxDate  time.Time
	Currency string
	Lines    []openLine
	Kind     string
}

// kind names the document valued in full and in short, the short name
// for "the order's pricing date" and "the order's value" in a refusal: "sales
// order" and "order", or its Kind twice.
func (o openOrder) kind() (string, string) {
	if o.Kind == "" {
		return "sales order", "order"
	}
	return o.Kind, o.Kind
}

// openOrders reads the confirmed orders of a company a customer pays for
// (its payer's, V251 billing: those whose payer it is, which are its own
// unless they name another payer) that are not blocked for credit, each
// with what is open of its items: an item's
// net value less what posted billing documents billed of it. Posting a
// billing document (T79b, PostBilling) moves it from `created` to
// `posted` and enters its customer invoice in the same transaction: from
// then on the part posted is the customer's open item and is no longer
// counted here, so nothing counts twice. A removed item (T78e) is not
// open. Orders with nothing open are left out. Each is read with the day
// its tax is valued on, its pricing date, else its date (pricedOn's rule,
// T77g). By order date, then id.
const openOrders = `SELECT o.document_number, o.order_date, coalesce(o.pricing_date, o.order_date), o.currency, x.lines` + openOrdersOf +
	` AND coalesce(o.payer_id, o.customer_id) = $2 ORDER BY o.order_date, o.id`

// openOrdersOf is the company's ($1) confirmed orders not blocked for
// credit, each with its open lines (x.lines), as openOrders reads them for
// one customer and cashOrders, for the liquidity forecast, for all: one
// rule of what is open of an order.
const openOrdersOf = `
	FROM sales.sales_order o CROSS JOIN LATERAL (
		SELECT json_agg(json_build_object('item_no', t.item_no, 'net_amount', t.net_amount - p.posted, 'tax_code', t.tax_code) ORDER BY t.item_no) AS lines
		FROM sales.sales_order_item t CROSS JOIN LATERAL (` + postedOfItem + `) p
		WHERE t.tenant_id = o.tenant_id AND t.sales_order_id = o.id AND t.removed_in_change IS NULL AND t.net_amount > p.posted) x
	WHERE o.legal_entity_id = $1 AND o.status = 'confirmed' AND o.credit_block <> 'blocked' AND x.lines IS NOT NULL`

// postedOfItem is what posted billing documents billed of the order item
// t (posted): the part of it that is an open item, or paid, and no longer
// the order's.
const postedOfItem = `
			SELECT coalesce(sum(i.net_amount), 0)::bigint AS posted
			FROM sales.billing_document_item i JOIN sales.billing_document b ON b.tenant_id = i.tenant_id AND b.id = i.billing_document_id
			WHERE i.tenant_id = t.tenant_id AND i.sales_order_id = t.sales_order_id AND i.order_item_no = t.item_no AND b.status = 'posted'`

// openPart is what is open of the order's items: each item's net value
// less what posted billing documents billed of it (postedOfItem), read in
// the transaction under the order's lock; an item billed whole is left
// out. It is the rule of openOrdersOf for an order whatever its block, and
// for items as a change leaves them, an item added by it billed of
// nothing.
func openPart(ctx context.Context, tx pgx.Tx, o Order, items []OrderItem) ([]OrderItem, error) {
	rows, _ := tx.Query(ctx, `SELECT t.item_no, p.posted FROM sales.sales_order_item t CROSS JOIN LATERAL (`+postedOfItem+`) p
		WHERE t.sales_order_id = $1 AND p.posted > 0`, o.ID)
	posted := map[int32]money.Minor{}
	var no int32
	var amount money.Minor
	if _, err := pgx.ForEachRow(rows, []any{&no, &amount}, func() error { posted[no] = amount; return nil }); err != nil {
		return nil, fmt.Errorf("sales: what is billed of sales order %s: %w", o.ID, err)
	}
	open := make([]OrderItem, 0, len(items))
	for _, it := range items {
		if it.Net > posted[it.ItemNo] {
			it.Net -= posted[it.ItemNo]
			open = append(open, it)
		}
	}
	return open, nil
}

// OpenOrders is the sales context's published read for the customer's
// credit exposure (ADR-0066 §3, As built T77b): how many confirmed
// orders of the company the customer pays for (its payer's; V251
// billing) have a part not yet billed,
// those blocked for credit left out, and what those parts come to in the
// company's currency, each at its net value plus its output tax
// (valuation). Company access is the caller's to check. An order whose
// value cannot be calculated refuses the read; it is never left out.
func (e *Endpoints) OpenOrders(ctx context.Context, legalEntity, customer uuid.UUID) (int32, money.Minor, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return 0, 0, err
	}
	rows, _ := tx.Query(ctx, openOrders, legalEntity, customer)
	orders, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (openOrder, error) {
		var o openOrder
		return o, r.Scan(&o.Number, &o.Date, &o.TaxDate, &o.Currency, &o.Lines)
	})
	if err != nil {
		return 0, 0, fmt.Errorf("sales: read the open orders of customer %s in legal entity %s: %w", customer, legalEntity, err)
	}
	if len(orders) == 0 {
		return 0, 0, nil
	}
	le, _, err := e.LegalEntities.Entity(ctx, legalEntity) // a stored order's legal entity exists
	if err != nil {
		return 0, 0, fmt.Errorf("sales: company of the open orders of customer %s: %w", customer, err)
	}
	v, err := e.valuation(ctx, le)
	if err != nil {
		return 0, 0, err
	}
	values := make([]money.Minor, len(orders))
	for i, o := range orders {
		if _, values[i], err = v.value(ctx, o); err != nil {
			return 0, 0, err
		}
	}
	total, err := money.Sum(values...)
	if err != nil { // money.Sum's only error is the range
		return 0, 0, problem.Unprocessable("sales.amount_too_large", "The customer's open orders add up to more than an amount can hold.")
	}
	return int32(len(orders)), total, nil
}

// valuation values the orders of one company for the customer's credit:
// an order's net value plus its output tax, in the company's currency.
// The tax is the calculator's (internal/tax) over the items that carry a
// code, rounded as the company's tax settings say, which is how
// receivables calculates an invoice's (ADR-0063 §4), at the rates of the
// order's pricing date, the day its prices and its tax codes are
// determined on, else its date (product owner 2026-12-25, T77g;
// unsigned, to be confirmed by the tax adviser): that day stands in for
// the tax date billing will have, and the order's value is the same
// whatever day it is calculated on. The rate into the company's currency
// stays the order date's (ADR-0066 As built T77b). Each tax code is read
// once per date.
type valuation struct {
	e        *Endpoints
	le       tenancy.Entity
	rounding tax.Rounding
	codes    map[string]ledger.TaxCode
}

func (e *Endpoints) valuation(ctx context.Context, le tenancy.Entity) (*valuation, error) {
	settings, _, err := e.Settings.Document(ctx)
	if err != nil {
		return nil, fmt.Errorf("sales: tax settings of company %s: %w", le.Code, err)
	}
	v := &valuation{e: e, le: le, codes: map[string]ledger.TaxCode{}}
	// A company the configuration lacks rounds by the default, per document.
	if co := settings.Company(le.Code); co != nil {
		v.rounding = tax.Rounding(co.TaxSettings.Rounding)
	}
	return v, nil
}

// value is the order's gross value, its lines' net values plus their
// output tax, in the order's currency and in the company's: the same
// amount for an order in the company's currency, else converted at the
// average rate valid on the order's date, rounded once. A value too
// large for an amount is refused (422 sales.amount_too_large).
func (v *valuation) value(ctx context.Context, o openOrder) (gross, inCompany money.Minor, err error) {
	if gross, err = v.gross(ctx, o); err == nil {
		inCompany, err = v.convert(ctx, o, gross)
	}
	if errors.Is(err, money.ErrOverflow) {
		return 0, 0, problem.Unprocessable("sales.amount_too_large", "The value of sales order "+o.Number+" with its tax is too large.")
	}
	return gross, inCompany, err
}

// gross adds the lines' output tax to their net values, exactly.
func (v *valuation) gross(ctx context.Context, o openOrder) (money.Minor, error) {
	doc := tax.Document{Company: v.le.Code, TaxDate: o.TaxDate, Currency: o.Currency, Codes: map[string]tax.Code{}, Rounding: v.rounding}
	amounts := make([]money.Minor, 0, 2*len(o.Lines))
	for _, l := range o.Lines {
		amounts = append(amounts, l.Net)
		if l.TaxCode == nil {
			continue // an item without a code bears no tax
		}
		t, err := v.code(ctx, o, l)
		if err != nil {
			return 0, err
		}
		doc.Codes[t.Code] = t.Calculable()
		doc.Lines = append(doc.Lines, tax.Line{Amount: l.Net, Code: t.Code})
	}
	if len(doc.Lines) > 0 {
		res, err := tax.Calculate(doc)
		if err != nil { // the codes were read on the date with their rates: only the range is expected
			kind, _ := o.kind()
			return 0, fmt.Errorf("sales: output tax of %s %s on %s: %w", kind, o.Number, o.TaxDate.Format(time.DateOnly), err)
		}
		for _, it := range res.Items {
			amounts = append(amounts, it.Tax)
		}
	}
	sum, err := money.Sum(amounts...)
	if err != nil {
		kind, _ := o.kind()
		return 0, fmt.Errorf("sales: gross value of %s %s: %w", kind, o.Number, err)
	}
	return sum, nil
}

// code reads the line's tax code on the day the order's tax is taken on
// (openOrder.TaxDate): an output tax code of the company with a rate in
// force then, as the order's creation or its repricing required of the
// items it priced. One that is none then refuses the valuation (422
// sales.unknown_tax_code naming the order and the item): the order's
// value is not guessed.
func (v *valuation) code(ctx context.Context, o openOrder, l openLine) (ledger.TaxCode, error) {
	day := o.TaxDate.Format(time.DateOnly)
	kind, short := o.kind()
	key := *l.TaxCode + " " + day
	if t, ok := v.codes[key]; ok {
		return t, nil
	}
	t, ok, err := v.e.Accounts.TaxCode(ctx, v.le.ID, *l.TaxCode, o.TaxDate)
	if err != nil {
		return ledger.TaxCode{}, fmt.Errorf("sales: tax code %s of %s %s: %w", *l.TaxCode, kind, o.Number, err)
	}
	if !ok || t.Direction != config.TaxOutput {
		return ledger.TaxCode{}, problem.Unprocessable("sales.unknown_tax_code", fmt.Sprintf(
			"Tax code %s of item %d of %s %s is not an output tax code of the legal entity on the %s's pricing date %s; the %s's value with its tax cannot be calculated.",
			*l.TaxCode, l.ItemNo, kind, o.Number, short, day, short))
	}
	v.codes[key] = t
	return t, nil
}

// convert is the amount in the company's currency.
func (v *valuation) convert(ctx context.Context, o openOrder, amount money.Minor) (money.Minor, error) {
	if o.Currency == v.le.LocalCurrency {
		return amount, nil
	}
	c, err := v.e.Rates.Conversion(ctx, o.Currency, v.le.LocalCurrency, o.Date)
	if p := problem.From(err); err != nil && p.Code == "ledger.no_exchange_rate" {
		// The ledger's refusal names a document's currency field; here the order and its date are what the reader needs.
		return 0, problem.Unprocessable("ledger.no_exchange_rate", fmt.Sprintf(
			"Sales order %s is in %s: no average exchange rate into %s, the company's currency, is valid on its date %s, so its value for the customer's credit cannot be calculated; record the rate first.",
			o.Number, o.Currency, v.le.LocalCurrency, o.Date.Format(time.DateOnly)))
	}
	if err != nil {
		return 0, fmt.Errorf("sales: value of sales order %s in %s: %w", o.Number, v.le.LocalCurrency, err)
	}
	return c.Convert(amount)
}

// What checked an order's credit (V063): its confirmation, a change of
// it, the creation of an outbound delivery of it, or an incoming payment
// of its customer (V064), which only lifts a block. The audit record of
// the check and SalesOrderCreditBlocked name it as `occasion`.
const (
	onConfirmation = "confirmation"
	onChange       = "change"
	onDelivery     = "delivery"
	onPayment      = "payment"
)

// checked is the credit check of an order: the block it gives, what
// checked it (occasion), the order's gross value in its own currency and
// in the company's (local), the amount checked in the company's (the
// whole value at a confirmation, what is open of an order blocked
// already, the increase of what is open of it at a change, what is open
// of the order at a delivery), whose
// minor-unit digits are exp, and credit's answer, its exposure without
// the order. again marks the check of an order blocked already, which a
// change makes (V063): within the limit it lifts the block, over it the
// block stays and records the value checked.
type checked struct {
	block    string
	occasion string
	again    bool
	gross    money.Minor
	local    money.Minor
	amount   money.Minor
	exp      int
	answer   CreditCheck
}

// blockRecord is what an order blocked by a check records of its block
// (As built T77e): when, at, and the order's gross value in its own
// currency and in the company's, which the credit block worklist shows.
// All three are nil for a check that blocks nothing, or for no check, so
// the record is left as it is.
type blockRecord struct {
	at           *time.Time
	gross, local *money.Minor
}

// record is c's block record at instant now: when the order was blocked
// and its value then. An order blocked already that a check keeps blocked
// (again) records the value checked and keeps the date its block began.
func (c *checked) record(now time.Time) blockRecord {
	if c == nil || c.block != Blocked {
		return blockRecord{}
	}
	if c.again {
		return blockRecord{gross: &c.gross, local: &c.local}
	}
	return blockRecord{at: &now, gross: &c.gross, local: &c.local}
}

// creditCheck checks an order being confirmed against its customer's
// credit limit (ADR-0066, As built T77b): the order's gross value in the
// company's currency with the customer's exposure, which does not hold
// this order yet, since it is still a draft. An order that is not within
// the limit is blocked; a customer without a limit is never blocked.
func (e *Endpoints) creditCheck(ctx context.Context, tx pgx.Tx, o Order, le tenancy.Entity) (checked, error) {
	v, err := e.valuation(ctx, le)
	if err != nil {
		return checked{}, err
	}
	c := checked{block: NoBlock, occasion: onConfirmation}
	if c.gross, c.amount, err = v.value(ctx, linesOf(o, standing(o.Items))); err != nil { // a removed item is out of its value (T78e)
		return checked{}, err
	}
	c.local = c.amount // a draft is billed of nothing: all of it is checked
	return c, e.ask(ctx, tx, o, le, &c)
}

// blockedCheck checks an order blocked for credit again (V063, V064;
// ADR-0066, As built V063 and V064), on the occasion of a change that
// moves its value or of a payment by its customer: what is open of the
// order with items (valueOpen), with the customer's exposure, which does
// not hold a blocked order and holds its billed part as open items while
// unpaid. Within the limit the block is lifted; over it the order stays
// blocked, recording its whole value.
func (e *Endpoints) blockedCheck(ctx context.Context, tx pgx.Tx, o Order, after []OrderItem, le tenancy.Entity, occasion string) (checked, error) {
	c := checked{block: NoBlock, occasion: occasion, again: true}
	if err := e.valueOpen(ctx, tx, o, after, le, &c); err != nil {
		return checked{}, err
	}
	return c, e.ask(ctx, tx, o, le, &c)
}

// ask asks credit about c's amount and gives c the company currency's
// minor-unit digits.
func (e *Endpoints) ask(ctx context.Context, tx pgx.Tx, o Order, le tenancy.Entity, c *checked) error {
	if err := e.askCredit(ctx, o, le, c); err != nil {
		return err
	}
	return companyExponent(ctx, tx, le, c)
}

// valueOpen gives c the order's gross value with items, a removed item
// out of it (T78e), in the order's currency and the company's, which a
// block records, and as amount what is open of it in the company's: the
// items less what posted billing documents billed of them (openPart).
func (e *Endpoints) valueOpen(ctx context.Context, tx pgx.Tx, o Order, items []OrderItem, le tenancy.Entity, c *checked) error {
	open, err := openPart(ctx, tx, o, standing(items))
	if err != nil {
		return err
	}
	v, err := e.valuation(ctx, le)
	if err != nil {
		return err
	}
	if c.gross, c.local, err = v.value(ctx, linesOf(o, standing(items))); err != nil {
		return err
	}
	_, c.amount, err = v.value(ctx, linesOf(o, open))
	return err
}

// linesOf is the order with items as its value is calculated, its tax on
// the day its items are priced (pricedOn).
func linesOf(o Order, items []OrderItem) openOrder {
	lines := make([]openLine, len(items))
	for i, it := range items {
		lines[i] = openLine{ItemNo: it.ItemNo, Net: it.Net, TaxCode: it.TaxCode}
	}
	return openOrder{Number: o.DocumentNumber, Date: o.OrderDate, TaxDate: pricedOn(o.PricingDate, o.OrderDate), Currency: o.Currency, Lines: lines}
}

// askCredit asks credit whether c's amount is within the order's payer's
// limit and blocks c when it is not: the limit and the exposure are the
// party whose open items the order's invoices become (V251 billing), the
// customer itself unless the order names another payer.
func (e *Endpoints) askCredit(ctx context.Context, o Order, le tenancy.Entity, c *checked) error {
	var err error
	if c.answer, err = e.Credit.Check(ctx, le.ID, o.Parties.Payer, c.amount); err != nil {
		return fmt.Errorf("sales: credit check of sales order %s: %w", o.DocumentNumber, err)
	}
	if !c.answer.Within {
		c.block = Blocked
	}
	return nil
}

// companyExponent gives c the company currency's minor-unit digits, in
// which the audit record writes the check's amounts.
func companyExponent(ctx context.Context, tx pgx.Tx, le tenancy.Entity, c *checked) error {
	exp, err := currency.Exponent(ctx, tx, le.LocalCurrency, nil) // a legal entity's currency exists
	if err != nil {
		return fmt.Errorf("sales: currency of company %s: %w", le.Code, err)
	}
	c.exp = exp
	return nil
}

// increaseCheck checks a change that raises a confirmed order's value
// against its customer's credit limit (ADR-0066; ADR-0067, As built
// T78d): the increase, in the company's currency, of what is open of the
// order (openPart), which is its part of the customer's exposure, the
// items after the change valued as the items before it are, each with
// its tax on the pricing date the order has then (to is the order as the
// change prices it: a repricing moves the day, T77g, of the billed items
// too, whose value is the customer's open item and no longer the
// order's), with the customer's exposure, which holds the order's open
// part before the change already. An increase that is not within the
// limit blocks the order again; a customer without a limit is never
// blocked. The value a block records is the whole order's after the
// change.
func (e *Endpoints) increaseCheck(ctx context.Context, tx pgx.Tx, o, to Order, after []OrderItem, le tenancy.Entity) (checked, error) {
	v, err := e.valuation(ctx, le)
	if err != nil {
		return checked{}, err
	}
	c := checked{block: NoBlock, occasion: onChange}
	if c.gross, c.local, err = v.value(ctx, linesOf(to, standing(after))); err != nil { // a removed item is out of the order's value (T78e)
		return checked{}, err
	}
	var open [2]money.Minor // what is open of the order before and after the change
	for i, s := range []struct {
		o     Order
		items []OrderItem
	}{{o, o.Items}, {to, after}} {
		part, err := openPart(ctx, tx, s.o, standing(s.items))
		if err != nil {
			return checked{}, err
		}
		if _, open[i], err = v.value(ctx, linesOf(s.o, part)); err != nil {
			return checked{}, err
		}
	}
	c.amount = open[1] - open[0] // two amounts in range
	if c.amount > 0 {            // a change that does not raise the open value in the company's currency takes no room
		if err := e.askCredit(ctx, o, le, &c); err != nil {
			return checked{}, err
		}
	}
	return c, companyExponent(ctx, tx, le, &c)
}

// blockedEvent is SalesOrderCreditBlocked for the order: what checked
// it, its gross value, the amount checked, and the limit and the exposure
// it was checked against, the last three in the company's currency, with
// the payer whose limit and exposure they are (V251 billing), by id as
// SalesOrderChanged names it (ADR-0067 As built V251, decision 6).
func (c checked) blockedEvent(o Order, le tenancy.Entity, customerNumber string) outbox.Event {
	local := func(m money.Minor) map[string]string { return money.EventAmount(m, le.LocalCurrency, c.exp) }
	return outbox.Event{Context: "sales", Name: "sales_order_credit_blocked", AggregateType: "sales.sales_order", AggregateID: o.ID,
		Payload: map[string]any{"sales_order_id": o.ID, "document_number": o.DocumentNumber, "legal_entity_id": o.LegalEntityID,
			"legal_entity_code": le.Code, "customer_id": o.CustomerID, "customer_number": customerNumber, "payer_id": o.Parties.Payer,
			"occasion":     c.occasion,
			"gross_amount": money.EventAmount(c.gross, o.Currency, o.Exponent), "checked_amount": local(c.amount),
			"limit": local(c.answer.Limit), "exposure": local(c.answer.Exposure), "version": o.Version}}
}

// blocks says whether the check blocked an order that was not blocked,
// which SalesOrderCreditBlocked announces; an order a check keeps blocked
// (again) was announced when its block began.
func (c checked) blocks() bool { return c.block == Blocked && !c.again }

// detail is what the audit record of the order's confirmation, change or
// delivery says of the check: what checked it, the amount checked, and
// the limit and the exposure when the customer has a limit; for an order
// blocked already, whether its block stays.
func (c checked) detail(le tenancy.Entity) map[string]any {
	d := map[string]any{"occasion": c.occasion, "amount": money.EventAmount(c.amount, le.LocalCurrency, c.exp), "has_limit": c.answer.HasLimit}
	if c.answer.HasLimit {
		d["limit"] = money.EventAmount(c.answer.Limit, le.LocalCurrency, c.exp)
		d["exposure"] = money.EventAmount(c.answer.Exposure, le.LocalCurrency, c.exp)
	}
	if c.again {
		d["block_kept"] = c.block == Blocked
	}
	return d
}

// atDelivery is the credit check of an order at an outbound delivery's
// creation: the order's company and the check, nil when none was made.
type atDelivery struct {
	le    tenancy.Entity
	check *checked
}

// deliveryCheck checks an order's credit again at the creation of an
// outbound delivery of it (V063; ADR-0066, As built V063): the customer's
// exposure, which holds what is open of the order (it is confirmed and
// not blocked), is compared with the limit, so a customer that went over
// its limit since the order was confirmed is stopped before anything
// ships. An order a credit manager released is not checked: the release
// is their decision, which a change raising the order's value ends
// (T78d). Credit is asked first and the order valued only for a customer
// with a limit in effect, so a customer without one is answered without a
// valuation; with one, the exposure has valued the order already. The
// amount checked is what is open of the order, and the exposure reported
// is without it, as at a confirmation. A check that finds the customer
// over the limit blocks the order (atDelivery.block).
func (e *Endpoints) deliveryCheck(ctx context.Context, tx pgx.Tx, o Order) (atDelivery, error) {
	if o.CreditBlock != NoBlock {
		return atDelivery{}, nil // released; a blocked order takes no delivery (shippable)
	}
	le, _, err := e.LegalEntities.Entity(ctx, o.LegalEntityID) // a stored order's legal entity exists
	if err != nil {
		return atDelivery{}, fmt.Errorf("sales: company of sales order %s: %w", o.ID, err)
	}
	c := checked{block: NoBlock, occasion: onDelivery}
	if err := e.askCredit(ctx, o, le, &c); err != nil {
		return atDelivery{}, err
	}
	if c.answer.HasLimit {
		if err := e.deliveryValue(ctx, tx, o, le, &c); err != nil {
			return atDelivery{}, err
		}
	}
	return atDelivery{le: le, check: &c}, companyExponent(ctx, tx, le, &c)
}

// block blocks the order, read under its row lock, when the check found
// its customer over the limit, recording the block (As built T77e) at
// instant now; the change rule admits a confirmed order's block without a
// change (sales_order_confirmed_once, migration 000636).
func (d atDelivery) block(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o Order, now time.Time) error {
	if !d.blocked() {
		return nil
	}
	rec := d.check.record(now)
	if _, err := tx.Exec(ctx, `UPDATE sales.sales_order SET credit_block = $2, credit_blocked_at = $3, credit_block_gross = $4,
			credit_block_gross_local = $5, version = version + 1, updated_by = $6 WHERE id = $1 AND credit_block = $7`,
		o.ID, Blocked, rec.at, rec.gross, rec.local, p.ID, NoBlock); err != nil {
		return fmt.Errorf("sales: block sales order %s at its delivery: %w", o.ID, err)
	}
	return nil
}

// blocked says whether the check blocked the order.
func (d atDelivery) blocked() bool { return d.check != nil && d.check.block == Blocked }

// detail is what the shipping's audit record says of the check, nil when
// none was made.
func (d atDelivery) detail() map[string]any {
	if d.check == nil {
		return nil
	}
	return d.check.detail(d.le)
}

// record audits the block the check made, once the delivery holds the
// order's items, and publishes the order as SalesOrderChanged and
// SalesOrderCreditBlocked (recordOrder), naming the delivery whose
// creation checked it. A check that blocked nothing records nothing more
// than the shipping's audit record says.
func (d atDelivery) record(ctx context.Context, tx pgx.Tx, o Order, customerNumber string, delivery map[string]any) error {
	if !d.blocked() {
		return nil
	}
	after, err := loadOrder(ctx, tx, o.ID, false)
	if err != nil {
		return err
	}
	return recordOrder(ctx, "sales.sales_order.check_credit", after, d.le, customerNumber, &o.Status, d.check, delivery)
}

// deliveryValue gives c the order's value (valueOpen), what is open of
// it being its part of the exposure credit answered with, which it takes
// out of that exposure, valued from the same lines the same way. Both
// are read in the request's transaction under the order's lock, as the
// exposure was.
func (e *Endpoints) deliveryValue(ctx context.Context, tx pgx.Tx, o Order, le tenancy.Entity, c *checked) error {
	if err := e.valueOpen(ctx, tx, o, o.Items, le, c); err != nil {
		return err
	}
	c.answer.Exposure -= c.amount // in range: the exposure holds the amount
	return nil
}

// ReleaseCreditBlock releases the credit block of an order confirmed
// over its customer's limit (ADR-0066, As built T77b), once. The order's
// row is read FOR UPDATE and only a blocked order is released (ADR-0008):
// a second release waits for the first and is then refused, 409
// sales.order_not_credit_blocked. Who released it, by id and by the name
// they have then, as a sign-off keeps its signer's, and when, the audit
// record and SalesOrderCreditReleased are written in the request's
// transaction. Nothing is checked again: the release is the credit
// manager's decision, whatever the amount. The release ends the block, so
// its record (when, and the value then; As built T77e) goes with it.
func (e *Endpoints) ReleaseCreditBlock(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (Order, error) {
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
	if o.Status == Cancelled {
		return Order{}, problem.Conflict("sales.invalid_status", "Sales order "+o.DocumentNumber+" is cancelled; its credit block is not released.")
	}
	if o.CreditBlock != Blocked {
		return Order{}, problem.Conflict("sales.order_not_credit_blocked",
			"Sales order "+o.DocumentNumber+" is not blocked for credit (its credit block is "+o.CreditBlock+"); only a blocked order is released.")
	}
	le, _, err := e.LegalEntities.Entity(ctx, o.LegalEntityID) // a stored order's legal entity exists
	if err != nil {
		return Order{}, fmt.Errorf("sales: company of sales order %s: %w", id, err)
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{o.CustomerID})
	if err != nil {
		return Order{}, fmt.Errorf("sales: customer of sales order %s: %w", id, err)
	}
	people, err := e.People.PersonNames(ctx, []uuid.UUID{p.ID})
	if err != nil {
		return Order{}, fmt.Errorf("sales: name of the person releasing sales order %s: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales.sales_order SET credit_block = $2, credit_released_by = $3, credit_released_by_name = $6,
			credit_released_at = $4, credit_blocked_at = NULL, credit_block_gross = NULL, credit_block_gross_local = NULL,
			version = version + 1, updated_by = $3 WHERE id = $1 AND credit_block = $5`,
		id, Released, p.ID, clock.Now(e.Now), Blocked, people[p.ID]); err != nil {
		return Order{}, fmt.Errorf("sales: release the credit block of sales order %s: %w", id, err)
	}
	released, err := loadOrder(ctx, tx, id, false)
	if err != nil {
		return Order{}, err
	}
	at := released.CreditReleasedAt.UTC().Format(time.RFC3339Nano)
	payload := map[string]any{"sales_order_id": released.ID, "document_number": released.DocumentNumber, "legal_entity_id": released.LegalEntityID,
		"legal_entity_code": le.Code, "customer_id": released.CustomerID, "customer_number": names[o.CustomerID].Number,
		"released_by": p.ID, "released_at": at, "version": released.Version}
	detail := map[string]any{"document_number": released.DocumentNumber, "customer_id": released.CustomerID, "credit_block": Released,
		"credit_block_before": Blocked, "released_by_name": people[p.ID], "released_at": at}
	if err := audit.Record(ctx, "sales.sales_order.release_credit_block", "sales.sales_order", id, detail,
		outbox.Event{Context: "sales", Name: "sales_order_credit_released", AggregateType: "sales.sales_order", AggregateID: id, Payload: payload}); err != nil {
		return Order{}, fmt.Errorf("sales: record the release of the credit block of sales order %s: %w", id, err)
	}
	return released, nil
}

// RejectCreditBlock rejects an order blocked for credit (ADR-0066, As
// built T77f): the credit manager's decision not to release it, with a
// reason. The order is cancelled as CancelOrder cancels one, under its row
// lock at the version the caller read, and its block ends rejected. Only
// a confirmed, blocked order is rejected (409
// sales.order_not_credit_blocked); a cancelled one is refused as its
// cancellation is (409 sales.invalid_status), and so is one blocked again
// by a change after something of it was delivered or while an outbound
// delivery holds some of it (409 sales.order_delivered). A blocked order
// counts in no exposure and a cancelled one neither (openOrdersOf), so the
// customer's exposure is as it was.
func (e *Endpoints) RejectCreditBlock(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (Order, error) {
	tx, p, o, err := toClose(ctx, id, ifMatch, reason, "it is not rejected.")
	if err == nil && (o.Status != Confirmed || o.CreditBlock != Blocked) {
		err = problem.Conflict("sales.order_not_credit_blocked", "Sales order "+o.DocumentNumber+" is not blocked for credit (it is "+o.Status+
			", its credit block "+o.CreditBlock+"); only a confirmed order blocked for credit is rejected.")
	}
	if err == nil {
		err = undelivered(o)
	}
	if err != nil {
		return Order{}, err
	}
	return e.closeOrder(ctx, tx, p, o, reason, closing{action: "sales.sales_order.reject_credit_block", who: "rejecting", block: BlockRejected})
}
