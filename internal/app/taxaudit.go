package app

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/payables"
	"github.com/mustie7iy/agentic-erp/internal/payments"
	"github.com/mustie7iy/agentic-erp/internal/platform/buildinfo"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
	"github.com/mustie7iy/agentic-erp/internal/taxfiling"
)

// auditSources gives the tax filing context what an FTA VAT Audit File
// lists (ADR-0061 §10, As built T65g) over the published APIs of payables
// and receivables (the posted documents), the ledger (their entries' tax
// items and numbers, and the leading ledger's lines) and partner (the
// suppliers and customers), each in the caller's transaction, so tax
// filing imports none of them.
type auditSources struct{ keys *fieldcrypt.Keyring }

// auditProduct is the audit file's ProductVersion (Appendix 5: the
// accounting software's name and version).
func auditProduct() string { return "agentic-erp " + buildinfo.Get().Version }

func (auditSources) Purchases(ctx context.Context, company uuid.UUID, from, to time.Time) ([]taxfiling.TaxDocument, error) {
	posted, err := payables.Invoices{}.Posted(ctx, company, from, to)
	if err != nil {
		return nil, err
	}
	// A fiscal year is named within a year of the calendar year of its
	// days, so a reversal posted from `from` on is of no earlier year
	// than from's less one.
	reversed, err := payables.Invoices{}.Reversed(ctx, company, int16(from.Year()-1), to)
	if err != nil {
		return nil, err
	}
	docs, reversals := make([]taxfiling.TaxDocument, len(posted)), make([]taxfiling.TaxDocument, len(reversed))
	for i, d := range posted {
		docs[i] = purchase(d, entryOf(d.JournalEntryYear, d.JournalEntryID), false)
	}
	for i, d := range reversed {
		reversals[i] = purchase(d, entryOf(d.ReversalEntryYear, d.ReversalEntryID), true)
	}
	return listed(ctx, docs, reversals, from, to)
}

// purchase is a supplier document as the audit file lists it, with the
// entry given (its own, or its reversal's, when reversal).
func purchase(d payables.Invoice, entry ledger.EntryRef, reversal bool) taxfiling.TaxDocument {
	lines := make([]taxfiling.TaxDocumentLine, len(d.Items))
	for k, it := range d.Items {
		lines[k] = taxfiling.TaxDocumentLine{No: it.ItemNo, Description: deref(it.Description), Net: it.Amount, Code: deref(it.TaxCode)}
	}
	credit := d.Kind == payables.KindCreditMemo || d.Kind == payables.KindSubsequentCredit
	return taxfiling.TaxDocument{ID: d.ID, Credit: credit != reversal, Number: d.SupplierReference, DocumentNumber: d.DocumentNumber,
		Date: d.InvoiceDate, PartnerID: d.SupplierID, Currency: d.Currency, Exponent: d.Exponent, Entry: entry, Lines: lines}
}

func (auditSources) Supplies(ctx context.Context, company uuid.UUID, from, to time.Time) ([]taxfiling.TaxDocument, error) {
	posted, err := receivables.PostedInvoices(ctx, company, from, to)
	if err != nil {
		return nil, err
	}
	reversed, err := receivables.ReversedInvoices(ctx, company, from, to)
	if err != nil {
		return nil, err
	}
	docs, reversals := make([]taxfiling.TaxDocument, len(posted)), make([]taxfiling.TaxDocument, len(reversed))
	for i, d := range posted {
		docs[i] = supply(d, entryOf(d.EntryYear, d.EntryID), false)
	}
	for i, d := range reversed {
		var entry ledger.EntryRef
		if d.Reversal != nil { // a reversed document has its reversal (customer_invoice_reversed)
			entry = ledger.EntryRef{FiscalYear: d.Reversal.EntryYear, EntryID: d.Reversal.EntryID}
		}
		reversals[i] = supply(d, entry, true)
	}
	return listed(ctx, docs, reversals, from, to)
}

