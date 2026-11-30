package closing

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/idref"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The checks this build runs (ADR-0058 §6, ADR-0060 §8; config.CloseChecks
// and config.YearCloseChecks list them for the template's validation).
const (
	CheckNoParked         = "no_parked_entries"
	CheckRevaluation      = "revaluation_posted"
	CheckVariances        = "variances_explained"
	CheckDepreciation     = "depreciation_posted"
	CheckDecided          = "accruals_decided"
	CheckReversed         = "accruals_reversed"
	CheckDepreciationYear = "depreciation_year_posted"
	CheckCarryForward     = "carry_forward_current"
	CheckSettled          = "internal_orders_settled"
)

// maxNamed is how many parked entries a no_parked_entries result names,
// and how many rows a variances_explained result names; each counts them
// all (ADR-0058 §6).
const maxNamed = 20

// openParked are the statuses of a parked entry still waiting for a
// person: parked, or submitted for approval and not yet decided (T35).
var openParked = []string{"parked", "pending_approval"}

// found is what a check found, recorded on its task (check_result) as it
// was when the check ran, names included: a later change of a name or an
// entry does not rewrite what the person saw.
type found struct {
	Summary     string        `json:"summary"`
	ParkedCount int           `json:"parked_entries_count,omitempty"`
	Parked      []foundParked `json:"parked_entries,omitempty"`
	Ledgers     []foundLedger `json:"ledgers,omitempty"`
	// depreciation_year_posted: how many of the covered ledgers' regular
	// periods fail; Ledgers names the first of them.
	FailingPeriods int `json:"ledger_periods_count,omitempty"`
	// variances_explained: how many rows are unexplained, the first of them.
	Compared         bool            `json:"compared,omitempty"` // a basis was compared: the count is one
	UnexplainedCount int             `json:"unexplained_rows_count,omitempty"`
	Unexplained      []foundVariance `json:"unexplained_rows,omitempty"`
	// accruals_decided and accruals_reversed (T64f): how many proposals are
	// undecided, or posted and not reversed, the first of them, and for
	// accruals_reversed the previous close looked at.
	Accrual       bool           `json:"accrual,omitempty"` // an accrual check: the count is one
	AccrualsCount int            `json:"accruals_count,omitempty"`
	Accruals      []foundAccrual `json:"accruals,omitempty"`
	PreviousClose *uuid.UUID     `json:"previous_close_id,omitempty"`
	Previous      *[2]int16      `json:"previous_period,omitempty"` // its fiscal year and period
	// internal_orders_settled (T60p): how many internal orders hold costs
	// unsettled up to the period, the first of them.
	Settlement  bool         `json:"settlement,omitempty"` // a settlement check: the count is one
	OrdersCount int          `json:"internal_orders_count,omitempty"`
	Orders      []foundOrder `json:"internal_orders,omitempty"`
	// Any check: what it warns of without failing, how many, the first.
	WarningCount int            `json:"warnings_count,omitempty"`
	Warnings     []foundWarning `json:"warnings,omitempty"`
}

// The warnings a check reports (ADR-0058 §6 as built).
const warnCatchUp = "depreciation_catch_up"

// foundWarning is what a check warns of without failing: for
// depreciation_catch_up a late asset of a ledger, the first period it has
// no depreciation booked for, the later period whose posted run a run of
// that period or after catches it up through, and the catch-up then.
type foundWarning struct {
	Code             string    `json:"code"`
	Message          string    `json:"message"`
	LedgerID         uuid.UUID `json:"ledger_id"`
	LedgerCode       string    `json:"ledger_code"`
	AssetID          uuid.UUID `json:"asset_id"`
	AssetNumber      string    `json:"asset_number"`
	AssetDescription string    `json:"asset_description"`
	MissingFrom      *[2]int16 `json:"missing_from,omitempty"`
	MissingThrough   [2]int16  `json:"missing_through"`
	LaterRun         uuid.UUID `json:"later_depreciation_run_id"`
	CatchUp          string    `json:"catch_up"`
	Currency         string    `json:"currency"`
}

