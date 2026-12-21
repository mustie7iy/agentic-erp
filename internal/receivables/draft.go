package receivables

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A draft changed or cancelled (V002; ADR-0063 As built V002), as payables
// changes and cancels a parked supplier invoice (UpdateInvoice,
// CancelInvoice). Only a draft a person entered is changed or cancelled:
// one another context entered is its context's, which posts it in the
// transaction it enters it in. The number stays the document's: a change
// keeps its date in the fiscal year it was numbered in, and a cancelled
// draft keeps its number, so the range shows why that number posted
// nothing.
//
// Locks: the draft's row FOR UPDATE (ADR-0008), as posting takes it, so a
// change, a cancellation and a posting of one draft follow one another,
// and the second meets another version (412) or another status (409).
// What a change validates is read as an entry reads it: the invoice a
// credit memo names is locked when the memo posts (creditedInvoice).

// Change is a draft's change as a merge patch gives it (RFC 7396): a nil
// field is left as it is; for an optional one, a set pointer to nil clears
// it. Items replace the draft's, numbered from 1; nil leaves them.
type Change struct {
	InvoiceDate        *time.Time
	PostingDate        **time.Time
	Currency           *string
	PaymentTermCode    **string
	ReferenceInvoiceID **uuid.UUID
	Items              []ItemInput
}

// UpdateInvoice changes a draft at the version the client read and
// validates it again as an entry is validated (its tax calculated at its
// date's rates), keeping its number, company, customer and kind; it
// publishes CustomerInvoiceChanged with its audit record.
func (e *Endpoints) UpdateInvoice(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, ch Change) (Invoice, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Invoice{}, err
	}
	v, err := heldDraft(ctx, tx, id, ifMatch, "changed")
	if err != nil {
		return Invoice{}, err
	}
	if err := keepsItems(v, ch); err != nil {
		return Invoice{}, err
	}
	in := changed(v, ch)
	if err := e.sameYear(ctx, v, in.InvoiceDate); err != nil {
		return Invoice{}, err
	}
	c, err := e.validate(ctx, tx, in)
	if err != nil {
		return Invoice{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE receivables.customer_invoice SET invoice_date = $2, posting_date = $3, currency = $4, net_amount = $5,
			tax_amount = $6, gross_amount = $7, payment_term_code = $8, reference_invoice_id = $9, version = version + 1, updated_by = $10
		WHERE id = $1`, id, in.InvoiceDate, in.PostingDate, in.Currency, c.net, c.tax, c.gross, in.PaymentTermCode, in.ReferenceInvoiceID, p.ID); err != nil {
		return Invoice{}, fmt.Errorf("receivables: change customer invoice %s: %w", id, err)
	}
	// The items are written again by number, changed in place or added.
	if err := insertItems(ctx, tx, p.TenantID, id, c.items); err != nil {
		return Invoice{}, err
	}
	updated, err := load(ctx, tx, id, false)
	if err != nil {
		return Invoice{}, err
	}
	return updated, recordChanged(ctx, "receivables.customer_invoice.update", updated, c.le.Code, c.customer.Number, map[string]any{"items": len(c.items)})
}

// CancelInvoice cancels a draft at the version the client read, once,
// with the reason given; its number stays used. It publishes
// CustomerInvoiceChanged, without the reason, with its audit record.
func (e *Endpoints) CancelInvoice(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, reason string) (Invoice, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Invoice{}, err
	}
	if err := problem.RequireText("reason", reason); err != nil {
		return Invoice{}, err
	}
	v, err := heldDraft(ctx, tx, id, ifMatch, "cancelled")
	if err != nil {
		return Invoice{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE receivables.customer_invoice SET status = $2, cancellation_reason = $3, version = version + 1, updated_by = $4
		WHERE id = $1`, id, Cancelled, reason, p.ID); err != nil {
		return Invoice{}, fmt.Errorf("receivables: cancel customer invoice %s: %w", id, err)
	}
	cancelled, err := load(ctx, tx, id, false)
	if err != nil {
		return Invoice{}, err
	}
	le, _, err := e.LegalEntities.Entity(ctx, v.LegalEntityID) // a stored invoice's legal entity exists
	if err != nil {
		return Invoice{}, fmt.Errorf("receivables: company of %s %s: %w", v.Kind, v.ID, err)
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{v.CustomerID})
	if err != nil {
		return Invoice{}, fmt.Errorf("receivables: customer of %s %s: %w", v.Kind, v.ID, err)
	}
	return cancelled, recordChanged(ctx, "receivables.customer_invoice.cancel", cancelled, le.Code, names[v.CustomerID].Number, nil)
}

// heldDraft reads the document FOR UPDATE at the version the client read
// and refuses one that is not a draft (409 receivables.invalid_status) or
// that another context entered (409 receivables.entered_from_source).
func heldDraft(ctx context.Context, tx pgx.Tx, id uuid.UUID, ifMatch func(int32) error, done string) (Invoice, error) {
	v, err := get(ctx, tx, id, true)
	if err != nil {
		return Invoice{}, err
	}
	if err := ifMatch(v.Version); err != nil {
		return Invoice{}, err
	}
	if v.Status != Draft {
		return Invoice{}, problem.Conflict("receivables.invalid_status", "Customer document "+v.DocumentNumber+" is "+v.Status+
			"; only a draft is "+done+".")
	}
	if v.SourceDocumentID != nil {
		return Invoice{}, problem.Conflict("receivables.entered_from_source", "Customer document "+v.DocumentNumber+" was entered from "+
			*v.SourceDocumentNumber+" by another context, which corrects it.")
	}
	return v, nil
}

