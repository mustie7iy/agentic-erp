package inventory

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	platformcurrency "github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A write-down run's statuses: computed, its lines kept and nothing
// posted; posted, its write-down on the books as the company's allowance
// in force; reversed, that allowance reversed by the company's next
// posted run (V373 slice 2).
const (
	NRVComputed = "computed"
	NRVPosted   = "posted"
	NRVReversed = "reversed"
)

// NRVRun is a company's write-down of inventories to net realisable value
// as at a key date (V373; IAS 2 ¶9 and ¶29), item by item: its totals in
// the company's currency as computed.
type NRVRun struct {
	ID, LegalEntityID                    uuid.UUID
	KeyDate                              time.Time
	Currency                             string
	Exponent                             int
	Status                               string
	CarryingValue, WriteDown             money.Minor
	LineCount, WithoutValue, WrittenDown int32
	// NegativeValue counts the lines worth less than nothing as at the key
	// date, which are kept and not written down.
	NegativeValue int32
	CreatedAt     time.Time
	CreatedBy     uuid.UUID
	Version       int32
	// PostedAt and PostedBy, once posted; Entry, the journal entry posted
	// (none when nothing was written down); ReversedBy, the company's run
	// posted after it, and Reversal, its entry's reversal; Replaced, the
	// company's run in force when it was posted, which it reversed.
	PostedAt             *time.Time
	PostedBy             *uuid.UUID
	Entry, Reversal      entryRef
	ReversedBy, Replaced *uuid.UUID
}

// NRVLine is a run's line: a valuation with stock as at the key date, its
// quantity and carrying value then, the net realisable value entered for
// it per price unit (none: ValueID, Price and Value nil), that value of
// its stock and the write-down it needs.
type NRVLine struct {
	LineNo                  int32
	ValuationID, MaterialID uuid.UUID
	PlantID                 uuid.UUID
	ValuationClass          string
	PriceUnit               int32
	Quantity                string
	CarryingValue           money.Minor
	ValueID                 *uuid.UUID
	Price, Value            *money.Minor
	WriteDown               money.Minor
}

// stockAsAt reads a company's valuations with stock as at the end of the
// key date, in the order they were created, with the net realisable value
// entered for each and that day: a valuation's quantity and value then
// are its quantity and value now less what its material documents' lines
// posted after the day moved and its revaluations posted after the day
// added (ADR-0044 As built V549: a valuation changes by nothing else).
// Lines of documents created before the valuation, which it never held
// (S1c), are left out. One statement, so one snapshot.
const stockAsAt = `WITH v AS (
		SELECT id, material_id, plant_id, valuation_class, price_unit, quantity, value, created_at FROM inventory.valuation WHERE legal_entity_id = $1),
	later AS (
		SELECT v.id, sum(m.quantity) AS quantity, sum(m.amount) AS amount
		FROM v JOIN inventory.movement m ON m.material_id = v.material_id AND m.plant_id = v.plant_id
			JOIN inventory.material_document d ON d.tenant_id = m.tenant_id AND d.id = m.material_document_id
		WHERE d.posting_date > $2 AND d.created_at >= v.created_at
		GROUP BY v.id),
	revalued AS (
		SELECT r.valuation_id AS id, sum(r.amount) AS amount FROM (
			SELECT valuation_id, amount FROM inventory.price_change WHERE posting_date > $2
			UNION ALL
			SELECT valuation_id, amount FROM inventory.invoice_difference WHERE posting_date > $2) r
		WHERE r.valuation_id IN (SELECT id FROM v)
		GROUP BY r.valuation_id)
	SELECT v.id, v.material_id, v.plant_id, v.valuation_class, v.price_unit, trim_scale(v.quantity - coalesce(l.quantity, 0))::text,
		(v.value - coalesce(l.amount, 0) - coalesce(r.amount, 0))::bigint, n.id, n.price
	FROM v LEFT JOIN later l ON l.id = v.id LEFT JOIN revalued r ON r.id = v.id
		LEFT JOIN inventory.net_realizable_value n ON n.valuation_id = v.id AND n.key_date = $2
	WHERE v.quantity - coalesce(l.quantity, 0) > 0
	ORDER BY v.created_at, v.id`

