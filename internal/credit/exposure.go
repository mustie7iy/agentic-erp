package credit

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Exposure is a customer's credit exposure in a company and the check of
// an amount against its limit (ADR-0066 §3-§4, T77a, T77b). Every amount
// is minor units of the company's currency, whose minor-unit digits are
// Exponent. Owed is what the customer's Items open items add up to as
// booked, credits netted, a received advance at the gross amount received
// (owed); Ordered is what its Orders confirmed sales
// orders not yet billed come to, net plus output tax; Total is the two
// together, the exposure. Day is the company's day the limit's validity
// is judged on (T77c). Limit is the customer's limit in effect on Day
// (active and valid, Limit.InEffectOn), nil when none is; LimitID names
// the customer's limit whether it is in effect or not, nil when none is
// set. Available is the limit less Total, set with Limit. Checked is the
// amount asked about, nil when none was given. Within says whether Total
// and Checked together are no more than the limit: always true without a
// limit in effect, which restricts nothing.
type Exposure struct {
	Company   tenancy.Entity
	Exponent  int
	Customer  partner.Named
	Day       time.Time
	LimitID   *uuid.UUID
	Items     int32
	Owed      money.Minor
	Orders    int32
	Ordered   money.Minor
	Total     money.Minor
	Limit     *Limit
	Available money.Minor
	Checked   *money.Minor
	Within    bool
}

// ExposureOf computes a customer's exposure in a company the caller may
// act in, from the ledger's open customer items, the tax receivables'
// received advances still hold and the sales context's confirmed orders
// not yet billed as they are now, and checks the
// amount, when one is given, against the customer's limit valid on the
// company's day (T77c): one valid on another day is not compared. It
// stores nothing, changes nothing and blocks nothing. Any business
// partner can be asked about: one posted to without customer data in the
// company has open items all the same (ADR-0063), and one without any has
// an exposure of zero.
func (e *Endpoints) ExposureOf(ctx context.Context, legalEntity, customer uuid.UUID, amount *string) (Exposure, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Exposure{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return Exposure{}, fmt.Errorf("credit: company access for the credit exposure: %w", err)
	}
	le, ok, err := e.LegalEntities.Entity(ctx, legalEntity)
	if err != nil {
		return Exposure{}, fmt.Errorf("credit: company %s of the credit exposure: %w", legalEntity, err)
	}
	if !ok || !access.Allows(legalEntity) {
		return Exposure{}, problem.NotFoundOf("legal entity") // another company's is not found, so ids cannot be probed
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{customer})
	if err != nil {
		return Exposure{}, fmt.Errorf("credit: customer %s of the credit exposure: %w", customer, err)
	}
	named, ok := names[customer]
	if !ok {
		return Exposure{}, problem.NotFoundOf("business partner")
	}
	x, err := e.newExposure(ctx, tx, le, named)
	if err != nil {
		return Exposure{}, err
	}
	if amount != nil {
		checked, err := amountOf(*amount, le.LocalCurrency, x.Exponent, "amount")
		if err != nil {
			return Exposure{}, err
		}
		x.Checked = &checked
	}
	if err := e.measure(ctx, &x, le.ID, customer); err != nil {
		return Exposure{}, err
	}
	l, ok, err := limitOf(ctx, tx, le.ID, customer, false)
	if err != nil {
		return Exposure{}, err
	}
	if ok {
		x.LimitID = &l.ID
	}
	if !ok || !l.InEffectOn(x.Day) {
		x.Within = true // no limit is set, or none valid today: the customer is not restricted
		return x, nil
	}
	x.Limit = &l
	return x, x.check()
}

// newExposure is an exposure of the customer in the company before anything
// is measured: the company's day its limit is judged on (T77c) and its
// currency's minor-unit digits.
func (e *Endpoints) newExposure(ctx context.Context, tx pgx.Tx, le tenancy.Entity, named partner.Named) (Exposure, error) {
	x := Exposure{Company: le, Customer: named}
	var err error
	if x.Day, err = e.day(ctx, le); err != nil {
		return Exposure{}, err
	}
	if x.Exponent, err = currency.Exponent(ctx, tx, le.LocalCurrency, nil); err != nil { // a legal entity's currency exists
		return Exposure{}, fmt.Errorf("credit: currency of company %s: %w", le.Code, err)
	}
	return x, nil
}

