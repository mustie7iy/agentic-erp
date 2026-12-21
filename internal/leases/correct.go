package leases

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The correction of a lease contract entered wrong (ADR-0073 §10, V092).
// A draft has posted nothing, so any of its terms is corrected, checked
// as its entry checked it, and its payments are written again from the
// corrected terms as a new revision. An active contract's activation and
// runs posted from its figures: it takes only what changes no figure, its
// lessor and its cost center, with a reason. How an entry error in a
// figure is corrected once posted is not settled by the design, so such a
// correction is refused (409 leases.terms_fixed_once_active); a change of
// the terms agreed with the lessor is a lease modification (IFRS 16
// Appendix A), which this is not.

// Correction is a lease contract's correction as a person sends it: a
// field left nil stays as it is.
type Correction struct {
	LessorID, CostCenterID *uuid.UUID
	Commencement           *time.Time
	TermMonths             *int32
	Payment                *Amount
	Frequency, Timing      *string
	// Rate is the annual discount rate in percent, a decimal string.
	Rate *string
	// PaymentPosting is how the payments are posted (ADR-0073 §13).
	PaymentPosting *string
	// Reason is why the contract is corrected, required for an active one.
	Reason *string
}

// The days a cost center must be in force on: a draft's on the
// commencement date, as it was entered; an active contract's on the
// company's date today, since the runs to come post on it.
const (
	onCommencement = "the commencement date"
	onToday        = "the company's date today"
)

// figureFields are the request's fields an active contract's posted
// figures follow from (ADR-0073 §7-§9). The database holds the same rule
// the other way round, naming the columns an active contract may change
// (lease_contract_fixed_once_active); TestLeaseCorrectionRules changes
// each figure's column so that the two cannot drift apart.
var figureFields = map[string]bool{"commencement_date": true, "term_months": true, "payment_amount": true, "payment_frequency": true,
	"payment_timing": true, "annual_discount_rate_percent": true, "payment_posting": true}

// paymentFields are the figure fields the payments are written from; the
// rate discounts them and changes none.
var paymentFields = map[string]bool{"commencement_date": true, "term_months": true, "payment_amount": true, "payment_frequency": true,
	"payment_timing": true}

// corrected is a contract with a correction applied: its terms after it,
// what changed, and whether its payments follow from a changed field.
type corrected struct {
	in      Input
	ch      change
	rewrite bool
}

// note records that the request's field changed, with its value before.
func (k *corrected) note(field string, before any) {
	k.ch.fields = append(k.ch.fields, field)
	k.ch.before[field] = before
	k.rewrite = k.rewrite || paymentFields[field]
}

// apply is the contract with the correction applied: a field sent with
// the value the contract has changes nothing. An amount sent in the
// contract's currency is read with its decimals (400
// request.invalid_amount); a rate that is no decimal differs from any.
func apply(c Contract, corr Correction) (corrected, error) {
	k := corrected{ch: change{before: map[string]any{}, reason: corr.Reason}, in: inputOf(c)}
	if v := corr.LessorID; v != nil && *v != c.LessorID {
		k.in.LessorID = *v
		k.note("lessor_id", c.LessorID)
	}
	if v := corr.Commencement; v != nil && !v.Equal(c.CommencementDate) {
		k.in.Commencement = *v
		k.note("commencement_date", c.CommencementDate.Format(time.DateOnly))
	}
	if v := corr.TermMonths; v != nil && *v != c.TermMonths {
		k.in.TermMonths = *v
		k.note("term_months", c.TermMonths)
	}
	if v := corr.Payment; v != nil {
		same, err := samePayment(c, *v)
		if err != nil {
			return corrected{}, err
		}
		if !same {
			k.in.Payment = *v
			k.note("payment_amount", money.EventAmount(c.PaymentAmount, c.Currency, c.Exponent))
		}
	}
	for _, f := range []struct {
		name      string
		sent      *string
		now       string
		set       *string
		sameValue func(a, b string) bool
	}{
		{"payment_frequency", corr.Frequency, c.Frequency, &k.in.Frequency, equal},
		{"payment_timing", corr.Timing, c.Timing, &k.in.Timing, equal},
		{"annual_discount_rate_percent", corr.Rate, c.AnnualRate, &k.in.Rate, sameRate},
		{"payment_posting", corr.PaymentPosting, c.PaymentPosting, &k.in.PaymentPosting, equal},
	} {
		if f.sent != nil && !f.sameValue(*f.sent, f.now) {
			*f.set = *f.sent
			k.note(f.name, f.now)
		}
	}
	if v := corr.CostCenterID; v != nil && *v != c.CostCenterID {
		k.in.CostCenterID = *v
		k.note("cost_center_id", c.CostCenterID)
	}
	return k, nil
}