// ComputeNRV computes a company's write-down run as at a key date (V373,
// ADR-0082 As built V373): a line for each valuation with stock as at the
// end of the day, its carrying value compared with the net realisable
// value entered for it, and keeps the run with its lines and totals,
// changing nothing else. The company is one the caller may act in (422
// request.reference_not_found) and the key date not after its date today
// (422 inventory.nrv_key_date_invalid). A company with no stock as at the
// key date gets a run of no lines: posted, it releases the allowance of
// the run in force (ADR-0082 As built V373 slice 2). Audited.
func (e *Endpoints) ComputeNRV(ctx context.Context, legalEntity uuid.UUID, keyDate time.Time) (NRVRun, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return NRVRun{}, err
	}
	a, err := access(ctx)
	if err != nil {
		return NRVRun{}, err
	}
	le, err := tenancy.Accessible(ctx, e.LegalEntities, a, legalEntity, "legal_entity_id")
	if err != nil {
		return NRVRun{}, err
	}
	co, err := e.companyOf(ctx, le.ID)
	if err != nil {
		return NRVRun{}, err
	}
	if keyDate.After(co.day.Date) {
		return NRVRun{}, problem.Invalid("inventory.nrv_key_date_invalid", "key_date", fmt.Sprintf("Company %s's stock is valued as at a day "+
			"it has reached; today is %s there.", le.Code, co.day.Date.Format(time.DateOnly)))
	}
	exp, err := platformcurrency.Exponent(ctx, tx, le.LocalCurrency, nil)
	if err != nil {
		return NRVRun{}, fmt.Errorf("inventory: currency of company %s: %w", le.Code, err)
	}
	lines, err := nrvLines(ctx, tx, le, keyDate)
	if err != nil {
		return NRVRun{}, err
	}
	run := NRVRun{ID: uuid.Must(uuid.NewV7()), LegalEntityID: le.ID, KeyDate: keyDate, Currency: le.LocalCurrency, Exponent: exp, Status: NRVComputed,
		CreatedBy: p.ID}
	if err := totalNRV(&run, lines); err != nil {
		return NRVRun{}, err
	}
	if err := insertNRVRun(ctx, tx, p, run, lines); err != nil {
		return NRVRun{}, err
	}
	out, err := loadNRVRun(ctx, tx, run.ID, false)
	if err != nil {
		return NRVRun{}, err
	}
	return out, recordNRVRun(ctx, "inventory.nrv_run.create", out, le.Code)
}

// nrvLines are the company's lines as at the key date, each valued at the
// net realisable value entered for it: its quantity at the value per
// price unit, rounded half away from zero (as a standard price values a
// stock, valuation_standard_value), and the write-down the carrying value
// exceeds it by (IAS 2 ¶9).
func nrvLines(ctx context.Context, tx pgx.Tx, le tenancy.Entity, keyDate time.Time) ([]NRVLine, error) {
	rows, _ := tx.Query(ctx, stockAsAt, le.ID, keyDate)
	var lines []NRVLine
	var l NRVLine
	var valueID pgtype.UUID
	var price pgtype.Int8
	_, err := pgx.ForEachRow(rows, []any{&l.ValuationID, &l.MaterialID, &l.PlantID, &l.ValuationClass, &l.PriceUnit, &l.Quantity, &l.CarryingValue,
		&valueID, &price}, func() error {
		line := l
		line.LineNo = int32(len(lines) + 1)
		if valueID.Valid {
			id, p := uuid.UUID(valueID.Bytes), money.Minor(price.Int64)
			worth, err := money.Round(new(big.Rat).Quo(new(big.Rat).Mul(money.ParseRat(l.Quantity), rat(p)), rat(money.Minor(l.PriceUnit))), 0)
			if err != nil {
				return errAmountRange
			}
			line.ValueID, line.Price, line.Value, line.WriteDown = &id, &p, &worth, max(l.CarryingValue-worth, 0)
		}
		lines = append(lines, line)
		return nil
	})
	switch {
	case errors.Is(err, errAmountRange):
		return nil, problem.Unprocessable("inventory.amount_too_large", "A material's stock at its net realisable value in company "+le.Code+
			" is beyond the range of an amount.")
	case err != nil:
		return nil, fmt.Errorf("inventory: stock of company %s as at %s: %w", le.Code, keyDate.Format(time.DateOnly), err)
	}
	return lines, nil
}

// errAmountRange is a value beyond the range of an amount.
var errAmountRange = errors.New("inventory: beyond the range of an amount")

// totalNRV adds the lines up into the run.
func totalNRV(run *NRVRun, lines []NRVLine) error {
	carrying, down := make([]money.Minor, len(lines)), make([]money.Minor, len(lines))
	for i, l := range lines {
		carrying[i], down[i] = l.CarryingValue, l.WriteDown
		switch {
		case l.ValueID == nil:
			run.WithoutValue++
		case l.WriteDown > 0:
			run.WrittenDown++
		}
		if l.CarryingValue < 0 {
			run.NegativeValue++
		}
	}
	run.LineCount = int32(len(lines))
	var err1, err2 error
	run.CarryingValue, err1 = money.Sum(carrying...)
	run.WriteDown, err2 = money.Sum(down...)
	if err := errors.Join(err1, err2); err != nil {
		return problem.Unprocessable("inventory.amount_too_large", "The company's stock as at the key date is beyond the range of an amount.")
	}
	return nil
}

