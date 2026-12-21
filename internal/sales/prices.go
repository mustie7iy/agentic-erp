package sales

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Price is a row of sales.price (ADR-0067 §10, §11, §13): a record of an
// item key in a company, for every customer (CustomerID and PriceGroup
// nil), for one or for the customers of a price group, valid
// from a day and, when ValidTo is set, until it. It is a price, the net
// price per PriceUnit of Unit in minor units of Currency, whose
// minor-unit digits are Exponent, a discount of a condition type, a
// Percent of an item's value and nothing of a price's, or a fixed amount
// of a condition type (V265), an Amount in minor units of Currency that
// an item takes off or adds once. ConditionType is
// the record's condition type of the configuration, nil for a price
// recorded without one. A scaled record (ADR-0067 §12) has its
// ScaleBasis, the unit (ScaleUnit) or the currency (ScaleCurrency, whose
// minor-unit digits are ScaleExponent) its scale is read in, and its
// Scale levels by their start. A record is written once and never
// changed.
type Price struct {
	ID            uuid.UUID
	LegalEntityID uuid.UUID
	ItemKey       string
	CustomerID    *uuid.UUID
	PriceGroup    *string
	ConditionType *string
	Unit          *string
	Currency      *string
	Exponent      *int
	UnitPrice     *money.Minor
	PriceUnit     *int32
	Percent       *string
	Amount        *money.Minor
	ValidFrom     time.Time
	ValidTo       *time.Time
	ScaleBasis    *string
	ScaleUnit     *string
	ScaleCurrency *string
	ScaleExponent *int
	Scale         []ScaleLevel
	CreatedAt     time.Time
	CreatedBy     uuid.UUID
	// BatchID is the mass change or upload that recorded it (V276), nil
	// for a record recorded alone.
	BatchID *uuid.UUID
}

// Kind is what the record is: a discount when it has a percent, a fixed
// amount of its condition type's kind in the configuration when it has an
// amount (a type is never removed once activated and keeps its kind), else
// a price.
func (p Price) Kind(pricing config.Pricing) string {
	switch {
	case p.Percent != nil:
		return config.ConditionDiscountPercent
	case p.Amount != nil:
		t, _ := pricing.ConditionType(*p.ConditionType) // a fixed amount has a type (price_or_percent), which stays configured
		return t.Kind
	}
	return config.ConditionPrice
}

// PriceInput is a price record as a client sends it: a price gives Unit
// and UnitPrice, with PriceUnit when it is not 1; a discount gives
// ConditionType and Percent; a fixed amount ConditionType and Amount. A
// scaled record gives its ScaleBasis and its Scale levels.
type PriceInput struct {
	LegalEntityID uuid.UUID
	ItemKey       string
	CustomerID    *uuid.UUID
	PriceGroup    *string
	ConditionType *string
	Unit          *string
	UnitPrice     *Amount
	PriceUnit     *int32
	Percent       *string
	Amount        *Amount
	ValidFrom     time.Time
	ValidTo       *time.Time
	ScaleBasis    *string
	Scale         []ScaleLevelInput
}

// priceColumns are a record's columns as scanPrice reads them, from
// priceFrom; priceSelect reads records by them.
const (
	priceColumns = `p.id, p.legal_entity_id, p.item_key, p.customer_id, p.price_group, p.condition_type, p.uom_code, p.currency, c.exponent, p.unit_price,
		p.price_unit, trim_scale(p.percent)::text AS percent, p.amount, p.valid_from, p.valid_to, p.scale_basis, p.scale_uom_code, p.scale_currency,
		sc.exponent AS scale_exponent, p.created_at, p.created_by, p.batch_id`
	priceFrom   = `FROM sales.price p LEFT JOIN ref.currency c ON c.code = p.currency LEFT JOIN ref.currency sc ON sc.code = p.scale_currency`
	priceSelect = `SELECT ` + priceColumns + ` ` + priceFrom
)

func scanPrice(row pgx.Row) (Price, error) {
	var p Price
	columns := []any{&p.ID, &p.LegalEntityID, &p.ItemKey, &p.CustomerID, &p.PriceGroup, &p.ConditionType, &p.Unit, &p.Currency, &p.Exponent, &p.UnitPrice,
		&p.PriceUnit, &p.Percent, &p.Amount, &p.ValidFrom, &p.ValidTo, &p.ScaleBasis, &p.ScaleUnit, &p.ScaleCurrency, &p.ScaleExponent, &p.CreatedAt, &p.CreatedBy,
		&p.BatchID} // priceColumns, in order
	return p, errs.Wrapf(row.Scan(columns...), "scan sales price")
}

