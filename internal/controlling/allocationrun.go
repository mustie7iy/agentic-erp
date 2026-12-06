package controlling

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Runs of allocation cycles (ADR-0064 §5, T60f, T60g). A run for a fiscal
// period reads the sender's primary costs of the period per account and
// posts one entry through the ledger's port. A distribution's entry
// credits, per account, the sender with its cost and debits each receiver
// with its share on the same account; an assessment's credits the sender
// with the total of its costs and debits each receiver with its share, all
// on the cycle's assessment account, so the sender's primary costs stay on
// their accounts. The shares are split with money.Allocate so they add up
// to the amount to the minor unit. Every cycle of the sender is held FOR
// UPDATE from before the run is looked for and the costs are read until
// the run is kept (heldCycle), so there is one run per cycle and period,
// which the database holds too, and two cycles of one sender never charge
// the same cost: a distribution leaves none behind, and a sender assessed
// for a period is not run again for it (senderAssessed).

func init() {
	// A code is checked by its constraint alone. A second run is refused by
	// the application, which holds the cycle FOR UPDATE; the constraint
	// backs that up for any other writer.
	problem.RegisterConstraint("allocation_cycle_code_once", func() *problem.Problem {
		return problem.Conflict("controlling.allocation_cycle_exists", "The legal entity already has an allocation cycle with this code.")
	})
	// One run in force per cycle and period (T60k): the next attempt once
	// the run before it is reversed.
	problem.RegisterConstraint("allocation_run_once", runExists)
	problem.RegisterConstraint("allocation_run_attempt_once", runExists)
	problem.RegisterConstraint("allocation_run_in_force_once", runExists)
}

func runExists() *problem.Problem {
	return problem.Conflict("controlling.allocation_run_exists", "The allocation cycle was already run for this period.")
}

// allocationRun is a row of controlling.allocation_run with its cycle's
// code, name, kind and sender; SenderCode is named by the ledger's port
// when the run is shown.
type allocationRun struct {
	ID, CycleID, LegalEntityID uuid.UUID
	CycleCode, CycleName, Kind string
	FiscalYear, FiscalPeriod   int16
	PostingDate                time.Time
	SenderID                   uuid.UUID
	SenderCode                 string
	EntryID                    uuid.UUID
	DocumentNumber             string
	Amount                     money.Minor
	Accounts                   int32
	CreatedAt                  time.Time
	CreatedBy                  uuid.UUID
	// Attempt is the run's place among its cycle's runs of the period, one
	// more after each reversal; Reversal is its reversal, nil while it is
	// in force (T60k).
	Attempt  int16
	Reversal *runReversal
	// Values are the key figure's values a run by key figure took its
	// shares from, for its audit record; Bases the actual values a run by
	// actual values took them from, for its result and audit record (T60s).
	// Neither is kept on the run.
	Values []shareValue
	Bases  []baseValue
}

// runReversal is a run's reversal (controlling.allocation_run_reversal).
type runReversal struct {
	EntryID        uuid.UUID
	DocumentNumber string
	CreatedAt      time.Time
	CreatedBy      uuid.UUID
}

// runSelect reads runs with their cycles and reversals, as one relation
// r: a listing's cursor names the run's id without a table
// (pagination.Keyset).
const runSelect = `SELECT r.id, r.cycle_id, r.legal_entity_id, r.cycle_code, r.cycle_name, r.kind, r.fiscal_year, r.fiscal_period, r.posting_date,
	r.sender_cost_center_id, r.journal_entry_id, r.document_number, r.amount, r.account_count, r.created_at, r.created_by, r.attempt,
	r.reversal_journal_entry_id, r.reversal_document_number, r.reversed_at, r.reversed_by
	FROM (SELECT a.id, a.cycle_id, a.legal_entity_id, c.code, c.name, c.kind, a.fiscal_year, a.fiscal_period, a.posting_date, c.sender_cost_center_id,
			a.journal_entry_id, a.document_number, a.amount, a.account_count, a.created_at, a.created_by, a.attempt, v.journal_entry_id, v.document_number,
			v.created_at, v.created_by
		FROM controlling.allocation_run a JOIN controlling.allocation_cycle c ON c.tenant_id = a.tenant_id AND c.id = a.cycle_id
		LEFT JOIN controlling.allocation_run_reversal v ON v.tenant_id = a.tenant_id AND v.run_id = a.id)
		AS r(id, cycle_id, legal_entity_id, cycle_code, cycle_name, kind, fiscal_year, fiscal_period, posting_date, sender_cost_center_id,
			journal_entry_id, document_number, amount, account_count, created_at, created_by, attempt, reversal_journal_entry_id, reversal_document_number,
			reversed_at, reversed_by)`

