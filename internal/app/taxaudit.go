package app

import (
	"context"
	"fmt"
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
	docs, err := payables.Invoices{}.Posted(ctx, company, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]taxfiling.TaxDocument, len(docs))
	for i, d := range docs {
		lines := make([]taxfiling.TaxDocumentLine, len(d.Items))
		for k, it := range d.Items {
			lines[k] = taxfiling.TaxDocumentLine{No: it.ItemNo, Description: deref(it.Description), Net: it.Amount, Code: deref(it.TaxCode)}
		}
		out[i] = taxfiling.TaxDocument{ID: d.ID, Credit: d.Kind == payables.KindCreditMemo || d.Kind == payables.KindSubsequentCredit,
			Number: d.SupplierReference, DocumentNumber: d.DocumentNumber, Date: d.InvoiceDate, PartnerID: d.SupplierID, Currency: d.Currency, Exponent: d.Exponent, Lines: lines}
		if d.JournalEntryID != nil { // a posted invoice has its entry (supplier_invoice's check)
			out[i].EntryID = *d.JournalEntryID
		}
	}
	return out, withEntries(ctx, out)
}

func (auditSources) Supplies(ctx context.Context, company uuid.UUID, from, to time.Time) ([]taxfiling.TaxDocument, error) {
	docs, err := receivables.PostedInvoices(ctx, company, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]taxfiling.TaxDocument, len(docs))
	for i, d := range docs {
		lines := make([]taxfiling.TaxDocumentLine, len(d.Items))
		for k, it := range d.Items {
			tax := it.Tax
			lines[k] = taxfiling.TaxDocumentLine{No: it.ItemNo, Description: deref(it.Description), Net: it.Net, Tax: &tax, Code: deref(it.TaxCode)}
		}
		out[i] = taxfiling.TaxDocument{ID: d.ID, Credit: d.Kind == receivables.KindCreditMemo, Number: d.DocumentNumber, DocumentNumber: d.DocumentNumber,
			Date:      d.InvoiceDate,
			PartnerID: d.CustomerID, Currency: d.Currency, Exponent: d.Exponent, Lines: lines}
		if d.EntryID != nil { // a posted invoice has its entry
			out[i].EntryID = *d.EntryID
		}
	}
	return out, withEntries(ctx, out)
}

// withEntries gives the documents their entries' tax items.
func withEntries(ctx context.Context, docs []taxfiling.TaxDocument) error {
	ids := make([]uuid.UUID, len(docs))
	for i, d := range docs {
		ids[i] = d.EntryID
	}
	items, err := ledger.TaxItems{}.OfEntries(ctx, ids)
	if err != nil {
		return err
	}
	for i, d := range docs {
		docs[i].Items = items[d.EntryID]
	}
	return nil
}

// Parties reads the partners as a UAE tax invoice names them on the day.
func (s auditSources) Parties(ctx context.Context, ids []uuid.UUID, day time.Time) (map[uuid.UUID]taxfiling.AuditParty, error) {
	out := make(map[uuid.UUID]taxfiling.AuditParty, len(ids))
	for _, id := range ids {
		p, ok, err := partner.InvoiceParties{Keys: s.keys}.Party(ctx, id, uaeTaxScheme, day)
		if err != nil {
			return nil, err
		}
		if !ok { // a posted document's partner is never deleted
			return nil, fmt.Errorf("app: no business partner %s", id)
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