// foundVariance is a row a variances_explained check found unexplained,
// with its variance then as a decimal in the currency's digits.
type foundVariance struct {
	Basis         string    `json:"basis"`
	AccountID     uuid.UUID `json:"account_id"`
	AccountNumber string    `json:"account_number"`
	AccountName   string    `json:"account_name"`
	Variance      string    `json:"variance"`
	Currency      string    `json:"currency"`
	StaleComment  bool      `json:"stale_comment"`
}

// foundParked is a parked entry a no_parked_entries check named.
type foundParked struct {
	ID            uuid.UUID `json:"id"`
	DocumentType  string    `json:"document_type"`
	PostingDate   string    `json:"posting_date"`
	Status        string    `json:"status"`
	Reference     *string   `json:"reference,omitempty"`
	HeaderText    *string   `json:"header_text,omitempty"`
	CreatedBy     uuid.UUID `json:"created_by"`
	CreatedByKind string    `json:"created_by_kind"`
	CreatedByName string    `json:"created_by_name"`
}

// foundLedger is a covered ledger as a revaluation_posted, a
// depreciation_posted or a carry_forward_current check found it, or a
// covered ledger's period (Period) as a depreciation_year_posted check
// found it: its run, for depreciation without a posted run how many assets
// a run would select, and for a carry-forward whether it is stale and the
// periods opened since it.
type foundLedger struct {
	LedgerID     uuid.UUID  `json:"ledger_id"`
	LedgerCode   string     `json:"ledger_code"`
	LedgerName   string     `json:"ledger_name"`
	KeyDate      string     `json:"key_date"`
	Run          *uuid.UUID `json:"revaluation_run_id,omitempty"`
	Depreciation *uuid.UUID `json:"depreciation_run_id,omitempty"`
	ToDepreciate *int       `json:"assets_to_depreciate,omitempty"`
	Later        *uuid.UUID `json:"later_depreciation_run_id,omitempty"`
	LaterOf      *[2]int16  `json:"later_depreciation,omitempty"` // its fiscal year and period
	Period       *int16     `json:"fiscal_period,omitempty"`
	CarryForward *uuid.UUID `json:"carry_forward_run_id,omitempty"`
	Stale        *bool      `json:"stale,omitempty"`
	OpenedSince  [][2]int16 `json:"opened_since,omitempty"` // each period's fiscal year and period
}

// missing is whether the ledger fails the depreciation of its period: no
// posted run of it nor of a later period, and assets a run would select.
func (l foundLedger) missing() bool {
	return l.Depreciation == nil && *l.ToDepreciate > 0 && l.Later == nil
}

// toAPI shows a recorded result; what a check found is shown for its own
// check only, an empty list when it found nothing.
func (f *found) toAPI(check string, passed bool, at time.Time, by uuid.UUID, byName string) gen.CloseCheckResult {
	out := gen.CloseCheckResult{Check: check, Passed: passed, CheckedAt: at, CheckedBy: by, CheckedByName: byName, Summary: f.Summary,
		WarningsCount: int32(f.WarningCount), Warnings: make([]gen.CloseCheckWarning, len(f.Warnings))} // at most a company's assets
	for i, w := range f.Warnings {
		out.Warnings[i] = w.toAPI()
	}
	switch check {
	case CheckNoParked:
		out.ParkedEntriesCount.SetTo(int32(f.ParkedCount)) // at most the entries of one period
		out.ParkedEntries = make([]gen.CloseCheckParkedEntry, len(f.Parked))
		for i, p := range f.Parked {
			day, _ := time.Parse(time.DateOnly, p.PostingDate) // written by run from a date
			out.ParkedEntries[i] = gen.CloseCheckParkedEntry{ID: p.ID, DocumentType: p.DocumentType, PostingDate: day, Status: p.Status,
				Reference: apitypes.OptString(p.Reference), HeaderText: apitypes.OptString(p.HeaderText), CreatedBy: p.CreatedBy,
				CreatedByKind: p.CreatedByKind, CreatedByName: p.CreatedByName}
		}
	case CheckRevaluation, CheckDepreciation, CheckDepreciationYear, CheckCarryForward:
		out.Ledgers = make([]gen.CloseCheckLedger, len(f.Ledgers))
		for i, l := range f.Ledgers {
			out.Ledgers[i] = l.toAPI()
		}
		if check == CheckDepreciationYear {
			out.LedgerPeriodsCount.SetTo(int32(f.FailingPeriods)) // at most 12 per covered ledger
		}
	case CheckVariances:
		if f.Compared {
			out.UnexplainedRowsCount.SetTo(int32(f.UnexplainedCount)) // at most the accounts of one chart per basis
		}
		out.UnexplainedRows = make([]gen.CloseCheckVariance, len(f.Unexplained))
		for i, u := range f.Unexplained {
			out.UnexplainedRows[i] = gen.CloseCheckVariance{Basis: u.Basis, AccountID: u.AccountID, AccountNumber: u.AccountNumber, AccountName: u.AccountName,
				Variance: gen.Money{Amount: u.Variance, Currency: u.Currency}, StaleComment: u.StaleComment}
		}
	case CheckDecided, CheckReversed:
		if f.Accrual {
			out.AccrualsCount.SetTo(int32(f.AccrualsCount)) // at most the proposals of one close
		}
		out.PreviousCloseID = apitypes.OptUUID(f.PreviousClose)
		if f.Previous != nil {
			out.PreviousFiscalYear.SetTo(int32(f.Previous[0]))
			out.PreviousFiscalPeriod.SetTo(int32(f.Previous[1]))
		}
		out.Accruals = make([]gen.CloseCheckAccrual, len(f.Accruals))
		for i, a := range f.Accruals {
			out.Accruals[i] = a.toAPI()
		}
	case CheckSettled:
		f.ordersToAPI(&out)
	}
	return out
}

