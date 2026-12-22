package leases

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The lease liability split into current and non-current at a key date
// (ADR-0073 §11, V103; IAS 1.60, 1.61, 1.69 and 1.71; IFRS 16.47(b)). A
// read: nothing is posted, no reclassification entry being described by
// the plan or this ADR.
//
// An active contract's liability at a day is what its stored schedule
// leaves outstanding then: the right-of-use amount its activation
// credited (the liability at commencement and a payment due on the
// commencement date), plus the interest of the lines whose interval ended
// by the day, less the payments due by the day, plus what the
// modifications effective by the day remeasured it by (ADR-0073 §12); the
// lines and payments are those of the version the contract reads. The liability at the key
// date is split by the schedule: the part still outstanding twelve months
// later is non-current, the rest, the principal of the payments due within
// the twelve months, is current; interest of intervals ending after the
// key date is in neither. Current and non-current add up to the liability
// exactly, the one being the other's remainder.
//
// The split reconciles to the ledger's balance of the company's lease
// liability account at the key date: the liability less the interest of
// lines due by then that no run dated by then posted is what the leases
// context posted and the payments due took off; the account's balance
// differs from it by the lessor's invoices for the payments due that a
// person posted against the account, or did not, and anything else posted
// there (the difference).

// SplitLine is an active contract's lease liability at the key date and
// its split, in minor units of the company's local currency, with the
// interest of its lines due by then that no run dated by then posted.
type SplitLine struct {
	ContractID        uuid.UUID
	DocumentNumber    string
	LessorID          uuid.UUID
	CostCenterID      uuid.UUID
	Terms             Terms
	Liability         money.Minor
	Current           money.Minor
	NonCurrent        money.Minor
	InterestNotPosted money.Minor
}

// Split is the lease liability split of a company and ledger at a key
// date (Until is twelve months later), its lines by contract number and
// their totals, and its reconciliation to the lease liability account's
// balance in the ledger: AccountBalance is that balance as a credit,
// PostedLiability the liability less the interest not posted, Difference
// the balance less it. Amounts are minor units of the company's local
// currency, whose digits are Exponent.
type Split struct {
	Company           tenancy.Entity
	Ledger            ledger.LedgerRef
	KeyDate, Until    time.Time
	Exponent          int
	Lines             []SplitLine
	Liability         money.Minor
	Current           money.Minor
	NonCurrent        money.Minor
	InterestNotPosted money.Minor
	Account           ledger.AccountRef
	AccountBalance    money.Minor
	PostedLiability   money.Minor
	Difference        money.Minor
}

// LiabilitySplit reads the lease liability split of the company in the
// ledger (nil: the leading one) at the key date (ADR-0073 §11): the
// company is one the caller may act in (422 request.reference_not_found),
// it has a lease liability account (422 leases.no_lease_accounts) and
// keeps the ledger (422 ledger.ledger_not_kept), and has at most
// MaxRunContracts active contracts commenced by the key date (422
// leases.split_too_large); totals beyond an amount are 422
// leases.amount_too_large.
func (e *Endpoints) LiabilitySplit(ctx context.Context, legalEntity uuid.UUID, ledgerID *uuid.UUID, keyDate time.Time) (Split, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Split{}, err
	}
	co, err := e.company(ctx, legalEntity)
	if err != nil {
		return Split{}, err
	}
	accounts, err := e.leaseAccounts(ctx, co.ID, co.Code, LiabilityKey)
	if err != nil {
		return Split{}, err
	}
	s := Split{Company: co, KeyDate: keyDate, Until: twelveMonthsAfter(keyDate)}
	balance, ok, err := e.Accounts.LedgerBalance(ctx, co.ID, ledgerID, accounts[0], keyDate)
	if err != nil {
		return Split{}, fmt.Errorf("leases: lease liability of company %s on %s: %w", co.Code, keyDate.Format(time.DateOnly), err)
	}
	if !ok {
		return Split{}, problem.InvalidDetail("ledger.ledger_not_kept", fmt.Sprintf("Company %s does not keep this ledger.", co.Code), "ledger_id",
			"a ledger the company keeps")
	}
	s.Ledger, s.Account = balance.Ledger, balance.Account
	if s.Exponent, err = currency.Exponent(ctx, tx, co.LocalCurrency, nil); err != nil {
		return Split{}, fmt.Errorf("leases: currency of company %s: %w", co.Code, err)
	}
	if s.Lines, err = e.splitLines(ctx, tx, co, s.KeyDate, s.Until); err != nil {
		return Split{}, err
	}
	return s, s.total(balance.Balance)
}

