package receivables

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Payment differences credited by a credit memo (V012; ADR-0063 As built
// V012; the product owner's decision of 2026-12-21): what an item is paid
// short and its reason writes off is a credit memo crediting the item's
// invoice, its tax the invoice's share, when the reason's kind is one the
// company's country reduces the output tax for (a cash discount within the
// terms and a price reduced after the invoice in the UAE, by a tax credit
// note; a price reduction in Canada, by a credit note; tolerance and bad
// debt nowhere), as its country pack says
// (companies[].tax_settings.payment_differences, unsigned). The memo is
// entered and posted in the application's transaction, as collections
// credits an accepted dispute case (T86d), and applied with the invoice:
// the invoice is paid in full by the receipt and the memo, the memo's net
// on the reason's account.
//
// Locks, in the order every caller takes them: the customers
// (holdRelieved), the memos' numbers (CreateInvoice), the credited
// invoices' rows by id, then every entry lock of the tenant
// (Postings.LockAllEntries), before the memos' and the application's
// journal numbers. A memo posted elsewhere (collections, sales) takes its
// number before its invoice's row, and an invoice's reversal its row
// before its entry's lock, so no wait closes a cycle; the entry locks
// taken first keep the ledger's rule that none follows a number range.

// creditedDifference is an item's payment difference credited by a credit
// memo: the memo, posted, and what it credited, in the receipt's currency,
// which is the invoice's.
type creditedDifference struct {
	memo   Invoice
	amount money.Minor
}

// creditSource is the payment a difference's credit memo is entered from,
// and the number of its items before the application's.
type creditSource struct {
	payment uuid.UUID
	first   int32
}

// id is the memo's source id of the application's item i: a name-based
// id (UUID version 5) of the payment and the item's number, one per
// payment item, since an invoice names its source once
// (customer_invoice_source_once) and a payment may credit several items
// and applications.
func (s creditSource) id(i int) uuid.UUID {
	return uuid.NewSHA1(s.payment, []byte(s.number(i)))
}

// number is the memo's source number of the application's item i: the
// payment's id in 32 hexadecimal digits and the item's number in the
// payment, within the 40 characters a source number holds
// (customer_invoice's source_document_number) for any payment of fewer
// than ten million items.
func (s creditSource) number(i int) string {
	return fmt.Sprintf("%x/%d", s.payment[:], s.first+int32(i)+1)
}

// creditDifferences posts a credit memo for each item whose residual
// (inputs, as read into app.Residuals) a credit reason writes off
// (rules), and adds it to the application: the memo's open item, line 1
// of its entry, applied as an item after the request's, the item's
// residual set to none and what the memos credited counted against the
// tolerance (app.Credited). Each memo is dated the application's posting
// date and names its source, the payment's item (creditSource). It
// returns the credited differences by item, nil for an item without, and
// nil when there are none.
func (e *Endpoints) creditDifferences(ctx context.Context, tx pgx.Tx, app *ledger.ReceiptApplication, inputs []*ResidualInput, rules differenceRules,
	source creditSource) ([]*creditedDifference, error) {
	var credited []int
	for i, r := range inputs {
		if r != nil && rules.reasons[r.Reason].credit {
			credited = append(credited, i)
		}
	}
	if len(credited) == 0 {
		return nil, nil
	}
	drafts := make([]Invoice, len(credited))
	invoices := make([]uuid.UUID, len(credited))
	for k, i := range credited {
		inv, err := e.creditedInvoice(ctx, tx, *app, i)
		if err != nil {
			return nil, err
		}
		invoices[k] = inv.ID
		if drafts[k], err = e.differenceMemo(ctx, *app, inv, i, rules.reasons[inputs[i].Reason].account, source); err != nil {
			return nil, err
		}
	}
	if err := lockCredited(ctx, tx, invoices); err != nil {
		return nil, err
	}
	if err := e.Postings.LockAllEntries(ctx); err != nil {
		return nil, fmt.Errorf("receivables: lock the entries before crediting %d payment differences: %w", len(credited), err)
	}
	return e.postDifferenceMemos(ctx, app, credited, drafts)
}

// postDifferenceMemos posts the entered memos and adds them to the
// application (creditDifferences).
func (e *Endpoints) postDifferenceMemos(ctx context.Context, app *ledger.ReceiptApplication, credited []int, drafts []Invoice) ([]*creditedDifference, error) {
	out := make([]*creditedDifference, len(app.Items))
	amounts := make([]money.Minor, len(credited))
	date := app.PostingDate
	for k, i := range credited {
		field := fmt.Sprintf("items[%d].residual.reason", i)
		// The draft is this transaction's: no one else can have read it, so it posts at the version it was entered at.
		memo, err := e.PostInvoice(ctx, drafts[k].ID, func(int32) error { return nil }, &date)
		if err != nil {
			return nil, asDifference(fmt.Errorf("receivables: post credit memo %s of item %d: %w", drafts[k].DocumentNumber, i+1, err), field,
				fmt.Sprintf("Item %d's credit memo %s, crediting %s %s, cannot be posted: ", i+1, drafts[k].DocumentNumber,
					drafts[k].Gross.Plain(drafts[k].Exponent), drafts[k].Currency))
		}
		amounts[k] = app.Residuals[i].Amount
		out[i] = &creditedDifference{memo: memo, amount: amounts[k]}
		app.Residuals[i] = ledger.Residual{}
		app.Items = append(app.Items, ledger.ItemRef{FiscalYear: *memo.EntryYear, EntryID: *memo.EntryID, LineNo: 1})
		app.Residuals = append(app.Residuals, ledger.Residual{})
		if len(app.CashDiscounts) != 0 {
			app.CashDiscounts = append(app.CashDiscounts, false)
		}
	}
	app.Credited = amounts
	return append(out, make([]*creditedDifference, len(credited))...), nil
}

// creditedInvoice is the posted customer invoice item i of the
// application is the open item of: line 1 of the invoice's entry, an
// invoice (not a credit or debit memo) in the receipt's currency. Any
// other item is refused, 422 receivables.no_credited_invoice naming
// items[i].residual.reason: a residual item, a memo, a document of
// another context or one in another currency has no invoice a memo could
// credit by its share. A difference not less than the invoice is refused,
// 422 receivables.invalid_residual naming items[i].residual.amount. The
// read takes no lock (lockCredited).
func (e *Endpoints) creditedInvoice(ctx context.Context, tx pgx.Tx, app ledger.ReceiptApplication, i int) (Invoice, error) {
	if len(app.CashDiscounts) != 0 && app.CashDiscounts[i] { // the ledger's refusal, which the cleared residual would no longer meet there
		return Invoice{}, problem.Invalid("ledger.invalid_discount", fmt.Sprintf("items[%d].cash_discount", i),
			fmt.Sprintf("Item %d is paid in part: an item takes its cash discount when it is paid in full.", i+1))
	}
	ref := app.Items[i]
	refused := problem.Invalid("receivables.no_credited_invoice", fmt.Sprintf("items[%d].residual.reason", i), fmt.Sprintf("Item %d is no "+
		"posted customer invoice in %s, which the reason's credit memo would credit (the company's country reduces the tax of the reason's "+
		"kind by a credit memo): leave the difference open with a residual reason, or write it off with another.", i+1, app.Currency))
	if ref.LineNo != 1 {
		return Invoice{}, refused
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM receivables.customer_invoice WHERE legal_entity_id = $1 AND journal_entry_year = $2 AND journal_entry_id = $3`,
		app.LegalEntityID, ref.FiscalYear, ref.EntryID).Scan(&id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Invoice{}, refused
	case err != nil:
		return Invoice{}, fmt.Errorf("receivables: the invoice of item %d: %w", i+1, err)
	}
	inv, err := load(ctx, tx, id, false)
	if err != nil {
		return Invoice{}, fmt.Errorf("receivables: the invoice of item %d: %w", i+1, err)
	}
	if inv.Kind != KindInvoice || inv.Status != Posted || inv.Currency != app.Currency {
		return Invoice{}, refused
	}
	if app.Residuals[i].Amount >= inv.Gross { // the ledger's check of a residual (ledger.invalid_residual), which a credited one no longer meets there
		return Invoice{}, problem.Invalid("receivables.invalid_residual", fmt.Sprintf("items[%d].residual.amount", i), fmt.Sprintf("Item %d's "+
			"difference must be less than its invoice, %s %s: a credit memo credits part of an invoice; a whole one is reversed.", i+1, inv.Gross.Plain(inv.Exponent), inv.Currency))
	}
	return inv, nil
}

// differenceMemo enters the credit memo of item i's payment difference:
// the invoice's company, customer, sold-to party and currency, dated the application's
// posting date, crediting the invoice's items by the difference with
// their descriptions and tax (CreditedItems), each item's net on the
// reason's account, the payment its source. A refusal names the item's
// reason (asDifference).
func (e *Endpoints) differenceMemo(ctx context.Context, app ledger.ReceiptApplication, inv Invoice, i int, account uuid.UUID,
	source creditSource) (Invoice, error) {
	date := app.PostingDate
	items := CreditedItems(inv, app.Residuals[i].Amount)
	for k := range items {
		items[k].AccountID = account
	}
	draft, err := e.CreateInvoice(ctx, Input{LegalEntityID: app.LegalEntityID, CustomerID: inv.CustomerID, SoldToID: inv.SoldToID, Kind: KindCreditMemo, ReferenceInvoiceID: &inv.ID,
		InvoiceDate: date, PostingDate: &date, Currency: inv.Currency, Items: items,
		Source: &Source{ID: source.id(i), Number: source.number(i)}})
	if err != nil {
		return Invoice{}, asDifference(fmt.Errorf("receivables: enter the credit memo of item %d: %w", i+1, err), fmt.Sprintf("items[%d].residual.reason", i),
			fmt.Sprintf("Item %d's credit memo, crediting %s %s of customer invoice %s, cannot be entered: ", i+1,
				app.Residuals[i].Amount.Plain(inv.Exponent), inv.Currency, inv.DocumentNumber))
	}
	return draft, nil
}

// lockCredited locks the credited invoices' rows, in id order, before the
// entries' locks (creditDifferences).
func lockCredited(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	if _, err := tx.Exec(ctx, `SELECT FROM receivables.customer_invoice WHERE id = ANY($1) ORDER BY id FOR UPDATE`, ids); err != nil {
		return fmt.Errorf("receivables: lock %d credited invoices: %w", len(ids), err)
	}
	return nil
}

// asDifference is a refusal of a credit memo's entry or posting, which
// names the memo's own fields, as a refusal of the item's reason: its
// detail led by lead, its fields field but posting_date, which is the
// request's too.
func asDifference(err error, field, lead string) error {
	var p *problem.Problem
	if !errors.As(err, &p) {
		return err
	}
	refused := *p
	refused.Detail = lead + p.Detail
	refused.Errors = slices.Clone(p.Errors)
	for k := range refused.Errors {
		if refused.Errors[k].Field != "posting_date" {
			refused.Errors[k].Field = field
		}
	}
	return &refused
}
