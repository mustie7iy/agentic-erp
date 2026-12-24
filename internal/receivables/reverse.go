package receivables

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Reversal is what reversing an invoice, credit memo or debit memo
// takes: the reason, required, and the reversal's posting date, nil for
// the document's own.
type Reversal struct {
	Reason      string
	PostingDate *time.Time
}

// ReverseInvoice reverses a posted customer invoice, credit memo or debit
// memo once (ADR-0063 As built T75k, V001; SAP's FB08, from memory): the
// ledger posts the reversal of its entry (ledger.Postings.Reverse), the
// original's lines with the signs turned, its tax items taken back on the
// original's tax date, and clears the document's open item against the
// reversal's. The reversal posts on the date asked, else on the
// document's own posting date, which must be in an open period (the
// ledger's 409 ledger.period_not_open, the period's problem) and not
// before the document posted. The document becomes reversed, so a credit
// memo no longer counts against its invoice's limit (creditedInvoice
// counts posted memos alone).
//
// The document's row is read FOR UPDATE (ADR-0008) and only a posted one
// is reversed, at the version the client read: a second reversal waits
// for the first and then meets another version (412), or, sent at the
// new version, a reversed document (409 receivables.invalid_status). A
// document another context entered from its own (sales') is corrected by
// that context. An invoice is reversed only while nothing stands on it
// (invoiceReversible): no posted credit memo names it, no down payment
// clearing in force takes from it, and no e-invoice was issued for it.
// Whether the item is cleared is read here only to refuse with this
// context's problem; the ledger's reversal checks it again under the
// entry's lock, which an application of the item takes too, so a
// clearing committed meanwhile refuses the reversal there
// (ledger.entry_cleared) and nothing changes.
//
// Locks: the document's row, then the entry's lock the ledger takes. A
// credit memo's posting and a down payment's clearing lock the invoice
// they name FOR UPDATE and refuse it once reversed, so neither commits
// against an invoice this reversal has read as free of them; rendering an
// e-invoice holds the document FOR SHARE before it writes the e-invoice
// (receivables.HoldInvoice), so it waits for the reversal and then finds
// the document reversed.
func (e *Endpoints) ReverseInvoice(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, in Reversal) (Invoice, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Invoice{}, err
	}
	v, err := get(ctx, tx, id, true)
	if err != nil {
		return Invoice{}, err
	}
	if err := ifMatch(v.Version); err != nil {
		return Invoice{}, err
	}
	date, err := reversible(v, in, false)
	if err != nil {
		return Invoice{}, err
	}
	if v.Kind == KindInvoice {
		if err := e.invoiceReversible(ctx, tx, v); err != nil {
			return Invoice{}, err
		}
	}
	if err := e.notCleared(ctx, v); err != nil {
		return Invoice{}, err
	}
	return e.reverse(ctx, tx, p, v, in, date)
}

// ReverseSourced reverses a posted memo another context entered from its
// document, for that context: collections, cancelling the dunning run
// whose notice the debit memo charged (T76i), and sales, cancelling the
// credit memo request the credit memo posted (V307). It is ReverseInvoice
// without the version check, which the caller makes on its own document,
// and without the refusal of a memo entered from a source: source must be
// the memo's source document, or it is an error, not a refusal (the
// caller holds the pair it recorded). The memo's row is read FOR UPDATE,
// and what ReverseInvoice refuses is refused alike: a memo that is not
// posted, one whose item is cleared or reserved (a refund requested of a
// credit memo, V015), a date before it posted or in a period not open.
func (e *Endpoints) ReverseSourced(ctx context.Context, id, source uuid.UUID, in Reversal) (Invoice, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Invoice{}, err
	}
	v, err := get(ctx, tx, id, true)
	if err != nil {
		return Invoice{}, err
	}
	if v.Kind == KindInvoice || v.SourceDocumentID == nil || *v.SourceDocumentID != source { // an invoice is corrected where it was entered
		return Invoice{}, fmt.Errorf("receivables: customer %s %s was not entered from document %s", v.Kind, v.DocumentNumber, source)
	}
	date, err := reversible(v, in, true)
	if err != nil {
		return Invoice{}, err
	}
	if err := e.notCleared(ctx, v); err != nil {
		return Invoice{}, err
	}
	return e.reverse(ctx, tx, p, v, in, date)
}