func scanRun(r pgx.Row) (allocationRun, error) {
	var a allocationRun
	var entry, by *uuid.UUID
	var number *string
	var at *time.Time
	err := r.Scan(&a.ID, &a.CycleID, &a.LegalEntityID, &a.CycleCode, &a.CycleName, &a.Kind, &a.FiscalYear, &a.FiscalPeriod, &a.PostingDate, &a.SenderID,
		&a.EntryID, &a.DocumentNumber, &a.Amount, &a.Accounts, &a.CreatedAt, &a.CreatedBy, &a.Attempt, &entry, &number, &at, &by)
	if entry != nil { // the reversal's columns are NOT NULL: all or none
		a.Reversal = &runReversal{EntryID: *entry, DocumentNumber: *number, CreatedAt: *at, CreatedBy: *by}
	}
	return a, errs.Wrapf(err, "controlling: scan allocation run")
}

func runToAPI(r allocationRun, currency string, exp int) gen.AllocationRun {
	out := gen.AllocationRun{ID: r.ID, AllocationCycleID: r.CycleID, AllocationCycleCode: r.CycleCode, AllocationCycleName: r.CycleName, Kind: r.Kind,
		LegalEntityID: r.LegalEntityID, FiscalYear: int32(r.FiscalYear), FiscalPeriod: int32(r.FiscalPeriod), PostingDate: r.PostingDate,
		SenderCostCenterID: r.SenderID, SenderCostCenterCode: r.SenderCode, Amount: apitypes.Money(r.Amount, currency, exp), AccountCount: r.Accounts,
		JournalEntryID: r.EntryID, JournalEntryNumber: r.DocumentNumber, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy}
	if v := r.Reversal; v != nil {
		out.ReversalJournalEntryID, out.ReversalJournalEntryNumber = gen.NewOptUUID(v.EntryID), gen.NewOptString(v.DocumentNumber)
		out.ReversedAt, out.ReversedBy = gen.NewOptDateTime(v.CreatedAt), gen.NewOptUUID(v.CreatedBy)
	}
	return out
}

// fixedWeights are the receivers' parts of the whole by the cycle's fixed
// percentages, in the cycle's order.
func fixedWeights(c cycle) []*big.Rat {
	out := make([]*big.Rat, len(c.Receivers))
	for j, r := range c.Receivers {
		out[j] = big.NewRat(int64(r.ShareBP), wholeBP)
	}
	return out
}

// split divides an amount among the receivers by their parts of the
// whole: the amount times each part, divided by largest remainder
// (money.Allocate), so the shares add up to the amount to the minor unit.
func split(amount money.Minor, weights []*big.Rat) ([]money.Minor, error) {
	exact := make([]*big.Rat, len(weights))
	for j, w := range weights {
		exact[j] = new(big.Rat).Mul(big.NewRat(int64(amount), 1), w)
	}
	return money.Allocate(exact)
}

// distributionLines are a distribution's lines, account by account in
// the order the costs came in: the sender credited with the account's
// cost and each receiver, in the cycle's order, debited with its share
// of it, a receiver whose share rounds to nothing left out; and the total
// moved. An account's shares are its cost split by the receivers' parts
// of the whole (weights, in the cycle's order), so they add up to the
// cost to the minor unit and the entry balances per account.
func distributionLines(c cycle, costs []accountCost, weights []*big.Rat) ([]ledger.PostingLine, money.Minor, error) {
	var lines []ledger.PostingLine
	amounts := make([]money.Minor, len(costs))
	for i, cost := range costs {
		amounts[i] = cost.Amount
		shares, err := split(cost.Amount, weights)
		if err != nil {
			return nil, 0, fmt.Errorf("controlling: shares of account %s in allocation cycle %s: %w", cost.Number, c.ID, err)
		}
		lines = append(lines, ledger.PostingLine{AccountID: cost.AccountID, Amount: -cost.Amount, CostCenterID: &c.SenderID})
		for j, share := range shares {
			if share != 0 {
				lines = append(lines, ledger.PostingLine{AccountID: cost.AccountID, Amount: share, CostCenterID: &c.Receivers[j].CostCenterID})
			}
		}
	}
	total, err := money.Sum(amounts...)
	if err != nil {
		return nil, 0, fmt.Errorf("controlling: total of allocation cycle %s: %w", c.ID, err)
	}
	return lines, total, nil
}

