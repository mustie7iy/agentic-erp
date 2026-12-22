package leases

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Lease modifications and reassessments (ADR-0073 §12, V093 and V105;
// IFRS 16.39-46). An active contract's rent or term changes from the first
// day of one of its payment intervals that no run posted, as agreed (or
// reassessed) on an effective date no later: its lease liability at the
// start of that interval is remeasured as the present
// value of the revised payments at the revised (or, for a reassessment of
// the payments, the unchanged) rate; the difference adjusts the
// right-of-use asset, after a decrease in scope (a modification that
// shortens the term, IFRS 16.46(a)) has taken its proportion of both and
// recognized the difference in profit or loss, and the asset never falls
// below zero (IFRS 16.39). The schedule gets a new version, the earlier
// lines as they were, and one entry posts the changes on the effective
// date, the day of the agreement. The person judges the kind, the dates and the rate; the system
// does the arithmetic (ADR-0073 §2).

// The kinds of a remeasurement (ADR-0073 §12). The enumeration is open.
const (
	// KindModification is a change of the scope or the consideration
	// agreed with the lessor that was not part of the original terms
	// (IFRS 16 Appendix A, 45-46).
	KindModification = "modification"
	// KindReassessment is a change of the lease term on a reassessment of
	// an option (IFRS 16.20-21, 40(a)) or of the payments by an index or
	// a rate (IFRS 16.42(b)).
	KindReassessment = "reassessment"
)

// The account determination keys a remeasurement posts a gain or a loss
// to (ADR-0073 §12).
const (
	GainKey = "lease_modification_gain"
	LossKey = "lease_modification_loss"
)

// Change is a modification or reassessment as a person sends it: the day
// it was agreed or made, the first day of the interval it changes, the term
// and the payment from that interval on, each nil when it stays, the
// revised annual rate in percent, nil when none is sent, and why.
type Change struct {
	Kind       string
	Effective  time.Time
	From       time.Time
	TermMonths *int32
	Payment    *Amount
	Rate       *string
	Reason     string
}

// Modification is a row of leases.modification with its contract's number,
// company and currency: what a modification changed and what its
// remeasurement posted, in minor units of Currency. ContractVersion is the
// contract's version after it, as it was answered.
type Modification struct {
	ID                              uuid.UUID
	ContractID                      uuid.UUID
	DocumentNumber                  string
	LegalEntityID                   uuid.UUID
	ScheduleVersion                 int32
	ContractVersion                 int32
	Kind                            string
	Effective                       time.Time
	ChangesFrom                     time.Time
	FirstLine                       int32
	TermBefore, TermAfter           int32
	PaymentBefore, PaymentAfter     money.Minor
	RateBefore, RateAfter           string
	LiabilityBefore, LiabilityAfter money.Minor
	RightOfUseBefore                money.Minor
	RightOfUseAfter                 money.Minor
	ProfitOrLoss                    money.Minor
	Reason                          string
	Currency                        string
	Exponent                        int
	EntryID                         *uuid.UUID
	EntryYear                       *int16
	EntryNumber                     *string
	CreatedAt                       time.Time
	CreatedBy                       uuid.UUID
}

// remeasurement is a contract's schedule remeasured from line from
// (0-based): the revised terms, payments and rate, the lines from it on
// and the figures the modification keeps.
type remeasurement struct {
	terms    Terms
	amount   money.Minor
	rate     string
	payments []Payment
	lines    []Line // the new version's: the earlier lines as they were, the rest remeasured
	m        Modification
}

// checkChange refuses what the request says wrongly before anything is
// read: a kind that is none (422 leases.unknown_modification_kind), a
// reason of white space, and a change of neither the term nor the payment
// (422 leases.modification_changes_nothing).
func checkChange(ch Change) error {
	if ch.Kind != KindModification && ch.Kind != KindReassessment {
		return problem.Invalid("leases.unknown_modification_kind", "kind",
			fmt.Sprintf("%q is not a kind of change; a lease is changed by a modification or a reassessment.", ch.Kind))
	}
	if err := problem.RequireText("reason", ch.Reason); err != nil {
		return err
	}
	if ch.TermMonths == nil && ch.Payment == nil {
		return problem.Invalid("leases.modification_changes_nothing", "term_months",
			"A modification or reassessment changes the term, the payment or both.")
	}
	return nil
}

// fromLine is the 0-based index of the schedule's line whose interval
// starts on the change's first day: an effective date on or after the
// commencement date (422 leases.effective_date_before_commencement) and no
// later than that day (422 leases.changes_before_effective_date), a line
// after the first (422 leases.changes_not_from_interval_start), after the
// last line or payment a run posted (409 leases.modification_before_posted).
func fromLine(c Contract, s Schedule, ch Change, posted int32) (int, error) {
	if ch.Effective.Before(c.CommencementDate) {
		return 0, problem.Invalid("leases.effective_date_before_commencement", "effective_date",
			fmt.Sprintf("Lease contract %s commences on %s; a change agreed before is entered on the contract before it is activated.",
				c.DocumentNumber, c.CommencementDate.Format(time.DateOnly)))
	}
	if ch.From.Before(ch.Effective) {
		return 0, problem.Invalid("leases.changes_before_effective_date", "changes_from",
			fmt.Sprintf("A change agreed on %s applies from then on, not from %s.", ch.Effective.Format(time.DateOnly), ch.From.Format(time.DateOnly)))
	}
	from := -1
	for i, l := range s.Lines {
		if l.Start.Equal(ch.From) {
			from = i
		}
	}
	if from < 1 {
		return 0, problem.Invalid("leases.changes_not_from_interval_start", "changes_from",
			fmt.Sprintf("%s is not the first day of one of lease contract %s's payment intervals after its first; its second starts on %s.",
				ch.From.Format(time.DateOnly), c.DocumentNumber, s.Lines[min(1, len(s.Lines)-1)].Start.Format(time.DateOnly)))
	}
	if int32(from) < posted {
		p := problem.Conflict("leases.modification_before_posted", fmt.Sprintf("A lease run posted line or payment %d of lease contract %s, whose interval starts "+
			"on %s or later; a change applies from an interval no run posted, the first on %s.", posted, c.DocumentNumber,
			ch.From.Format(time.DateOnly), nextStart(s, posted)))
		p.Errors = []problem.FieldError{{Field: "changes_from", Code: "invalid", Message: "in an interval a lease run posted"}}
		return 0, p
	}
	return from, nil
}

// nextStart is the first day of the interval after line posted, or "none"
// when the run posted the schedule's last line.
func nextStart(s Schedule, posted int32) string {
	if int(posted) < len(s.Lines) {
		return s.Lines[posted].Start.Format(time.DateOnly)
	}
	return "none: every line is posted"
}

// revisedTerms are the contract's terms with the change: the term and its
// intervals checked as an entry checks them (422 naming the field), a term
// that ends before the interval of its first day refused (422
// leases.term_ends_before_changes), and the rate the kind asks for:
// a revised one for a modification and a reassessment of the term (422
// leases.revised_rate_required; IFRS 16.40-41, 45(c)), the contract's for a
// reassessment of the payments alone (422 leases.rate_unchanged_on_reassessment;
// IFRS 16.42(b), 43).
func revisedTerms(c Contract, ch Change, from int) (Terms, string, error) {
	in := inputOf(c)
	if ch.TermMonths != nil {
		in.TermMonths = *ch.TermMonths
	}
	termChanged := in.TermMonths != c.TermMonths
	switch {
	case ch.Rate != nil && ch.Kind == KindReassessment && !termChanged && !sameRate(*ch.Rate, c.AnnualRate):
		return Terms{}, "", problem.Invalid("leases.rate_unchanged_on_reassessment", "annual_discount_rate_percent",
			"A reassessment of the payments alone keeps the contract's discount rate, "+c.AnnualRate+" percent (IFRS 16.42(b), 43).")
	case ch.Rate == nil && (ch.Kind == KindModification || termChanged):
		return Terms{}, "", problem.Invalid("leases.revised_rate_required", "annual_discount_rate_percent",
			"A modification, and a reassessment of the term, remeasure the liability at the revised discount rate of the effective date "+
				"(IFRS 16.40-41, 45(c)); annual_discount_rate_percent gives it.")
	case ch.Rate != nil:
		in.Rate = *ch.Rate
	}
	t, err := terms(in)
	if err != nil {
		return Terms{}, "", err
	}
	if t.intervals() <= from {
		return Terms{}, "", problem.Invalid("leases.term_ends_before_changes", "term_months",
			fmt.Sprintf("A term of %d months ends on %s, before the interval the changes apply from; ending a lease early is not a modification.",
				in.TermMonths, t.End().Format(time.DateOnly)))
	}
	return t, in.Rate, nil
}

// revisedPayments are the contract's payments before line from as they
// were and the revised terms' payments of the amount from it on.
func revisedPayments(old []Payment, t Terms, amount money.Minor, from int) []Payment {
	return append(append([]Payment(nil), old[:from]...), t.Payments(amount)[from:]...)
}

// proportion is the amount's share of removed in remaining, rounded half
// away from zero to the minor unit; both counts are above zero and removed
// is below remaining, so it is within the amount.
func proportion(amount money.Minor, removed, remaining int) money.Minor {
	share, _ := money.Round(new(big.Rat).Mul(new(big.Rat).SetInt64(int64(amount)), big.NewRat(int64(removed), int64(remaining))), 0)
	return share
}

// remeasure computes the remeasurement from line from (ADR-0073 §12): the
// liability before is the line's opening liability, the right-of-use
// asset's carrying amount before the previous line's closing one; the
// liability after the present value of the revised payments from the line
// on. A modification that shortens the term first takes the share of
// intervals removed in those remaining off both, the difference a gain or
// a loss (IFRS 16.46(a)); the rest of the remeasurement adjusts the asset
// (IFRS 16.39, 46(b)), which goes no lower than zero, the rest a gain.
func remeasure(c Contract, s Schedule, ch Change, t Terms, rate string, amount money.Minor, from int) remeasurement {
	r := remeasurement{terms: t, amount: amount, rate: rate, payments: revisedPayments(c.Payments, t, amount, from)}
	rat, _ := new(big.Rat).SetString(rate) // checked by terms
	balances := t.balances(r.payments, from, rat)
	before, rouBefore := s.Lines[from].Opening, s.Lines[from-1].RightOfUseCarrying
	reduced, rouReduced := before, rouBefore
	if ch.Kind == KindModification && t.intervals() < len(s.Lines) {
		removed, remaining := len(s.Lines)-t.intervals(), len(s.Lines)-from
		reduced -= proportion(before, removed, remaining)
		rouReduced -= proportion(rouBefore, removed, remaining)
	}
	rouAfter := max(rouReduced+balances[0]-reduced, 0)
	r.lines = append(append([]Line(nil), s.Lines[:from]...), t.lines(r.payments, from, balances, rouAfter)...)
	r.m = Modification{ID: uuid.Must(uuid.NewV7()), ContractID: c.ID, DocumentNumber: c.DocumentNumber, LegalEntityID: c.LegalEntityID, ScheduleVersion: c.ScheduleVersion + 1,
		Kind: ch.Kind, Effective: ch.Effective, ChangesFrom: ch.From, FirstLine: s.Lines[from].No, TermBefore: c.TermMonths, TermAfter: int32(t.TermMonths),
		PaymentBefore: s.Lines[from].Payment, PaymentAfter: amount, RateBefore: c.AnnualRate, RateAfter: rate, LiabilityBefore: before,
		LiabilityAfter: balances[0], RightOfUseBefore: rouBefore, RightOfUseAfter: rouAfter, Reason: ch.Reason, Currency: c.Currency,
		Exponent: c.Exponent}
	r.m.ProfitOrLoss = (rouAfter - rouBefore) - (balances[0] - before)
	return r
}

// lastPosted is the last schedule line a run posted of the contract, or
// the last payment it posted as the lessor's open item when that is later
// (a payment in advance is posted before its interval's line, ADR-0073
// §13), 0 when none: an interval whose payment is posted is not changed.
func lastPosted(ctx context.Context, tx pgx.Tx, c Contract) (int32, error) {
	var last int32
	if err := tx.QueryRow(ctx, `SELECT greatest((SELECT coalesce(max(last_line_no), 0) FROM leases.run_posting WHERE contract_id = $1),
			(SELECT coalesce(max(last_payment_no), 0) FROM leases.payment_posting WHERE contract_id = $1))`, c.ID).Scan(&last); err != nil {
		return 0, fmt.Errorf("leases: lines posted of contract %s: %w", c.DocumentNumber, err)
	}
	return last, nil
}

// lockActive is lockContract of an active contract (409
// leases.invalid_status for a draft), with the company's lease runs held
// (leaseRuns.Hold) so that no run posts from the schedule version the
// modification supersedes. The row lock comes first, then the runs' lock,
// which a run takes before anything it posts; a run takes no contract's
// row lock, so the two never wait for each other in opposite order.
func lockActive(ctx context.Context, tx pgx.Tx, p reqctx.Principal, id uuid.UUID, ifMatch func(int32) error, le func(uuid.UUID) (tenancy.Entity, error)) (Contract, tenancy.Entity, error) {
	c, err := lockContract(ctx, tx, id, ifMatch)
	if err != nil {
		return Contract{}, tenancy.Entity{}, err
	}
	if c.Status != Active {
		return Contract{}, tenancy.Entity{}, problem.Conflict("leases.invalid_status", "Lease contract "+c.DocumentNumber+" is "+c.Status+
			"; only an active contract is modified or reassessed, a draft is corrected (updateLeaseContract).")
	}
	company, err := le(c.LegalEntityID)
	if err != nil {
		return Contract{}, tenancy.Entity{}, err
	}
	return c, company, leaseRuns.Hold(ctx, tx, p.TenantID, company.ID, company.Code)
}

// Modify modifies or reassesses an active lease contract and remeasures it
// (ADR-0073 §12), at the caller's version: the change is checked, the
// contract locked with its company's runs held, the effective date's line
// found, the revised terms and payment checked, the remeasurement computed
// and posted, and the contract moved to its new schedule version with its
// payments written again. The audit record and LeaseContractChanged are
// written in the same transaction.
func (e *Endpoints) Modify(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, ch Change) (Modification, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Modification{}, err
	}
	if err := checkChange(ch); err != nil {
		return Modification{}, err
	}
	c, le, err := lockActive(ctx, tx, p, id, ifMatch, e.entity(ctx))
	if err != nil {
		return Modification{}, err
	}
	r, err := e.measure(ctx, tx, c, le, ch)
	if err != nil {
		return Modification{}, err
	}
	if err := e.postRemeasurement(ctx, c, le, &r.m); err != nil {
		return Modification{}, err
	}
	after, err := e.keepRemeasurement(ctx, tx, p, c, &r)
	if err != nil {
		return Modification{}, err
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{after.LessorID})
	if err != nil {
		return Modification{}, fmt.Errorf("leases: lessor of contract %s: %w", id, err)
	}
	status := c.Status
	return r.m, record(ctx, "leases.contract.modify", after, le, names[after.LessorID].Number, &status, change{modified: &r.m})
}