// loadPrice reads a price record with its scale whatever its company;
// GetPrice applies company access.
func loadPrice(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Price, error) {
	p, err := scanPrice(tx.QueryRow(ctx, priceSelect+` WHERE p.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Price{}, problem.NotFoundOf("sales price")
	}
	if err != nil {
		return Price{}, fmt.Errorf("sales: read price %s: %w", id, err)
	}
	one := []Price{p}
	if err := withScales(ctx, tx, one); err != nil {
		return Price{}, err
	}
	return one[0], nil
}

// GetPrice returns a price record of a legal entity the caller may act
// in; another's is not found, so ids cannot be probed (04 §4.9).
func GetPrice(ctx context.Context, id uuid.UUID) (Price, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Price{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return Price{}, fmt.Errorf("sales: company access for price %s: %w", id, err)
	}
	p, err := loadPrice(ctx, tx, id)
	if err == nil && !access.Allows(p.LegalEntityID) {
		return Price{}, problem.NotFoundOf("sales price")
	}
	return p, err
}

// rate is what a record says beyond its key and validity, checked: its
// kind; a price's unit, currency with its minor-unit digits, amount and
// price unit; a discount's percent; or a fixed amount's currency and
// amount (fixed).
type rate struct {
	kind           string
	unit, currency *string
	exp            int
	amount         *money.Minor
	priceUnit      *int32
	percent        *string
	fixed          *money.Minor
}

// RecordPrice records a price for an item key in a company (ADR-0067
// §10), or a discount on it (§11), for every customer or for one that may
// be sold to there, valid from a day until one not before it. A price is
// per a price unit of a unit of measure of the reference data, more than
// zero in a known currency; a discount is of a configured condition type
// of kind discount_percent, a percentage more than 0 and less than 100; a
// fixed amount (V265) of a type of kind discount_amount or
// surcharge_amount, an amount more than zero in a known currency.
// Records are insert-only: a new price is a new record, which
// determination prefers by its later valid_from (pricing.go). It
// publishes SalesPriceChanged with its audit record.
func (e *Endpoints) RecordPrice(ctx context.Context, in PriceInput) (Price, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Price{}, err
	}
	le, err := e.company(ctx, in.LegalEntityID)
	if err != nil {
		return Price{}, err
	}
	c, err := e.checkPrice(ctx, tx, le, in)
	if err != nil {
		return Price{}, err
	}
	return insertPrice(ctx, tx, p, le, c, nil)
}

// checkedPrice is a record as checkPrice found it right: what the client
// sent, its rate and scale checked, and its customer's number.
type checkedPrice struct {
	in             PriceInput
	r              rate
	s              scaled
	customerNumber *string
}

// checkPrice checks a record of the company as RecordPrice records it,
// writing nothing: a mass change and an upload (V276) check each of their
// records by it, so a batch is held to what one record is.
func (e *Endpoints) checkPrice(ctx context.Context, tx pgx.Tx, le tenancy.Entity, in PriceInput) (checkedPrice, error) {
	if err := problem.RequireText("item_key", in.ItemKey); err != nil {
		return checkedPrice{}, fmt.Errorf("sales: item key of a price: %w", err)
	}
	customerNumber, err := e.priceCustomer(ctx, le, in.CustomerID)
	if err != nil {
		return checkedPrice{}, err
	}
	if in.PriceGroup != nil && in.CustomerID != nil {
		return checkedPrice{}, problem.Invalid("sales.customer_or_group", "price_group", "A record is for one customer or for a price group, not both.")
	}
	if err := e.priceGroup(ctx, in.PriceGroup); err != nil {
		return checkedPrice{}, err
	}
	r, err := e.rate(ctx, tx, in)
	if err != nil {
		return checkedPrice{}, err
	}
	s, err := scale(ctx, tx, in, r)
	if err != nil {
		return checkedPrice{}, err
	}
	if in.ValidTo != nil && in.ValidTo.Before(in.ValidFrom) {
		return checkedPrice{}, problem.Invalid("sales.invalid_validity", "valid_to",
			"A price is valid until a day not before the day it is valid from, "+in.ValidFrom.Format(time.DateOnly)+".")
	}
	return checkedPrice{in: in, r: r, s: s, customerNumber: customerNumber}, nil
}

// insertPrice records a checked record of the company, of the batch that
// records it or of none, with its scale, its audit record and its event.
func insertPrice(ctx context.Context, tx pgx.Tx, p reqctx.Principal, le tenancy.Entity, c checkedPrice, batch *uuid.UUID) (Price, error) {
	in, r, s := c.in, c.r, c.s
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO sales.price (tenant_id, id, legal_entity_id, item_key, customer_id, price_group, condition_type, uom_code,
			currency, unit_price, price_unit, percent, amount, valid_from, valid_to, scale_basis, scale_uom_code, scale_currency, created_by, batch_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::numeric, $13, $14, $15, $16, $17, $18, $19, $20)`,
		p.TenantID, id, le.ID, in.ItemKey, in.CustomerID, in.PriceGroup, in.ConditionType, r.unit, r.currency, r.amount, r.priceUnit, r.percent,
		r.fixed, in.ValidFrom, in.ValidTo, s.basis, s.unit, s.currency, p.ID, batch); err != nil {
		return Price{}, fmt.Errorf("sales: insert price %s: %w", id, err)
	}
	if err := insertScale(ctx, tx, p.TenantID, id, s.levels); err != nil {
		return Price{}, err
	}
	recorded, err := loadPrice(ctx, tx, id)
	if err != nil {
		return Price{}, err
	}
	return recorded, recordPrice(ctx, recorded, r.kind, le, c.customerNumber)
}

// priceCustomer is the number of the customer a price is for, nil for a
// general price: a customer is checked as a quotation's is (customer).
func (e *Endpoints) priceCustomer(ctx context.Context, le tenancy.Entity, customer *uuid.UUID) (*string, error) {
	if customer == nil {
		return nil, nil
	}
	named, err := e.customer(ctx, le, *customer)
	if err != nil {
		return nil, err
	}
	return &named.Number, nil
}

// rate checks what the record says by its kind (ADR-0067 §11): a record
// without a condition type is a price; one with a type is what the type's
// kind in the active configuration says, and a type the configuration
// does not have is refused (422 sales.unknown_condition_type naming
// condition_type), as is a header type (V266; 422
// sales.header_condition_type), whose rate a document is given. A price gives a unit and a price and no percent, a
// discount a percent and nothing of a price, a fixed amount (V265) an
// amount and nothing of a price or a discount (422 sales.price_or_percent
// naming the field given or missing).
func (e *Endpoints) rate(ctx context.Context, tx pgx.Tx, in PriceInput) (rate, error) {
	kind := config.ConditionPrice
	if in.ConditionType != nil {
		cfg, _, err := e.Settings.Document(ctx)
		if err != nil {
			return rate{}, fmt.Errorf("sales: condition type %s of a price: %w", *in.ConditionType, err)
		}
		t, ok := cfg.Pricing.ConditionType(*in.ConditionType)
		if !ok {
			return rate{}, problem.Invalid("sales.unknown_condition_type", "condition_type",
				"Condition type "+*in.ConditionType+" is not one of the configuration's (pricing.condition_types).")
		}
		if t.Header {
			return rate{}, problem.Invalid("sales.header_condition_type", "condition_type", "Condition type "+*in.ConditionType+
				" is a header condition type: its rate is entered on a quotation or a sales order (header_conditions), not recorded.")
		}
		kind = t.Kind
	}
	if err := ratesGiven(in, kind); err != nil {
		return rate{}, err
	}
	var r rate
	var err error
	switch {
	case kind == config.ConditionDiscountPercent:
		r, err = discountRate(*in.Percent, "percent")
	case config.FixedAmount(kind):
		r, err = fixedRate(ctx, tx, *in.Amount)
	default:
		r, err = priceRate(ctx, tx, in)
	}
	r.kind = kind
	return r, err
}

// rateFamily is which kinds of record a rate field belongs to: a price's,
// a discount's or a fixed amount's.
func rateFamily(kind string) string {
	if config.FixedAmount(kind) {
		return "fixed"
	}
	return kind
}

// ratesGiven refuses a record that gives a field of another kind than its
// own, or lacks one its kind requires (422 sales.price_or_percent naming
// the field). A field of another kind is refused first: it says what the
// client meant, so a percent without a condition type is refused as that,
// not as a price that lacks its unit.
func ratesGiven(in PriceInput, kind string) error {
	given := []struct {
		field    string
		set      bool
		family   string
		required bool
	}{{"unit", in.Unit != nil, config.ConditionPrice, true}, {"unit_price", in.UnitPrice != nil, config.ConditionPrice, true},
		{"price_unit", in.PriceUnit != nil, config.ConditionPrice, false}, {"percent", in.Percent != nil, config.ConditionDiscountPercent, true},
		{"amount", in.Amount != nil, "fixed", true}}
	family := rateFamily(kind)
	for _, g := range given {
		if g.set && g.family != family {
			return problem.Invalid("sales.price_or_percent", g.field, "A price gives unit and unit_price, with price_unit when it is not 1; "+
				"a discount gives condition_type, a type of kind discount_percent, and percent; a fixed amount gives condition_type, "+
				"a type of kind discount_amount or surcharge_amount, and amount. This record is a "+kindName(kind)+".")
		}
	}
	for _, g := range given {
		if !g.set && g.required && g.family == family {
			return problem.Invalid("sales.price_or_percent", g.field, "A "+kindName(kind)+" gives "+g.field+".")
		}
	}
	return nil
}

// fixedRate is a fixed amount's amount in minor units of its currency:
// more than zero (422 sales.amount_not_positive naming amount.amount), in
// a known currency (422 sales.unknown_currency naming amount.currency).
func fixedRate(ctx context.Context, tx pgx.Tx, in Amount) (rate, error) {
	exp, err := currency.Exponent(ctx, tx, in.Currency, problem.Invalid("sales.unknown_currency", "amount.currency", "The currency is not known."))
	if err != nil {
		return rate{}, fmt.Errorf("sales: currency %s of a fixed amount: %w", in.Currency, err)
	}
	amount, err := currency.ParseAmount(in.Value, in.Currency, exp, "amount.amount")
	if err != nil {
		return rate{}, fmt.Errorf("sales: amount of a fixed amount record: %w", err)
	}
	if amount <= 0 {
		return rate{}, problem.Invalid("sales.amount_not_positive", "amount.amount", "A fixed amount is more than zero.")
	}
	code := in.Currency
	return rate{currency: &code, exp: exp, fixed: &amount}, nil
}

// kindName names a condition kind in a message.
func kindName(kind string) string {
	switch {
	case kind == config.ConditionDiscountPercent:
		return "discount"
	case config.FixedAmount(kind):
		return "fixed amount"
	}
	return "price"
}

// hundred is the percentage a discount stays below.
var hundred = big.NewRat(100, 1)

// discountRate is a discount's percent: a plain decimal more than 0 and
// less than 100 of at most six decimals (422 sales.invalid_percent naming
// field, the record's percent or a scale level's). A discount of 100
// percent would leave an item no value, which no item may have (ADR-0067
// default 4).
func discountRate(percent, field string) (rate, error) {
	if money.PositiveQuantity(percent) != nil || money.ParseRat(percent).Cmp(hundred) >= 0 {
		return rate{}, problem.Invalid("sales.invalid_percent", field,
			fmt.Sprintf("A discount is a percentage more than 0 and less than 100, a plain decimal of at most %d decimals.", money.QuantityDecimals))
	}
	return rate{percent: &percent}, nil
}

// priceRate is a price's unit price in minor units of its currency: more
// than zero (422 sales.amount_not_positive naming unit_price.amount), in
// a known currency (422 sales.unknown_currency naming
// unit_price.currency), per a price unit, 1 when none is given, of a unit
// of measure of the reference data (422 sales.unknown_unit naming unit).
func priceRate(ctx context.Context, tx pgx.Tx, in PriceInput) (rate, error) {
	units, err := knownUnits(ctx, tx, []string{*in.Unit})
	if err != nil {
		return rate{}, err
	}
	if !units[*in.Unit] {
		return rate{}, problem.Invalid("sales.unknown_unit", "unit", "Unit of measure "+*in.Unit+" is not known.")
	}
	code := in.UnitPrice.Currency
	exp, err := currency.Exponent(ctx, tx, code, problem.Invalid("sales.unknown_currency", "unit_price.currency", "The currency is not known."))
	if err != nil {
		return rate{}, fmt.Errorf("sales: currency %s of a price: %w", code, err)
	}
	amount, err := currency.ParseAmount(in.UnitPrice.Value, code, exp, "unit_price.amount")
	if err != nil {
		return rate{}, fmt.Errorf("sales: unit price of a price record: %w", err)
	}
	if amount <= 0 {
		return rate{}, problem.Invalid("sales.amount_not_positive", "unit_price.amount", "A price is more than zero.")
	}
	priceUnit := int32(1)
	if in.PriceUnit != nil {
		priceUnit = *in.PriceUnit
	}
	return rate{unit: in.Unit, currency: &code, exp: exp, amount: &amount, priceUnit: &priceUnit}, nil
}

// recordPrice adds the audit record of a new price record and publishes
// SalesPriceChanged in the same transaction (ADR-0007, ADR-0011). The
// event names the customer by id and number, never by name (product
// owner, 2026-11-05); both are null for a general record. A price's
// unit, unit price and price unit are null for a discount and a fixed
// amount, a discount's percent for the others, and a fixed amount's
// amount for the others (V265); a record without a scale has a null basis
// and no levels. kind is the record's, as rate checked it.
func recordPrice(ctx context.Context, p Price, kind string, le tenancy.Entity, customerNumber *string) error {
	var amount, fixed map[string]string
	if p.UnitPrice != nil {
		amount = money.EventAmount(*p.UnitPrice, *p.Currency, *p.Exponent)
	}
	if p.Amount != nil {
		fixed = money.EventAmount(*p.Amount, *p.Currency, *p.Exponent)
	}
	var validTo *string
	if p.ValidTo != nil {
		day := p.ValidTo.Format(time.DateOnly)
		validTo = &day
	}
	levels := scaleEvent(p)
	payload := map[string]any{"price_id": p.ID, "legal_entity_id": p.LegalEntityID, "legal_entity_code": le.Code, "item_key": p.ItemKey,
		"customer_id": p.CustomerID, "customer_number": customerNumber, "price_group": p.PriceGroup, "kind": kind, "condition_type": p.ConditionType, "unit": p.Unit,
		"unit_price": amount, "price_unit": p.PriceUnit, "percent": p.Percent, "amount": fixed, "valid_from": p.ValidFrom.Format(time.DateOnly), "valid_to": validTo,
		"scale_basis": p.ScaleBasis, "scale": levels}
	detail := map[string]any{"legal_entity_id": p.LegalEntityID, "item_key": p.ItemKey, "customer_id": p.CustomerID, "price_group": p.PriceGroup, "kind": kind,
		"condition_type": p.ConditionType, "unit": p.Unit, "unit_price": amount, "price_unit": p.PriceUnit, "percent": p.Percent, "amount": fixed,
		"valid_from": p.ValidFrom.Format(time.DateOnly), "valid_to": validTo, "scale_basis": p.ScaleBasis, "scale": levels}
	if p.BatchID != nil { // a record of a batch (V276) names it; one recorded alone has no batch_id, as before
		payload["batch_id"], detail["batch_id"] = *p.BatchID, *p.BatchID
	}
	return record(ctx, "sales.price.create", "price", "sales_price_changed", p.ID, detail, payload)
}

// scaleEvent is a record's scale levels as its event and audit record
// carry them: each with its start and its rate, the others null.
func scaleEvent(p Price) []map[string]any {
	out := make([]map[string]any, len(p.Scale))
	for i, l := range p.Scale {
		var from, at, price map[string]string
		if l.FromQuantity != nil {
			from = map[string]string{"value": *l.FromQuantity, "unit": *p.ScaleUnit}
		}
		if l.FromAmount != nil {
			at = money.EventAmount(*l.FromAmount, *p.ScaleCurrency, *p.ScaleExponent)
		}
		if l.UnitPrice != nil {
			price = money.EventAmount(*l.UnitPrice, *p.Currency, *p.Exponent)
		}
		out[i] = map[string]any{"level": l.Level, "from_quantity": from, "from_amount": at, "unit_price": price, "percent": l.Percent}
	}
	return out
}