// assessmentLines are an assessment's lines, all on the cycle's assessment
// account: the sender credited with the total of its costs and each
// receiver, in the cycle's order, debited with its share of it, a
// receiver whose share rounds to nothing left out; and the total charged.
// The shares are the total split by the receivers' parts of the whole
// (weights), so they add up to the total to the minor unit and the entry
// balances on the account. Costs that add up to nothing have no lines.
func assessmentLines(c cycle, costs []accountCost, weights []*big.Rat) ([]ledger.PostingLine, money.Minor, error) {
	amounts := make([]money.Minor, len(costs))
	for i, cost := range costs {
		amounts[i] = cost.Amount
	}
	total, err := money.Sum(amounts...)
	if err != nil {
		return nil, 0, fmt.Errorf("controlling: total of allocation cycle %s: %w", c.ID, err)
	}
	if total == 0 {
		return nil, 0, nil
	}
	shares, err := split(total, weights)
	if err != nil {
		return nil, 0, fmt.Errorf("controlling: shares of allocation cycle %s: %w", c.ID, err)
	}
	lines := []ledger.PostingLine{{AccountID: *c.AssessmentID, Amount: -total, CostCenterID: &c.SenderID}}
	for j, share := range shares {
		if share != 0 {
			lines = append(lines, ledger.PostingLine{AccountID: *c.AssessmentID, Amount: share, CostCenterID: &c.Receivers[j].CostCenterID})
		}
	}
	return lines, total, nil
}

// fixedAmountLines are an assessment by fixed amounts' lines, all on the
// cycle's assessment account: each receiver, in the cycle's order, debited
// with its amount and the sender credited with their total, whatever its
// costs; and the total charged.
func fixedAmountLines(c cycle) ([]ledger.PostingLine, money.Minor, error) {
	amounts := make([]money.Minor, len(c.Receivers))
	for j, r := range c.Receivers {
		amounts[j] = r.Amount
	}
	total, err := money.Sum(amounts...)
	if err != nil {
		return nil, 0, fmt.Errorf("controlling: total of allocation cycle %s: %w", c.ID, err)
	}
	lines := []ledger.PostingLine{{AccountID: *c.AssessmentID, Amount: -total, CostCenterID: &c.SenderID}}
	for j := range c.Receivers {
		lines = append(lines, ledger.PostingLine{AccountID: *c.AssessmentID, Amount: c.Receivers[j].Amount, CostCenterID: &c.Receivers[j].CostCenterID})
	}
	return lines, total, nil
}

// runLines are the lines of the cycle's run by its kind, with the amount
// charged, the costs split by the receivers' parts of the whole.
func runLines(c cycle, costs []accountCost, weights []*big.Rat) ([]ledger.PostingLine, money.Minor, error) {
	if c.Kind == CycleAssessment {
		return assessmentLines(c, costs, weights)
	}
	return distributionLines(c, costs, weights)
}

// shareValue is a receiver's value of its segment's key figure in the
// period run, as the run's audit record keeps it.
type shareValue struct {
	Segment      int16
	CostCenterID uuid.UUID
	Code, Value  string
}

// keyFigureWeights are the receivers' parts of the whole by their values
// of the cycle's key figure in the period: each value over their total,
// exact; a receiver without a value takes nothing. A negative value, or
// values that add up to nothing, refuse the run (409) before anything is
// posted: no share can be taken from them. It returns the values used,
// in the cycle's order, for the run's audit record.
func keyFigureWeights(ctx context.Context, tx pgx.Tx, c cycle, period ledger.FiscalPeriod) ([]*big.Rat, []shareValue, error) {
	centers := make([]uuid.UUID, len(c.Receivers))
	for j, r := range c.Receivers {
		centers[j] = r.CostCenterID
	}
	values, err := receiverValues(ctx, tx, *c.KeyFigureID, period, centers)
	if err != nil {
		return nil, nil, err
	}
	total, weights, used := new(big.Rat), make([]*big.Rat, len(c.Receivers)), make([]shareValue, len(c.Receivers))
	for j, r := range c.Receivers {
		text := cmp.Or(values[r.CostCenterID], "0")
		v, _ := new(big.Rat).SetString(text) // a numeric column's text, or 0: always a decimal
		if v.Sign() < 0 {
			return nil, nil, problem.Conflict("controlling.allocation_key_figure_negative", fmt.Sprintf("Receiver %s's value of key figure %s in %d/%d is %s: "+
				"no share is taken from a negative value; post a correction first.", r.Code, c.KeyFigureCode, period.FiscalYear, period.Number, text))
		}
		total.Add(total, v)
		weights[j], used[j] = v, shareValue{CostCenterID: r.CostCenterID, Code: r.Code, Value: text}
	}
	if total.Sign() == 0 {
		return nil, nil, problem.Conflict("controlling.allocation_key_figure_missing", fmt.Sprintf("The receivers have no values of key figure %s in %d/%d, "+
			"so the costs have nothing to be shared by; post the period's values first.", c.KeyFigureCode, period.FiscalYear, period.Number))
	}
	for j := range weights {
		weights[j].Quo(weights[j], total)
	}
	return weights, used, nil
}

