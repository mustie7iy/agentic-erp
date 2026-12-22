package sales

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A price batch (V276; ADR-0067 As built V276) records many price records
// of a company at once: a mass change, new records valid from a day
// changed by a percentage or an amount from the records valid on it, or an
// upload, the rows of a CSV file. Each record of a batch is checked as
// RecordPrice checks one (checkPrice), every finding is reported at once,
// and one wrong record writes nothing; a preview checks the same and writes
// nothing at all. Records stay insert-only: the batch adds records, which
// determination prefers by their later valid_from.

// Origins of a price batch: a mass change, an upload, or a take-over of
// SAP's condition records by a migration run (V277).
const (
	BatchChange = "change"
	BatchUpload = "upload"
	BatchSAP    = "sap"
)

// maxBatchRecords bounds the records of one batch, an upload's rows as
// every upload of the product (csvupload.DefaultLimits) and a change's
// records alike; maxBatchErrors the field errors of a refused one.
const (
	maxBatchRecords = 5000
	maxBatchErrors  = 100
)

// PriceBatch is a recorded batch: its company, its origin, the reason it
// was recorded for and how many records it recorded, which name it, and
// their ids in the order recorded.
type PriceBatch struct {
	ID            uuid.UUID
	LegalEntityID uuid.UUID
	Origin        string
	Reason        string
	Records       int
	CreatedAt     time.Time
	CreatedBy     uuid.UUID
	RecordIDs     []uuid.UUID
}

// Proposal is a record a batch would record, as a preview shows it: the
// record (no id yet) and its kind; an upload's row its file line, a
// change's record the record it is changed from (BasedOn).
type Proposal struct {
	Price
	Kind    string
	Line    int
	BasedOn *Price
}

// PriceChange is a mass change as a client sends it: the company, the day
// the new records are valid from and, with ValidTo, until; the reason; the
// records it changes, those valid on ValidFrom of ConditionType (nil: the
// prices recorded without a type), narrowed by ItemKeys, CustomerID,
// PriceGroup and Currency; and the change, a Percent or an Amount, signed.
type PriceChange struct {
	LegalEntityID uuid.UUID
	ValidFrom     time.Time
	ValidTo       *time.Time
	Reason        string
	ConditionType *string
	ItemKeys      []string
	CustomerID    *uuid.UUID
	PriceGroup    *string
	Currency      *string
	Percent       *string
	Amount        *Amount
}

// planned is a batch checked and ready to record in the request's
// transaction by its principal: its company and its records in the order
// they are recorded.
type planned struct {
	tx      pgx.Tx
	p       reqctx.Principal
	le      tenancy.Entity
	records []checkedPrice
	shown   []Proposal
}

// batchInvalid is the refusal of a batch whose records are not all right:
// every finding, at most maxBatchErrors of them.
func batchInvalid(code, detail string, bad []problem.FieldError) error {
	return problem.Unprocessable(code, detail, bad[:min(len(bad), maxBatchErrors)]...)
}

// requireReason refuses a reason of white space alone or of more than 200
// characters (422 request.validation_failed naming reason).
func requireReason(reason string) error {
	if strings.TrimSpace(reason) == "" || utf8.RuneCountInString(reason) > 200 {
		return problem.Invalid("request.validation_failed", "reason", "A batch is recorded for a reason of 1 to 200 characters.")
	}
	return nil
}

// checkAll checks each record of a batch as RecordPrice checks one,
// naming a wrong one's fields by field(i, f): every finding is collected,
// and none is written. An error that is not a refusal of the record's
// fields, such as a configuration that is not there, stops at once.
func (e *Endpoints) checkAll(ctx context.Context, tx pgx.Tx, le tenancy.Entity, ins []PriceInput, field func(i int, f string) string) ([]checkedPrice, []problem.FieldError, error) {
	out := make([]checkedPrice, len(ins))
	var bad []problem.FieldError
	for i, in := range ins {
		c, err := e.checkPrice(ctx, tx, le, in)
		var p *problem.Problem
		switch {
		case err == nil:
			out[i] = c
		case errors.As(err, &p) && len(p.Errors) > 0:
			for _, fe := range p.Errors {
				fe.Field = field(i, fe.Field)
				bad = append(bad, fe)
			}
		default:
			return nil, nil, err
		}
	}
	return out, bad, nil
}

