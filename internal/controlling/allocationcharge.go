package controlling

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// What a run charges (ADR-0064 §5, T60f-T60t): the senders' costs of the
// period as a book the run moves in memory, and the lines of each segment
// in the cycle's order, which allocationrun.go posts as one entry.

// accountCost is the sender's cost of the period on a primary cost
// account, debit positive.
type accountCost struct {
	AccountID uuid.UUID
	Number    string
	Amount    money.Minor
}

// costsPage is how many rows of the sender's actuals one read takes.
const costsPage = 500

// centerActuals are the centers' actuals of the period per account: what
// the cost center report shows for them in the period (the ledger's
// actuals, exact at the read), read page by page.
func (e *Endpoints) centerActuals(ctx context.Context, le uuid.UUID, centers []uuid.UUID, period ledger.FiscalPeriod) ([]ledger.AssignmentActual, error) {
	q := ledger.ActualsQuery{LegalEntityID: le, FiscalYear: period.FiscalYear, PeriodFrom: period.Number, PeriodTo: period.Number,
		Centers: centers, Limit: costsPage}
	var actuals []ledger.AssignmentActual
	for {
		page, err := e.Ledger.CostCenterActuals(ctx, q)
		if err != nil {
			return nil, fmt.Errorf("controlling: actuals of %d cost centers in %d/%d: %w", len(centers), period.FiscalYear, period.Number, err)
		}
		actuals = append(actuals, page...)
		if len(page) < costsPage {
			return actuals, nil
		}
		q.After = &page[len(page)-1].CenterAccount
	}
}

// costBook is the senders' costs of the period per primary cost account
// as a run charges them (T60t): read before anything is posted, and moved
// in memory as each segment's distribution moves them, so a sender of a
// later segment sends what the earlier segments left it, the shares they
// gave it included. numbers are the accounts' numbers.
type costBook struct {
	byCenter map[uuid.UUID]map[uuid.UUID]money.Minor
	numbers  map[uuid.UUID]string
}

// sendersCosts are the senders' costs of the period per primary cost
// account: their actuals (centerActuals) less the accounts that are no
// primary cost accounts (revenue) and those whose cost is zero. No
// senders, as a cycle by fixed amounts alone has, read nothing.
func (e *Endpoints) sendersCosts(ctx context.Context, le uuid.UUID, senders []uuid.UUID, period ledger.FiscalPeriod) (costBook, error) {
	book := costBook{byCenter: map[uuid.UUID]map[uuid.UUID]money.Minor{}, numbers: map[uuid.UUID]string{}}
	if len(senders) == 0 {
		return book, nil
	}
	actuals, err := e.centerActuals(ctx, le, senders, period)
	if err != nil {
		return costBook{}, err
	}
	ids := make([]uuid.UUID, len(actuals))
	for i, a := range actuals {
		ids[i] = a.AccountID
	}
	accounts, err := e.Ledger.CostAccounts(ctx, le, ids)
	if err != nil {
		return costBook{}, fmt.Errorf("controlling: accounts of %d senders' costs: %w", len(senders), err)
	}
	for _, a := range actuals {
		if acc := accounts[a.AccountID]; acc.PrimaryCost && a.Amount != 0 {
			if book.byCenter[a.CenterID] == nil {
				book.byCenter[a.CenterID] = map[uuid.UUID]money.Minor{}
			}
			book.byCenter[a.CenterID][a.AccountID], book.numbers[a.AccountID] = a.Amount, acc.Number
		}
	}
	return book, nil
}

// of are a sender's costs as the book holds them, the accounts whose cost
// is not zero, by account number.
func (b costBook) of(center uuid.UUID) []accountCost {
	var costs []accountCost
	for account, amount := range b.byCenter[center] {
		if amount != 0 {
			costs = append(costs, accountCost{AccountID: account, Number: b.numbers[account], Amount: amount})
		}
	}
	slices.SortFunc(costs, func(a, b accountCost) int {
		return cmp.Or(strings.Compare(a.Number, b.Number), strings.Compare(a.AccountID.String(), b.AccountID.String()))
	})
	return costs
}

// move books a distribution's lines: each center's cost on the line's
// account moved by its amount. A distribution's lines are on the primary
// cost accounts its senders' costs were on, whose numbers the book has.
func (b costBook) move(lines []ledger.PostingLine) error {
	for _, l := range lines {
		center := *l.CostCenterID
		if b.byCenter[center] == nil {
			b.byCenter[center] = map[uuid.UUID]money.Minor{}
		}
		amount, err := money.Sum(b.byCenter[center][l.AccountID], l.Amount)
		if err != nil {
			return fmt.Errorf("controlling: cost of cost center %s on account %s after a segment: %w", center, b.numbers[l.AccountID], err)
		}
		b.byCenter[center][l.AccountID] = amount
	}
	return nil
}

