package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A posted credit cancelled by an additional tax invoice (V307b; ADR-0067
// As built V307b): the product owner's direction of 2026-12-23, to be
// confirmed by the tax adviser. A tax credit note only reduces output
// tax; cancelling one that was issued to the customer or reported raises
// it again, which a new tax invoice does, reported in the period the
// cancellation is made in. The credit note is never deleted or changed:
// it stays posted, and the tax invoice names it. One never issued nor
// reported is reversed with its audit record (V307), and so is one that
// bore no tax, which needs no tax document.

// restores tells whether cancelling request r takes its credit memo memo
// back by an additional tax invoice rather than a reversal: only under
// the company's memo rules, only a credit (a debit's cancellation reverses
// it, as V307 built), only a memo that bore tax, and only one issued (its
// e-invoice rendered, or the canceller says it was given to the customer
// otherwise) or reported (a tax return prepared, approved or filed claims
// its tax). Such a memo taxed in a jurisdiction the rules leave to a
// person is refused (manualReview); one reversed is not, a reversal
// needing no memo rule (V307).
func (e *Endpoints) restores(ctx context.Context, rules *config.MemoTax, r CreditMemoRequest, memo receivables.Invoice, issued bool) (bool, error) {
	if rules == nil || r.Kind != CreditRequest || memo.Tax == 0 {
		return false, nil
	}
	restore, err := e.issuedOrReported(ctx, memo, issued)
	if err != nil || !restore {
		return false, err
	}
	items := make([]taxedItem, len(memo.Items))
	for i, it := range memo.Items {
		items[i] = taxedItem{code: it.TaxCode, jurisdiction: it.TaxJurisdiction}
	}
	if err := e.manualReview(ctx, rules, r.LegalEntityID, r.DocumentNumber, memo.InvoiceDate, items); err != nil {
		return false, err
	}
	return true, nil
}

// issuedOrReported tells whether the credit memo was issued (the
// canceller says so, or a valid e-invoice was rendered of it) or reported
// (a tax return claims its tax).
func (e *Endpoints) issuedOrReported(ctx context.Context, memo receivables.Invoice, issued bool) (bool, error) {
	if issued {
		return true, nil
	}
	rendered, err := e.EInvoices.Rendered(ctx, memo.ID)
	if err != nil {
		return false, fmt.Errorf("sales: e-invoice of credit memo %s: %w", memo.DocumentNumber, err)
	}
	if rendered {
		return true, nil
	}
	// A posted memo names its entry (customer_invoice_posted).
	reported, err := e.TaxReports.Reported(ctx, *memo.EntryYear, *memo.EntryID)
	if err != nil {
		return false, fmt.Errorf("sales: is credit memo %s reported: %w", memo.DocumentNumber, err)
	}
	return reported, nil
}

// restore enters and posts the additional tax invoice that gives back
// the tax credit memo memo took off, and clears the two against each
// other: a customer debit memo of the memo's company, customer (its
// payer, V251 billing), sold-to party and currency naming it (reference_invoice_id), the request as its source,
// the memo's items one for one with their descriptions, accounts, codes,
// jurisdictions and centers, each with the net and the tax the memo's
// item bore, so the tax is restored at the credit's rate to the minor
// unit; dated (its tax date) and posted on the date given, else the
// company's date today, never before the memo posted, so its tax is
// reported in the period of the cancellation. Receivables posts Dr the
// customer, Cr each item's account and output tax (document type DD), and
// the ledger holds the tax to the codes' rates on its date within a minor
// unit per line, so a rate changed since the credit refuses it (422
// ledger.output_tax_mismatch). Its open item and the credit memo's then
// clear each other (receivables.ClearLinked), so the credit can no longer
// be paid out or cleared. A refusal leads with the request.
func (e *Endpoints) restore(ctx context.Context, r CreditMemoRequest, memo receivables.Invoice, le tenancy.Entity, given *time.Time) (receivables.Invoice, error) {
	date, err := e.restoreDate(ctx, le, memo, given)
	if err != nil {
		return receivables.Invoice{}, err
	}
	in := receivables.Input{LegalEntityID: memo.LegalEntityID, CustomerID: memo.CustomerID, SoldToID: memo.SoldToID, Kind: receivables.KindDebitMemo,
		ReferenceInvoiceID: &memo.ID,
		InvoiceDate:        date, PostingDate: &date, Currency: memo.Currency, Items: make([]receivables.ItemInput, len(memo.Items)),
		Source: &receivables.Source{ID: restoreSource(r.ID), Number: r.DocumentNumber}}
	for i, it := range memo.Items {
		tax := it.Tax
		in.Items[i] = receivables.ItemInput{Description: it.Description, AccountID: it.AccountID,
			Net: receivables.Amount{Value: it.Net.Plain(memo.Exponent), Currency: memo.Currency}, TaxCode: it.TaxCode, TaxJurisdiction: it.TaxJurisdiction,
			GoodsType: it.GoodsType, GTIN: it.GTIN, CostCenterID: it.CostCenterID, ProfitCenterID: it.ProfitCenterID, Tax: &tax}
	}
	lead := "Credit memo request " + r.DocumentNumber + " cannot be cancelled: "
	draft, err := e.Invoices.CreateInvoice(ctx, in)
	if err != nil {
		return receivables.Invoice{}, asPosting(fmt.Errorf("sales: enter the tax invoice restoring credit memo %s: %w", memo.DocumentNumber, err), lead, len(memo.Items))
	}
	v, err := e.Invoices.PostInvoice(ctx, draft.ID, func(int32) error { return nil }, nil)
	if err != nil {
		return receivables.Invoice{}, asPosting(fmt.Errorf("sales: post tax invoice %s restoring credit memo %s: %w", draft.DocumentNumber, memo.DocumentNumber, err),
			lead, len(memo.Items))
	}
	if err := e.Invoices.ClearLinked(ctx, v.ID); err != nil {
		return receivables.Invoice{}, problem.Led(fmt.Errorf("sales: clear tax invoice %s against credit memo %s: %w", v.DocumentNumber, memo.DocumentNumber, err), lead)
	}
	return v, nil
}

// restoreDate is the additional tax invoice's date: the one given, else
// the company's date today; one before the credit memo posted is refused
// (422 sales.cancellation_before_posting naming posting_date).
func (e *Endpoints) restoreDate(ctx context.Context, le tenancy.Entity, memo receivables.Invoice, given *time.Time) (time.Time, error) {
	date := given
	if date == nil {
		day, err := e.today(ctx, le.Code)
		if err != nil {
			return time.Time{}, err
		}
		date = &day.Date
	}
	if date.Before(*memo.PostingDate) { // a posted memo names its posting date (customer_invoice_posted)
		return time.Time{}, problem.Invalid("sales.cancellation_before_posting", "posting_date",
			"The credit is taken back on or after "+memo.PostingDate.Format(time.DateOnly)+", the date credit memo "+memo.DocumentNumber+" posted on.")
	}
	return *date, nil
}

// restoreSource is the source id the additional tax invoice of request
// id's cancellation names: derived from the request's (a name-based UUID,
// RFC 9562 §5.5), so it is the same however often it is computed and
// tells the request it came from, the request's own id being its credit
// memo's source.
func restoreSource(id uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(id, []byte("tax-invoice"))
}
