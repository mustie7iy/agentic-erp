package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Customer open items as the contexts that work on receivables read them
// (ADR-0063 §1, T75b): the aging (T75e), dunning and the collection
// worklist (T76a, T76c) and the credit exposure (T77a) read one reader of
// the ledger rather than receivables' documents, so a customer item posted
// by a manual or migrated entry counts as an invoice's does.

// ReceivableItem is an open item on a customer reconciliation account of
// the leading ledger: what the customer owes is positive (a debit), a
// credit (a credit memo, a payment on the account) negative.
type ReceivableItem struct {
	ItemRef
	AccountID    uuid.UUID
	PartnerID    uuid.UUID // the customer
	DocumentDate time.Time
	PostingDate  time.Time
	// Amount is in Currency, the entry's transaction currency, whose
	// minor-unit digits are Exponent; AmountLC in LocalCurrency, the
	// company's, with LocalExponent digits, as the item was booked.
	Currency      string
	Exponent      int
	Amount        money.Minor
	LocalCurrency string
	LocalExponent int
	AmountLC      money.Minor
	// Terms are the payment terms the item was posted with (T75b), or nil
	// for an item posted without (a manual or migrated entry): such an
	// item is due on its document date (NetDueDate).
	Terms *ItemTerms
	// SpecialGL is the item's special G/L indicator, or nil for an
	// ordinary item.
	SpecialGL *string
	// Number and Reference are its journal entry's document number and
	// reference; SourceContext and SourceDocumentID the context that
	// posted the entry and its document there (receivables and the
	// customer invoice, for one).
	Number           string
	Reference        *string
	SourceContext    string
	SourceDocumentID *uuid.UUID
	// ProfitCenterID and SegmentID are the customer line's own
	// assignment as posted (ADR-0050 §5), nil for none: a customer
	// invoice's line carries none, a manual entry's what it names (the
	// AR aging by profit center or segment, T75m).
	ProfitCenterID *uuid.UUID
	SegmentID      *uuid.UUID
}

// NetDueDate is when the customer item is due: by the payment terms it
// was posted with, or, posted without any (a manual or migrated entry), on
// its document date (product owner 2026-11-12; ADR-0063 §10, ADR-0065
// §4). This is the one place that rule is kept: the AR aging, a dunning
// run, the collection worklist and whatever else reads a customer item's
// due date ask here and never look at Terms for it, so they agree. The
// rule is the customer items' alone: a supplier item without terms is due
// by its supplier's current terms (PayableItem.DueDate), and the open
// items' list ages items as posted (aging.go).
func (r ReceivableItem) NetDueDate() time.Time {
	if r.Terms == nil {
		return r.DocumentDate
	}
	return r.Terms.NetDueDate()
}

// DaysOverdue is how many days past its net due date (NetDueDate) the
// item is on the date, 0 when it is not yet due: due on the date counts
// as not due, so an item without terms is overdue from the day after its
// document date. Only on's calendar date counts, whatever its time and
// zone: a company's date (config.CompanyDay) or a key date a request
// names.
func (r ReceivableItem) DaysOverdue(on time.Time) int {
	return DaysPast(on, r.NetDueDate())
}

// DaysPast is how many days the date on is past date, 0 when it is not:
// only on's calendar date counts, as DaysOverdue counts it, and date is a
// date read at midnight UTC (a due date, a document date). The AR aging
// by document date (T75l) counts an item's days from its document date
// with it.
func DaysPast(on, date time.Time) int {
	day := time.Date(on.Year(), on.Month(), on.Day(), 0, 0, 0, 0, time.UTC) // dates are read at midnight UTC
	return max(int(day.Sub(date).Hours()/24), 0)
}

// Receivable returns the legal entity's open customer items, of the
// customers named or, without any, of every customer: ordered by customer
// and item, in every currency, with the terms each was posted with.
// Cleared lines and lines of a reversed entry or of a reversal are left
// out, as Payable leaves them out; special G/L items and items an owner
// holds are kept, since the customer owes them all the same. The legal
// entity is not checked against the caller's companies: the caller's
// context does that.
func (OpenItems) Receivable(ctx context.Context, legalEntity uuid.UUID, customers []uuid.UUID) ([]ReceivableItem, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, receivableSelect+` WHERE l.legal_entity_id = $1 AND (coalesce(cardinality($2::uuid[]), 0) = 0 OR l.partner_id = ANY($2))
			AND `+receivableOpen+`
		ORDER BY l.partner_id, l.fiscal_year, l.journal_entry_id, l.line_no`, legalEntity, customers)
	items, err := pgx.CollectRows(rows, scanReceivable)
	if err != nil {
		return nil, fmt.Errorf("ledger: open customer items of %s: %w", legalEntity, err)
	}
	return items, nil
}