// toAPI shows a warning as its check found it.
func (w foundWarning) toAPI() gen.CloseCheckWarning {
	out := gen.CloseCheckWarning{Code: w.Code, Message: w.Message, LedgerID: gen.NewOptUUID(w.LedgerID), LedgerCode: gen.NewOptString(w.LedgerCode),
		AssetID: gen.NewOptUUID(w.AssetID), AssetNumber: gen.NewOptString(w.AssetNumber), AssetDescription: gen.NewOptString(w.AssetDescription),
		MissingThroughYear: gen.NewOptInt32(int32(w.MissingThrough[0])), MissingThroughPeriod: gen.NewOptInt32(int32(w.MissingThrough[1])),
		LaterDepreciationRunID: gen.NewOptUUID(w.LaterRun), CatchUp: gen.NewOptMoney(gen.Money{Amount: w.CatchUp, Currency: w.Currency})}
	if w.MissingFrom != nil {
		out.MissingFromYear.SetTo(int32(w.MissingFrom[0]))
		out.MissingFromPeriod.SetTo(int32(w.MissingFrom[1]))
	}
	return out
}

// toAPI shows a covered ledger as its check found it.
func (l foundLedger) toAPI() gen.CloseCheckLedger {
	day, _ := time.Parse(time.DateOnly, l.KeyDate) // written by run from a date
	out := gen.CloseCheckLedger{LedgerID: l.LedgerID, LedgerCode: l.LedgerCode, LedgerName: l.LedgerName, KeyDate: day,
		Posted: l.Run != nil || l.Depreciation != nil || l.CarryForward != nil, RevaluationRunID: apitypes.OptUUID(l.Run),
		DepreciationRunID: apitypes.OptUUID(l.Depreciation), LaterDepreciationRunID: apitypes.OptUUID(l.Later), CarryForwardRunID: apitypes.OptUUID(l.CarryForward)}
	if l.Period != nil {
		out.FiscalPeriod.SetTo(int32(*l.Period))
	}
	if l.Stale != nil {
		out.Stale.SetTo(*l.Stale)
		out.OpenedSince = make([]gen.CarryForwardOpenedPeriod, len(l.OpenedSince))
		for i, p := range l.OpenedSince {
			out.OpenedSince[i] = gen.CarryForwardOpenedPeriod{LedgerID: l.LedgerID, LedgerCode: l.LedgerCode, FiscalYear: int32(p[0]), Period: int32(p[1])}
		}
	}
	if l.LaterOf != nil {
		out.LaterDepreciationFiscalYear.SetTo(int32(l.LaterOf[0]))
		out.LaterDepreciationPeriod.SetTo(int32(l.LaterOf[1]))
	}
	if l.ToDepreciate != nil {
		out.AssetsToDepreciate.SetTo(int32(*l.ToDepreciate)) // at most a company's assets
	}
	return out
}