// baseValue is a receiver's actual value of the period on its segment's
// basis accounts, which a run by actual values took its share from (T60s).
type baseValue struct {
	Segment      int16
	CostCenterID uuid.UUID
	Code         string
	Value        money.Minor
}

// actualWeights are the receivers' parts of the whole by their actual
// values of the period on the cycle's basis accounts (T60s): each value
// over their total, exact. A value is what the cost center report shows
// for the receiver on the accounts, a cost account's debit and a revenue
// account's credit counted positive (the accounts are all of one kind); a
// receiver without postings on them takes nothing. A negative value, or
// values that add up to nothing, refuse the run (409) before anything is
// posted: no share can be taken from them. Read before the run's own
// entry, so they are the values the period held when it was run. It
// returns the values used, in the cycle's order.
func (e *Endpoints) actualWeights(ctx context.Context, c cycle, period ledger.FiscalPeriod) ([]*big.Rat, []baseValue, error) {
	centers, onBasis := make([]uuid.UUID, len(c.Receivers)), map[uuid.UUID]bool{}
	for j, r := range c.Receivers {
		centers[j] = r.CostCenterID
	}
	for _, a := range c.BasisAccounts {
		onBasis[a.ID] = true
	}
	actuals, err := e.centerActuals(ctx, c.LegalEntityID, centers, period)
	if err != nil {
		return nil, nil, err
	}
	byCenter := map[uuid.UUID][]money.Minor{}
	for _, a := range actuals {
		if onBasis[a.AccountID] {
			byCenter[a.CenterID] = append(byCenter[a.CenterID], a.Amount)
		}
	}
	bases, values := make([]baseValue, len(c.Receivers)), make([]money.Minor, len(c.Receivers))
	for j, r := range c.Receivers {
		value, err := money.Sum(byCenter[r.CostCenterID]...)
		if err != nil {
			return nil, nil, fmt.Errorf("controlling: actual value of receiver %s of allocation cycle %s: %w", r.Code, c.ID, err)
		}
		if c.BasisAccounts[0].Revenue { // a revenue is a credit: counted positive
			value = -value
		}
		bases[j], values[j] = baseValue{CostCenterID: r.CostCenterID, Code: r.Code, Value: value}, value
	}
	weights, err := baseWeights(c, period, bases, values)
	return weights, bases, err
}

// baseWeights are the receivers' actual values over their total, or the
// run's refusal when a value is negative or they add up to nothing.
func baseWeights(c cycle, period ledger.FiscalPeriod, bases []baseValue, values []money.Minor) ([]*big.Rat, error) {
	for _, b := range bases {
		if b.Value < 0 {
			return nil, problem.Conflict("controlling.allocation_actual_base_negative", fmt.Sprintf("Receiver %s's actual value on the cycle's accounts in %d/%d "+
				"is negative: no share is taken from a negative value.", b.Code, period.FiscalYear, period.Number))
		}
	}
	total, err := money.Sum(values...)
	if err != nil {
		return nil, fmt.Errorf("controlling: actual values of allocation cycle %s: %w", c.ID, err)
	}
	if total == 0 {
		return nil, problem.Conflict("controlling.allocation_actual_base_zero", fmt.Sprintf("The receivers have no actual values on the cycle's accounts "+
			"in %d/%d, so the costs have nothing to be shared by.", period.FiscalYear, period.Number))
	}
	weights := make([]*big.Rat, len(values))
	for j, v := range values {
		weights[j] = big.NewRat(int64(v), int64(total))
	}
	return weights, nil
}

