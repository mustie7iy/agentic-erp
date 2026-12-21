package leases

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Lease payments posted by the run (ADR-0073 §13, V102). A contract whose
// payments the run posts (PostedByRun) has, in each run, its payments due
// by the period's last day that no run posted posted as the lessor's open
// item: one entry per contract, the lease liability debited and the
// lessor's reconciliation account credited, due on the entry's date, which
// a payment run pays as any supplier's item. The entry is dated the last
// payment's due date, so a payment run on that day finds it, or the
// period's first day for payments of earlier periods caught up. No tax is
// posted: a lease payment's tax is not built (ADR-0073 §13).

// PaymentTermKey is the payment terms key of a lease payment's open item:
// due on its baseline date, the payment's date, without discount. It names
// no configured payment term: the contract's payment dates are the terms.
const PaymentTermKey = "LEASE"

// PaymentDocumentType is the document type of a payment's entry: a
// supplier's open item, as a supplier invoice's and an expense report's.
const PaymentDocumentType = "KR"

// PaymentPosting is a row of leases.payment_posting with its contract's
// number and lessor: what a run posted of one contract's payments, its
// payments First to Last of schedule version ScheduleVersion, their Amount
// in minor units of the run's currency, the entry dated PostingDate.
type PaymentPosting struct {
	ID              uuid.UUID
	ContractID      uuid.UUID
	DocumentNumber  string
	LessorID        uuid.UUID
	ScheduleVersion int32
	First, Last     int32
	Amount          money.Minor
	// PostingDate is the entry's date and its open item's due date.
	PostingDate time.Time
	EntryID     uuid.UUID
	EntryYear   int16
	EntryNumber string
}

// paymentsDue are, by contract number, the payments of the contracts
// (those of the run's active contracts whose payments it posts) due by the
// period's last day after the last payment a run posted, from the schedule
// version each reads (a payment is numbered as its line), added up.
func paymentsDue(ctx context.Context, tx pgx.Tx, b runBasis, contracts []uuid.UUID) ([]PaymentPosting, error) {
	if len(contracts) == 0 {
		return nil, nil
	}
	rows, _ := tx.Query(ctx, `SELECT k.id, k.document_number, k.lessor_id, k.schedule_version, min(l.line_no), max(l.line_no), sum(l.payment)::bigint,
			max(p.due_date)
		FROM leases.contract k
		JOIN leases.schedule_line l ON l.tenant_id = k.tenant_id AND l.contract_id = k.id AND l.schedule_version = k.schedule_version
		JOIN leases.payment p ON p.tenant_id = l.tenant_id AND p.contract_id = l.contract_id AND p.revision = k.payments_revision AND p.payment_no = l.line_no
		WHERE k.id = ANY($1) AND p.due_date <= $2
			AND l.line_no > coalesce((SELECT max(q.last_payment_no) FROM leases.payment_posting q WHERE q.tenant_id = k.tenant_id AND q.contract_id = k.id), 0)
		GROUP BY k.id, k.document_number, k.lessor_id, k.schedule_version
		ORDER BY k.document_number, k.id`, contracts, b.period.End)
	due, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PaymentPosting, error) {
		var p PaymentPosting
		err := r.Scan(&p.ContractID, &p.DocumentNumber, &p.LessorID, &p.ScheduleVersion, &p.First, &p.Last, &p.Amount, &p.PostingDate)
		if err == nil && p.PostingDate.Before(b.period.Start) {
			p.PostingDate = b.period.Start
		}
		return p, errs.Wrapf(err, "scan lease payments due")
	})
	if err != nil {
		return nil, fmt.Errorf("leases: payments due of company %s to %s: %w", b.le.Code, b.period.End.Format(time.DateOnly), err)
	}
	return due, nil
}

// paymentTotal is the payment postings' amounts added up; a sum beyond an
// amount is refused (422 leases.amount_too_large).
func paymentTotal(postings []PaymentPosting) (money.Minor, error) {
	amounts := make([]money.Minor, len(postings))
	for i, p := range postings {
		amounts[i] = p.Amount
	}
	total, err := money.Sum(amounts...)
	if err != nil {
		return 0, problem.Unprocessable("leases.amount_too_large", "The company's lease payments add up to more than an amount holds.").WithCause(err)
	}
	return total, nil
}