// proposals are the checked records as a preview shows them.
func proposals(records []checkedPrice, line func(i int) int, basedOn func(i int) *Price) []Proposal {
	out := make([]Proposal, len(records))
	for i, c := range records {
		out[i] = Proposal{Price: c.proposed(), Kind: c.r.kind, Line: line(i), BasedOn: basedOn(i)}
	}
	return out
}

// proposed is a checked record as it would be recorded, without the id,
// the time and the person its recording gives it.
func (c checkedPrice) proposed() Price {
	in, r, s := c.in, c.r, c.s
	p := Price{LegalEntityID: in.LegalEntityID, ItemKey: in.ItemKey, CustomerID: in.CustomerID, PriceGroup: in.PriceGroup, ConditionType: in.ConditionType,
		Unit: r.unit, Currency: r.currency, UnitPrice: r.amount, PriceUnit: r.priceUnit, Percent: r.percent, Amount: r.fixed, ValidFrom: in.ValidFrom,
		ValidTo: in.ValidTo, ScaleBasis: s.basis, ScaleUnit: s.unit, ScaleCurrency: s.currency, Scale: s.levels}
	if r.currency != nil {
		exp := r.exp
		p.Exponent = &exp
	}
	return p // a batch's records have no value scale (a discount's): no scale currency to give digits of
}

// recordBatch records a checked batch: the batch first, then each record
// naming it, with its audit record and SalesPriceChanged as RecordPrice
// records one, and the batch's own audit record.
func recordBatch(ctx context.Context, origin, reason string, b planned) (PriceBatch, error) {
	tx, p := b.tx, b.p
	batch := PriceBatch{ID: uuid.Must(uuid.NewV7()), LegalEntityID: b.le.ID, Origin: origin, Reason: reason, Records: len(b.records), CreatedBy: p.ID}
	if err := tx.QueryRow(ctx, `INSERT INTO sales.price_batch (tenant_id, id, legal_entity_id, origin, reason, records, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING created_at`, p.TenantID, batch.ID, batch.LegalEntityID, origin, reason, batch.Records, p.ID).Scan(&batch.CreatedAt); err != nil {
		return PriceBatch{}, fmt.Errorf("sales: insert price batch %s: %w", batch.ID, err)
	}
	for _, c := range b.records {
		recorded, err := insertPrice(ctx, tx, p, b.le, c, &batch.ID)
		if err != nil {
			return PriceBatch{}, err
		}
		batch.RecordIDs = append(batch.RecordIDs, recorded.ID)
	}
	detail := map[string]any{"legal_entity_id": batch.LegalEntityID, "origin": origin, "reason": reason, "records": batch.Records}
	return batch, auditBatch(ctx, batch.ID, detail) // the caller drops the batch with the error, and the unit of work rolls it back
}

// auditBatch adds a batch's own audit record; its records publish their
// events one by one. It fails only outside a unit of work, whose audit
// buffer it adds to.
func auditBatch(ctx context.Context, id uuid.UUID, detail map[string]any) error {
	if err := audit.Record(ctx, "sales.price_batch.create", "sales.price_batch", id, detail); err != nil {
		return fmt.Errorf("sales: record price batch %s: %w", id, err)
	}
	return nil
}

// PreviewPriceChange checks a mass change and answers the records it
// would record, writing nothing.
func (e *Endpoints) PreviewPriceChange(ctx context.Context, in PriceChange) (tenancy.Entity, []Proposal, error) {
	b, err := e.planChange(ctx, in)
	return b.le, b.shown, err
}