// nothingToCharge reports whether the costs give a run no line: a sender
// without costs, or an assessment's costs that add up to nothing. A total
// beyond an amount is left to runLines, which refuses it.
func nothingToCharge(c cycle, costs []accountCost) bool {
	amounts := make([]money.Minor, len(costs))
	for i, cost := range costs {
		amounts[i] = cost.Amount
	}
	total, err := money.Sum(amounts...)
	return len(costs) == 0 || (c.Kind == CycleAssessment && err == nil && total == 0)
}

// weights are the receivers' parts of the whole by the cycle's share
// basis, with the key figure's values or the actual values they come
// from (none on fixed percentages).
func (e *Endpoints) weights(ctx context.Context, tx pgx.Tx, c cycle, period ledger.FiscalPeriod) ([]*big.Rat, []shareValue, []baseValue, error) {
	switch c.ShareBasis {
	case SharesKeyFigure:
		parts, values, err := keyFigureWeights(ctx, tx, c, period)
		return parts, values, nil, err
	case SharesActualValues:
		parts, bases, err := e.actualWeights(ctx, c, period)
		return parts, nil, bases, err
	}
	return fixedWeights(c), nil, nil, nil
}

// charges are what a run charges, sender by sender in the segments'
// order: the lines, each sender's total, the number of the senders'
// accounts whose costs were charged, and the key figure values and actual
// values the shares came from.
type charges struct {
	lines    []ledger.PostingLine
	totals   []money.Minor
	accounts int
	values   []shareValue
	bases    []baseValue
}

// charge posts the senders' costs to the receivers by the cycle's kind
// and each segment's share basis on the period's last day, as the run's
// attempt, in one entry, and keeps the run, which names what it charged
// and the number of the senders' accounts whose costs it charged. Costs
// that give no line post nothing and keep no run: posted is false.
func (e *Endpoints) charge(ctx context.Context, tx pgx.Tx, p reqctx.Principal, c cycle, le tenancy.Entity, period ledger.FiscalPeriod,
	attempt int16) (allocationRun, bool, error) {
	var senders []uuid.UUID
	for _, s := range segmentsOf(c) {
		for _, d := range s.Senders {
			if s.ShareBasis != SharesFixedAmounts { // fixed amounts charge no costs
				senders = append(senders, d.CostCenterID)
			}
		}
	}
	book, err := e.sendersCosts(ctx, le.ID, senders, period)
	if err != nil {
		return allocationRun{}, false, err
	}
	var out charges
	for _, s := range segmentsOf(c) {
		if err := e.chargeSegment(ctx, tx, c, s, period, book, &out); err != nil {
			return allocationRun{}, false, err
		}
	}
	if len(out.lines) == 0 {
		return allocationRun{}, false, nil
	}
	total, err := money.Sum(out.totals...)
	if err != nil {
		return allocationRun{}, false, fmt.Errorf("controlling: total of allocation cycle %s: %w", c.ID, err)
	}
	run, err := e.post(ctx, tx, p, c, le, period, attempt, out.lines, total, out.accounts)
	run.Values, run.Bases = out.values, out.bases
	return run, err == nil, err
}

// chargeSegment charges each sender of a segment, in its order, to the
// segment's receivers: fixed amounts whatever its costs, otherwise its
// costs as the book holds them, which a distribution then moves. The
// shares are taken once per segment, and only for costs to charge.
func (e *Endpoints) chargeSegment(ctx context.Context, tx pgx.Tx, c cycle, s segment, period ledger.FiscalPeriod, book costBook, out *charges) error {
	var parts []*big.Rat
	for _, sender := range s.Senders {
		v, costs := c.view(s, sender), book.of(sender.CostCenterID)
		var lines []ledger.PostingLine
		var total money.Minor
		var err error
		switch {
		case s.ShareBasis == SharesFixedAmounts:
			lines, total, err = fixedAmountLines(v)
			costs = nil
		case nothingToCharge(v, costs):
			continue
		case parts == nil:
			if parts, err = e.segmentWeights(ctx, tx, v, s.Number, period, out); err != nil {
				return err
			}
			fallthrough
		default:
			lines, total, err = runLines(v, costs, parts)
		}
		if err != nil {
			return err
		}
		out.lines, out.totals, out.accounts = append(out.lines, lines...), append(out.totals, total), out.accounts+len(costs)
		if c.Kind == CycleDistribution {
			if err := book.move(lines); err != nil {
				return err
			}
		}
	}
	return nil
}

// segmentWeights are a segment's receivers' parts of the whole by its
// share basis (weights), the values they come from kept on the charges
// with the segment's number.
func (e *Endpoints) segmentWeights(ctx context.Context, tx pgx.Tx, v cycle, number int16, period ledger.FiscalPeriod, out *charges) ([]*big.Rat, error) {
	parts, values, bases, err := e.weights(ctx, tx, v, period)
	if err != nil {
		return nil, err
	}
	for _, value := range values {
		value.Segment = number
		out.values = append(out.values, value)
	}
	for _, b := range bases {
		b.Segment = number
		out.bases = append(out.bases, b)
	}
	return parts, nil
}