// postPayments posts the contract's payments as the lessor's open item and
// keeps the posting: the lessor is a supplier still usable in the company
// (422 leases.lessor_not_usable naming the contract), whose reconciliation
// account is credited. The entry has the contract's number as its
// reference and the posting as its source document.
func (e *Endpoints) postPayments(ctx context.Context, tx pgx.Tx, pr reqctx.Principal, b runBasis, run Run, p *PaymentPosting) error {
	s, why, err := e.usableLessor(ctx, p.LessorID, b.le.ID)
	if err != nil {
		return err
	}
	if why != "" {
		return problem.Unprocessable("leases.lessor_not_usable", fmt.Sprintf("The lease run posts the payments of lease contract %s to its lessor, "+
			"who cannot be posted to: %s. Correct the contract's lessor (updateLeaseContract) or unblock the supplier, then run again.", p.DocumentNumber, why))
	}
	p.ID = uuid.Must(uuid.NewV7())
	text := fmt.Sprintf("Lease payments %d to %d", p.First, p.Last)
	header := fmt.Sprintf("Lease run %d/%d", run.FiscalYear, run.FiscalPeriod)
	lessor := p.LessorID
	entry, err := e.Postings.Post(ctx, ledger.Posting{LegalEntityID: b.le.ID, DocumentType: PaymentDocumentType, DocumentDate: p.PostingDate,
		PostingDate: p.PostingDate, Currency: run.Currency, Reference: &p.DocumentNumber, HeaderText: &header, SourceContext: "leases", SourceDocumentID: p.ID,
		Terms: &ledger.ItemTerms{PaymentTermCode: PaymentTermKey, BaselineDate: p.PostingDate},
		Lines: []ledger.PostingLine{{AccountID: b.accounts[1], Amount: p.Amount, Text: &text},
			{AccountID: s.ReconciliationID, Amount: -p.Amount, PartnerID: &lessor, Text: &text}}})
	if err != nil {
		return fmt.Errorf("leases: post the lease payments of contract %s: %w", p.DocumentNumber, err)
	}
	p.EntryID, p.EntryYear, p.EntryNumber = entry.ID, entry.FiscalYear, entry.DocumentNumber
	if _, err := tx.Exec(ctx, `INSERT INTO leases.payment_posting (tenant_id, run_id, contract_id, id, schedule_version, first_payment_no, last_payment_no,
			payment_amount, posting_date, lessor_id, journal_entry_id, journal_entry_year, journal_entry_number)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		pr.TenantID, run.ID, p.ContractID, p.ID, p.ScheduleVersion, p.First, p.Last, p.Amount, p.PostingDate, p.LessorID, p.EntryID, p.EntryYear,
		p.EntryNumber); err != nil {
		return fmt.Errorf("leases: keep the lease payment posting of contract %s: %w", p.DocumentNumber, err)
	}
	return nil
}

// runPayments reads the run's payment postings by their contracts' numbers.
func runPayments(ctx context.Context, tx pgx.Tx, run uuid.UUID) ([]PaymentPosting, error) {
	return runRows(ctx, tx, run, "payment postings", `SELECT p.id, p.contract_id, k.document_number, p.lessor_id, p.schedule_version,
			p.first_payment_no, p.last_payment_no, p.payment_amount, p.posting_date, p.journal_entry_id, p.journal_entry_year, p.journal_entry_number
		FROM leases.payment_posting p JOIN leases.contract k ON k.tenant_id = p.tenant_id AND k.id = p.contract_id
		WHERE p.run_id = $1 ORDER BY k.document_number, p.contract_id`,
		func(r pgx.CollectableRow) (PaymentPosting, error) {
			var p PaymentPosting
			err := r.Scan(&p.ID, &p.ContractID, &p.DocumentNumber, &p.LessorID, &p.ScheduleVersion, &p.First, &p.Last, &p.Amount, &p.PostingDate,
				&p.EntryID, &p.EntryYear, &p.EntryNumber)
			return p, errs.Wrapf(err, "scan lease payment posting")
		})
}