// senderAssessed refuses a run for a period in which a cycle naming one
// of the cycle's senders, in any segment, was already run as an
// assessment: an assessment leaves its senders' primary costs on their
// accounts, so another run of the period, of whichever cycle and kind,
// would read them again and charge them a second time. An assessment by
// fixed amounts counts too: it charged the receivers for the sender's
// period already, and a run of the costs besides would charge them twice
// for it (ADR-0064 As built T60k, default 6). A reversed run counts no
// more. The senders' cycles are held (heldCycle), so no such run is under
// way.
func senderAssessed(ctx context.Context, tx pgx.Tx, c cycle, period ledger.FiscalPeriod) error {
	var center uuid.UUID
	var code, number string
	err := tx.QueryRow(ctx, `SELECT s.center, c.code, r.document_number FROM controlling.allocation_run r
		JOIN controlling.allocation_cycle c ON c.tenant_id = r.tenant_id AND c.id = r.cycle_id
		CROSS JOIN LATERAL (SELECT c.sender_cost_center_id UNION ALL SELECT d.cost_center_id FROM controlling.allocation_sender d
			WHERE d.tenant_id = c.tenant_id AND d.cycle_id = c.id) AS s(center)
		WHERE c.legal_entity_id = $1 AND s.center = ANY($2) AND c.kind = $3 AND r.fiscal_year = $4 AND r.fiscal_period = $5
			AND NOT EXISTS (SELECT FROM controlling.allocation_run_reversal v WHERE v.tenant_id = r.tenant_id AND v.run_id = r.id)
		ORDER BY r.id, s.center LIMIT 1`, c.LegalEntityID, sendersOf(c), CycleAssessment, period.FiscalYear, period.Number).Scan(&center, &code, &number)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("controlling: assessments of the senders of allocation cycle %s in %d/%d: %w", c.ID, period.FiscalYear, period.Number, err)
	}
	var sender string
	for _, s := range segmentsOf(c) {
		for _, d := range s.Senders {
			if d.CostCenterID == center {
				sender = d.Code
			}
		}
	}
	return problem.Conflict("controlling.allocation_sender_assessed", fmt.Sprintf("Cost center %s was already assessed for %d/%d by cycle %s (journal entry %s): "+
		"its primary costs stay on their accounts, so another run of the period would charge them again.", sender, period.FiscalYear, period.Number,
		code, number))
}

// centersValid refuses a run whose sender or a receiver, in any segment,
// is not valid on the posting date, naming the first in the cycle's
// order, so that it is refused as the cycle's and not as a line of an
// entry the caller never wrote; the ledger checks the centers again under
// its locks. One read for all of them: a cycle of 20 segments names up to
// about 3,900 centers.
func (e *Endpoints) centersValid(ctx context.Context, c cycle, day time.Time) error {
	var centers []cycleReceiver
	for _, s := range segmentsOf(c) {
		for _, d := range s.Senders {
			centers = append(centers, cycleReceiver{CostCenterID: d.CostCenterID, Code: d.Code})
		}
		centers = append(centers, s.Receivers...)
	}
	ids := make([]uuid.UUID, len(centers))
	for i, center := range centers {
		ids[i] = center.CostCenterID
	}
	valid, err := e.Ledger.CostCentersValidOn(ctx, ids, day)
	if err != nil {
		return fmt.Errorf("controlling: cost centers of allocation cycle %s: %w", c.ID, err)
	}
	for _, center := range centers {
		if !valid[center.CostCenterID] {
			return problem.Conflict("controlling.allocation_center_not_valid", "Cost center "+center.Code+" of the cycle is not valid on "+
				day.Format(time.DateOnly)+", the period's last day.")
		}
	}
	return nil
}

// runOf is the cycle's run of the period in force, if it has one, and
// the attempt a run of the period would be: one more than its runs, all
// reversed but the one in force. Read under the sender's cycles' lock.
func runOf(ctx context.Context, tx pgx.Tx, cycle uuid.UUID, period ledger.FiscalPeriod) (allocationRun, bool, int16, error) {
	rows, _ := tx.Query(ctx, runSelect+` WHERE r.cycle_id = $1 AND r.fiscal_year = $2 AND r.fiscal_period = $3 ORDER BY r.attempt`, cycle, period.FiscalYear,
		period.Number)
	runs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (allocationRun, error) { return scanRun(r) })
	if err != nil {
		return allocationRun{}, false, 0, fmt.Errorf("controlling: runs of allocation cycle %s in %d/%d: %w", cycle, period.FiscalYear, period.Number, err)
	}
	next := int16(len(runs) + 1)
	if len(runs) == 0 || runs[len(runs)-1].Reversal != nil {
		return allocationRun{}, false, next, nil
	}
	return runs[len(runs)-1], true, next, nil
}