// entity reads a stored contract's company, which exists.
func (e *Endpoints) entity(ctx context.Context) func(uuid.UUID) (tenancy.Entity, error) {
	return func(id uuid.UUID) (tenancy.Entity, error) {
		le, _, err := e.LegalEntities.Entity(ctx, id)
		if err != nil {
			return tenancy.Entity{}, fmt.Errorf("leases: company %s: %w", id, err)
		}
		return le, nil
	}
}

// measure reads the contract's stored schedule and what runs posted of it
// and computes the remeasurement the change makes.
func (e *Endpoints) measure(ctx context.Context, tx pgx.Tx, c Contract, le tenancy.Entity, ch Change) (remeasurement, error) {
	s, err := c.Schedule(ctx, tx)
	if err != nil {
		return remeasurement{}, err
	}
	posted, err := lastPosted(ctx, tx, c)
	if err != nil {
		return remeasurement{}, err
	}
	from, err := fromLine(c, s, ch, posted)
	if err != nil {
		return remeasurement{}, err
	}
	t, rate, err := revisedTerms(c, ch, from)
	if err != nil {
		return remeasurement{}, err
	}
	amount := c.PaymentAmount
	if ch.Payment != nil {
		if amount, err = payment(ctx, tx, le, *ch.Payment, t.intervals()); err != nil {
			return remeasurement{}, err
		}
	}
	if int(t.TermMonths) == int(c.TermMonths) && amount == s.Lines[from].Payment {
		return remeasurement{}, problem.Invalid("leases.modification_changes_nothing", "payment_amount",
			"The term and the payment from "+ch.From.Format(time.DateOnly)+" are as they are; a modification or reassessment changes one.")
	}
	if _, err := money.Sum(paymentAmounts(revisedPayments(c.Payments, t, amount, from))...); err != nil {
		return remeasurement{}, problem.Invalid("leases.amount_too_large", "payment_amount.amount",
			fmt.Sprintf("The %d payments of a term of %d months add up to more than an amount can hold.", t.intervals(), t.TermMonths))
	}
	return remeasure(c, s, ch, t, rate, amount, from), nil
}

