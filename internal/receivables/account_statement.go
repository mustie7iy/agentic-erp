package receivables

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The customer account statement (T75p, ADR-0063 As built): one
// customer's items in one company over a period, computed on read from
// the ledger's customer items, as the AR aging is, and stored nowhere:
// the customer's lines posted by the period's end, each with the day it
// was closed (ledger.OpenItems.ReceivableHistory), read once. Per document
// currency, the opening balance is the lines open on the day before the
// period and the closing balance those open on its last day
// (ledger.ReceivableLine.OpenOn, the rule of the aging as at a key date);
// between them are the period's lines: the customer lines posted in it
// and, per currency, what a clearing in the period settled against items
// in another currency. The ledger's rules make the opening balance and
// the lines add up to the closing balance in every currency
// (receivable_statement.go); the tests hold it on every case.

// Statement line kinds: a customer line posted in the period, or what a
// clearing settled of a currency's items against another currency's.
const (
	lineItem     = "item"
	lineClearing = "clearing"
)

// StatementQuery asks for a customer's account statement: the company,
// the customer, the period's first and last posting dates and the page:
// its size (PageSizeSet false for the default) and token.
type StatementQuery struct {
	LegalEntity uuid.UUID
	Customer    uuid.UUID
	From, To    time.Time
	PageSize    int32
	PageSizeSet bool
	PageToken   *string
}

// AccountStatement is a customer's account statement in a company over a
// period: the balances per document currency, by code, one page of the
// period's lines and the token of the next page ("" for none), with the
// company's currency's exponent, every LC amount's.
type AccountStatement struct {
	Company       tenancy.Entity
	Customer      uuid.UUID
	Named         partner.Named
	From, To      time.Time
	LocalExponent int
	Balances      []StatementBalance
	Page          []StatementRow
	Next          string
}

// statementSum is an amount in a document currency and in the company's.
type statementSum struct{ amount, lc money.Minor }

// add adds the amounts; a sum out of range is 422
// receivables.amount_too_large.
func (s *statementSum) add(amount, lc money.Minor) error {
	a, err := money.Sum(s.amount, amount)
	if err == nil {
		s.lc, err = money.Sum(s.lc, lc)
	}
	if err != nil { // money.Sum's only error is the range
		return problem.Unprocessable("receivables.amount_too_large", "The customer's amounts add up out of range.")
	}
	s.amount = a
	return nil
}

// StatementBalance is the customer's balances in one document currency:
// opening plus debits plus credits is closing, in it and in the
// company's; Lines counts the period's lines in it.
type StatementBalance struct {
	Currency                          string
	Exponent                          int
	Opening, Debits, Credits, Closing statementSum
	Lines                             int64
}

// StatementRow is a line of the statement: a customer line posted in the
// period (lineItem), or what a clearing in the period settled of the
// customer's items in the currency against another currency's, negated
// (lineClearing: dated and named by its clearing entry, without a line
// number, document date or clearing of its own).
type StatementRow struct {
	Kind         string
	Date         time.Time
	DocumentDate *time.Time
	DocumentType string
	EntryYear    int16
	EntryID      uuid.UUID
	Number       string
	LineNo       int32
	Reference    *string
	SpecialGL    *string
	Currency     string
	Exponent     int
	Amount       money.Minor
	AmountLC     money.Minor
	Open         bool
	NetDueDate   *time.Time
	Clearing     *ledger.ItemClearing
}

// statementCursor is where a page of the statement ends: its last row's
// key, which orders the rows (rowOrder).
type statementCursor struct {
	Date     time.Time `json:"date"`
	Year     int16     `json:"year"`
	Entry    uuid.UUID `json:"entry"`
	Line     int32     `json:"line"`
	Currency string    `json:"currency"`
}

func (r StatementRow) key() statementCursor {
	return statementCursor{Date: r.Date, Year: r.EntryYear, Entry: r.EntryID, Line: r.LineNo, Currency: r.Currency}
}

// rowOrder orders rows by date, journal entry and line, a clearing's
// rows (line 0) before its entry's lines, and by currency: a key no two
// rows share, since a clearing's rows are one per entry and currency.
func rowOrder(a, b statementCursor) int {
	return cmp.Or(a.Date.Compare(b.Date), cmp.Compare(a.Year, b.Year), bytes.Compare(a.Entry[:], b.Entry[:]), cmp.Compare(a.Line, b.Line),
		cmp.Compare(a.Currency, b.Currency))
}

// statementRequest is a request for a statement that passed validation.
type statementRequest struct {
	le       tenancy.Entity
	customer uuid.UUID
	from, to time.Time
	size     int
	scope    string
	after    *statementCursor
}