// ChangePrices records a mass change: for each record valid on its day
// that it selects, the one determination takes of each key, a new record
// valid from the day with its rate changed, all in the request's
// transaction.
func (e *Endpoints) ChangePrices(ctx context.Context, in PriceChange) (PriceBatch, error) {
	b, err := e.planChange(ctx, in)
	if err != nil {
		return PriceBatch{}, err
	}
	return recordBatch(ctx, BatchChange, in.Reason, b)
}

// planChange checks a mass change: its request, then the records it
// selects, each changed and checked as a new record of the company.
func (e *Endpoints) planChange(ctx context.Context, in PriceChange) (planned, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return planned{}, err
	}
	le, err := e.company(ctx, in.LegalEntityID)
	if err != nil {
		return planned{}, err
	}
	ch, err := e.checkChange(ctx, tx, in)
	if err != nil {
		return planned{}, err
	}
	sources, err := changedRecords(ctx, tx, le.ID, in, ch.currency)
	if err != nil {
		return planned{}, err
	}
	field := func(i int, f string) string { return "prices[" + sources[i].ID.String() + "]." + f }
	ins := make([]PriceInput, len(sources))
	var tooLarge []problem.FieldError
	for i, src := range sources {
		if ins[i], err = ch.changed(src, in); err != nil { // only an amount out of range fails
			tooLarge = append(tooLarge, problem.FieldError{Field: "prices[" + src.ID.String() + "]", Code: "invalid", Message: "The changed amount is out of range."})
		}
	}
	if len(tooLarge) > 0 {
		return planned{}, batchInvalid("sales.price_change_invalid", "Some records the change selects would not be valid records; nothing was recorded.", tooLarge)
	}
	records, bad, err := e.checkAll(ctx, tx, le, ins, field)
	if err != nil {
		return planned{}, err
	}
	if len(bad) > 0 {
		return planned{}, batchInvalid("sales.price_change_invalid", "Some records the change selects would not be valid records; nothing was recorded.", bad)
	}
	shown := proposals(records, func(int) int { return 0 }, func(i int) *Price { return &sources[i] })
	return planned{tx: tx, p: p, le: le, records: records, shown: shown}, nil
}

// change is a mass change's rate checked: a factor (100 + percent) of 100,
// or an amount in minor units of currency, which the records it changes
// are in.
type change struct {
	factor   string
	amount   *money.Minor
	currency *string
}

// hundredPercent is the factor's divisor: a percentage of 100.
const hundredPercent = 100

// checkChange checks a mass change's request: its reason, its validity,
// the condition type it changes the records of, a price's or a fixed
// amount's (422 sales.unknown_condition_type, sales.price_change_kind), and
// its rate, a percentage more than -100 and at most 1000, not zero, or an
// amount not zero in a known currency, the one it filters by if it names
// one (422 sales.price_change_rate, sales.invalid_percent,
// sales.unknown_currency, sales.currency_mismatch).
func (e *Endpoints) checkChange(ctx context.Context, tx pgx.Tx, in PriceChange) (change, error) {
	if err := requireReason(in.Reason); err != nil {
		return change{}, err
	}
	if in.ValidTo != nil && in.ValidTo.Before(in.ValidFrom) {
		return change{}, problem.Invalid("sales.invalid_validity", "valid_to",
			"The new records are valid until a day not before the day they are valid from, "+in.ValidFrom.Format(time.DateOnly)+".")
	}
	if err := e.changeableType(ctx, in.ConditionType); err != nil {
		return change{}, err
	}
	switch {
	case (in.Percent == nil) == (in.Amount == nil):
		return change{}, problem.Invalid("sales.price_change_rate", "percent", "A mass change gives a percent or an amount, not both and not neither.")
	case in.Percent != nil:
		return changeByPercent(*in.Percent, in.Currency)
	}
	return changeByAmount(ctx, tx, *in.Amount, in.Currency)
}