// paymentAmounts are the payments' amounts.
func paymentAmounts(payments []Payment) []money.Minor {
	out := make([]money.Minor, len(payments))
	for i, p := range payments {
		out[i] = p.Amount
	}
	return out
}

// postRemeasurement posts the remeasurement's entry on the effective date
// (ADR-0073 §12) and names it on the modification: the change of the
// right-of-use asset and of the lease liability, and a gain, or a loss on
// the contract's cost center; the company has the accounts it needs (422
// leases.no_lease_accounts). A remeasurement that moves nothing posts no
// entry.
func (e *Endpoints) postRemeasurement(ctx context.Context, c Contract, le tenancy.Entity, m *Modification) error {
	rou, liability := m.RightOfUseAfter-m.RightOfUseBefore, m.LiabilityAfter-m.LiabilityBefore
	if rou == 0 && liability == 0 {
		return nil
	}
	keys := []string{RightOfUseKey, LiabilityKey}
	switch {
	case m.ProfitOrLoss > 0:
		keys = append(keys, GainKey)
	case m.ProfitOrLoss < 0:
		keys = append(keys, LossKey)
	}
	accounts, err := e.leaseAccounts(ctx, le.ID, le.Code, keys...)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("Lease contract %s: %s from line %d", c.DocumentNumber, m.Kind, m.FirstLine)
	center := c.CostCenterID
	var lines []ledger.PostingLine
	if rou != 0 {
		lines = append(lines, ledger.PostingLine{AccountID: accounts[0], Amount: rou, Text: &text})
	}
	if liability != 0 {
		lines = append(lines, ledger.PostingLine{AccountID: accounts[1], Amount: -liability, Text: &text})
	}
	switch { // accounts[2] is the gain's or the loss's account
	case m.ProfitOrLoss < 0: // a loss is an expense of the contract's cost center
		lines = append(lines, ledger.PostingLine{AccountID: accounts[2], Amount: -m.ProfitOrLoss, CostCenterID: &center, Text: &text})
	case m.ProfitOrLoss > 0: // a cost center takes no revenue (ledger.cost_center_invalid)
		lines = append(lines, ledger.PostingLine{AccountID: accounts[2], Amount: -m.ProfitOrLoss, Text: &text})
	}
	entry, err := e.Postings.Post(ctx, ledger.Posting{LegalEntityID: le.ID, DocumentType: "SA", DocumentDate: m.Effective, PostingDate: m.Effective,
		Currency: c.Currency, Reference: &c.DocumentNumber, HeaderText: &text, SourceContext: "leases", SourceDocumentID: m.ID, Lines: lines})
	if err != nil {
		return fmt.Errorf("leases: post the remeasurement of contract %s: %w", c.DocumentNumber, err)
	}
	m.EntryID, m.EntryYear, m.EntryNumber = &entry.ID, &entry.FiscalYear, &entry.DocumentNumber
	return nil
}