// statementRequest checks the request: a company the caller may act in,
// a period whose dates are in the years 1900 to 2999 and whose end is not
// before its start (422 request.validation_failed naming the field), a
// page size and a page token of this statement.
func (e *Endpoints) statementRequest(ctx context.Context, q StatementQuery) (statementRequest, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return statementRequest{}, fmt.Errorf("receivables: company access for the account statement: %w", err)
	}
	r := statementRequest{customer: q.Customer, from: q.From, to: q.To}
	if r.le, err = tenancy.Accessible(ctx, e.LegalEntities, access, q.LegalEntity, "legal_entity_id"); err != nil {
		return statementRequest{}, fmt.Errorf("receivables: legal entity of the account statement: %w", err)
	}
	if err := statementPeriod(q.From, q.To); err != nil {
		return statementRequest{}, err
	}
	if r.size, err = pagination.Size(q.PageSize, q.PageSizeSet); err != nil {
		return statementRequest{}, fmt.Errorf("receivables: page of the account statement: %w", err)
	}
	r.scope = fmt.Sprintf("getCustomerAccountStatement|%s|%s|%s|%s", r.le.ID, r.customer, r.from.Format(time.DateOnly), r.to.Format(time.DateOnly))
	if q.PageToken != nil {
		var c statementCursor
		if err := e.Pages.Decode(r.scope, *q.PageToken, &c); err != nil {
			return statementRequest{}, fmt.Errorf("receivables: page of the account statement: %w", err)
		}
		r.after = &c
	}
	return r, nil
}

// statementPeriod refuses a period date outside the years 1900 to 2999,
// the contract's fiscal years (as the aging's key date), and an end
// before the start, naming the field.
func statementPeriod(from, to time.Time) error {
	for _, d := range []struct {
		field string
		date  time.Time
	}{{"from", from}, {"to", to}} {
		if y := d.date.Year(); y < minKeyYear || y > maxKeyYear {
			return problem.Invalid("request.validation_failed", d.field, fmt.Sprintf("The date is in the years %d to %d.", minKeyYear, maxKeyYear))
		}
	}
	if to.Before(from) {
		return problem.Invalid("request.validation_failed", "to", "The period ends on or after its first day, from.")
	}
	return nil
}

// Statement reads a customer's account statement in a company over a
// period: its balances per currency and a page of its lines.
func (e *Endpoints) Statement(ctx context.Context, q StatementQuery) (AccountStatement, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return AccountStatement{}, err
	}
	r, err := e.statementRequest(ctx, q)
	if err != nil {
		return AccountStatement{}, err
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{r.customer})
	if err != nil {
		return AccountStatement{}, fmt.Errorf("receivables: customer %s of the account statement: %w", r.customer, err)
	}
	named, ok := names[r.customer]
	if !ok {
		return AccountStatement{}, problem.ReferenceNotFound("customer_id", "business partner", "no business partner with this id")
	}
	out := AccountStatement{Company: r.le, Customer: r.customer, Named: named, From: r.from, To: r.to}
	if out.LocalExponent, err = currency.Exponent(ctx, tx, r.le.LocalCurrency, nil); err != nil { // a company's currency is a known one
		return AccountStatement{}, fmt.Errorf("receivables: currency of company %s: %w", r.le.Code, err)
	}
	rows, balances, err := e.statementLines(ctx, r)
	if err != nil {
		return AccountStatement{}, err
	}
	out.Balances = balances
	out.Page, out.Next = e.statementPage(rows, r)
	return out, nil
}

// statementLines reads the customer's lines and returns the statement's
// rows in order and its balances by currency code.
func (e *Endpoints) statementLines(ctx context.Context, r statementRequest) ([]StatementRow, []StatementBalance, error) {
	lines, err := e.OpenItems.ReceivableHistory(ctx, r.le.ID, r.customer, r.to)
	if err != nil {
		return nil, nil, fmt.Errorf("receivables: lines of customer %s in company %s: %w", r.customer, r.le.Code, err)
	}
	across, err := settledAcross(lines, r.from, r.to)
	if err != nil {
		return nil, nil, err
	}
	rows := append(itemRows(lines, r.from, r.to), across...)
	slices.SortFunc(rows, func(a, b StatementRow) int { return rowOrder(a.key(), b.key()) })
	balances, err := statementBalances(lines, r.from.AddDate(0, 0, -1), r.to, rows)
	return rows, balances, err
}

// itemRows are the customer lines posted from from to to as statement
// rows: each open on to with its net due date (ledger.ReceivableItem's
// NetDueDate, as the aging takes it), each with the clearing that closed
// it by then.
func itemRows(lines []ledger.ReceivableLine, from, to time.Time) []StatementRow {
	var rows []StatementRow
	for _, l := range lines {
		if l.PostingDate.Before(from) {
			continue
		}
		row := StatementRow{Kind: lineItem, Date: l.PostingDate, DocumentDate: &l.DocumentDate, DocumentType: l.DocumentType, EntryYear: l.FiscalYear,
			EntryID: l.EntryID, Number: l.Number, LineNo: l.LineNo, Reference: l.Reference, SpecialGL: l.SpecialGL, Currency: l.Currency,
			Exponent: l.Exponent, Amount: l.Amount, AmountLC: l.AmountLC, Open: l.OpenOn(to)}
		if row.Open {
			due := l.NetDueDate()
			row.NetDueDate = &due
		}
		if k := l.Clearing; k != nil && !k.Date.After(to) {
			row.Clearing = k
		}
		rows = append(rows, row)
	}
	return rows
}