// insertNRVRun keeps the run and its lines.
func insertNRVRun(ctx context.Context, tx pgx.Tx, p reqctx.Principal, run NRVRun, lines []NRVLine) error {
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.nrv_run (tenant_id, id, legal_entity_id, key_date, currency, status, carrying_value, write_down,
			line_count, without_value, written_down, negative_value, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		p.TenantID, run.ID, run.LegalEntityID, run.KeyDate, run.Currency, run.Status, run.CarryingValue, run.WriteDown, run.LineCount, run.WithoutValue,
		run.WrittenDown, run.NegativeValue, p.ID); err != nil {
		return fmt.Errorf("inventory: keep write-down run %s: %w", run.ID, err)
	}
	n := len(lines)
	nos, valuations, ms, plants := make([]int32, n), make([]uuid.UUID, n), make([]uuid.UUID, n), make([]uuid.UUID, n)
	classes, units, qty := make([]string, n), make([]int32, n), make([]string, n)
	carrying, down := make([]int64, n), make([]int64, n)
	ids, prices, values := make([]pgtype.UUID, n), make([]pgtype.Int8, n), make([]pgtype.Int8, n)
	for i, l := range lines {
		nos[i], valuations[i], ms[i], plants[i], classes[i], units[i], qty[i] = l.LineNo, l.ValuationID, l.MaterialID, l.PlantID, l.ValuationClass,
			l.PriceUnit, l.Quantity
		carrying[i], down[i] = int64(l.CarryingValue), int64(l.WriteDown)
		if l.ValueID != nil {
			ids[i], prices[i], values[i] = pgtype.UUID{Bytes: *l.ValueID, Valid: true}, pgtype.Int8{Int64: int64(*l.Price), Valid: true},
				pgtype.Int8{Int64: int64(*l.Value), Valid: true}
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.nrv_run_line (tenant_id, run_id, line_no, valuation_id, material_id, plant_id, valuation_class,
			price_unit, quantity, carrying_value, net_realizable_value_id, price, net_realizable_value, write_down)
		SELECT $1, $2, i.* FROM unnest($3::integer[], $4::uuid[], $5::uuid[], $6::uuid[], $7::text[], $8::integer[], $9::numeric[], $10::bigint[],
			$11::uuid[], $12::bigint[], $13::bigint[], $14::bigint[]) AS i`,
		p.TenantID, run.ID, nos, valuations, ms, plants, classes, units, qty, carrying, ids, prices, values, down); err != nil {
		return fmt.Errorf("inventory: keep the %d lines of write-down run %s: %w", n, run.ID, err)
	}
	return nil
}

const nrvRunSelect = `SELECT r.id, r.legal_entity_id, r.key_date, r.currency, c.exponent, r.status, r.carrying_value, r.write_down, r.line_count,
		r.without_value, r.written_down, r.negative_value, r.created_at, r.created_by, r.version, r.posted_at, r.posted_by, r.journal_entry_id,
		r.journal_entry_year, r.journal_entry_number, r.reversed_by_run_id, r.reversal_entry_id, r.reversal_entry_year, r.reversal_entry_number,
		(SELECT p.id FROM inventory.nrv_run p WHERE p.reversed_by_run_id = r.id) AS replaced_run_id
	FROM inventory.nrv_run r JOIN ref.currency c ON c.code = r.currency`

func scanNRVRun(row pgx.Row) (NRVRun, error) {
	var r NRVRun
	err := row.Scan(&r.ID, &r.LegalEntityID, &r.KeyDate, &r.Currency, &r.Exponent, &r.Status, &r.CarryingValue, &r.WriteDown, &r.LineCount,
		&r.WithoutValue, &r.WrittenDown, &r.NegativeValue, &r.CreatedAt, &r.CreatedBy, &r.Version, &r.PostedAt, &r.PostedBy, &r.Entry.id, &r.Entry.year,
		&r.Entry.number, &r.ReversedBy, &r.Reversal.id, &r.Reversal.year, &r.Reversal.number, &r.Replaced)
	return r, errs.Wrapf(err, "scan write-down run")
}

// loadNRVRun reads a run of a company the caller may act in, locked for
// update when lock; another company's is not found.
func loadNRVRun(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (NRVRun, error) {
	a, err := access(ctx)
	if err != nil {
		return NRVRun{}, err
	}
	query := nrvRunSelect + ` WHERE r.id = $1`
	if lock {
		query += ` FOR UPDATE OF r`
	}
	r, err := scanNRVRun(tx.QueryRow(ctx, query, id))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !a.Allows(r.LegalEntityID)) {
		return NRVRun{}, problem.NotFoundOf("write-down run")
	}
	if err != nil {
		return NRVRun{}, fmt.Errorf("inventory: read write-down run %s: %w", id, err)
	}
	return r, nil
}

// recordNRVRun adds a run's audit record, with its totals.
func recordNRVRun(ctx context.Context, action string, r NRVRun, company string) error {
	return errs.Wrapf(audit.Record(ctx, action, "inventory.nrv_run", r.ID, nrvDetail(r, company)), "inventory: record write-down run %s", r.ID)
}

// nrvDetail is a run's audit detail: its company, key date, status and
// totals.
func nrvDetail(r NRVRun, company string) map[string]any {
	return map[string]any{"legal_entity_id": r.LegalEntityID, "legal_entity_code": company, "key_date": r.KeyDate.Format(time.DateOnly),
		"status": r.Status, "carrying_value": money.EventAmount(r.CarryingValue, r.Currency, r.Exponent),
		"write_down": money.EventAmount(r.WriteDown, r.Currency, r.Exponent), "line_count": r.LineCount, "without_value": r.WithoutValue,
		"written_down": r.WrittenDown, "negative_value": r.NegativeValue}
}