// sameYear refuses a date in another fiscal year than the draft's: its
// number is of its date's year's range (CreateInvoice), and a number is
// never drawn again (422 receivables.invoice_date_other_year naming
// invoice_date). Such a draft is cancelled and entered anew.
func (e *Endpoints) sameYear(ctx context.Context, v Invoice, date time.Time) error {
	if date.Equal(v.InvoiceDate) {
		return nil
	}
	was, err := e.Calendar.FiscalYear(ctx, v.LegalEntityID, v.InvoiceDate)
	if err != nil {
		return fmt.Errorf("receivables: fiscal year of %s: %w", v.InvoiceDate.Format(time.DateOnly), err)
	}
	is, err := e.Calendar.FiscalYear(ctx, v.LegalEntityID, date)
	if err != nil {
		return fmt.Errorf("receivables: fiscal year of %s: %w", date.Format(time.DateOnly), err)
	}
	if is != was {
		return problem.Invalid("receivables.invoice_date_other_year", "invoice_date", fmt.Sprintf(
			"Customer document %s was numbered in fiscal year %d; a date of fiscal year %d needs a new document: cancel this draft and enter it again.",
			v.DocumentNumber, was, is))
	}
	return nil
}

// keepsItems refuses a change that would remove items from the draft:
// in this release items are changed in place and added, and removing
// them comes with the next (two releases, 06 §6.4; ADR-0063 As built
// V002): the previous version, which may still run beside this one, would
// read an item marked removed as one of the draft's.
func keepsItems(v Invoice, ch Change) error {
	if ch.Items == nil || len(ch.Items) >= len(v.Items) {
		return nil
	}
	return problem.InvalidDetail("receivables.draft_items_not_removable", fmt.Sprintf("The draft has %d items and the change gives %d; "+
		"items are not removed from a draft yet. Change them in place, or cancel the draft (POST /v1/customer-invoices/%s:cancel) "+
		"and enter it again.", len(v.Items), len(ch.Items), v.ID), "items", fmt.Sprintf("Give at least the draft's %d items.", len(v.Items)))
}

// changed is the draft's input with the change applied: its items as
// entered (their tax calculated again), unless the change replaces them.
func changed(v Invoice, ch Change) Input {
	in := Input{LegalEntityID: v.LegalEntityID, CustomerID: v.CustomerID, Kind: v.Kind, ReferenceInvoiceID: v.ReferenceInvoiceID,
		InvoiceDate: v.InvoiceDate, PostingDate: v.PostingDate, Currency: v.Currency, PaymentTermCode: v.PaymentTermCode, Items: ch.Items}
	if ch.Items == nil {
		in.Items = make([]ItemInput, len(v.Items))
		for i, it := range v.Items {
			in.Items[i] = ItemInput{Description: it.Description, AccountID: it.AccountID, Net: Amount{Value: it.Net.Plain(v.Exponent), Currency: v.Currency},
				TaxCode: it.TaxCode, TaxJurisdiction: it.TaxJurisdiction, GoodsType: it.GoodsType, GTIN: it.GTIN, CostCenterID: it.CostCenterID,
				ProfitCenterID: it.ProfitCenterID}
		}
	}
	if ch.InvoiceDate != nil {
		in.InvoiceDate = *ch.InvoiceDate
	}
	if ch.PostingDate != nil {
		in.PostingDate = *ch.PostingDate
	}
	if ch.Currency != nil {
		in.Currency = *ch.Currency
	}
	if ch.PaymentTermCode != nil {
		in.PaymentTermCode = *ch.PaymentTermCode
	}
	if ch.ReferenceInvoiceID != nil {
		in.ReferenceInvoiceID = *ch.ReferenceInvoiceID
	}
	return in
}

// recordChanged adds the audit record of a draft's change or cancellation
// and publishes CustomerInvoiceChanged in the same transaction (ADR-0007,
// ADR-0011), its status before draft; detail adds to the audit record.
func recordChanged(ctx context.Context, action string, v Invoice, company, customer string, detail map[string]any) error {
	amount := func(m money.Minor) any { return money.EventAmount(signed(v, m), v.Currency, v.Exponent) }
	payload := map[string]any{"customer_invoice_id": v.ID, "document_number": v.DocumentNumber, "legal_entity_id": v.LegalEntityID,
		"legal_entity_code": company, "customer_id": v.CustomerID, "customer_number": customer, "kind": v.Kind,
		"reference_invoice_id": v.ReferenceInvoiceID, "reference_invoice_number": v.ReferenceInvoiceNumber, "invoice_date": v.InvoiceDate.Format(time.DateOnly),
		"net_amount": amount(v.Net), "tax_amount": amount(v.Tax), "gross_amount": amount(v.Gross), "status": v.Status, "status_before": Draft,
		"version": v.Version}
	all := map[string]any{"document_number": v.DocumentNumber, "customer_id": v.CustomerID, "kind": v.Kind, "status": v.Status, "status_before": Draft,
		"gross_amount": amount(v.Gross)}
	for k, x := range detail {
		all[k] = x
	}
	if err := audit.Record(ctx, action, "receivables.customer_invoice", v.ID, all,
		outbox.Event{Context: "receivables", Name: "customer_invoice_changed", AggregateType: "receivables.customer_invoice", AggregateID: v.ID,
			Payload: payload}); err != nil {
		return fmt.Errorf("receivables: record %s of customer invoice %s: %w", action, v.ID, err)
	}
	return nil
}