// heldCycle reads the cycle a run is for with every cycle naming one of
// its senders, in any segment, held FOR UPDATE, the cycle itself among
// them, until the transaction ends. A run reads its senders' costs and
// then moves them, so the runs of cycles sharing a sender must follow one
// another: two such cycles run at once would otherwise both read the cost
// and both move it. The cycles are locked in id order, the same for every
// run, after a first read without a lock that names the senders (a cycle
// keeps its senders: allocation_cycle_identity, and its senders are
// insert-only), so runs never wait for each other in a circle, whatever
// order their cycles name the senders in; the cycle is then read again
// under the lock.
func (e *Endpoints) heldCycle(ctx context.Context, tx pgx.Tx, id uuid.UUID) (cycle, tenancy.Entity, int, error) {
	c, _, _, err := e.cycleInCompany(ctx, tx, id)
	if err != nil {
		return cycle{}, tenancy.Entity{}, 0, err
	}
	if _, err := tx.Exec(ctx, `SELECT FROM controlling.allocation_cycle c WHERE c.legal_entity_id = $1 AND (c.sender_cost_center_id = ANY($2)
			OR EXISTS (SELECT FROM controlling.allocation_sender d WHERE d.tenant_id = c.tenant_id AND d.cycle_id = c.id AND d.cost_center_id = ANY($2)))
		ORDER BY c.id FOR UPDATE OF c`, c.LegalEntityID, sendersOf(c)); err != nil {
		return cycle{}, tenancy.Entity{}, 0, fmt.Errorf("controlling: hold the cycles of the senders of allocation cycle %s for a run: %w", c.ID, err)
	}
	return e.cycleInCompany(ctx, tx, id)
}

// RunAllocationCycle implements POST /v1/allocation-cycles/{id}:run, at
// the cycle's version the caller read.
func (e *Endpoints) RunAllocationCycle(ctx context.Context, req *gen.AllocationCycleRun, params gen.RunAllocationCycleParams) (gen.RunAllocationCycleRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	c, le, exp, err := e.heldCycle(ctx, tx, params.ID)
	if err != nil {
		return nil, err
	}
	if err := etag.IfMatch(params.IfMatch)(c.Version); err != nil {
		return nil, err
	}
	period, err := e.regularPeriod(ctx, le.ID, req.FiscalYear, req.FiscalPeriod)
	if err != nil {
		return nil, err
	}
	earlier, ran, attempt, err := runOf(ctx, tx, c.ID, period)
	if err != nil {
		return nil, err
	}
	if ran {
		return nil, problem.Conflict("controlling.allocation_run_exists", fmt.Sprintf("The allocation cycle was already run for %d/%d: journal entry %s.",
			period.FiscalYear, period.Number, earlier.DocumentNumber))
	}
	if err := senderAssessed(ctx, tx, c, period); err != nil {
		return nil, err
	}
	res := gen.AllocationRunResult{AllocationCycleID: c.ID, AllocationCycleCode: c.Code, AllocationCycleName: c.Name, LegalEntityID: le.ID,
		FiscalYear: req.FiscalYear, FiscalPeriod: req.FiscalPeriod}
	run, posted, err := e.charge(ctx, tx, p, c, le, period, attempt)
	if err != nil {
		return nil, err
	}
	if !posted {
		return &gen.AllocationRunResultHeaders{Response: res}, nil
	}
	res.Posted = true
	res.Run.SetTo(runToAPI(run, le.LocalCurrency, exp))
	for _, b := range run.Bases {
		res.BaseValues = append(res.BaseValues, gen.AllocationBaseValue{Segment: int32(b.Segment), CostCenterID: b.CostCenterID, CostCenterCode: b.Code,
			Value: apitypes.Money(b.Value, le.LocalCurrency, exp)})
	}
	return &gen.AllocationRunResultHeaders{Response: res}, recordRun(ctx, run, le.LocalCurrency, exp)
}

