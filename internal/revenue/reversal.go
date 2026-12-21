package revenue

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A recognition run reversed (V047; ADR-0068 As built V047). The run is
// reversed as a whole: each of its postings' entries is reversed on the
// run's posting date, in every ledger the company keeps, and the run is
// kept, marked reversed with who reversed it, when and why. Only the
// company's latest run in force is reversed (coordinator 2026-12-20,
// accepted default): the runs after one took off what it posted, so
// reversing an earlier one alone would leave their figures wrong. The
// runs before it stand, and what they posted is what the next run takes
// off (posted), so the company's next run, for the reversed run's period
// too, posts the same as if the run had never been.
//
// Locks: the company's runs (recognitionRuns), as a run takes them, then
// the run's row FOR UPDATE (ADR-0008), so a reversal and a run of one
// company follow one another, and two reversals of one run too: the
// second finds it reversed (409 revenue.recognition_run_reversed). The
// database holds the rules as well (recognition_run_reversed_once).

// RunReversal is how a run was reversed: when, by whom and why.
type RunReversal struct {
	At     time.Time
	By     uuid.UUID
	Reason string
}

// PostingReversal is the entry reversing a posting's.
type PostingReversal struct {
	EntryID        uuid.UUID
	EntryYear      int16
	DocumentNumber string
}

// ReverseRun reverses the recognition run at the version the client
// read with the reason given, which is kept with it: a run of a company
// the caller may act in (404 otherwise), at that version (412), in force (409 revenue.recognition_run_reversed), the
// company's latest in force (409 revenue.recognition_run_not_latest),
// its entries reversed on its posting date, in a period open in every
// ledger (the ledger's 409 ledger.period_not_open). The run's audit
// record and RevenueRecognitionReversed are written with it.
func (e *Endpoints) ReverseRun(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (Run, tenancy.Entity, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Run{}, tenancy.Entity{}, err
	}
	if err := problem.RequireText("reason", reason); err != nil {
		return Run{}, tenancy.Entity{}, err
	}
	run, le, err := e.heldRun(ctx, tx, p, id, ifMatch)
	if err != nil {
		return Run{}, tenancy.Entity{}, err
	}
	// The run's entries' locks at once, in the ledger's order, so the
	// reversals one by one below take none another transaction may hold
	// while waiting for one of these (ADR-0008, as a settlement run's
	// reversal holds its entries).
	entries := make([]uuid.UUID, len(run.Postings))
	for i, p := range run.Postings {
		entries[i] = p.EntryID
	}
	if err := e.Postings.LockEntries(ctx, entries); err != nil {
		return Run{}, tenancy.Entity{}, fmt.Errorf("revenue: hold the entries of recognition run %s: %w", id, err)
	}
	text := fmt.Sprintf("Reversal of revenue recognition %d/%d", run.FiscalYear, run.FiscalPeriod)
	for i := range run.Postings {
		if err := e.reversePosting(ctx, tx, p, run, &run.Postings[i], &text); err != nil {
			return Run{}, tenancy.Entity{}, err
		}
	}
	run.Reversal = &RunReversal{By: p.ID, Reason: reason}
	if err := tx.QueryRow(ctx, `UPDATE revenue.recognition_run SET reversed_at = now(), reversed_by = $2, reversal_reason = $3, version = version + 1
		WHERE id = $1 AND reversed_at IS NULL RETURNING reversed_at, version`, id, p.ID, reason).Scan(&run.Reversal.At, &run.Version); err != nil {
		return Run{}, tenancy.Entity{}, fmt.Errorf("revenue: mark recognition run %s reversed: %w", id, err)
	}
	return run, le, recordReversal(ctx, run, le)
}