// inputOf is the contract's terms as they were entered.
func inputOf(c Contract) Input {
	return Input{
		LegalEntityID: c.LegalEntityID, LessorID: c.LessorID, CostCenterID: c.CostCenterID,
		Commencement: c.CommencementDate, TermMonths: c.TermMonths,
		Payment:   Amount{Value: c.PaymentAmount.Plain(c.Exponent), Currency: c.Currency},
		Frequency: c.Frequency, Timing: c.Timing, Rate: c.AnnualRate, PaymentPosting: c.PaymentPosting,
	}
}

func equal(a, b string) bool { return a == b }

// sameRate says whether two rates are the same number ("6" and "6.0"); a
// rate that is no decimal is the same as none.
func sameRate(sent, now string) bool {
	a, err := money.ParsePlain(sent)
	if err != nil {
		return false
	}
	b, _ := money.ParsePlain(now) // the stored rate is a numeric as the database prints it, which parses
	return a.Cmp(b) == 0
}

// samePayment says whether the amount sent is the contract's payment: in
// its currency and of its value.
func samePayment(c Contract, sent Amount) (bool, error) {
	if sent.Currency != c.Currency {
		return false, nil
	}
	amount, err := currency.ParseAmount(sent.Value, sent.Currency, c.Exponent, "payment_amount.amount")
	if err != nil {
		return false, err
	}
	return amount == c.PaymentAmount, nil
}

// judgeActive refuses what an active contract does not take: a term that
// is not valid as entry checks it (422, as a draft's), a field that
// bears a figure (409 leases.terms_fixed_once_active naming it), and a
// correction without a reason (422 leases.reason_required); a lessor and
// a cost center are checked as an entry checks them, the cost center on
// the company's date today.
func (e *Endpoints) judgeActive(ctx context.Context, c Contract, le tenancy.Entity, k corrected) error {
	if _, err := terms(k.in); err != nil {
		return err
	}
	for _, f := range k.ch.fields {
		if figureFields[f] {
			p := problem.Conflict("leases.terms_fixed_once_active", fmt.Sprintf("Lease contract %s is active: its activation and runs post from its %s, "+
				"which a correction does not change. Only its lessor and its cost center are corrected once it is active.", c.DocumentNumber, f))
			p.Errors = []problem.FieldError{{Field: f, Code: "invalid", Message: "fixed once the contract is active"}}
			return p
		}
	}
	if k.ch.reason == nil {
		return problem.Invalid("leases.reason_required", "reason", "An active lease contract is corrected with a reason.")
	}
	if err := e.judgeParties(ctx, le, k); err != nil {
		return err
	}
	if k.in.CostCenterID == c.CostCenterID {
		return nil
	}
	day, err := config.DocumentDay(ctx, e.Settings, le.Code, clock.Now(e.Now))
	if err != nil {
		return fmt.Errorf("leases: today in company %s: %w", le.Code, err)
	}
	return e.costCenter(ctx, k.in.CostCenterID, le.ID, day.Date, onToday)
}

// judgeParties checks a reason sent and a lessor corrected.
func (e *Endpoints) judgeParties(ctx context.Context, le tenancy.Entity, k corrected) error {
	if k.ch.reason != nil {
		if err := problem.RequireText("reason", *k.ch.reason); err != nil {
			return err
		}
	}
	if _, ok := k.ch.before["lessor_id"]; ok {
		return e.lessor(ctx, k.in.LessorID, le.ID)
	}
	return nil
}