// post posts a run's lines and keeps the run as its attempt: total is
// what it charged the receivers and accounts the number of the senders'
// accounts. The run names how many senders it took (sender_count), which
// the previous version does not: the database refuses that version's run
// of a cycle a further sender or segment touches (000567).
func (e *Endpoints) post(ctx context.Context, tx pgx.Tx, p reqctx.Principal, c cycle, le tenancy.Entity, period ledger.FiscalPeriod, attempt int16,
	lines []ledger.PostingLine, total money.Minor, accounts int) (allocationRun, error) {
	if err := e.centersValid(ctx, c, period.End); err != nil {
		return allocationRun{}, err
	}
	id := uuid.Must(uuid.NewV7())
	text := "Distribution " + c.Code
	if c.Kind == CycleAssessment {
		text = "Assessment " + c.Code
	}
	entry, err := e.Postings.Post(ctx, ledger.Posting{LegalEntityID: le.ID, DocumentType: "SA", DocumentDate: period.End, PostingDate: period.End,
		Currency: le.LocalCurrency, Reference: &c.Code, HeaderText: &text, SourceContext: "controlling", SourceDocumentID: id, Lines: lines})
	if err != nil {
		return allocationRun{}, fmt.Errorf("controlling: post the run of allocation cycle %s: %w", c.ID, err)
	}
	run := allocationRun{ID: id, CycleID: c.ID, LegalEntityID: le.ID, CycleCode: c.Code, CycleName: c.Name, Kind: c.Kind, FiscalYear: period.FiscalYear,
		FiscalPeriod: period.Number, PostingDate: period.End, SenderID: c.SenderID, SenderCode: c.SenderCode, EntryID: entry.ID,
		DocumentNumber: entry.DocumentNumber, Amount: total, Accounts: int32(accounts), CreatedBy: p.ID, Attempt: attempt}
	err = tx.QueryRow(ctx, `INSERT INTO controlling.allocation_run (tenant_id, id, cycle_id, legal_entity_id, fiscal_year, fiscal_period, posting_date,
			journal_entry_id, document_number, amount, account_count, created_by, attempt, sender_count)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING created_at`, p.TenantID, run.ID, run.CycleID, run.LegalEntityID, run.FiscalYear,
		run.FiscalPeriod, run.PostingDate, run.EntryID, run.DocumentNumber, run.Amount, run.Accounts, run.CreatedBy, run.Attempt,
		len(sendersOf(c))).Scan(&run.CreatedAt)
	if err != nil {
		return allocationRun{}, fmt.Errorf("controlling: keep the run of allocation cycle %s: %w", c.ID, err)
	}
	return run, nil
}

// recordRun audits a run and publishes it.
func recordRun(ctx context.Context, r allocationRun, currency string, exp int) error {
	day := r.PostingDate.Format(time.DateOnly)
	detail := map[string]any{"allocation_run_id": r.ID, "legal_entity_id": r.LegalEntityID, "code": r.CycleCode, "kind": r.Kind, "fiscal_year": r.FiscalYear,
		"fiscal_period": r.FiscalPeriod, "posting_date": day, "sender_cost_center_id": r.SenderID, "sender_cost_center_code": r.SenderCode,
		"amount": r.Amount.Plain(exp), "currency": currency, "account_count": r.Accounts, "journal_entry_id": r.EntryID, "journal_entry_number": r.DocumentNumber}
	if r.Values != nil {
		values := make([]map[string]any, len(r.Values))
		for i, v := range r.Values {
			values[i] = map[string]any{"segment": v.Segment, "cost_center_id": v.CostCenterID, "cost_center_code": v.Code, "value": v.Value}
		}
		detail["key_figure_values"] = values
	}
	if r.Bases != nil {
		bases := make([]map[string]any, len(r.Bases))
		for i, b := range r.Bases {
			bases[i] = map[string]any{"segment": b.Segment, "cost_center_id": b.CostCenterID, "cost_center_code": b.Code, "value": b.Value.Plain(exp)}
		}
		detail["base_values"] = bases
	}
	return audit.Record(ctx, "controlling.allocation_cycle.run", "controlling.allocation_cycle", r.CycleID, detail,
		outbox.Event{Context: "controlling", Name: "allocation_run_posted", AggregateType: "controlling.allocation_cycle", AggregateID: r.CycleID,
			Payload: map[string]any{"allocation_run_id": r.ID, "allocation_cycle_id": r.CycleID, "legal_entity_id": r.LegalEntityID, "code": r.CycleCode,
				"name": r.CycleName, "kind": r.Kind, "fiscal_year": r.FiscalYear, "fiscal_period": r.FiscalPeriod, "posting_date": day,
				"sender_cost_center_id": r.SenderID, "sender_cost_center_code": r.SenderCode, "amount": money.EventAmount(r.Amount, currency, exp),
				"account_count": r.Accounts, "journal_entry_id": r.EntryID, "journal_entry_number": r.DocumentNumber}})
}

