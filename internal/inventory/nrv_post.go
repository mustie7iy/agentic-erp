package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

func init() {
	// Two runs of a company posted at once: the second's update to posted
	// waits on the unique index and fails once the first commits, whether
	// none was in force when both read it or both locked the same run in
	// force (which, after the wait, the second finds reversed).
	problem.RegisterConstraint("nrv_run_posted_once", func() *problem.Problem {
		return problem.Conflict("inventory.nrv_run_posted_meanwhile", "Another write-down run of the company was posted meanwhile; "+
			"post this run again, which reverses that one.")
	})
}

// PostNRV posts a computed run at the caller's version (V373 slice 2,
// ADR-0082 As built V373; the product owner's decision of 2026-12-21): on
// its key date, each valuation class's write-down debited to its
// write-down account and credited to its write-down allowance account,
// one journal entry (document type SA; none when nothing is written down),
// and the company's run in force, posted before it, reversed in the same
// transaction on the new run's key date, so the allowance on the books is
// the new run's. The material's price and stock value stay as they are.
// Refused once posted (409 inventory.nrv_run_not_computed) and for a key
// date before the run in force's (409 inventory.nrv_run_out_of_order);
// a class without one of the two accounts is 422
// inventory.no_inventory_account. Audited, the reversed run too.
func (e *Endpoints) PostNRV(ctx context.Context, id uuid.UUID, ifMatch func(int32) error) (NRVRun, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return NRVRun{}, err
	}
	run, err := loadNRVRun(ctx, tx, id, true)
	if err != nil {
		return NRVRun{}, err
	}
	if err := ifMatch(run.Version); err != nil {
		return NRVRun{}, err
	}
	co, err := e.companyOf(ctx, run.LegalEntityID)
	if err != nil {
		return NRVRun{}, err
	}
	if run.Status != NRVComputed {
		return NRVRun{}, problem.Conflict("inventory.nrv_run_not_computed", fmt.Sprintf("Company %s's write-down run as at %s is %s already; "+
			"compute a new run to post another write-down.", co.le.Code, run.KeyDate.Format(time.DateOnly), run.Status))
	}
	prior, err := runInForce(ctx, tx, run, co.le.Code)
	if err != nil {
		return NRVRun{}, err
	}
	entry, err := e.postWriteDown(ctx, tx, run, co.le.Code)
	if err != nil {
		return NRVRun{}, err
	}
	if prior != nil {
		if err := e.reverseNRVRun(ctx, tx, *prior, run, co.le.Code); err != nil {
			return NRVRun{}, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE inventory.nrv_run SET status = 'posted', version = version + 1, posted_at = now(), posted_by = $2,
			journal_entry_id = $3, journal_entry_year = $4, journal_entry_number = $5
		WHERE id = $1`, run.ID, p.ID, entry.id, entry.year, entry.number); err != nil {
		return NRVRun{}, fmt.Errorf("inventory: post write-down run %s: %w", run.ID, err)
	}
	out, err := loadNRVRun(ctx, tx, run.ID, false)
	if err != nil {
		return NRVRun{}, err
	}
	return out, recordNRVPosting(ctx, "inventory.nrv_run.post", out, co.le.Code, prior)
}

// runInForce is the company's posted run, locked, nil when it has none;
// one as at a later key date than run's is refused, so the allowance on
// the books is never set back to an earlier year's.
func runInForce(ctx context.Context, tx pgx.Tx, run NRVRun, company string) (*NRVRun, error) {
	prior, err := scanNRVRun(tx.QueryRow(ctx, nrvRunSelect+` WHERE r.legal_entity_id = $1 AND r.status = 'posted' FOR UPDATE OF r`, run.LegalEntityID))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("inventory: write-down run in force in company %s: %w", company, err)
	case prior.KeyDate.After(run.KeyDate):
		return nil, problem.Conflict("inventory.nrv_run_out_of_order", fmt.Sprintf("Company %s's write-down run in force is as at %s, after %s; "+
			"a run as at that day or later replaces it.", company, prior.KeyDate.Format(time.DateOnly), run.KeyDate.Format(time.DateOnly)))
	}
	return &prior, nil
}

// postWriteDown posts the run's write-down on its key date: by valuation
// class, in class order, its write-down account debited and its
// allowance account credited. A run that writes nothing down posts no
// entry.
func (e *Endpoints) postWriteDown(ctx context.Context, tx pgx.Tx, run NRVRun, company string) (entryRef, error) {
	if run.WriteDown == 0 {
		return entryRef{}, nil
	}
	rows, _ := tx.Query(ctx, `SELECT valuation_class, sum(write_down)::bigint FROM inventory.nrv_run_line WHERE run_id = $1 AND write_down > 0
		GROUP BY valuation_class ORDER BY valuation_class`, run.ID)
	type class struct {
		code   string
		amount money.Minor
	}
	var classes []class
	var c class
	if _, err := pgx.ForEachRow(rows, []any{&c.code, &c.amount}, func() error { classes = append(classes, c); return nil }); err != nil {
		return entryRef{}, fmt.Errorf("inventory: write-downs of run %s by valuation class: %w", run.ID, err)
	}
	a := e.accounts(run.LegalEntityID, company)
	var lines []ledger.PostingLine
	for _, c := range classes {
		down, err := a.of(ctx, config.InventoryWriteDown, c.code)
		if err != nil {
			return entryRef{}, err
		}
		allowance, err := a.of(ctx, config.InventoryWriteDownAllowance, c.code)
		if err != nil {
			return entryRef{}, err
		}
		lines = append(lines, ledger.PostingLine{AccountID: down, Amount: c.amount}, ledger.PostingLine{AccountID: allowance, Amount: -c.amount})
	}
	text := "Write-down to net realisable value as at " + run.KeyDate.Format(time.DateOnly)
	entry, err := e.Postings.Post(ctx, ledger.Posting{LegalEntityID: run.LegalEntityID, DocumentType: "SA", DocumentDate: run.KeyDate,
		PostingDate: run.KeyDate, Currency: run.Currency, HeaderText: &text, SourceContext: "inventory", SourceDocumentID: run.ID, Lines: lines})
	if err != nil {
		return entryRef{}, fmt.Errorf("inventory: post write-down run %s of company %s: %w", run.ID, company, err)
	}
	return entryOf(entry), nil
}

// reverseNRVRun reverses the run in force, which runInForce locked: its
// entry, if it posted one, on the new run's key date, and the run marked
// reversed by the new one; audited (who reversed it is who posted the new
// run).
func (e *Endpoints) reverseNRVRun(ctx context.Context, tx pgx.Tx, prior, by NRVRun, company string) error {
	var rev entryRef
	if prior.Entry.id != nil {
		text := "Write-down as at " + prior.KeyDate.Format(time.DateOnly) + " replaced by the run as at " + by.KeyDate.Format(time.DateOnly)
		entry, err := e.Postings.Reverse(ctx, *prior.Entry.id, &by.KeyDate, &text)
		if err != nil {
			return fmt.Errorf("inventory: reverse write-down run %s of company %s: %w", prior.ID, company, err)
		}
		rev = entryOf(entry)
	}
	if _, err := tx.Exec(ctx, `UPDATE inventory.nrv_run SET status = 'reversed', version = version + 1, reversed_by_run_id = $2,
			reversal_entry_id = $3, reversal_entry_year = $4, reversal_entry_number = $5
		WHERE id = $1`, prior.ID, by.ID, rev.id, rev.year, rev.number); err != nil {
		return fmt.Errorf("inventory: mark write-down run %s reversed: %w", prior.ID, err)
	}
	prior.Status, prior.Version, prior.ReversedBy, prior.Reversal = NRVReversed, prior.Version+1, &by.ID, rev
	return recordNRVPosting(ctx, "inventory.nrv_run.reverse", prior, company, nil)
}

// recordNRVPosting adds the audit record of a run posted or reversed: its
// totals, its entries and the run it replaced or was replaced by.
func recordNRVPosting(ctx context.Context, action string, r NRVRun, company string, replaced *NRVRun) error {
	detail := nrvDetail(r, company)
	detail["version"], detail["journal_entry_id"], detail["journal_entry_number"] = r.Version, r.Entry.id, r.Entry.number
	detail["reversed_by_run_id"], detail["reversal_entry_id"], detail["reversal_entry_number"] = r.ReversedBy, r.Reversal.id, r.Reversal.number
	if replaced != nil {
		detail["replaced_run_id"] = replaced.ID
	}
	return errs.Wrapf(audit.Record(ctx, action, "inventory.nrv_run", r.ID, detail), "inventory: record write-down run %s", r.ID)
}