// CheckCloseTask implements POST
// /v1/period-closes/{id}/tasks/{code}:check: runs a check task's check
// now, once every task it depends on is done, records the result on the
// task, and sets it done when it passed and open when it did not.
func (e *Endpoints) CheckCloseTask(ctx context.Context, params gen.CheckCloseTaskParams) (gen.CheckCloseTaskRes, error) {
	return periodTask(e.taskAction(ctx, periodCloses, params.ID, params.Code, params.IfMatch, e.check))
}

// check runs a check task's check of a close of either kind, once every
// task it depends on is done, and records its result on the task.
func (e *Endpoints) check(ctx context.Context, tx pgx.Tx, k *closeKind, p reqctx.Principal, t task) (change, bool, error) {
	switch {
	case t.Kind != config.CloseCheck:
		return change{}, false, problem.Conflict("closing.task_not_check", "Task "+t.Code+" is a manual task; a person completes it with :complete.")
	case len(t.BlockedBy) > 0:
		return change{}, false, problem.Conflict("closing.task_blocked", "Task "+t.Code+" waits for "+strings.Join(t.BlockedBy, ", ")+
			", still open; complete them first.")
	}
	passed, f, err := e.run(ctx, tx, k, t)
	if err != nil {
		return change{}, false, err
	}
	if err := recordCheck(ctx, tx, k, p, t, passed, f); err != nil {
		return change{}, false, err
	}
	return change{action: "check_task", name: "task_checked", task: &t.Code, passed: &passed,
		detail: map[string]any{"check": *t.Check, "passed": passed, "summary": f.Summary, "warnings_count": f.WarningCount}}, true, nil
}

// recordCheck records a check's result on its task: a pass makes it done,
// keeping the completion of a task done already; a failure makes it open.
// The close's lock serialises its writes, so nothing changes the task
// between its read and this update.
func recordCheck(ctx context.Context, tx pgx.Tx, k *closeKind, p reqctx.Principal, t task, passed bool, f found) error {
	result, _ := json.Marshal(f) // strings, numbers, ids and lists of them always encode
	_, err := tx.Exec(ctx, k.q(`UPDATE {task} SET checked_at = now(), checked_by = $3, check_passed = $4, check_result = $5,
			status = CASE WHEN $4 THEN 'done' ELSE 'open' END,
			completed_by = CASE WHEN $4 THEN coalesce(completed_by, $3) END, completed_at = CASE WHEN $4 THEN coalesce(completed_at, now()) END,
			version = version + 1, updated_by = $3
		WHERE close_id = $1 AND code = $2`), t.CloseID, t.Code, p.ID, passed, result)
	return errs.Wrapf(err, "closing: record check of task %s of "+k.noun+" %s", t.Code, t.CloseID)
}

// run runs a task's check of a close of a kind on its close's ledgers as
// the ledger holds them now; a check this build does not know is broken
// data (the template's validation admits only config.CloseChecks, and
// config.YearCloseChecks on a year close).
func (e *Endpoints) run(ctx context.Context, tx pgx.Tx, k *closeKind, t task) (bool, found, error) {
	if k.year {
		return e.runYear(ctx, tx, t)
	}
	covered, err := e.coveredPeriods(ctx, tx, t.CloseID, t.LegalEntityID, t.FiscalYear, t.FiscalPeriod)
	if err != nil {
		return false, found{}, err
	}
	switch *t.Check {
	case CheckNoParked:
		lead := covered[0].Period // the leading ledger, always covered, first
		return e.noParked(ctx, t.LegalEntityID, lead.StartDate, lead.EndDate, false)
	case CheckRevaluation:
		return e.revaluationPosted(ctx, t.LegalEntityID, covered, "period")
	case CheckVariances:
		return e.variancesExplained(ctx, tx, t)
	case CheckDepreciation:
		return e.depreciationPosted(ctx, tx, t.LegalEntityID, FiscalPeriod{t.FiscalYear, t.FiscalPeriod}, covered)
	case CheckDecided:
		return e.accrualsDecided(ctx, tx, t)
	case CheckReversed:
		return e.accrualsReversed(ctx, tx, t)
	case CheckSettled:
		return e.ordersSettled(ctx, tx, t)
	}
	return false, found{}, fmt.Errorf("closing: task %s of close %s runs check %q, which this build does not", t.Code, t.CloseID, *t.Check)
}