// ReceivableItem returns the legal entity's open customer item at the
// journal line, as Receivable returns it, by its key; ok is false when the
// line is no open customer item of the legal entity in the leading ledger.
func (OpenItems) ReceivableItem(ctx context.Context, legalEntity uuid.UUID, ref ItemRef) (it ReceivableItem, ok bool, err error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return ReceivableItem{}, false, err
	}
	rows, _ := tx.Query(ctx, receivableSelect+` WHERE l.legal_entity_id = $1 AND l.fiscal_year = $2 AND l.journal_entry_id = $3 AND l.line_no = $4
			AND `+receivableOpen, legalEntity, ref.FiscalYear, ref.EntryID, ref.LineNo)
	items, err := pgx.CollectRows(rows, scanReceivable)
	if err != nil {
		return ReceivableItem{}, false, fmt.Errorf("ledger: open customer item %d/%s/%d of %s: %w", ref.FiscalYear, ref.EntryID, ref.LineNo, legalEntity, err)
	}
	if len(items) == 0 {
		return ReceivableItem{}, false, nil
	}
	return items[0], true, nil
}

// receivableSelect reads customer items of the leading ledger with their
// entries' and currencies' columns (scanReceivable); receivableOpen keeps
// the open ones: neither cleared nor of a reversed entry or a reversal.
// A currency's exponent is looked up by its code per row (the entry's
// currencies reference ref.currency, so each finds one): as joins, the
// planner, which expects few items, read the item rows once per currency
// of the table, spilled to disk, a quarter of a read of 20,000 items
// (cashperf). receivableColumns and receivableFrom are its two halves, for
// a read that adds columns after them (receivable_statement.go).
const (
	receivableSelect  = `SELECT ` + receivableColumns + receivableFrom
	receivableColumns = `l.fiscal_year, l.journal_entry_id, l.line_no, l.account_id, l.partner_id, e.document_date, l.posting_date,
			e.currency_tc, (SELECT exponent FROM ref.currency WHERE code = e.currency_tc), l.amount_tc, e.currency_lc,
			(SELECT exponent FROM ref.currency WHERE code = e.currency_lc), l.amount_lc, l.special_gl, e.document_number, e.reference,
			e.source_context, e.source_document_id, l.profit_center_id, l.segment_id, ` + termsColumns
	receivableFrom = `
		FROM ledger.journal_line l
		LEFT JOIN ledger.open_item_terms t ON t.tenant_id = l.tenant_id AND t.fiscal_year = l.fiscal_year AND t.journal_entry_id = l.journal_entry_id
			AND t.line_no = l.line_no
		JOIN ledger.ledger g ON g.tenant_id = l.tenant_id AND g.id = l.ledger_id AND g.is_leading
		JOIN ledger.gl_account a ON a.tenant_id = l.tenant_id AND a.id = l.account_id AND a.reconciliation_kind = 'customer'
		JOIN ledger.journal_entry e ON e.tenant_id = l.tenant_id AND e.fiscal_year = l.fiscal_year AND e.id = l.journal_entry_id`
	receivableOpen = `NOT EXISTS (SELECT FROM ledger.clearing_item c WHERE c.tenant_id = l.tenant_id AND c.fiscal_year = l.fiscal_year
				AND c.journal_entry_id = l.journal_entry_id AND c.line_no = l.line_no)
			AND NOT ` + reversedLine
)

func scanReceivable(r pgx.CollectableRow) (ReceivableItem, error) {
	var it ReceivableItem
	err := it.scan(r, "scan receivable item")
	return it, err
}

// scan reads receivableColumns into the item and, after them, the row's
// further columns into rest.
func (it *ReceivableItem) scan(r pgx.Row, what string, rest ...any) error {
	var err error
	it.Terms, err = scanWithTerms(r, what, []any{&it.FiscalYear, &it.EntryID, &it.LineNo, &it.AccountID, &it.PartnerID, &it.DocumentDate,
		&it.PostingDate, &it.Currency, &it.Exponent, &it.Amount, &it.LocalCurrency, &it.LocalExponent, &it.AmountLC, &it.SpecialGL, &it.Number, &it.Reference,
		&it.SourceContext, &it.SourceDocumentID, &it.ProfitCenterID, &it.SegmentID}, rest...)
	return err
}
