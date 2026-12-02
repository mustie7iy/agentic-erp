package grc

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The kinds of period a control is signed off for (ADR-0078 §14); which
// one a frequency gives is grc.sign_off_period_kind's.
const (
	PeriodMonth   = "month"
	PeriodQuarter = "quarter"
	PeriodYear    = "year"
)

// The statuses of a sign-off.
const (
	Signed    = "signed"
	Withdrawn = "withdrawn"
)

// conclusions are what an owner concludes of a control in a period.
var conclusions = []string{"effective", "effective_with_exceptions", "not_effective"}

// Period is a month, a quarter or a year by its kind and first day.
type Period struct {
	Kind  string
	Start time.Time
}

// months is the length of a period of each kind.
var months = map[string]int{PeriodMonth: 1, PeriodQuarter: 3, PeriodYear: 12}

// End is the period's last day.
func (p Period) End() time.Time { return p.Start.AddDate(0, months[p.Kind], -1) }

// String is the period as the API writes it: 2026-11, 2026-Q4 or 2026.
func (p Period) String() string {
	switch p.Kind {
	case PeriodMonth:
		return p.Start.Format("2006-01")
	case PeriodQuarter:
		return fmt.Sprintf("%d-Q%d", p.Start.Year(), (int(p.Start.Month())-1)/3+1)
	}
	return p.Start.Format("2006")
}

// periodForm is a period as the API writes it, the contract's pattern:
// a year, then a month or a quarter, or neither.
var periodForm = regexp.MustCompile(`^([1-9][0-9]{3})(?:-(0[1-9]|1[0-2])|-Q([1-4]))?$`)

// parsePeriod reads a period as the API writes it.
func parsePeriod(s string) (Period, error) {
	m := periodForm.FindStringSubmatch(s)
	if m == nil {
		return Period{}, problem.Invalid("request.validation_failed", "period", "a month (2026-11), a quarter (2026-Q4) or a year (2026)")
	}
	year, _ := strconv.Atoi(m[1])    // the pattern holds four digits
	month, _ := strconv.Atoi(m[2])   // two digits or none (0)
	quarter, _ := strconv.Atoi(m[3]) // one digit or none (0)
	switch {
	case month > 0:
		return Period{Kind: PeriodMonth, Start: time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)}, nil
	case quarter > 0:
		return Period{Kind: PeriodQuarter, Start: time.Date(year, time.Month(3*quarter-2), 1, 0, 0, 0, 0, time.UTC)}, nil
	}
	return Period{Kind: PeriodYear, Start: time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)}, nil
}

// SignOff is a row of grc.control_sign_off with its control's code; the
// withdrawal's fields are nil while it stands.
type SignOff struct {
	ID               uuid.UUID
	ControlID        uuid.UUID
	ControlCode      string
	Period           Period
	Conclusion       string
	Comment          string
	Status           string
	SignedBy         uuid.UUID
	SignedAt         time.Time
	WithdrawalReason *string
	WithdrawnBy      *uuid.UUID
	WithdrawnAt      *time.Time
	Version          int32
}

// signOffSelect reads a control's sign-offs under the alias s.
const signOffSelect = `SELECT s.id, s.period_kind, s.period_start, s.conclusion, s.comment, s.status, s.signed_by, s.created_at,
		s.withdrawal_reason, s.withdrawn_by, s.withdrawn_at, s.version
	FROM grc.control_sign_off s`

// scanSignOff reads a row of signOffSelect of the control c.
func scanSignOff(row pgx.Row, c Control) (SignOff, error) {
	s := SignOff{ControlID: c.ID, ControlCode: c.Code}
	err := row.Scan(&s.ID, &s.Period.Kind, &s.Period.Start, &s.Conclusion, &s.Comment, &s.Status, &s.SignedBy, &s.SignedAt,
		&s.WithdrawalReason, &s.WithdrawnBy, &s.WithdrawnAt, &s.Version)
	return s, errs.Wrapf(err, "scan control sign-off")
}

// NewSignOff is a sign-off as the control's owner gives it.
type NewSignOff struct {
	Period     string
	Conclusion string
	Comment    string
}

// errNotOwner refuses a sign-off, or its withdrawal, by anyone but the
// control's owner.
func errNotOwner(code string) *problem.Problem {
	return problem.Forbidden("grc.not_control_owner", "Only the owner of control "+code+" signs it off or withdraws its sign-off.")
}

// signable checks that the caller may sign the control off or withdraw
// a sign-off of it: an active control, and the caller its owner.
func signable(c Control, p reqctx.Principal) error {
	switch {
	case c.Status != Active:
		return errRetired(c.Code)
	case p.ID != c.OwnerID:
		return errNotOwner(c.Code)
	}
	return nil
}

// periodOf checks the period a control is signed off for: of the kind
// its frequency gives, and started by the database's date today, which
// is when its current period started at the latest.
func periodOf(c Control, given string) (Period, error) {
	period, err := parsePeriod(given)
	switch {
	case err != nil:
		return Period{}, err
	case period.Kind != c.CurrentPeriod.Kind:
		return Period{}, problem.Invalid("grc.sign_off_period_mismatch", "period", fmt.Sprintf(
			"Control %s, of frequency %s, is signed off by the %s, as %s.", c.Code, c.Frequency, c.CurrentPeriod.Kind, c.CurrentPeriod))
	case period.Start.After(c.CurrentPeriod.Start):
		return Period{}, problem.Invalid("grc.sign_off_period_in_future", "period", fmt.Sprintf(
			"Period %s has not started: control %s is signed off for %s or an earlier %s.", period, c.Code, c.CurrentPeriod, c.CurrentPeriod.Kind))
	}
	return period, nil
}