// noParked passes when no parked entry of the company dated from from to
// to (the leading ledger's period, or its regular periods of a year) waits
// for a person, those parked for a special period counted when special is
// (a year close's, ADR-0060 §3), and names the first of those that do with
// who parked them.
func (e *Endpoints) noParked(ctx context.Context, legalEntity uuid.UUID, from, to time.Time, special bool) (bool, found, error) {
	n, ps, err := e.Ledger.Parked(ctx, legalEntity, from, to, openParked, special, maxNamed)
	if err != nil {
		return false, found{}, fmt.Errorf("closing: parked entries of %s: %w", legalEntity, err)
	}
	people, err := idref.Resolve(ctx, e.People.Named, idref.Of(ps, func(p ParkedEntry) *uuid.UUID { return &p.CreatedBy }), personRef)
	if err != nil {
		return false, found{}, fmt.Errorf("closing: who parked %d entries: %w", len(ps), err)
	}
	f := found{ParkedCount: n, Parked: make([]foundParked, len(ps))}
	for i, p := range ps {
		f.Parked[i] = foundParked{ID: p.ID, DocumentType: p.DocumentType, PostingDate: p.PostingDate.Format(time.DateOnly), Status: p.Status,
			Reference: p.Reference, HeaderText: p.HeaderText, CreatedBy: p.CreatedBy, CreatedByKind: p.CreatedByKind, CreatedByName: people[p.CreatedBy].Name}
	}
	span := from.Format(time.DateOnly) + " to " + to.Format(time.DateOnly)
	switch n {
	case 0:
		f.Summary = "No parked entry dated " + span + " is parked or pending approval."
	case 1:
		f.Summary = "1 parked entry dated " + span + " is parked or pending approval; post or cancel it."
	default:
		f.Summary = fmt.Sprintf("%d parked entries dated %s are parked or pending approval; post or cancel them.", n, span)
	}
	return n == 0, f, nil
}

// revaluationPosted passes when each covered ledger has a posted
// revaluation run keyed on its period's last day (ADR-0042; a year close
// gives each ledger its last regular period, span "year"), and names each
// ledger with its run.
func (e *Endpoints) revaluationPosted(ctx context.Context, legalEntity uuid.UUID, covered []LedgerPeriod, span string) (bool, found, error) {
	f := found{Ledgers: make([]foundLedger, len(covered))}
	var missing []string
	for i, k := range covered {
		run, ok, err := e.Ledger.PostedRevaluation(ctx, legalEntity, k.LedgerID, k.Period.EndDate)
		if err != nil {
			return false, found{}, fmt.Errorf("closing: revaluation of ledger %s: %w", k.Code, err)
		}
		f.Ledgers[i] = foundLedger{LedgerID: k.LedgerID, LedgerCode: k.Code, LedgerName: k.Name, KeyDate: k.Period.EndDate.Format(time.DateOnly)}
		if ok {
			f.Ledgers[i].Run = &run
		} else {
			missing = append(missing, k.Code)
		}
	}
	f.Summary = "Every covered ledger has a posted revaluation run at its " + span + "'s last day."
	if len(missing) > 0 {
		f.Summary = "No posted revaluation run at the " + span + "'s last day in ledger " + strings.Join(missing, ", ") + "; run the revaluation first."
	}
	return len(missing) == 0, f, nil
}