// heldRun reads the run with its postings, of a company the caller may
// act in, and holds the company's runs and the run's row at the version
// the client read; a run reversed or one the company has a later run in
// force after is refused.
func (e *Endpoints) heldRun(ctx context.Context, tx pgx.Tx, p reqctx.Principal, id uuid.UUID, ifMatch func(int32) error) (Run, tenancy.Entity, error) {
	run, err := GetRun(ctx, id)
	if err != nil {
		return Run{}, tenancy.Entity{}, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, run.LegalEntityID) // a stored run's legal entity exists
	if err != nil {
		return Run{}, tenancy.Entity{}, fmt.Errorf("revenue: company of recognition run %s: %w", id, err)
	}
	last, order, err := recognitionRuns.InOrder(ctx, tx, p.TenantID, le.ID, le.Code,
		ledger.FiscalPeriod{FiscalYear: run.FiscalYear, Number: run.FiscalPeriod, End: run.PostingDate})
	if err != nil {
		return Run{}, tenancy.Entity{}, err
	}
	var reversed *time.Time
	var version int32
	if err := tx.QueryRow(ctx, `SELECT reversed_at, version FROM revenue.recognition_run WHERE id = $1 FOR UPDATE`, id).Scan(&reversed, &version); err != nil {
		return Run{}, tenancy.Entity{}, fmt.Errorf("revenue: hold recognition run %s: %w", id, err)
	}
	if err := ifMatch(version); err != nil {
		return Run{}, tenancy.Entity{}, err
	}
	switch {
	case reversed != nil:
		return Run{}, tenancy.Entity{}, problem.Conflict("revenue.recognition_run_reversed", fmt.Sprintf(
			"The revenue recognition run of company %s for %d/%d was reversed already.", le.Code, run.FiscalYear, run.FiscalPeriod))
	case order != ledger.RunSamePeriod:
		return Run{}, tenancy.Entity{}, problem.Conflict("revenue.recognition_run_not_latest", fmt.Sprintf(
			"Company %s's latest revenue recognition run in force is for %d/%d; only the latest run is reversed, the later ones first "+
				"(GET /v1/revenue-recognition-runs?in_force=true&legal_entity_id= lists them, latest first).", le.Code, last.FiscalYear, last.Period))
	}
	return run, le, nil
}

// reversePosting reverses the posting's entry on the run's posting date
// and keeps the reversal.
func (e *Endpoints) reversePosting(ctx context.Context, tx pgx.Tx, pr reqctx.Principal, run Run, p *Posting, text *string) error {
	day := run.PostingDate
	entry, err := e.Postings.Reverse(ctx, p.EntryID, &day, text)
	if err != nil {
		return fmt.Errorf("revenue: reverse the recognition of sales order %s's contract: %w", p.SalesOrderNumber, err)
	}
	p.Reversal = &PostingReversal{EntryID: entry.ID, EntryYear: entry.FiscalYear, DocumentNumber: entry.DocumentNumber}
	if _, err := tx.Exec(ctx, `INSERT INTO revenue.recognition_posting_reversal (tenant_id, run_id, contract_id, journal_entry_id, journal_entry_year,
			document_number) VALUES ($1, $2, $3, $4, $5, $6)`, pr.TenantID, run.ID, p.ContractID, entry.ID, entry.FiscalYear, entry.DocumentNumber); err != nil {
		return fmt.Errorf("revenue: keep the reversal of contract %s's recognition posting: %w", p.ContractID, err)
	}
	return nil
}

// recordReversal adds the run's audit record and publishes
// RevenueRecognitionReversed in the same transaction (ADR-0007,
// ADR-0011): the run, what it had moved revenue by and, in the audit
// record, each posting's reversal entry; not the reason.
func recordReversal(ctx context.Context, r Run, le tenancy.Entity) error {
	day := r.PostingDate.Format(time.DateOnly)
	entries := make([]map[string]any, len(r.Postings))
	for i, p := range r.Postings {
		entries[i] = map[string]any{"revenue_contract_id": p.ContractID, "sales_order_number": p.SalesOrderNumber, "journal_entry_id": p.EntryID,
			"reversal_entry_id": p.Reversal.EntryID, "reversal_entry_number": p.Reversal.DocumentNumber}
	}
	payload := map[string]any{"revenue_recognition_run_id": r.ID, "legal_entity_id": r.LegalEntityID, "legal_entity_code": le.Code,
		"fiscal_year": r.FiscalYear, "fiscal_period": r.FiscalPeriod, "posting_date": day, "posting_count": r.Posted,
		"revenue_amount": money.EventAmount(r.Revenue, r.Currency, r.Exponent), "reversed_at": r.Reversal.At}
	detail := map[string]any{"legal_entity_id": r.LegalEntityID, "fiscal_year": r.FiscalYear, "fiscal_period": r.FiscalPeriod, "posting_date": day,
		"currency": r.Currency, "posting_count": r.Posted, "revenue_amount": r.Revenue.Plain(r.Exponent), "reversals": entries}
	if err := audit.Record(ctx, "revenue.recognition_run.reverse", "revenue.recognition_run", r.ID, detail,
		outbox.Event{Context: "revenue", Name: "revenue_recognition_reversed", AggregateType: "revenue.recognition_run", AggregateID: r.ID,
			Payload: payload}); err != nil {
		return fmt.Errorf("revenue: record the reversal of recognition run %s: %w", r.ID, err)
	}
	return nil
}