// supply is a customer document as the audit file lists it, with the
// entry given (its own, or its reversal's, when reversal). Its partner is
// the party sold to, the payer's being only the open item (ADR-0067 As
// built V251 billing, for the tax adviser to confirm).
func supply(d receivables.Invoice, entry ledger.EntryRef, reversal bool) taxfiling.TaxDocument {
	lines := make([]taxfiling.TaxDocumentLine, len(d.Items))
	for k, it := range d.Items {
		tax := it.Tax
		lines[k] = taxfiling.TaxDocumentLine{No: it.ItemNo, Description: deref(it.Description), Net: it.Net, Tax: &tax, Code: deref(it.TaxCode)}
	}
	return taxfiling.TaxDocument{ID: d.ID, Credit: (d.Kind == receivables.KindCreditMemo) != reversal, Number: d.DocumentNumber,
		DocumentNumber: d.DocumentNumber, Date: d.InvoiceDate, PartnerID: d.SoldTo(), Currency: d.Currency, Exponent: d.Exponent,
		Entry: entry, Lines: lines}
}

// listed gives the documents and reversals their entries' tax items, and
// each reversal its entry's posting date as its date; it keeps the
// reversals dated from through to.
func listed(ctx context.Context, docs, reversals []taxfiling.TaxDocument, from, to time.Time) ([]taxfiling.TaxDocument, error) {
	all := slices.Concat(docs, reversals)
	refs := make([]ledger.EntryRef, len(all))
	for i, d := range all {
		refs[i] = d.Entry
	}
	entries, err := ledger.TaxItems{}.OfEntries(ctx, refs)
	if err != nil {
		return nil, err
	}
	out := make([]taxfiling.TaxDocument, 0, len(all))
	for i, d := range all {
		e := entries[d.Entry.EntryID] // a posted or reversed document's entry exists (its foreign key)
		d.Items = e.Items
		if i >= len(docs) {
			if d.Date = e.PostingDate; d.Date.Before(from) || d.Date.After(to) {
				continue
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// entryOf names a document's entry by its year and id; none (the zero
// ref, which names no entry) for a document without one, which posted
// and reversed documents never are.
func entryOf(year *int16, id *uuid.UUID) ledger.EntryRef {
	var out ledger.EntryRef
	if year != nil && id != nil {
		out = ledger.EntryRef{FiscalYear: *year, EntryID: *id}
	}
	return out
}

// Parties reads the partners as a UAE tax invoice names them on the day;
// an id of none is left out.
func (s auditSources) Parties(ctx context.Context, ids []uuid.UUID, day time.Time) (map[uuid.UUID]taxfiling.AuditParty, error) {
	out := make(map[uuid.UUID]taxfiling.AuditParty, len(ids))
	for _, id := range ids {
		p, ok, err := partner.InvoiceParties{Keys: s.keys}.Party(ctx, id, partner.UAETaxRegistration, day)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		party := taxfiling.AuditParty{Name: p.Name, TRN: p.TaxID}
		if p.Address != nil {
			party.CountryCode = p.Address.CountryCode
		}
		out[id] = party
	}
	return out, nil
}

// Ledger reads the leading ledger's lines with their source types.
func (auditSources) Ledger(ctx context.Context, companies []uuid.UUID, from, to time.Time, fn func(taxfiling.LedgerLine) error) error {
	return ledger.Archive{}.LeadingLines(ctx, companies, from, to, func(l ledger.AuditLine) error {
		return fn(taxfiling.LedgerLine{AuditLine: l, SourceType: sourceType(l)})
	})
}

// sourceTypes are the audit file's source types (Appendix 1, p. 15) of the
// document types the posting contexts own: a customer invoice or debit
// memo AR, its credit memo AR - Cancel, a supplier invoice AP, its credit
// AP - Cancel, a receipt or a payment Cash Book Entries.
var sourceTypes = map[string]string{
	receivables.DocumentType: taxfiling.SourceAR, receivables.DebitDocumentType: taxfiling.SourceAR,
	receivables.CreditDocumentType: taxfiling.SourceARCancel, payables.DocumentType: taxfiling.SourceAP,
	payables.CreditDocumentType: taxfiling.SourceAPCancel, receivables.PaymentDocumentType: taxfiling.SourceCashBook,
	payments.DocumentType: taxfiling.SourceCashBook,
}

// sourceType is a line's source type: by its entry's document type, a
// bank statement's posting by its payments source, any other a journal
// entry.
func sourceType(l ledger.AuditLine) string {
	if t, ok := sourceTypes[l.DocType]; ok {
		return t
	}
	if l.SourceContext == "payments" {
		return taxfiling.SourceCashBook
	}
	return taxfiling.SourceJournal
}