// twelveMonthsAfter is the last day of the twelve months after the day:
// a month's last day reaches the same month's last day a year later (28
// February 2027 to 29 February 2028, 29 February 2028 to 28 February
// 2029), any other day the same day a year later (28 February 2028 to 28
// February 2029).
func twelveMonthsAfter(day time.Time) time.Time {
	if next := day.AddDate(0, 0, 1); next.Day() == 1 {
		return clock.AddMonths(next, 12).AddDate(0, 0, -1)
	}
	return clock.AddMonths(day, 12)
}

// total adds the lines up and reconciles them to the account's balance,
// debit positive (422 leases.amount_too_large for sums beyond an amount).
func (s *Split) total(debit money.Minor) error {
	n := len(s.Lines)
	liability, current, nonCurrent, notPosted := make([]money.Minor, n), make([]money.Minor, n), make([]money.Minor, n), make([]money.Minor, n)
	for i, l := range s.Lines {
		liability[i], current[i], nonCurrent[i], notPosted[i] = l.Liability, l.Current, l.NonCurrent, l.InterestNotPosted
	}
	var err error
	for _, t := range []struct {
		sum   *money.Minor
		parts []money.Minor
	}{{&s.Liability, liability}, {&s.Current, current}, {&s.NonCurrent, nonCurrent}, {&s.InterestNotPosted, notPosted}} {
		if *t.sum, err = money.Sum(t.parts...); err != nil {
			return problem.Unprocessable("leases.amount_too_large", "The company's lease liabilities add up to more than an amount holds.").WithCause(err)
		}
	}
	// The liability and the interest not posted are each within an
	// amount's range and the second is part of the first, so their
	// difference is. The difference is the credit balance less it, the
	// negated sum of the debit balance and it, which Sum keeps in range
	// (and out of the one value whose negation is not).
	s.PostedLiability = s.Liability - s.InterestNotPosted
	if _, err = money.Sum(debit); err != nil {
		return problem.Unprocessable("leases.amount_too_large", "The lease liability account's balance is more than an amount holds.").WithCause(err)
	}
	sum, err := money.Sum(debit, s.PostedLiability)
	if err != nil {
		return problem.Unprocessable("leases.amount_too_large", "The lease liability account's balance and the lease liabilities differ by more than an amount holds.").WithCause(err)
	}
	s.AccountBalance, s.Difference = -debit, -sum
	return nil
}