// changeableType refuses a condition type the configuration does not
// have, and one whose records are not changed by a rate: a percentage
// discount's (a percent of a percent says nothing a client means) and a
// header type's, which has no records.
func (e *Endpoints) changeableType(ctx context.Context, code *string) error {
	if code == nil {
		return nil
	}
	cfg, _, err := e.Settings.Document(ctx)
	if err != nil {
		return fmt.Errorf("sales: condition type %s of a mass change: %w", *code, err)
	}
	t, ok := cfg.Pricing.ConditionType(*code)
	switch {
	case !ok:
		return problem.Invalid("sales.unknown_condition_type", "condition_type", "Condition type "+*code+" is not one of the configuration's (pricing.condition_types).")
	case t.Header || t.Kind == config.ConditionDiscountPercent:
		return problem.Invalid("sales.price_change_kind", "condition_type",
			"A mass change changes prices and fixed amounts; condition type "+*code+" is of kind "+t.Kind+".")
	}
	return nil
}

// thousand bounds a mass change's percentage from above.
var thousand = big.NewRat(1000, 1)

// changeByPercent is a change by a signed percentage of at most six
// decimals, more than -100 (a record keeps a value) and at most 1000, not
// zero (422 sales.invalid_percent naming percent).
func changeByPercent(percent string, filter *string) (change, error) {
	p, err := money.ParseDecimalRat(percent)
	if err != nil || !money.HasDecimals(p, money.QuantityDecimals) || p.Sign() == 0 || p.Cmp(new(big.Rat).Neg(hundred)) <= 0 || p.Cmp(thousand) > 0 {
		return change{}, problem.Invalid("sales.invalid_percent", "percent", fmt.Sprintf(
			"A mass change's percent is a signed decimal of at most %d decimals, more than -100 and at most 1000, and not zero.", money.QuantityDecimals))
	}
	return change{factor: money.PlainQuantity(p.Add(p, hundred)), currency: filter}, nil
}

// changeByAmount is a change by a signed amount, not zero, in a known
// currency: the records changed are in it, the currency the change names
// if it names one.
func changeByAmount(ctx context.Context, tx pgx.Tx, in Amount, filter *string) (change, error) {
	if filter != nil && *filter != in.Currency {
		return change{}, problem.Invalid("sales.currency_mismatch", "amount.currency", "The amount is in the currency of the records it changes, "+*filter+".")
	}
	exp, err := currency.Exponent(ctx, tx, in.Currency, problem.Invalid("sales.unknown_currency", "amount.currency", "The currency is not known."))
	if err != nil {
		return change{}, fmt.Errorf("sales: currency %s of a mass change: %w", in.Currency, err)
	}
	amount, err := currency.ParseAmount(in.Value, in.Currency, exp, "amount.amount")
	if err != nil {
		return change{}, fmt.Errorf("sales: amount of a mass change: %w", err)
	}
	if amount == 0 {
		return change{}, problem.Invalid("sales.price_change_rate", "amount.amount", "A mass change by an amount changes the records by an amount that is not zero.")
	}
	code := in.Currency
	return change{amount: &amount, currency: &code}, nil
}

// rated is an amount of a record changed: by the factor, rounded half
// away from zero at the minor unit, or by the amount. A result not more
// than zero is the record's check's to refuse.
func (ch change) rated(m money.Minor) (money.Minor, error) {
	if ch.amount != nil {
		v, err := money.Sum(m, *ch.amount)
		return v, errs.Wrapf(err, "sales: %s changed by %s", m, *ch.amount)
	}
	v, err := money.Scale(m, ch.factor, hundredPercent)
	return v, errs.Wrapf(err, "sales: %s changed by %s of 100", m, ch.factor)
}