// keepRemeasurement moves the contract to its new schedule version and
// payments' revision with the revised terms at its version, writes the
// revised payments, the new version's lines (the earlier lines as they
// were) and the modification, and reads the contract back.
func (e *Endpoints) keepRemeasurement(ctx context.Context, tx pgx.Tx, p reqctx.Principal, c Contract, r *remeasurement) (Contract, error) {
	if _, err := tx.Exec(ctx, `UPDATE leases.contract SET term_months = $3, payment_amount = $4, annual_rate = $5::numeric,
			payments_revision = payments_revision + 1, schedule_version = schedule_version + 1, version = version + 1, updated_by = $6
		WHERE id = $1 AND version = $2`, c.ID, c.Version, r.terms.TermMonths, r.amount, r.rate, p.ID); err != nil {
		return Contract{}, fmt.Errorf("leases: remeasure contract %s: %w", c.DocumentNumber, err)
	}
	if err := insertPayments(ctx, tx, p.TenantID, c.ID, c.DocumentNumber, c.PaymentsRevision+1, r.payments); err != nil {
		return Contract{}, err
	}
	if err := insertLines(ctx, tx, p.TenantID, c, r.m.ScheduleVersion, r.lines); err != nil {
		return Contract{}, err
	}
	r.m.ContractVersion = c.Version + 1
	if err := insertModification(ctx, tx, p, &r.m); err != nil {
		return Contract{}, err
	}
	return load(ctx, tx, c.ID)
}