// reverse reverses the document, read under its row lock and found
// reversible on date: the ledger's reversal is posted and the document
// marked reversed, with its audit record and event.
func (e *Endpoints) reverse(ctx context.Context, tx pgx.Tx, p reqctx.Principal, v Invoice, in Reversal, date time.Time) (Invoice, error) {
	text := "Reversal of " + strings.ToLower(documentTypes[v.Kind].text) + v.DocumentNumber
	rev, err := e.Postings.Reverse(ctx, *v.EntryID, &date, &text)
	if err != nil {
		return Invoice{}, fmt.Errorf("receivables: reverse %s %s: %w", v.Kind, v.DocumentNumber, err)
	}
	if err := markReversed(ctx, tx, p, v, rev, in.Reason); err != nil {
		return Invoice{}, err
	}
	reversed, err := load(ctx, tx, v.ID, false)
	if err != nil {
		return Invoice{}, err
	}
	return reversed, e.recordReversed(ctx, reversed, rev)
}

// reversible refuses what is not reversed and returns the reversal's
// posting date: only a posted document a person entered, or, sourced,
// its context reversing one it entered (409 receivables.invalid_status,
// receivables.entered_from_source), with a reason that is not white
// space alone, on a date not before the document posted (422
// receivables.reversal_before_posting).
func reversible(v Invoice, in Reversal, sourced bool) (time.Time, error) {
	switch {
	case v.Status != Posted:
		return time.Time{}, problem.Conflict("receivables.invalid_status", "Customer document "+v.DocumentNumber+" is "+v.Status+
			"; only a posted invoice, credit memo or debit memo is reversed.")
	case v.SourceDocumentID != nil && !sourced:
		return time.Time{}, problem.Conflict("receivables.entered_from_source", "Customer "+strings.ReplaceAll(v.Kind, "_", " ")+" "+v.DocumentNumber+
			" was entered from "+sourceOf(v))
	}
	if err := problem.RequireText("reason", in.Reason); err != nil {
		return time.Time{}, err
	}
	date := *v.PostingDate // a posted document names its posting date (customer_invoice_posted)
	if in.PostingDate != nil {
		date = *in.PostingDate
	}
	if date.Before(*v.PostingDate) {
		return time.Time{}, problem.Invalid("receivables.reversal_before_posting", "posting_date",
			"The reversal posts on or after "+v.PostingDate.Format(time.DateOnly)+", the date "+v.DocumentNumber+" posted on.")
	}
	return date, nil
}

// notCleared refuses a document whose open item is cleared (409
// receivables.document_cleared). It is read after what stands on an
// invoice (invoiceReversible), so a memo cleared against the invoice is
// named as the correction to reverse first.
func (e *Endpoints) notCleared(ctx context.Context, v Invoice) error {
	cleared, err := e.Postings.IsCleared(ctx, *v.EntryYear, *v.EntryID) // a posted document names its entry (customer_invoice_posted)
	if err != nil {
		return fmt.Errorf("receivables: is %s %s cleared: %w", v.Kind, v.DocumentNumber, err)
	}
	if cleared {
		return problem.Conflict("receivables.document_cleared", "The open item of "+v.DocumentNumber+
			" is cleared (paid, in part too, netted when a payment was applied, written off, or cleared against another item); undo that clearing first.")
	}
	return nil
}

// invoiceReversible refuses an invoice a document still stands on (V001),
// as payables refuses a supplier invoice's reversal (ADR-0063 As built
// V001): posted credit memos naming it (409
// receivables.invoice_has_corrections, each by number and id: reverse
// them first),
// down payments cleared against it in force (409
// receivables.down_payments_cleared: reverse the clearings first), and an
// e-invoice issued for it (409 receivables.invoice_not_reversible: a
// credit memo corrects it, whose tax credit note the customer receives).
// The invoice's row lock, held by the caller, keeps the memos and
// clearings read here (creditedInvoice and clearedInvoice lock it too).
func (e *Endpoints) invoiceReversible(ctx context.Context, tx pgx.Tx, v Invoice) error {
	rows, _ := tx.Query(ctx, `SELECT document_number || ' ' || id FROM receivables.customer_invoice
		WHERE reference_invoice_id = $1 AND kind = 'credit_memo' AND status = 'posted' ORDER BY document_number`, v.ID)
	memos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("receivables: read the credit memos naming invoice %s: %w", v.DocumentNumber, err)
	}
	if len(memos) > 0 {
		return problem.Conflict("receivables.invoice_has_corrections", "Posted credit memos name customer invoice "+v.DocumentNumber+
			" ("+strings.Join(memos, ", ")+"); reverse them first (POST /v1/customer-invoices/{id}:reverse).")
	}
	// A down payment cleared in parts is named once, with its id, which
	// its clearing's reversal takes.
	rows, _ = tx.Query(ctx, `SELECT DISTINCT d.document_number || ' ' || d.id FROM receivables.down_payment_clearing c
		JOIN receivables.down_payment d ON d.tenant_id = c.tenant_id AND d.id = c.down_payment_id
		WHERE c.invoice_id = $1 AND c.status = 'active' ORDER BY 1`, v.ID)
	downPayments, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("receivables: read the down payments cleared against invoice %s: %w", v.DocumentNumber, err)
	}
	if len(downPayments) > 0 {
		return problem.Conflict("receivables.down_payments_cleared", "Down payments are cleared against customer invoice "+v.DocumentNumber+
			" ("+strings.Join(downPayments, ", ")+"); reverse their clearings first (POST /v1/customer-down-payments/{id}:reverseClearing).")
	}
	issued, err := e.EInvoices.Final(ctx, v.ID)
	if err != nil {
		return fmt.Errorf("receivables: e-invoice of invoice %s: %w", v.DocumentNumber, err)
	}
	if issued {
		return problem.Conflict("receivables.invoice_not_reversible", "Customer invoice "+v.DocumentNumber+
			" is not reversed: its e-invoice was issued (GET /v1/outgoing-e-invoices?customer_invoice_id="+v.ID.String()+
			"). Enter a credit memo naming it (POST /v1/customer-invoices with kind credit_memo).")
	}
	return nil
}

