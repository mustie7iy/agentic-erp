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

// What the tax filing context's FTA VAT Audit File reads from the ledger
// (ADR-0061 §10 and As built T65g): the leading ledger's lines of a
// period, for its general ledger table, and the tax items of the journal
// entries of the tax documents it lists. Both read in the caller's
// transaction, change nothing and apply no company access: the caller has
// checked it for every company it asks for, as Archive's callers do.

// AuditLine is a line of the leading ledger as the audit file's general
// ledger table shows it: its entry's company, fiscal year, posting date,
// document number and type (which with the company and year name the
// entry), source context, reference and header text, the line's account
// by number and name, its text, its business partner (nil for none) and
// its signed amount in the company's currency (a debit positive).
type AuditLine struct {
	LegalEntityID              uuid.UUID
	FiscalYear                 int16
	PostingDate                time.Time
	DocumentNumber, DocType    string
	SourceContext              string
	Reference, HeaderText      *string
	AccountNumber, AccountName string
	LineText                   *string
	PartnerID                  *uuid.UUID
	AmountLocal                money.Minor
}

// LeadingLines calls fn with each line of the leading ledger's journal
// entries of the companies posted from one date to another, both
// included, by posting date, account number, entry (company, fiscal year,
// document type and number, its unique key in the leading ledger) and
// line: the order the audit file's general ledger table is sorted in
// (TransactionDate, AccountID, TransactionID), then a unique key. One
// statement reads them, so they are the period's lines at one moment. An
// error from fn stops the read and is returned.
func (Archive) LeadingLines(ctx context.Context, legalEntities []uuid.UUID, from, to time.Time, fn func(AuditLine) error) error {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	rows, _ := tx.Query(ctx, `SELECT e.legal_entity_id, e.fiscal_year, e.posting_date, e.document_number, e.document_type, e.source_context, e.reference, e.header_text,
			a.number, a.name, jl.line_text, jl.partner_id, jl.amount_lc
		FROM ledger.journal_entry e
		JOIN ledger.ledger g ON g.tenant_id = e.tenant_id AND g.id = e.ledger_id AND g.is_leading
		JOIN ledger.journal_line jl ON jl.tenant_id = e.tenant_id AND jl.fiscal_year = e.fiscal_year AND jl.journal_entry_id = e.id
		JOIN ledger.gl_account a ON a.tenant_id = jl.tenant_id AND a.id = jl.account_id
		WHERE e.legal_entity_id = ANY($1) AND e.posting_date BETWEEN $2 AND $3
		ORDER BY e.posting_date, a.number, e.legal_entity_id, e.fiscal_year, e.document_type, e.document_number, jl.line_no`, legalEntities, from, to)
	var l AuditLine
	_, err = pgx.ForEachRow(rows, []any{&l.LegalEntityID, &l.FiscalYear, &l.PostingDate, &l.DocumentNumber, &l.DocType, &l.SourceContext, &l.Reference, &l.HeaderText,
		&l.AccountNumber, &l.AccountName, &l.LineText, &l.PartnerID, &l.AmountLocal}, func() error { return fn(l) })
	if err != nil {
		return fmt.Errorf("ledger: leading ledger lines from %s to %s: %w", from.Format(time.DateOnly), to.Format(time.DateOnly), err)
	}
	return nil
}

// EntryTaxes are a journal entry's posting date and its tax items in item
// order.
type EntryTaxes struct {
	PostingDate time.Time
	Items       []TaxItem
}

// OfEntries returns, by entry, the posting date and tax items of the
// journal entries, each named with its fiscal year (the journal's
// partition); an entry without tax items has none. Entries that do not
// exist are left out.
func (TaxItems) OfEntries(ctx context.Context, entries []EntryRef) (map[uuid.UUID]EntryTaxes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	years, ids := make([]int16, len(entries)), make([]uuid.UUID, len(entries))
	for i, e := range entries {
		years[i], ids[i] = e.FiscalYear, e.EntryID
	}
	rows, _ := tx.Query(ctx, `SELECT id, posting_date FROM ledger.journal_entry
		WHERE (fiscal_year, id) IN (SELECT * FROM unnest($1::smallint[], $2::uuid[]))`, years, ids)
	out := map[uuid.UUID]EntryTaxes{}
	var id uuid.UUID
	var day time.Time
	if _, err := pgx.ForEachRow(rows, []any{&id, &day}, func() error {
		out[id] = EntryTaxes{PostingDate: day}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("ledger: posting dates of %d entries: %w", len(entries), err)
	}
	rows, _ = tx.Query(ctx, taxItemSelect+` WHERE (i.fiscal_year, i.journal_entry_id) IN (SELECT * FROM unnest($1::smallint[], $2::uuid[]))
		ORDER BY i.journal_entry_id, i.item_no`, years, ids)
	items, err := pgx.CollectRows(rows, scanTaxItem)
	if err != nil {
		return nil, fmt.Errorf("ledger: tax items of %d entries: %w", len(entries), err)
	}
	for _, t := range items {
		e := out[t.EntryID] // an item's entry exists (tax_item's foreign key)
		e.Items = append(e.Items, t)
		out[t.EntryID] = e
	}
	return out, nil
}