// changed is the record src becomes: the same key, valid from the
// change's day until its last day or, without one, the record's, with its
// price, its scale levels' prices or its fixed amount changed.
func (ch change) changed(src Price, in PriceChange) (PriceInput, error) {
	out := PriceInput{LegalEntityID: src.LegalEntityID, ItemKey: src.ItemKey, CustomerID: src.CustomerID, PriceGroup: src.PriceGroup,
		ConditionType: src.ConditionType, Unit: src.Unit, PriceUnit: src.PriceUnit, ValidFrom: in.ValidFrom, ValidTo: cmp.Or(in.ValidTo, src.ValidTo),
		ScaleBasis: src.ScaleBasis}
	amount := func(m money.Minor) (*Amount, error) {
		v, err := ch.rated(m)
		return &Amount{Value: v.Plain(*src.Exponent), Currency: *src.Currency}, err
	}
	var err error
	if src.UnitPrice == nil { // a fixed amount, which has no scale
		out.Amount, err = amount(*src.Amount)
		return out, err
	}
	if out.UnitPrice, err = amount(*src.UnitPrice); err != nil {
		return out, err
	}
	for _, l := range src.Scale {
		level := ScaleLevelInput{FromQuantity: &Measure{Value: *l.FromQuantity, Unit: *src.ScaleUnit}}
		if level.UnitPrice, err = amount(*l.UnitPrice); err != nil {
			return out, err
		}
		out.Scale = append(out.Scale, level)
	}
	return out, nil
}

// changedRecords are the records a mass change selects: of the company,
// valid on its day, prices and fixed amounts of its condition type (none:
// those recorded without a type), narrowed by its filters, and of each
// key (item key, customer, price group, type, unit and currency) the one a
// determination takes (ADR-0067 §10), by key. More than maxBatchRecords
// is refused (422 sales.price_batch_too_large), none too (422
// sales.price_change_empty), both naming valid_from.
func changedRecords(ctx context.Context, tx pgx.Tx, le uuid.UUID, in PriceChange, curr *string) ([]Price, error) {
	keys := in.ItemKeys
	if keys == nil {
		keys = []string{}
	}
	rows, _ := tx.Query(ctx, `SELECT s.* FROM (SELECT DISTINCT ON (p.item_key, p.customer_id, p.price_group, p.condition_type, p.uom_code, p.currency)
			`+priceColumns+` `+priceFrom+`
		WHERE p.legal_entity_id = $1 AND p.valid_from <= $2 AND (p.valid_to IS NULL OR p.valid_to >= $2) AND p.percent IS NULL
			AND p.condition_type IS NOT DISTINCT FROM $3 AND (cardinality($4::text[]) = 0 OR p.item_key = ANY($4)) AND ($5::uuid IS NULL OR p.customer_id = $5)
			AND ($6::text IS NULL OR p.price_group = $6) AND ($7::text IS NULL OR p.currency = $7)
		ORDER BY p.item_key, p.customer_id, p.price_group, p.condition_type, p.uom_code, p.currency, p.valid_from DESC, p.created_at DESC, p.id DESC) s
		ORDER BY s.item_key, s.customer_id NULLS FIRST, s.price_group NULLS FIRST, s.uom_code, s.currency, s.id LIMIT $8`,
		le, in.ValidFrom, in.ConditionType, keys, in.CustomerID, in.PriceGroup, curr, maxBatchRecords+1)
	prices, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Price, error) { return scanPrice(r) })
	if err != nil {
		return nil, fmt.Errorf("sales: records of a mass change: %w", err)
	}
	switch {
	case len(prices) > maxBatchRecords:
		return nil, problem.Invalid("sales.price_batch_too_large", "valid_from",
			fmt.Sprintf("The change selects more than %d records; narrow it by item keys, customer, price group or currency.", maxBatchRecords))
	case len(prices) == 0:
		return nil, problem.Invalid("sales.price_change_empty", "valid_from", "No price or fixed amount the change selects is valid on "+in.ValidFrom.Format(time.DateOnly)+".")
	}
	return prices, withScales(ctx, tx, prices)
}