// insertModification keeps the modification, which it marks with when
// and by whom.
func insertModification(ctx context.Context, tx pgx.Tx, p reqctx.Principal, m *Modification) error {
	m.CreatedBy = p.ID
	if err := tx.QueryRow(ctx, `INSERT INTO leases.modification (tenant_id, contract_id, id, schedule_version, contract_version, kind, effective_date,
			changes_from, first_line_no, term_months_before, term_months_after, payment_before, payment_after, rate_before, rate_after,
			liability_before, liability_after, right_of_use_before, right_of_use_after, profit_or_loss, reason, journal_entry_id,
			journal_entry_year, journal_entry_number, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::numeric, $15::numeric, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25)
		RETURNING created_at`,
		p.TenantID, m.ContractID, m.ID, m.ScheduleVersion, m.ContractVersion, m.Kind, m.Effective, m.ChangesFrom, m.FirstLine, m.TermBefore,
		m.TermAfter, m.PaymentBefore, m.PaymentAfter, m.RateBefore, m.RateAfter, m.LiabilityBefore, m.LiabilityAfter, m.RightOfUseBefore,
		m.RightOfUseAfter, m.ProfitOrLoss, m.Reason, m.EntryID, m.EntryYear, m.EntryNumber, p.ID).Scan(&m.CreatedAt); err != nil {
		return fmt.Errorf("leases: keep modification %d of contract %s: %w", m.ScheduleVersion, m.DocumentNumber, err)
	}
	return nil
}