// splitLines are the company's active contracts commenced by the key
// date, by number, each with its liability at the key date and twelve
// months later and the interest not posted (SplitLine); a contract with
// neither a liability nor interest not posted (its term over and posted)
// has no line. More than MaxRunContracts such contracts are 422
// leases.split_too_large.
func (e *Endpoints) splitLines(ctx context.Context, tx pgx.Tx, co tenancy.Entity, keyDate, until time.Time) ([]SplitLine, error) {
	limit := e.MaxRunContracts
	if limit == 0 {
		limit = MaxRunContracts
	}
	rows, _ := tx.Query(ctx, `SELECT k.id, k.document_number, k.lessor_id, k.cost_center_id, k.commencement_date, k.term_months,
			k.payment_frequency, k.payment_timing, k.right_of_use_amount,
			interest.by_key, interest.by_until, interest.not_posted, paid.by_key, paid.by_until, remeasured.by_key, remeasured.by_until
		FROM leases.contract k
		CROSS JOIN LATERAL (SELECT max(rp.last_line_no) AS last_line_no FROM leases.run_posting rp
			JOIN leases.run r ON r.tenant_id = rp.tenant_id AND r.id = rp.run_id
			WHERE rp.tenant_id = k.tenant_id AND rp.contract_id = k.id AND r.posting_date <= $3) posted
		CROSS JOIN LATERAL (SELECT coalesce(sum(s.interest) FILTER (WHERE s.period_end <= $3), 0)::bigint AS by_key,
				coalesce(sum(s.interest) FILTER (WHERE s.period_end <= $4), 0)::bigint AS by_until,
				coalesce(sum(s.interest) FILTER (WHERE s.period_end <= $3 AND s.line_no > coalesce(posted.last_line_no, 0)), 0)::bigint AS not_posted
			FROM leases.schedule_line s WHERE s.tenant_id = k.tenant_id AND s.contract_id = k.id AND s.schedule_version = k.schedule_version) interest
		CROSS JOIN LATERAL (SELECT coalesce(sum(p.amount) FILTER (WHERE p.due_date <= $3), 0)::bigint AS by_key,
				coalesce(sum(p.amount) FILTER (WHERE p.due_date <= $4), 0)::bigint AS by_until
			FROM leases.payment p WHERE p.tenant_id = k.tenant_id AND p.contract_id = k.id AND p.revision = k.payments_revision) paid
		CROSS JOIN LATERAL (SELECT coalesce(sum(m.liability_after - m.liability_before) FILTER (WHERE m.effective_date <= $3), 0)::bigint AS by_key,
				coalesce(sum(m.liability_after - m.liability_before) FILTER (WHERE m.effective_date <= $4), 0)::bigint AS by_until
			FROM leases.modification m WHERE m.tenant_id = k.tenant_id AND m.contract_id = k.id) remeasured
		WHERE k.legal_entity_id = $1 AND k.status = $2 AND k.commencement_date <= $3
		ORDER BY k.document_number, k.id LIMIT $5`, co.ID, Active, keyDate, until, limit+1)
	var out []SplitLine
	var count int
	var row struct {
		l                                              SplitLine
		commencement                                   time.Time
		term                                           int
		frequency, timing                              string
		rightOfUse                                     money.Minor
		interestKey, interestUntil, paidKey, paidUntil money.Minor
		remeasuredKey, remeasuredUntil                 money.Minor
	}
	_, err := pgx.ForEachRow(rows, []any{&row.l.ContractID, &row.l.DocumentNumber, &row.l.LessorID, &row.l.CostCenterID, &row.commencement, &row.term,
		&row.frequency, &row.timing, &row.rightOfUse, &row.interestKey, &row.interestUntil, &row.l.InterestNotPosted, &row.paidKey, &row.paidUntil, &row.remeasuredKey,
		&row.remeasuredUntil}, func() error {
		count++
		l := row.l
		l.Terms = Terms{Commencement: row.commencement, TermMonths: row.term, Interval: frequencies[row.frequency], Timing: row.timing}
		// Each is a liability the stored schedule leaves outstanding on a
		// day, between zero and the payments' sum, which is an amount: what
		// the activation credited, moved by the interest, the payments and
		// the remeasurements of the modifications effective by then.
		l.Liability = row.rightOfUse + row.interestKey - row.paidKey + row.remeasuredKey
		l.NonCurrent = row.rightOfUse + row.interestUntil - row.paidUntil + row.remeasuredUntil
		l.Current = l.Liability - l.NonCurrent
		if l.Liability != 0 || l.InterestNotPosted != 0 {
			out = append(out, l)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("leases: lease liabilities of company %s on %s: %w", co.Code, keyDate.Format(time.DateOnly), err)
	}
	if count > limit {
		return nil, problem.Unprocessable("leases.split_too_large", fmt.Sprintf("Company %s has more than %d active lease contracts, "+
			"the most one split reads; larger ones are not supported yet.", co.Code, limit))
	}
	return out, nil
}