// Check answers the sales context when it confirms an order (ADR-0066,
// As built T77b): whether the amount, the order's gross value in the
// company's currency, and the customer's exposure together are within
// its limit in the company. The customer's key in the company is held
// until the request's transaction ends (hold; ADR-0008), whether it has
// a limit or not, and the limit and the exposure are read after it is
// held, so of two orders of one customer confirmed at once the second is
// checked against an exposure that holds the first: they cannot both
// take the room only one fits; and a limit is not set beside a
// confirmation under way, which the next check would not see. The
// limit's row is read FOR UPDATE as well, so a change of the limit waits
// too. A customer without a limit is within it, and its exposure is not
// read: no limit restricts nothing; so is one whose limit is not in
// effect on the company's day: pending its approval (T77d) or outside its
// validity (T77c), the day read only when the customer has a limit. The
// caller has found the order's company, which legalEntity names (the
// company's day is read by its code), and checked the caller's access to
// it;
// Company, Customer, Exponent and LimitID are not set, nor Day without a
// limit.
func (e *Endpoints) Check(ctx context.Context, legalEntity, customer uuid.UUID, amount money.Minor) (Exposure, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Exposure{}, err
	}
	if err := hold(ctx, tx, legalEntity, customer); err != nil {
		return Exposure{}, err
	}
	l, ok, err := limitOf(ctx, tx, legalEntity, customer, true)
	if err != nil {
		return Exposure{}, err
	}
	x := Exposure{Checked: &amount}
	if !ok {
		x.Within = true
		return x, nil
	}
	le, err := e.companyOf(ctx, legalEntity)
	if err != nil {
		return Exposure{}, err
	}
	if x.Day, err = e.day(ctx, le); err != nil {
		return Exposure{}, err
	}
	if !l.InEffectOn(x.Day) {
		x.Within = true
		return x, nil
	}
	x.Limit = &l
	if err := e.measure(ctx, &x, legalEntity, customer); err != nil {
		return Exposure{}, err
	}
	return x, x.check()
}

// measure gives the exposure its two parts and their sum: what the
// customer's confirmed orders not yet billed come to, and what it owes
// (owed). The orders are read first: an invoice posted for an order
// between the two reads is then counted in both, never in neither (the
// read of GET /v1/credit-exposure is a snapshot, and sees one state).
func (e *Endpoints) measure(ctx context.Context, x *Exposure, legalEntity, customer uuid.UUID) error {
	var err error
	if x.Orders, x.Ordered, err = e.Orders.OpenOrders(ctx, legalEntity, customer); err != nil {
		return fmt.Errorf("credit: open orders of customer %s in legal entity %s: %w", customer, legalEntity, err)
	}
	if x.Items, x.Owed, err = e.owed(ctx, legalEntity, customer); err != nil {
		return err
	}
	if x.Total, err = money.Sum(x.Owed, x.Ordered); err != nil {
		return errTooLarge()
	}
	return nil
}

// owed is how many open items the customer has in the company and what it
// owes there: its open items in the company's currency as booked, credits
// netted, a received advance at the gross amount received (the product
// owner, 2026-12-05; ADR-0063 As built A011): its special G/L item, booked
// net of the output tax its receipt charged, and the tax left of it, which
// a clearing moves to the ordinary credit of the part cleared, so the sum
// is the same before and after. The advances' tax is read after the open
// items and counted only beside the special item it is keyed by among
// them: an advance received, cleared, reset or reversed between the two
// reads counts as its item was read, net of its tax, never its tax alone
// nor twice.
func (e *Endpoints) owed(ctx context.Context, legalEntity, customer uuid.UUID) (int32, money.Minor, error) {
	open, err := e.OpenItems.Receivable(ctx, legalEntity, []uuid.UUID{customer})
	if err != nil {
		return 0, 0, fmt.Errorf("credit: open items of customer %s in legal entity %s: %w", customer, legalEntity, err)
	}
	tax, err := e.Advances.AdvanceTax(ctx, legalEntity, customer)
	if err != nil {
		return 0, 0, fmt.Errorf("credit: advances of customer %s in legal entity %s: %w", customer, legalEntity, err)
	}
	booked := make([]money.Minor, 0, len(open)+len(tax))
	for _, it := range open {
		booked = append(booked, it.AmountLC)
		if t, ok := tax[it.ItemRef]; ok {
			booked = append(booked, -t) // the advance is a credit: its tax lowers what is owed with it
		}
	}
	owed, err := money.Sum(booked...)
	if err != nil { // money.Sum's only error is the range
		return 0, 0, errTooLarge()
	}
	return int32(len(open)), owed, nil
}

// check compares the exposure, and the amount asked about, with the
// limit: what is available is the limit less the exposure, and the
// amount is within the limit when both together are no more than it.
// Amounts out of range are refused rather than compared wrongly.
func (x *Exposure) check() error {
	var err error
	if x.Available, err = money.Diff(x.Limit.Amount, x.Total); err != nil { // money.Diff's only error is the range
		return errTooLarge()
	}
	total := x.Total
	if x.Checked != nil {
		if total, err = money.Sum(x.Total, *x.Checked); err != nil {
			return errTooLarge()
		}
	}
	x.Within = total <= x.Limit.Amount
	return nil
}
