package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// keepAllTerms keeps what a posting gives its open items as terms: one
// set for all of them (Posting.Terms, keepTerms), or each line's own
// (PostingLine.Terms), as keepPaymentMethods keeps the payment methods.
func keepAllTerms(ctx context.Context, tx pgx.Tx, entry Entry, in Posting) error {
	var lines []lineTerms
	for i, l := range in.Lines {
		if l.Terms != nil {
			lines = append(lines, lineTerms{no: int32(i + 1), terms: *l.Terms})
		}
	}
	if len(lines) == 0 {
		return keepTerms(ctx, tx, entry, in.Terms)
	}
	if in.Terms != nil {
		return fmt.Errorf("ledger: terms of a line of entry %s, which gives terms to all its items", entry.ID)
	}
	return keepLineTerms(ctx, tx, entry, lines)
}

// lineTerms are the terms of the line numbered no.
type lineTerms struct {
	no    int32
	terms ItemTerms
}

// keepLineTerms keeps the terms single lines give their customer open
// items, by line number: a posting's lines are numbered from 1 in the
// order given (V007). Each must be an ordinary line of a customer
// reconciliation account; terms on any other line are refused, rather
// than dropped. A migrated item carries the date SAP's terms make it due
// on alone, no cash discount (ADR-0063 As built V007), so discount tiers
// are refused too, and a key that is none (an item's terms show it).
func keepLineTerms(ctx context.Context, tx pgx.Tx, entry Entry, lines []lineTerms) error {
	nos, codes, baselines, days := make([]int32, len(lines)), make([]string, len(lines)), make([]time.Time, len(lines)), make([]int32, len(lines))
	for i, l := range lines {
		if len(l.terms.Discounts) > 0 {
			return fmt.Errorf("ledger: terms of line %d of entry %s with a cash discount, which a line's terms do not hold", l.no, entry.ID)
		}
		if !config.ValidPaymentTermKey(l.terms.PaymentTermCode) {
			return fmt.Errorf("ledger: terms of line %d of entry %s with key %q, which is no payment terms key", l.no, entry.ID, l.terms.PaymentTermCode)
		}
		nos[i], codes[i], baselines[i], days[i] = l.no, l.terms.PaymentTermCode, l.terms.BaselineDate, int32(l.terms.NetDays)
	}
	tag, err := tx.Exec(ctx, `INSERT INTO ledger.open_item_terms (tenant_id, fiscal_year, journal_entry_id, line_no, payment_term_code, baseline_date, net_days)
		SELECT l.tenant_id, l.fiscal_year, l.journal_entry_id, l.line_no, t.code, t.baseline, t.days
		FROM unnest($3::int[], $4::text[], $5::date[], $6::int[]) AS t(line_no, code, baseline, days)
		JOIN ledger.journal_line l ON l.fiscal_year = $1 AND l.journal_entry_id = $2 AND l.line_no = t.line_no AND l.special_gl IS NULL
		JOIN ledger.gl_account a ON a.tenant_id = l.tenant_id AND a.id = l.account_id AND a.reconciliation_kind = 'customer'`,
		entry.FiscalYear, entry.ID, nos, codes, baselines, days)
	if err != nil {
		return fmt.Errorf("ledger: keep the terms of the lines of entry %s: %w", entry.ID, err)
	}
	if tag.RowsAffected() != int64(len(lines)) {
		return fmt.Errorf("ledger: terms of a line of entry %s that is no customer open item", entry.ID)
	}
	return nil
}