// unit is a company's local currency with its digits.
type unit struct {
	currency string
	exp      int
}

// units are the companies' currencies, each read once. The companies are
// of rows read under row-level security in companies the caller may act
// in, so each is found.
func (e *Endpoints) units(ctx context.Context, tx pgx.Tx, companies []uuid.UUID) (map[uuid.UUID]unit, error) {
	units := map[uuid.UUID]unit{}
	for _, id := range companies {
		if _, ok := units[id]; ok {
			continue
		}
		le, exp, _, err := e.company(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		units[id] = unit{le.LocalCurrency, exp}
	}
	return units, nil
}

// shownRuns names the runs' senders and gives each its company's
// currency: runs are listed across the companies the caller may act in.
func (e *Endpoints) shownRuns(ctx context.Context, tx pgx.Tx, runs []allocationRun) (func(allocationRun) gen.AllocationRun, error) {
	senders, companies := make([]uuid.UUID, len(runs)), make([]uuid.UUID, len(runs))
	for i, r := range runs {
		senders[i], companies[i] = r.SenderID, r.LegalEntityID
	}
	units, err := e.units(ctx, tx, companies)
	if err != nil {
		return nil, fmt.Errorf("controlling: companies of allocation runs: %w", err)
	}
	refs, err := e.Ledger.CostCenterRefs(ctx, senders)
	if err != nil {
		return nil, fmt.Errorf("controlling: senders of allocation runs: %w", err)
	}
	return func(r allocationRun) gen.AllocationRun {
		r.SenderCode = refs[r.SenderID].Code
		return runToAPI(r, units[r.LegalEntityID].currency, units[r.LegalEntityID].exp)
	}, nil
}

// GetAllocationRun implements GET /v1/allocation-runs/{id}.
func (e *Endpoints) GetAllocationRun(ctx context.Context, params gen.GetAllocationRunParams) (gen.GetAllocationRunRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	r, err := scanRun(tx.QueryRow(ctx, runSelect+` WHERE r.id = $1`, params.ID))
	if err := authz.Visible(err, access, r.LegalEntityID, problem.NotFoundOf("allocation run"), "controlling: read allocation run %s", params.ID); err != nil {
		return nil, err
	}
	shown, err := e.shownRuns(ctx, tx, []allocationRun{r})
	if err != nil {
		return nil, err
	}
	out := shown(r)
	return &out, nil
}

var runSort = pagination.Sort{Default: "posting_date", DefaultDesc: true,
	Fields: []pagination.Field{{Name: "posting_date", Column: "r.posting_date", Type: "date"}}}

// ListAllocationRuns implements GET /v1/allocation-runs.
func (e *Endpoints) ListAllocationRuns(ctx context.Context, params gen.ListAllocationRunsParams) (gen.ListAllocationRunsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, cycleID := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.AllocationCycleID)
	year, period := apitypes.Ptr[int32](params.FiscalYear), apitypes.Ptr[int32](params.FiscalPeriod)
	reversed := apitypes.Ptr[bool](params.Reversed)
	scope := fmt.Sprintf("listAllocationRuns|%v|%v|%d|%d|%t %t", le, cycleID, params.FiscalYear.Value, params.FiscalPeriod.Value, params.Reversed.Set,
		params.Reversed.Value)
	ks, err := e.Pages.Keyset(runSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(runSelect+` WHERE ($1 OR r.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR r.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR r.cycle_id = $4) AND ($5::int IS NULL OR r.fiscal_year = $5) AND ($6::int IS NULL OR r.fiscal_period = $6)
		AND ($7::boolean IS NULL OR (r.reversal_journal_entry_id IS NOT NULL) = $7)`,
		[]any{access.All, access.IDs, le, cycleID, year, period, reversed})
	rows, _ := tx.Query(ctx, q, args...)
	runs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (allocationRun, error) { return scanRun(r) })
	if err != nil {
		return nil, fmt.Errorf("controlling: list allocation runs: %w", err)
	}
	shown, err := e.shownRuns(ctx, tx, runs)
	if err != nil {
		return nil, err
	}
	items, next := apitypes.PageOf(ks, runs, func(r allocationRun) (string, uuid.UUID) { return r.PostingDate.Format(time.DateOnly), r.ID }, shown)
	return &gen.AllocationRunPage{Items: items, NextPageToken: next}, nil
}
