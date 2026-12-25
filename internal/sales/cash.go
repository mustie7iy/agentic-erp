package sales

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// CashOrder is a confirmed sales order's part not yet billed as the
// liquidity forecast reads it (ADR-0051 §4, §5, As built T53l1): the
// order, its customer, its currency, the day it was ordered and the
// delivery date it asks for (nil for none), its payment term with the
// net days it is due by, and what is open of it with its output tax
// (Gross, as the customer's credit exposure values it). TermFallback is
// "" when NetDays are its own term's; when its term is not configured, it
// says what gave them instead (PO 2026-11-30): TermFallbackCustomer, the
// customer's payment term in the company, FallbackTermCode; or
// TermFallbackNone, no term at all, so NetDays is 0.
type CashOrder struct {
	ID               uuid.UUID
	Number           string
	Customer         uuid.UUID
	Currency         string
	OrderDate        time.Time
	DeliveryDate     *time.Time
	PaymentTermCode  string
	NetDays          int
	TermFallback     string
	FallbackTermCode string
	Gross            money.Minor
}

// What dates an open order for the forecast when its own payment term is
// not configured (CashOrder.TermFallback).
const (
	TermFallbackCustomer = "customer_term"
	TermFallbackNone     = "no_term"
)

// cashOrders reads the company's open orders as openOrders reads one
// customer's (openOrdersOf).
const cashOrders = `SELECT o.id, o.document_number, o.customer_id, o.order_date, o.requested_delivery_date, o.currency, o.payment_term_code, x.lines` +
	openOrdersOf + ` ORDER BY o.order_date, o.id`

// cashOrder is a CashOrder as read, before it is valued.
type cashOrder struct {
	CashOrder
	open openOrder
}

// CashOrders is the sales context's published read for the liquidity
// forecast (ADR-0051 §4, As built T53l1): the company's confirmed orders
// with a part not yet posted as a customer invoice, each valued by the
// valuation the customer's credit exposure uses (OpenOrders): the open
// net values plus their output tax, in the order's currency, never
// converted. The tax is the order date's here; the exposure takes it on
// the order's pricing date from T77g (ADR-0066 As built T77g), which the
// product owner's decision gave the credit check alone, so a repriced
// order may count with another tax in the two. An order blocked for credit takes no delivery and is
// left out, as the exposure leaves it out; once released it counts. A
// line whose tax code is no longer an output code of the company on the
// order's date adds no tax rather than refuse the forecast, as a purchase
// order's code that cannot be calculated adds none (ADR-0051 As built
// T53g); the order's other lines keep theirs. A payment term not
// configured does not refuse it either (cashTerms.date). Company access is
// the caller's to check. A value out of range (422
// sales.amount_too_large) refuses the read.
func (e *Endpoints) CashOrders(ctx context.Context, legalEntity uuid.UUID) ([]CashOrder, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	orders, err := readCashOrders(ctx, tx, legalEntity)
	if err != nil || len(orders) == 0 {
		return nil, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, legalEntity) // a stored order's legal entity exists
	if err != nil {
		return nil, fmt.Errorf("sales: company of the open orders of legal entity %s: %w", legalEntity, err)
	}
	v, err := e.valuation(ctx, le)
	if err != nil {
		return nil, err
	}
	terms := &cashTerms{e: e, legalEntity: legalEntity, days: map[string]*int{}, customers: map[uuid.UUID]string{}}
	out := make([]CashOrder, len(orders))
	for i, o := range orders {
		if o.Gross, err = v.cashGross(ctx, o.open); err != nil {
			return nil, err
		}
		if err = terms.date(ctx, &o.CashOrder); err != nil {
			return nil, err
		}
		out[i] = o.CashOrder
	}
	return out, nil
}