// variancesExplained passes when every row requiring a comment of each
// basis the company configures has an accepted comment that is not stale
// (ADR-0058 §6, §10), and names the first of those that have none, or a
// stale one. A company that configures no basis fails: the template asks
// for its variances to be explained, and nothing would be compared.
func (e *Endpoints) variancesExplained(ctx context.Context, tx pgx.Tx, t task) (bool, found, error) {
	bases, code, err := e.bases(ctx, t.LegalEntityID)
	if err != nil {
		return false, found{}, err
	}
	if len(bases) == 0 {
		return false, found{Summary: "Company " + code + " compares its variances against no basis; configure companies[].close.variance first."}, nil
	}
	f := found{Compared: true}
	for _, basis := range bases {
		r, err := e.report(ctx, tx, t.CloseID, basis)
		if err != nil {
			return false, found{}, err
		}
		for _, row := range r.rows {
			if !row.flagged || row.explained {
				continue
			}
			if f.UnexplainedCount++; len(f.Unexplained) < maxNamed {
				f.Unexplained = append(f.Unexplained, foundVariance{Basis: basis, AccountID: row.AccountID, AccountNumber: row.Number, AccountName: row.Name,
					Variance: row.variance.Plain(r.exp), Currency: r.company.LocalCurrency, StaleComment: row.accepted != nil})
			}
		}
	}
	against := strings.Join(bases, ", ")
	switch f.UnexplainedCount {
	case 0:
		f.Summary = "Every row requiring a comment against " + against + " has an accepted comment that is current."
	case 1:
		f.Summary = "1 row requiring a comment against " + against + " has no accepted comment that is current; explain it or accept a proposal."
	default:
		f.Summary = fmt.Sprintf("%d rows requiring a comment against %s have no accepted comment that is current; explain them or accept proposals.",
			f.UnexplainedCount, against)
	}
	return f.UnexplainedCount == 0, f, nil
}

// bases are the variance bases a legal entity's company configures, with
// its code.
func (e *Endpoints) bases(ctx context.Context, legalEntity uuid.UUID) ([]string, string, error) {
	co, err := e.company(ctx, legalEntity)
	if err != nil {
		return nil, "", err
	}
	doc, _, err := e.Settings.Document(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("closing: variance settings: %w", err)
	}
	if dc := doc.Company(co.Code); dc != nil && dc.Close.Variance != nil {
		return dc.Close.Variance.Bases, co.Code, nil
	}
	return nil, co.Code, nil
}

// company reads a legal entity's company; one the tenancy context does
// not hold is broken data.
func (e *Endpoints) company(ctx context.Context, legalEntity uuid.UUID) (Company, error) {
	co, ok, err := e.Companies.Company(ctx, legalEntity)
	if err == nil && !ok {
		err = fmt.Errorf("legal entity %s is not held by the tenancy context", legalEntity)
	}
	return co, errs.Wrapf(err, "closing: company of %s", legalEntity)
}

// depreciationPosted passes when each covered ledger has a posted
// depreciation run of the period, has no asset a run of it would select
// (ADR-0057 §7), or has a posted run of a later period, which refuses a
// run of this one (PO 2026-11-04): each asset a run of the period would
// select is then a warning naming its catch-up. It names each ledger with
// its run or, without one, how many assets a run would select and the
// later run.
func (e *Endpoints) depreciationPosted(ctx context.Context, tx pgx.Tx, legalEntity uuid.UUID, p FiscalPeriod, covered []LedgerPeriod) (bool, found, error) {
	f := found{Ledgers: make([]foundLedger, len(covered))}
	var missing, late []string
	for i, k := range covered {
		l, _, err := e.ledgerDepreciation(ctx, tx, &f, legalEntity, p, k, true)
		if err != nil {
			return false, found{}, err
		}
		f.Ledgers[i] = l
		switch {
		case l.Depreciation != nil:
		case l.missing():
			missing = append(missing, fmt.Sprintf("%s (%s)", k.Code, assetCount(*l.ToDepreciate)))
		case l.Later != nil:
			late = append(late, fmt.Sprintf("%s (%s, caught up by a run of %d/%d or later)", k.Code, lateCount(*l.ToDepreciate), l.LaterOf[0], l.LaterOf[1]))
		}
	}
	f.Summary = fmt.Sprintf("Every covered ledger has a posted depreciation run of %d/%d or nothing to depreciate.", p.FiscalYear, p.Period)
	switch {
	case len(missing) > 0:
		f.Summary = fmt.Sprintf("No posted depreciation run of %d/%d in ledger %s; run the depreciation first.", p.FiscalYear, p.Period, strings.Join(missing, ", "))
	case len(late) > 0:
		f.Summary = fmt.Sprintf("Every covered ledger has a posted depreciation run of %d/%d, nothing to depreciate or a posted run of a later period; "+
			"ledger %s, see the warnings.", p.FiscalYear, p.Period, strings.Join(late, ", "))
	}
	return len(missing) == 0, f, nil
}