// sourceOf names the kind of document a document entered from another
// context's came from, and how it is corrected there: a debit memo whose
// source number is its source's id is a dunning notice's, whose charge
// and interest a confirmed dunning run posted (T76h) and whose
// cancellation reverses it (T76i); any other is sales', a credit memo's
// or, from a debit memo request (V302), a debit memo's, whose number is a
// number range's, never an id.
func sourceOf(v Invoice) string {
	number := *v.SourceDocumentNumber // named with its id (customer_invoice_source)
	if v.Kind == KindDebitMemo && number == v.SourceDocumentID.String() {
		return "dunning notice " + number + "; it is reversed by cancelling the dunning run that posted it " +
			"(POST /v1/dunning-runs/{id}:cancel), not here."
	}
	if v.Kind == KindInvoice {
		return "sales document " + number + " (" + v.SourceDocumentID.String() + "); it is corrected there, not reversed here."
	}
	return "sales document " + number + " (" + v.SourceDocumentID.String() + "); a credit or debit memo request's is reversed by cancelling " +
		"the request (POST /v1/credit-memo-requests/{id}:cancel), a billing document's cancellation's is not reversed; neither is reversed here."
}

// markReversed moves the document from posted to reversed with its
// reversal. ReverseInvoice holds the row's lock and read it as posted;
// the database refuses any other change of a posted document, and a
// reversal of an invoice another context entered from its document
// (customer_invoice_posted_once, customer_invoice_reversed); a memo so
// entered is reversed for that context only (ReverseSourced), which the
// database no longer tells apart since V307 (migration 000668).
func markReversed(ctx context.Context, tx pgx.Tx, p reqctx.Principal, v Invoice, rev ledger.Entry, reason string) error {
	if _, err := tx.Exec(ctx, `UPDATE receivables.customer_invoice SET status = 'reversed', reversal_date = $2, reversal_entry_year = $3,
			reversal_entry_id = $4, reversal_reason = $5, version = version + 1, updated_by = $6
		WHERE id = $1`, v.ID, rev.PostingDate, rev.FiscalYear, rev.ID, reason, p.ID); err != nil {
		return fmt.Errorf("receivables: mark %s %s reversed: %w", v.Kind, v.ID, err)
	}
	return nil
}

