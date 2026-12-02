package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A customer's lines with the day each was closed, for its account
// statement (T75p, ADR-0063 As built): read once, they give the items open
// on the day before the period and on its last day (OpenOn, ReceivableOn's
// rule), the lines posted in the period and the items closed in it, so
// that the opening balance and the period's lines add up to the closing
// balance in every currency:
//
//   - a line moves the balance on its posting date and leaves it on the
//     day it is closed, by a clearing (on its clearing_date) or a reversal
//     (on the reversal's posting date), as ReceivableOn reads it;
//   - the lines one clearing or one reversal closes net to zero in their
//     currency (clearingLines, clearReversal), except a clearing of items
//     in several currencies (T75n: a receipt in another currency than the
//     items), whose items net to zero only in the company's currency: per
//     currency, what such a clearing closed is a line of its own on the
//     statement (the receivables context sums it from Clearing);
//   - a reversal the ledger dated before its original leaves the pair
//     open on no day (receivable_on.go), so neither line is a movement on
//     any day: both are left out, and the pair, netting to nothing,
//     changes no balance.

// ItemClearing is the clearing that holds an item: its id and date, and
// its clearing entry by year, id, document number and type.
type ItemClearing struct {
	ID           uuid.UUID
	Date         time.Time
	EntryYear    int16
	EntryID      uuid.UUID
	Number       string
	DocumentType string
}

// ReceivableLine is a customer line read as ReceivableItem is, with its
// entry's document type, the day it was closed (ClosedOn: its clearing's
// date or the posting date of its entry's reversal, or of the reversal it
// is, the earlier; nil while neither exists) and the clearing that holds
// it (nil for none: open, or closed by a reversal alone).
type ReceivableLine struct {
	ReceivableItem
	DocumentType string
	ClosedOn     *time.Time
	Clearing     *ItemClearing
}

// OpenOn reports whether the line is open on the day: posted on or before
// it and not closed by then. It is ReceivableOn's rule (receivableOpenOn)
// on a line read with the day it was closed, and holds what ReceivableOn
// returns for every day (TestReceivableHistory).
func (l ReceivableLine) OpenOn(day time.Time) bool {
	return !l.PostingDate.After(day) && (l.ClosedOn == nil || l.ClosedOn.After(day))
}

// ReceivableHistory returns the customer's lines on the legal entity's
// customer reconciliation accounts of the leading ledger posted on or
// before the date, open or closed, by posting date and line, in every
// currency, each with the day it was closed and its clearing; the lines
// of a reversal dated before its original and of that original are left
// out. The legal entity is not checked against the caller's companies:
// the caller's context does that.
func (OpenItems) ReceivableHistory(ctx context.Context, legalEntity, customer uuid.UUID, to time.Time) ([]ReceivableLine, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, receivableHistorySQL, legalEntity, customer, to)
	lines, err := pgx.CollectRows(rows, scanReceivableLine)
	if err != nil {
		return nil, fmt.Errorf("ledger: lines of customer %s in %s posted by %s: %w", customer, legalEntity, to.Format(time.DateOnly), err)
	}
	return lines, nil
}

func scanReceivableLine(r pgx.CollectableRow) (ReceivableLine, error) {
	var l ReceivableLine
	var k struct {
		id, entryID     *uuid.UUID
		date            *time.Time
		year            *int16
		number, docType *string
	}
	err := l.scan(r, "scan customer line", &l.DocumentType, &l.ClosedOn, &k.id, &k.date, &k.year, &k.entryID, &k.number, &k.docType)
	if err == nil && k.id != nil { // a clearing's columns are null together; a failed scan may leave them half set
		l.Clearing = &ItemClearing{ID: *k.id, Date: *k.date, EntryYear: *k.year, EntryID: *k.entryID, Number: *k.number, DocumentType: *k.docType}
	}
	return l, err
}

// receivableHistorySQL is ReceivableHistory's query. Each line's
// clearing and reversal are looked up by key, one line at a time (LATERAL),
// as receivableOpenOn's EXISTS checks are: as joins, the planner, which
// expects few lines of one partner, scanned the tenant's clearings once
// per line, which over 100,000 lines of one customer took most of the
// read's time (TestCustomerAccountStatementBudget). A line's entry is the
// original of one reversal at most (the reversal's key) and the reversal
// of one original at most (Postings.Reverse posts one reversal entry per
// original), found by reversal_by_reversal_entry (migration 000540).
const receivableHistorySQL = `SELECT ` + receivableColumns + `, e.document_type, least(k.clearing_date, ro.reversed_on, rr.reversed_on),
			k.id, k.clearing_date, k.clearing_entry_year, k.clearing_entry_id, k.document_number, k.document_type` + receivableFrom + `
		LEFT JOIN LATERAL (SELECT kc.id, kc.clearing_date, kc.clearing_entry_year, kc.clearing_entry_id, ce.document_number, ce.document_type
			FROM ledger.clearing_item ci
			JOIN ledger.clearing kc ON kc.tenant_id = ci.tenant_id AND kc.id = ci.clearing_id
			JOIN ledger.journal_entry ce ON ce.tenant_id = kc.tenant_id AND ce.fiscal_year = kc.clearing_entry_year AND ce.id = kc.clearing_entry_id
			WHERE ci.tenant_id = l.tenant_id AND ci.fiscal_year = l.fiscal_year AND ci.journal_entry_id = l.journal_entry_id AND ci.line_no = l.line_no) k
			ON true
		LEFT JOIN LATERAL (SELECT v.posting_date AS reversed_on, v.posting_date < e.posting_date AS before_original
			FROM ledger.reversal r
			JOIN ledger.journal_entry v ON v.tenant_id = r.tenant_id AND v.fiscal_year = r.reversal_year AND v.id = r.reversal_entry_id
			WHERE r.tenant_id = l.tenant_id AND r.original_year = l.fiscal_year AND r.original_entry_id = l.journal_entry_id) ro ON true
		LEFT JOIN LATERAL (SELECT e.posting_date AS reversed_on, e.posting_date < o.posting_date AS before_original
			FROM ledger.reversal r
			JOIN ledger.journal_entry o ON o.tenant_id = r.tenant_id AND o.fiscal_year = r.original_year AND o.id = r.original_entry_id
			WHERE r.tenant_id = l.tenant_id AND r.reversal_year = l.fiscal_year AND r.reversal_entry_id = l.journal_entry_id) rr ON true
		WHERE l.legal_entity_id = $1 AND l.partner_id = $2 AND l.posting_date <= $3
			AND NOT coalesce(ro.before_original, rr.before_original, false)
		ORDER BY l.posting_date, l.fiscal_year, l.journal_entry_id, l.line_no`