// ledgerDepreciation is a covered ledger's depreciation of a period as
// T64k's check reads it (ADR-0057 §7): its latest posted run of the
// period or, without one, how many assets a run would select and the
// latest posted run of a later period, each of those assets then a
// depreciation_catch_up warning, added to f when warn is (a year's check
// warns once per later run, depreciationYearPosted).
func (e *Endpoints) ledgerDepreciation(ctx context.Context, tx pgx.Tx, f *found, legalEntity uuid.UUID, p FiscalPeriod, k LedgerPeriod,
	warn bool) (foundLedger, PeriodDepreciation, error) {
	d, err := e.Depreciation.Posted(ctx, legalEntity, k.LedgerID, p.FiscalYear, p.Period, k.Period.EndDate, maxNamed-len(f.Warnings))
	if err != nil {
		return foundLedger{}, d, fmt.Errorf("closing: depreciation of ledger %s in %d/%d: %w", k.Code, p.FiscalYear, p.Period, err)
	}
	l := foundLedger{LedgerID: k.LedgerID, LedgerCode: k.Code, LedgerName: k.Name, KeyDate: k.Period.EndDate.Format(time.DateOnly), Depreciation: d.Run}
	if d.Run != nil {
		return l, d, nil
	}
	l.ToDepreciate = &d.Selected
	if d.Selected > 0 && d.Later != nil {
		l.Later, l.LaterOf = &d.Later.ID, &[2]int16{d.Later.Of.FiscalYear, d.Later.Of.Period}
		if warn {
			if err := f.warnLate(ctx, tx, k, d); err != nil {
				return foundLedger{}, d, err
			}
		}
	}
	return l, d, nil
}

// warnLate adds a depreciation_catch_up warning for each late asset the
// assets context named of the ledger, counting them all, its catch-up in
// the later run's currency's digits; f names at most maxNamed.
func (f *found) warnLate(ctx context.Context, tx pgx.Tx, k LedgerPeriod, d PeriodDepreciation) error {
	f.WarningCount += d.Selected
	exp, err := currency.Exponent(ctx, tx, d.Later.Currency, nil)
	if err != nil {
		return fmt.Errorf("closing: digits of %s: %w", d.Later.Currency, err)
	}
	through := [2]int16{d.Later.Of.FiscalYear, d.Later.Of.Period}
	for _, a := range d.Late[:min(len(d.Late), maxNamed-len(f.Warnings))] {
		w := foundWarning{Code: warnCatchUp, LedgerID: k.LedgerID, LedgerCode: k.Code, AssetID: a.ID, AssetNumber: a.Number, AssetDescription: a.Description,
			MissingThrough: through, LaterRun: d.Later.ID, CatchUp: a.CatchUp.Plain(exp), Currency: d.Later.Currency}
		if a.MissingFrom != nil {
			w.MissingFrom = &[2]int16{a.MissingFrom.FiscalYear, a.MissingFrom.Period}
		}
		w.Message = w.message()
		f.Warnings = append(f.Warnings, w)
	}
	return nil
}

// message is a depreciation_catch_up warning in one sentence: the periods
// an asset has no depreciation booked for, or, without a first missing
// period (an acquisition reversed after depreciation posted), that what
// is booked differs from its plan; and what a run of the later period
// posts for it.
func (w foundWarning) message() string {
	y, p := w.MissingThrough[0], w.MissingThrough[1]
	if w.MissingFrom == nil {
		return fmt.Sprintf("Asset %s (%s) in ledger %s differs from its depreciation planned through %d/%d, whose run posted before it; a run of "+
			"%d/%d or later posts the difference, %s %s.", w.AssetNumber, w.AssetDescription, w.LedgerCode, y, p, y, p, w.CatchUp, w.Currency)
	}
	return fmt.Sprintf("Asset %s (%s) in ledger %s has no depreciation booked from %d/%d through %d/%d, whose run posted before it; a run of "+
		"%d/%d or later catches up %s %s.", w.AssetNumber, w.AssetDescription, w.LedgerCode, w.MissingFrom[0], w.MissingFrom[1], y, p, y, p, w.CatchUp, w.Currency)
}

// lateCount is n late assets in words.
func lateCount(n int) string {
	if n == 1 {
		return "1 late asset"
	}
	return fmt.Sprintf("%d late assets", n)
}

// assetCount is n assets in words.
func assetCount(n int) string {
	if n == 1 {
		return "1 asset to depreciate"
	}
	return fmt.Sprintf("%d assets to depreciate", n)
}