// recordReversed adds the audit record of the reversal and publishes
// CustomerInvoiceReversed in the same transaction (ADR-0007, ADR-0011).
// Neither carries the reason, which is free text a person wrote (ADR-0079):
// the document keeps it. The event names the customer by id and number,
// never by name (product owner, 2026-11-05), and carries the totals in
// the kind's direction (signed), as CustomerInvoicePosted did.
func (e *Endpoints) recordReversed(ctx context.Context, v Invoice, rev ledger.Entry) error {
	const action = "receivables.customer_invoice.reverse"
	le, _, err := e.LegalEntities.Entity(ctx, v.LegalEntityID) // a stored invoice's legal entity exists
	if err != nil {
		return fmt.Errorf("receivables: company of %s %s: %w", v.Kind, v.ID, err)
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{v.CustomerID})
	if err != nil {
		return fmt.Errorf("receivables: customer of %s %s: %w", v.Kind, v.ID, err)
	}
	numbers, err := e.Entries.Numbers(ctx, []uuid.UUID{*v.EntryID})
	if err != nil {
		return fmt.Errorf("receivables: journal entry of %s %s: %w", v.Kind, v.ID, err)
	}
	amount := func(m money.Minor) any { return money.EventAmount(signed(v, m), v.Currency, v.Exponent) }
	reversal := map[string]any{"reversal_entry_id": rev.ID, "reversal_entry_year": rev.FiscalYear, "reversal_entry_number": rev.DocumentNumber,
		"reversal_posting_date": rev.PostingDate.Format(time.DateOnly)}
	payload := map[string]any{"customer_invoice_id": v.ID, "document_number": v.DocumentNumber, "legal_entity_id": v.LegalEntityID,
		"legal_entity_code": le.Code, "customer_id": v.CustomerID, "customer_number": names[v.CustomerID].Number, "kind": v.Kind,
		"reference_invoice_id": v.ReferenceInvoiceID, "reference_invoice_number": v.ReferenceInvoiceNumber,
		"net_amount": amount(v.Net), "tax_amount": amount(v.Tax), "gross_amount": amount(v.Gross),
		"journal_entry_id": *v.EntryID, "journal_entry_year": *v.EntryYear, "journal_entry_number": numbers[*v.EntryID],
		"status": v.Status, "status_before": Posted, "version": v.Version}
	detail := map[string]any{"document_number": v.DocumentNumber, "customer_id": v.CustomerID, "kind": v.Kind, "status": v.Status,
		"status_before": Posted, "gross_amount": amount(v.Gross), "journal_entry_id": *v.EntryID}
	for k, x := range reversal {
		payload[k], detail[k] = x, x
	}
	if err := audit.Record(ctx, action, "receivables.customer_invoice", v.ID, detail,
		outbox.Event{Context: "receivables", Name: "customer_invoice_reversed", AggregateType: "receivables.customer_invoice", AggregateID: v.ID,
			Payload: payload}); err != nil {
		return fmt.Errorf("receivables: record %s of customer invoice %s: %w", action, v.ID, err)
	}
	return nil
}

// ClearLinked clears a posted debit memo entered from another context's
// document against the credit memo it names (V307b: sales' additional
// tax invoice giving back a cancelled tax credit note's tax, whose gross
// is the credit memo's): the two documents' open items, each its entry's
// customer line, on the debit memo's posting date, as a person's clearing
// does (ledger.Postings.ClearItems, held by Clearings). It locks no
// document row itself; its caller holds the credit memo's (sales'
// cancellation, LockedInvoice) and the debit memo's (PostInvoice) before
// the clearing guard takes the customer's hold and the relieved invoices'
// rows, the reverse of baddebt's hold-then-invoice order. That is safe
// because nothing takes a credit or debit memo's row under the hold: the
// hold locks only relieved invoices, of kind invoice. The ledger locks the
// items and refuses one no longer open or reserved (a refund requested, a
// payment run). Anything but such a pair is a caller's error.
func (e *Endpoints) ClearLinked(ctx context.Context, id uuid.UUID) error {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	d, err := load(ctx, tx, id, false)
	if err != nil {
		return err
	}
	if d.Kind != KindDebitMemo || d.Status != Posted || d.SourceDocumentID == nil || d.ReferenceInvoiceID == nil {
		return fmt.Errorf("receivables: customer %s %s is not a posted debit memo naming the credit memo it gives tax back to", d.Kind, d.DocumentNumber)
	}
	c, err := load(ctx, tx, *d.ReferenceInvoiceID, false)
	if err != nil {
		return fmt.Errorf("receivables: credit memo %s: %w", *d.ReferenceInvoiceID, err)
	}
	if c.Kind != KindCreditMemo || c.Status != Posted {
		return fmt.Errorf("receivables: %s names customer %s %s, which is not a posted credit memo", d.DocumentNumber, c.Kind, c.DocumentNumber)
	}
	// Posted documents name their entries; line 1 is the customer's open item (posting).
	items := []ledger.ItemRef{{FiscalYear: *c.EntryYear, EntryID: *c.EntryID, LineNo: 1}, {FiscalYear: *d.EntryYear, EntryID: *d.EntryID, LineNo: 1}}
	if _, err := e.Postings.ClearItems(ctx, d.LegalEntityID, *d.PostingDate, items); err != nil {
		return fmt.Errorf("receivables: clear %s against %s: %w", d.DocumentNumber, c.DocumentNumber, err)
	}
	return nil
}