// judgeDraft checks a draft's corrected terms as its entry checked them,
// and is the payment and, when they follow from a changed field, the
// payments written again; the cost center is checked when it or the
// commencement date changed.
func (e *Endpoints) judgeDraft(ctx context.Context, tx pgx.Tx, c Contract, le tenancy.Entity, k corrected) (money.Minor, []Payment, error) {
	t, err := terms(k.in)
	if err != nil {
		return 0, nil, err
	}
	amount := c.PaymentAmount
	if k.rewrite {
		if amount, err = payment(ctx, tx, le, k.in.Payment, t.intervals()); err != nil {
			return 0, nil, err
		}
	}
	if err := e.judgeParties(ctx, le, k); err != nil {
		return 0, nil, err
	}
	_, center := k.ch.before["cost_center_id"]
	_, day := k.ch.before["commencement_date"]
	if center || day {
		if err := e.costCenter(ctx, k.in.CostCenterID, le.ID, k.in.Commencement, onCommencement); err != nil {
			return 0, nil, err
		}
	}
	if !k.rewrite {
		return amount, nil, nil
	}
	return amount, t.Payments(amount), nil
}

// Correct corrects a lease contract entered wrong (ADR-0073 §10) at the
// caller's version, under its row lock (lockContract): a correction that
// changes nothing answers the contract as it is; otherwise a draft's
// terms are judged as its entry judged them and its payments written
// again when they follow from a changed field, an active contract's
// lessor and cost center alone are corrected with a reason, and the
// audit record and LeaseContractChanged are written in the same
// transaction. Nothing is posted.
func (e *Endpoints) Correct(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, corr Correction) (Contract, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Contract{}, err
	}
	c, err := lockContract(ctx, tx, id, ifMatch)
	if err != nil {
		return Contract{}, err
	}
	k, err := apply(c, corr)
	if err != nil || len(k.ch.fields) == 0 {
		return c, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, c.LegalEntityID) // a stored contract's legal entity exists
	if err != nil {
		return Contract{}, fmt.Errorf("leases: company of contract %s: %w", id, err)
	}
	amount, payments := c.PaymentAmount, []Payment(nil)
	if c.Status == Draft {
		amount, payments, err = e.judgeDraft(ctx, tx, c, le, k)
	} else {
		err = e.judgeActive(ctx, c, le, k)
	}
	if err != nil {
		return Contract{}, err
	}
	after, err := rewrite(ctx, tx, p, c, k.in, amount, payments)
	if err != nil {
		return Contract{}, err
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{after.LessorID})
	if err != nil {
		return Contract{}, fmt.Errorf("leases: lessor of contract %s: %w", id, err)
	}
	status := c.Status
	return after, record(ctx, "leases.contract.correct", after, le, names[after.LessorID].Number, &status, k.ch)
}

// rewrite writes the corrected contract at its version and, when given,
// its payments as its next revision, and reads it back.
func rewrite(ctx context.Context, tx pgx.Tx, p reqctx.Principal, c Contract, in Input, amount money.Minor, payments []Payment) (Contract, error) {
	revision := c.PaymentsRevision
	if payments != nil {
		revision++
	}
	if _, err := tx.Exec(ctx, `UPDATE leases.contract SET lessor_id = $3, cost_center_id = $4, commencement_date = $5, term_months = $6,
			payment_amount = $7, payment_frequency = $8, payment_timing = $9, annual_rate = $10::numeric, payments_revision = $11,
			payment_posting = $12, version = version + 1, updated_by = $13
		WHERE id = $1 AND version = $2`, c.ID, c.Version, in.LessorID, in.CostCenterID, in.Commencement, in.TermMonths, amount, in.Frequency,
		in.Timing, in.Rate, revision, in.PaymentPosting, p.ID); err != nil {
		return Contract{}, fmt.Errorf("leases: correct contract %s: %w", c.DocumentNumber, err)
	}
	if payments != nil {
		if err := insertPayments(ctx, tx, p.TenantID, c.ID, c.DocumentNumber, revision, payments); err != nil {
			return Contract{}, err
		}
	}
	return load(ctx, tx, c.ID)
}
