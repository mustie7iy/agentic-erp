package receivables

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A credit loss run posted and reversed (V020 slice 2; ADR-0063 As built
// V020). The ledger holds the allowance of the company's run in force,
// the one posted last and not reversed: posting a computed run posts only
// the change from that run's allowance to its own, on its key date, the
// impairment loss account against the allowance account (both named in
// the company's account determination), and the run it was posted
// against is superseded. Reversing the run in force reverses its entry on
// its key date and puts the run it superseded back in force, so the next
// run posts against that one, as if the reversed run had never been
// posted. Only the run in force is reversed: the runs after one were
// posted against what it posted. Posting and reversing respect the
// ledger's period locks: a key date in a period not open in every ledger
// the company keeps is refused (ledger.period_not_open), a change of zero,
// which posts no entry, too.
//
// Locks: the company's credit loss runs (lossRunsLock), then the run's
// row and the run in force's FOR UPDATE (ADR-0008), so two postings or
// reversals of one company follow one another and the second sees the
// first's run in force. The database holds the rules as well
// (credit_loss_run_in_force, credit_loss_posting_run,
// credit_loss_posting_previous, credit_loss_run_status_moves).

// A run's statuses once posted.
const (
	RunPosted     = "posted"
	RunSuperseded = "superseded"
	RunReversed   = "reversed"
)

// lossRunsLock is the lock of a company's credit loss runs.
const lossRunsLock = "receivables.credit_loss_run"

// LossPosting is how a run was posted: the run in force it was posted
// against (nil for the company's first), that run's key date and
// allowance, the change posted and its entry (nil for a change of zero).
type LossPosting struct {
	PreviousRunID   *uuid.UUID  `json:"previous_run_id"`
	PreviousKeyDate *time.Time  `json:"previous_key_date"`
	Previous        money.Minor `json:"previous_allowance"`
	Change          money.Minor `json:"change"`
	EntryID         *uuid.UUID  `json:"entry_id"`
	EntryYear       int16       `json:"entry_year"`
	DocumentNumber  string      `json:"document_number"`
	At              time.Time   `json:"posted_at"`
	By              uuid.UUID   `json:"posted_by"`
}

// LossReversal is how a run was reversed: the entry reversing its
// posting's (nil when it posted none), why, by whom and when.
type LossReversal struct {
	EntryID        *uuid.UUID `json:"entry_id"`
	EntryYear      int16      `json:"entry_year"`
	DocumentNumber string     `json:"document_number"`
	Reason         string     `json:"reason"`
	At             time.Time  `json:"reversed_at"`
	By             uuid.UUID  `json:"reversed_by"`
}

// inForce is the company's run in force: its id, key date and allowance.
type inForce struct {
	ID        uuid.UUID
	KeyDate   time.Time
	Allowance money.Minor
}

// lossAccounts are the ids of the accounts a company's runs post to.
type lossAccounts struct{ allowance, expense uuid.UUID }

// PostLossRun posts a computed run at the version the client read: the
// change of the allowance from the company's run in force, which it
// supersedes. Its audit records and CreditLossRunChanged, of the run and
// of the run it supersedes, are written with it.
func (e *Endpoints) PostLossRun(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (LossRun, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return LossRun{}, err
	}
	run, le, err := e.heldLossRun(ctx, tx, id, ifMatch)
	if err != nil {
		return LossRun{}, err
	}
	if run.Status != RunComputed {
		return LossRun{}, problem.Conflict("receivables.credit_loss_run_not_computed", fmt.Sprintf(
			"The credit loss run of company %s on %s is %s: only a computed run is posted; compute a new one (POST /v1/credit-loss-runs).",
			le.Code, run.KeyDate.Format(time.DateOnly), run.Status))
	}
	prev, found, err := runInForce(ctx, tx, le.ID)
	if err != nil {
		return LossRun{}, err
	}
	if found && prev.KeyDate.After(run.KeyDate) {
		return LossRun{}, problem.Conflict("receivables.credit_loss_run_out_of_order", fmt.Sprintf(
			"Company %s's credit loss run in force is on %s, after this run's key date %s: a run is posted on a key date not before the one in force.",
			le.Code, prev.KeyDate.Format(time.DateOnly), run.KeyDate.Format(time.DateOnly)))
	}
	accounts, err := e.lossAccounts(ctx, le)
	if err != nil {
		return LossRun{}, err
	}
	if err := e.Postings.Postable(ctx, le.ID, run.KeyDate); err != nil {
		return LossRun{}, fmt.Errorf("receivables: post credit loss run %s on %s: %w", id, run.KeyDate.Format(time.DateOnly), err)
	}
	posting := LossPosting{Previous: prev.Allowance, Change: run.Allowance - prev.Allowance} // both at least zero: no overflow
	if found {
		posting.PreviousRunID = &prev.ID
	}
	if err := e.postChange(ctx, run, le, accounts, &posting); err != nil {
		return LossRun{}, err
	}
	if err := keepLossPosting(ctx, tx, p, run, posting); err != nil {
		return LossRun{}, fmt.Errorf("receivables: keep the posting of credit loss run %s: %w", id, err)
	}
	if found {
		if err := e.moveLossRun(ctx, tx, p, prev.ID, RunSuperseded, "receivables.credit_loss_run.supersede", le); err != nil {
			return LossRun{}, err
		}
	}
	return e.moveRun(ctx, tx, p, run, RunPosted, "receivables.credit_loss_run.post", le)
}

// heldLossRun reads a run of a company the caller may act in (404
// otherwise), holds the company's runs and the run's row, reads it again
// under the lock and checks the version the client read (412).
func (e *Endpoints) heldLossRun(ctx context.Context, tx pgx.Tx, id uuid.UUID, ifMatch func(int32) error) (LossRun, tenancy.Entity, error) {
	run, err := GetLossRun(ctx, id)
	if err != nil {
		return LossRun{}, tenancy.Entity{}, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, run.LegalEntityID) // a run's company exists
	if err != nil {
		return LossRun{}, tenancy.Entity{}, fmt.Errorf("receivables: company of credit loss run %s: %w", id, err)
	}
	if err := database.LockTenant(ctx, tx, lossRunsLock, le.ID.String()); err != nil {
		return LossRun{}, tenancy.Entity{}, fmt.Errorf("receivables: hold the credit loss runs of company %s: %w", le.Code, err)
	}
	// Read again under the row lock: a posting or a reversal that
	// committed while this one waited has changed its status, posting and
	// version.
	if _, err := tx.Exec(ctx, `SELECT FROM receivables.credit_loss_run WHERE id = $1 FOR UPDATE`, id); err != nil {
		return LossRun{}, tenancy.Entity{}, fmt.Errorf("receivables: hold credit loss run %s: %w", id, err)
	}
	if run, err = loadLossRun(ctx, tx, id); err != nil {
		return LossRun{}, tenancy.Entity{}, err
	}
	if err := ifMatch(run.Version); err != nil {
		return LossRun{}, tenancy.Entity{}, err
	}
	return run, le, nil
}

// runInForce reads the company's run in force under its row lock; found
// is false when the company has none.
func runInForce(ctx context.Context, tx pgx.Tx, legalEntity uuid.UUID) (inForce, bool, error) {
	var r inForce
	err := tx.QueryRow(ctx, `SELECT id, key_date, allowance FROM receivables.credit_loss_run WHERE legal_entity_id = $1 AND status = 'posted'
		FOR UPDATE`, legalEntity).Scan(&r.ID, &r.KeyDate, &r.Allowance)
	if errors.Is(err, pgx.ErrNoRows) {
		return inForce{}, false, nil
	}
	if err != nil {
		return inForce{}, false, fmt.Errorf("receivables: credit loss run in force of company %s: %w", legalEntity, err)
	}
	return r, true, nil
}

// lossAccounts reads the accounts the company's runs post to from its
// account determination; a company naming none is refused.
func (e *Endpoints) lossAccounts(ctx context.Context, le tenancy.Entity) (lossAccounts, error) {
	doc, _, err := e.Settings.Document(ctx)
	if err != nil {
		return lossAccounts{}, fmt.Errorf("receivables: configuration for the credit loss accounts of company %s: %w", le.Code, err)
	}
	co := doc.Company(le.Code)
	if co == nil || !co.AccountDetermination.PostsCreditLosses() {
		return lossAccounts{}, problem.Conflict("receivables.no_credit_loss_accounts", "Company "+le.Code+
			" names no accounts for expected credit losses: set account_determination.credit_loss_allowance and credit_loss_expense in its configuration.")
	}
	ad := co.AccountDetermination
	ids, err := e.References.Accounts(ctx, le.ID, []string{ad.CreditLossAllowance, ad.CreditLossExpense})
	if err != nil {
		return lossAccounts{}, fmt.Errorf("receivables: credit loss accounts of company %s: %w", le.Code, err)
	}
	// The configuration names accounts of the company's chart, which the
	// ledger holds once it is active.
	return lossAccounts{allowance: ids[ad.CreditLossAllowance], expense: ids[ad.CreditLossExpense]}, nil
}

// postChange posts the change of the allowance on the run's key date: an
// increase debits the impairment loss and credits the allowance, a
// decrease the other way round; a change of zero posts nothing.
func (e *Endpoints) postChange(ctx context.Context, run LossRun, le tenancy.Entity, a lossAccounts, posting *LossPosting) error {
	if posting.Change == 0 {
		return nil
	}
	day := run.KeyDate.Format(time.DateOnly)
	text := "Allowance for expected credit losses on " + day
	entry, err := e.Postings.Post(ctx, ledger.Posting{LegalEntityID: le.ID, DocumentType: "SA", DocumentDate: run.KeyDate, PostingDate: run.KeyDate,
		Currency: run.Currency, HeaderText: &text, SourceContext: "receivables", SourceDocumentID: run.ID,
		Lines: []ledger.PostingLine{{AccountID: a.expense, Amount: posting.Change, Text: &text}, {AccountID: a.allowance, Amount: -posting.Change, Text: &text}}})
	if err != nil {
		return fmt.Errorf("receivables: post credit loss run %s of company %s on %s: %w", run.ID, le.Code, day, err)
	}
	posting.EntryID, posting.EntryYear, posting.DocumentNumber = &entry.ID, entry.FiscalYear, entry.DocumentNumber
	return nil
}

// keepLossPosting writes the run's posting.
func keepLossPosting(ctx context.Context, tx pgx.Tx, p reqctx.Principal, run LossRun, posting LossPosting) error {
	var year *int16
	var number *string
	if posting.EntryID != nil {
		year, number = &posting.EntryYear, &posting.DocumentNumber
	}
	_, err := tx.Exec(ctx, `INSERT INTO receivables.credit_loss_posting (tenant_id, run_id, legal_entity_id, posting_date, previous_run_id, previous_allowance,
			allowance, change, journal_entry_id, journal_entry_year, document_number, posted_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		p.TenantID, run.ID, run.LegalEntityID, run.KeyDate, posting.PreviousRunID, posting.Previous, run.Allowance, posting.Change, posting.EntryID, year,
		number, p.ID)
	if err != nil {
		return fmt.Errorf("insert: %w", err)
	}
	return nil
}

// moveLossRun moves another run of the company from one status to the
// next (the run in force superseded, or put back in force) with its audit
// record and CreditLossRunChanged.
func (e *Endpoints) moveLossRun(ctx context.Context, tx pgx.Tx, p reqctx.Principal, id uuid.UUID, to, action string, le tenancy.Entity) error {
	run, err := loadLossRun(ctx, tx, id)
	if err != nil {
		return err
	}
	_, err = e.moveRun(ctx, tx, p, run, to, action, le)
	return err
}

// moveRun moves the run to the status and records it.
func (e *Endpoints) moveRun(ctx context.Context, tx pgx.Tx, p reqctx.Principal, run LossRun, to, action string, le tenancy.Entity) (LossRun, error) {
	// Guarded by the status it is moved from (ADR-0008): the company's
	// runs are held, so a run found moved (pgx.ErrNoRows) is a broken
	// invariant, not a race to retry.
	var version int32
	if err := tx.QueryRow(ctx, `UPDATE receivables.credit_loss_run SET status = $2, version = version + 1, updated_by = $3 WHERE id = $1 AND status = $4
		RETURNING version`, run.ID, to, p.ID, run.Status).Scan(&version); err != nil {
		return LossRun{}, fmt.Errorf("receivables: move credit loss run %s from %s to %s: %w", run.ID, run.Status, to, err)
	}
	moved, err := loadLossRun(ctx, tx, run.ID)
	if err != nil {
		return LossRun{}, err
	}
	return moved, recordLossRun(ctx, action, moved, le.Code, &run.Status)
}

// ReverseLossRun reverses the company's run in force at the version the
// client read with the reason given, which is kept with it: its entry is
// reversed on its key date and the run it superseded is back in force.
// Its audit records and CreditLossRunChanged, of the run and of the run
// back in force, are written with it.
func (e *Endpoints) ReverseLossRun(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (LossRun, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return LossRun{}, err
	}
	if err := problem.RequireText("reason", reason); err != nil {
		return LossRun{}, err
	}
	run, le, err := e.heldLossRun(ctx, tx, id, ifMatch)
	if err != nil {
		return LossRun{}, err
	}
	if run.Status != RunPosted {
		return LossRun{}, problem.Conflict("receivables.credit_loss_run_not_in_force", fmt.Sprintf(
			"The credit loss run of company %s on %s is %s: only the company's run in force is reversed, the later ones first "+
				"(GET /v1/credit-loss-runs?legal_entity_id= lists them, the latest first).", le.Code, run.KeyDate.Format(time.DateOnly), run.Status))
	}
	if err := e.Postings.Postable(ctx, le.ID, run.KeyDate); err != nil {
		return LossRun{}, fmt.Errorf("receivables: reverse credit loss run %s on %s: %w", id, run.KeyDate.Format(time.DateOnly), err)
	}
	rev := LossReversal{Reason: reason}
	if entry := run.Posting.EntryID; entry != nil { // a posted run has its posting
		day, text := run.KeyDate, "Reversal of the allowance for expected credit losses on "+run.KeyDate.Format(time.DateOnly)
		reversal, err := e.Postings.Reverse(ctx, *entry, &day, &text)
		if err != nil {
			return LossRun{}, fmt.Errorf("receivables: reverse credit loss run %s's entry %s: %w", id, run.Posting.DocumentNumber, err)
		}
		rev.EntryID, rev.EntryYear, rev.DocumentNumber = &reversal.ID, reversal.FiscalYear, reversal.DocumentNumber
	}
	if err := keepLossReversal(ctx, tx, p, run.ID, rev); err != nil {
		return LossRun{}, fmt.Errorf("receivables: keep the reversal of credit loss run %s: %w", id, err)
	}
	reversed, err := e.moveRun(ctx, tx, p, run, RunReversed, "receivables.credit_loss_run.reverse", le)
	if err != nil {
		return LossRun{}, err
	}
	if prev := run.Posting.PreviousRunID; prev != nil {
		if err := e.moveLossRun(ctx, tx, p, *prev, RunPosted, "receivables.credit_loss_run.restore", le); err != nil {
			return LossRun{}, err
		}
	}
	return reversed, nil
}

// keepLossReversal writes the run's reversal.
func keepLossReversal(ctx context.Context, tx pgx.Tx, p reqctx.Principal, run uuid.UUID, rev LossReversal) error {
	var year *int16
	var number *string
	if rev.EntryID != nil {
		year, number = &rev.EntryYear, &rev.DocumentNumber
	}
	if _, err := tx.Exec(ctx, `INSERT INTO receivables.credit_loss_reversal (tenant_id, run_id, journal_entry_id, journal_entry_year, document_number,
			reason, reversed_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`, p.TenantID, run, rev.EntryID, year, number, rev.Reason, p.ID); err != nil {
		return fmt.Errorf("insert: %w", err)
	}
	return nil
}