// readCashOrders reads the company's orders with a part not yet billed.
func readCashOrders(ctx context.Context, tx pgx.Tx, legalEntity uuid.UUID) ([]cashOrder, error) {
	rows, _ := tx.Query(ctx, cashOrders, legalEntity)
	orders, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (cashOrder, error) {
		var o cashOrder
		err := r.Scan(&o.ID, &o.Number, &o.Customer, &o.OrderDate, &o.DeliveryDate, &o.Currency, &o.PaymentTermCode, &o.open.Lines)
		o.open.Number, o.open.Date, o.open.TaxDate, o.open.Currency = o.Number, o.OrderDate, o.OrderDate, o.Currency
		return o, errs.Wrapf(err, "scan a sales order's open part")
	})
	if err != nil {
		return nil, fmt.Errorf("sales: read the open orders of legal entity %s: %w", legalEntity, err)
	}
	return orders, nil
}

// cashTerms dates the open orders of a legal entity by their payment
// terms, each term and each customer read once.
type cashTerms struct {
	e           *Endpoints
	legalEntity uuid.UUID
	days        map[string]*int      // a term's net days, nil when not configured
	customers   map[uuid.UUID]string // a customer's term in the company, "" for none
}

// date sets the order's net days: its own payment term's; when that is
// not configured (an order is created and changed only with a configured
// term and terms are never removed, so only an order written outside
// sales has one), its customer's term in the company, as an order
// created without a term takes it; else none, net 0, so it is due on the
// day it is billed, as the forecast's supplier items are due on their
// baseline date when their supplier has no terms in the company
// (payments' Payees). Each fallback is marked so the forecast lists the
// order (PO 2026-11-30); one order never refuses the forecast.
func (t *cashTerms) date(ctx context.Context, o *CashOrder) error {
	days, err := t.netDays(ctx, o.PaymentTermCode, o.Number)
	if err != nil {
		return err
	}
	if days != nil {
		o.NetDays = *days
		return nil
	}
	code, err := t.customerTerm(ctx, o)
	if err != nil {
		return err
	}
	var customerDays *int
	if code != "" {
		// A customer's term references the term table (000266), so it resolves.
		if customerDays, err = t.netDays(ctx, code, o.Number); err != nil {
			return err
		}
	}
	if customerDays == nil {
		o.NetDays, o.TermFallback = 0, TermFallbackNone
		return nil
	}
	o.NetDays, o.TermFallback, o.FallbackTermCode = *customerDays, TermFallbackCustomer, code
	return nil
}

// netDays are a payment term's net days, nil when it is not configured.
func (t *cashTerms) netDays(ctx context.Context, code, order string) (*int, error) {
	if days, ok := t.days[code]; ok {
		return days, nil
	}
	term, ok, err := t.e.Terms.PaymentTerm(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("sales: payment term %s of sales order %s: %w", code, order, err)
	}
	var days *int
	if ok {
		days = &term.NetDays
	}
	t.days[code] = days
	return days, nil
}

// customerTerm is the order's customer's payment term in the legal
// entity, "" when it has no data there (or is no partner).
func (t *cashTerms) customerTerm(ctx context.Context, o *CashOrder) (string, error) {
	if code, ok := t.customers[o.Customer]; ok {
		return code, nil
	}
	c, _, err := t.e.CustomerData.Customer(ctx, o.Customer, t.legalEntity)
	if err != nil {
		return "", fmt.Errorf("sales: customer %s of sales order %s: %w", o.Customer, o.Number, err)
	}
	t.customers[o.Customer] = c.PaymentTermCode // "" unless set up in the company
	return c.PaymentTermCode, nil
}

// cashGross is the order's gross value for the forecast: gross's, its
// lines whose code is no longer an output code of the company on the
// order's date taken without tax.
func (v *valuation) cashGross(ctx context.Context, o openOrder) (money.Minor, error) {
	o.Lines = slices.Clone(o.Lines)
	for i, l := range o.Lines {
		if l.TaxCode == nil {
			continue
		}
		_, err := v.code(ctx, o, l)
		if p := problem.From(err); err != nil && p.Code == "sales.unknown_tax_code" {
			o.Lines[i].TaxCode = nil
		} else if err != nil {
			return 0, err
		}
	}
	gross, err := v.gross(ctx, o)
	if errors.Is(err, money.ErrOverflow) {
		return 0, problem.Unprocessable("sales.amount_too_large", "The value of sales order "+o.Number+" with its tax is too large.")
	}
	return gross, err
}
