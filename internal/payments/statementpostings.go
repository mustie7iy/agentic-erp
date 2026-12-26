package payments

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// StatementPostings names the bank statement lines behind the journal
// entries their postings posted, for a context that reads those entries
// in the ledger: accounts receivable shows a receipt waiting on a house
// bank's incoming payments clearing account with the statement and line
// that brought it (ADR-0063 §6, T75c), where a person finds who paid.
type StatementPostings struct{}

// PostedLine is the statement line an entry was posted for: the
// statement's id and reference and the line's number.
type PostedLine struct {
	StatementID  uuid.UUID
	StatementRef string
	LineNo       int32
}

// Lines returns, for each of the entries (fiscal year and id; LineNo is
// unused) a matched statement line posted, that line, keyed by the
// entry's id; an entry no statement line posted
// is left out. Company access is the caller's to check: it read the
// entries within the companies it may act in.
func (StatementPostings) Lines(ctx context.Context, entries []ledger.ItemRef) (map[uuid.UUID]PostedLine, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	years, ids := make([]int16, len(entries)), make([]uuid.UUID, len(entries))
	for i, e := range entries {
		years[i], ids[i] = e.FiscalYear, e.EntryID
	}
	// An entry is one match's, found by year and id (the index
	// statement_match_journal_entry).
	rows, _ := tx.Query(ctx, `SELECT m.journal_entry_id, s.id, s.statement_ref, m.line_no FROM unnest($1::smallint[], $2::uuid[]) AS x(y, je)
		JOIN payments.statement_match m ON m.journal_entry_year = x.y AND m.journal_entry_id = x.je
		JOIN payments.bank_statement s ON s.tenant_id = m.tenant_id AND s.id = m.statement_id`, years, ids)
	out := map[uuid.UUID]PostedLine{}
	var entry uuid.UUID
	var line PostedLine
	if _, err := pgx.ForEachRow(rows, []any{&entry, &line.StatementID, &line.StatementRef, &line.LineNo}, func() error {
		out[entry] = line
		return nil
	}); err != nil {
		return nil, fmt.Errorf("payments: statement lines of %d journal entries: %w", len(entries), err)
	}
	return out, nil
}

// PostedRemittance is what a statement line says of the payment it
// posted: the line's own text and its transactions' remittance texts,
// and the other side's names and accounts (the IBAN, else the account
// number) as the bank gave them.
type PostedRemittance struct {
	Texts    []string
	Names    []string
	Accounts []string
}

// Remittances returns, for each of the entries (fiscal year and id;
// LineNo is unused) a matched statement line posted, what that line says
// of the payment, keyed by the entry's id; an entry no statement line
// posted is left out. Company access is the caller's to check, as for
// Lines.
func (StatementPostings) Remittances(ctx context.Context, entries []ledger.ItemRef) (map[uuid.UUID]PostedRemittance, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	years, ids := make([]int16, len(entries)), make([]uuid.UUID, len(entries))
	for i, e := range entries {
		years[i], ids[i] = e.FiscalYear, e.EntryID
	}
	rows, _ := tx.Query(ctx, `SELECT m.journal_entry_id, l.text, l.details FROM unnest($1::smallint[], $2::uuid[]) AS x(y, je)
		JOIN payments.statement_match m ON m.journal_entry_year = x.y AND m.journal_entry_id = x.je
		JOIN payments.bank_statement_line l ON l.tenant_id = m.tenant_id AND l.statement_id = m.statement_id AND l.line_no = m.line_no`, years, ids)
	out := map[uuid.UUID]PostedRemittance{}
	var entry uuid.UUID
	var text string
	var details []LineDetail
	if _, err := pgx.ForEachRow(rows, []any{&entry, &text, &details}, func() error {
		r := PostedRemittance{Texts: []string{text}}
		for _, d := range details {
			r.Texts, r.Names, r.Accounts = appendFilled(r.Texts, d.Remittance), appendFilled(r.Names, d.CounterpartyName), appendFilled(r.Accounts, d.counterpartyAccount())
		}
		out[entry] = r
		return nil
	}); err != nil {
		return nil, fmt.Errorf("payments: remittances of %d journal entries: %w", len(entries), err)
	}
	return out, nil
}

// appendFilled appends a value that is not blank and not yet there.
func appendFilled(values []string, v string) []string {
	if strings.TrimSpace(v) == "" || slices.Contains(values, v) {
		return values
	}
	return append(values, v)
}