// settledAcross is, per clearing entry and currency, what the clearings
// in the period closed of the customer's items in that currency, negated,
// where it is not nothing: a clearing within one currency nets to nothing
// in it (the ledger's rule), one across currencies (T75n) does not, and
// its row takes the closed items out of that currency's balance. The
// rows come in the order of their clearings' first lines, sorted after.
func settledAcross(lines []ledger.ReceivableLine, from, to time.Time) ([]StatementRow, error) {
	var rows []StatementRow
	sums := map[statementCursor]*statementSum{}
	for _, it := range lines {
		k := it.Clearing
		if k == nil || k.Date.Before(from) || k.Date.After(to) {
			continue
		}
		key := statementCursor{Date: k.Date, Year: k.EntryYear, Entry: k.EntryID, Currency: it.Currency}
		s, ok := sums[key]
		if !ok {
			s = &statementSum{}
			sums[key] = s
			rows = append(rows, StatementRow{Kind: lineClearing, Date: k.Date, DocumentType: k.DocumentType, EntryYear: k.EntryYear, EntryID: k.EntryID,
				Number: k.Number, Currency: it.Currency, Exponent: it.Exponent})
		}
		if err := s.add(it.Amount, it.AmountLC); err != nil {
			return nil, err
		}
	}
	out := rows[:0]
	for _, row := range rows {
		s := sums[row.key()]
		if s.amount != 0 || s.lc != 0 {
			row.Amount, row.AmountLC = -s.amount, -s.lc // a sum is never int64's lowest value (money.Sum), so it negates
			out = append(out, row)
		}
	}
	return out, nil
}

// statementBalances sums per document currency the lines open on the day
// before the period (opening) and on its last day (closing), and the
// period's rows, a row a debit when its amount is positive (or nothing,
// with a positive LC amount), else a credit; by currency code.
func statementBalances(lines []ledger.ReceivableLine, before, last time.Time, rows []StatementRow) ([]StatementBalance, error) {
	set := balanceSet{}
	for _, l := range lines {
		if err := set.open(l, before, last); err != nil {
			return nil, err
		}
	}
	for _, row := range rows {
		b := set.of(row.Currency, row.Exponent)
		side := &b.Credits
		if row.Amount > 0 || row.Amount == 0 && row.AmountLC >= 0 {
			side = &b.Debits
		}
		if err := side.add(row.Amount, row.AmountLC); err != nil {
			return nil, err
		}
		b.Lines++
	}
	out := make([]StatementBalance, 0, len(set))
	for _, b := range set {
		out = append(out, *b)
	}
	slices.SortFunc(out, func(a, b StatementBalance) int { return cmp.Compare(a.Currency, b.Currency) })
	return out, nil
}

// balanceSet is a statement's balances by currency code, each made when
// its currency is first met.
type balanceSet map[string]*StatementBalance

func (set balanceSet) of(code string, exp int) *StatementBalance {
	b, ok := set[code]
	if !ok {
		b = &StatementBalance{Currency: code, Exponent: exp}
		set[code] = b
	}
	return b
}

// open adds the line to its currency's opening balance when it is open
// on the day before the period, and to its closing balance when it is
// open on the period's last day.
func (set balanceSet) open(l ledger.ReceivableLine, before, last time.Time) error {
	if l.OpenOn(before) {
		if err := set.of(l.Currency, l.Exponent).Opening.add(l.Amount, l.AmountLC); err != nil {
			return err
		}
	}
	if l.OpenOn(last) {
		return set.of(l.Currency, l.Exponent).Closing.add(l.Amount, l.AmountLC)
	}
	return nil
}

// statementPage is the page of rows after the request's cursor and the
// token of the next page when rows are left ("" otherwise).
func (e *Endpoints) statementPage(rows []StatementRow, r statementRequest) ([]StatementRow, string) {
	if r.after != nil {
		i, _ := slices.BinarySearchFunc(rows, *r.after, func(row StatementRow, after statementCursor) int {
			if c := rowOrder(row.key(), after); c != 0 {
				return c
			}
			return -1 // the cursor's row closed the page before
		})
		rows = rows[i:]
	}
	if len(rows) <= r.size {
		return rows, ""
	}
	token, _ := e.Pages.Encode(r.scope, rows[r.size-1].key()) // a cursor of a date, numbers, a uuid and a code always encodes
	return rows[:r.size], token
}