// RecordSignOff records that a control's owner signed it off for a
// period (ADR-0078 §14, T98d): a conclusion and a comment, by the
// caller, who is the control's owner. The control's row is locked, as a
// test locks it, so a sign-off never passes a retirement or a change of
// owner; its version does not move. A second sign-off of the period
// while one stands is refused by the database, 409
// grc.control_signed_off.
func RecordSignOff(ctx context.Context, controlID uuid.UUID, in NewSignOff) (SignOff, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return SignOff{}, err
	}
	if err := oneOf("conclusion", in.Conclusion, conclusions); err != nil {
		return SignOff{}, err
	}
	if err := problem.RequireText("comment", in.Comment); err != nil {
		return SignOff{}, err
	}
	c, err := control(ctx, tx, controlID, true)
	if err != nil {
		return SignOff{}, err
	}
	if err := signable(c, p); err != nil {
		return SignOff{}, err
	}
	period, err := periodOf(c, in.Period)
	if err != nil {
		return SignOff{}, err
	}
	s := SignOff{ID: uuid.Must(uuid.NewV7()), ControlID: c.ID, ControlCode: c.Code, Period: period, Conclusion: in.Conclusion, Comment: in.Comment,
		Status: Signed, SignedBy: p.ID, Version: 1}
	if err := tx.QueryRow(ctx, `INSERT INTO grc.control_sign_off (tenant_id, id, control_id, period_kind, period_start, conclusion, comment,
			signed_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8) RETURNING created_at`,
		p.TenantID, s.ID, c.ID, period.Kind, period.Start, s.Conclusion, s.Comment, p.ID).Scan(&s.SignedAt); err != nil {
		return SignOff{}, fmt.Errorf("grc: sign off control %s for %s: %w", c.Code, period, err)
	}
	return s, changed(ctx, c, change{action: "sign_off", name: "signed_off", signOff: &s, detail: signOffDetail(c, s)})
}

// signOffDetail is a sign-off as its audit records name it: never its
// comment or its withdrawal's reason, a person's free text.
func signOffDetail(c Control, s SignOff) map[string]any {
	return map[string]any{"code": c.Code, "sign_off_id": s.ID, "period": s.Period.String(), "conclusion": s.Conclusion}
}

// signOff reads a sign-off of the control c, locked for its withdrawal
// when forUpdate; one of another control is not found.
func signOff(ctx context.Context, tx pgx.Tx, c Control, id uuid.UUID, forUpdate bool) (SignOff, error) {
	q := signOffSelect + ` WHERE s.control_id = $1 AND s.id = $2`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	s, err := scanSignOff(tx.QueryRow(ctx, q, c.ID, id), c)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return SignOff{}, problem.NotFoundOf("sign-off of control " + c.Code)
	case err != nil:
		return SignOff{}, fmt.Errorf("grc: read sign-off %s of control %s: %w", id, c.Code, err)
	}
	return s, nil
}

// WithdrawSignOff withdraws a standing sign-off of an active control,
// once, with the caller's version of it and a reason (ADR-0078 §14,
// T98d): the row is kept as withdrawn (04 §4.3, no hard deletes) and the
// period can be signed off again. Only the control's owner now withdraws
// it. The control is locked before the sign-off, the order RecordSignOff
// and Retire take.
func WithdrawSignOff(ctx context.Context, controlID, id uuid.UUID, ifMatch func(int32) error, reason string) (SignOff, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return SignOff{}, err
	}
	if err := problem.RequireText("reason", reason); err != nil {
		return SignOff{}, err
	}
	c, err := control(ctx, tx, controlID, true)
	if err != nil {
		return SignOff{}, err
	}
	s, err := signOff(ctx, tx, c, id, true)
	if err != nil {
		return SignOff{}, err
	}
	if err := ifMatch(s.Version); err != nil {
		return SignOff{}, err
	}
	if err := signable(c, p); err != nil {
		return SignOff{}, err
	}
	if s.Status != Signed {
		return SignOff{}, problem.Conflict("grc.sign_off_withdrawn", "The sign-off was withdrawn already.")
	}
	if err := tx.QueryRow(ctx, `UPDATE grc.control_sign_off SET status = 'withdrawn', withdrawal_reason = $2, withdrawn_at = now(), withdrawn_by = $3,
			version = version + 1, updated_by = $3 WHERE id = $1 AND status = 'signed'
		RETURNING status, withdrawal_reason, withdrawn_by, withdrawn_at, version`, id, reason, p.ID).
		Scan(&s.Status, &s.WithdrawalReason, &s.WithdrawnBy, &s.WithdrawnAt, &s.Version); err != nil {
		return SignOff{}, fmt.Errorf("grc: withdraw sign-off %s of control %s: %w", id, c.Code, err)
	}
	return s, changed(ctx, c, change{action: "withdraw_sign_off", name: "sign_off_withdrawn", signOff: &s, detail: signOffDetail(c, s)})
}
