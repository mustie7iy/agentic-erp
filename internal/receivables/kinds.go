package receivables

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Kinds of customer invoice (ADR-0063 §2, §7), as payables' kinds are for
// supplier documents: the kind gives the direction of amounts that are
// never negative. A debit memo charges the customer more and posts as an
// invoice does (T75j).
const (
	KindInvoice    = "invoice"
	KindCreditMemo = "credit_memo" // T75d
	KindDebitMemo  = "debit_memo"  // T75j
)

// CreditDocumentType is the journal document type a customer credit memo
// posts as (SAP's DG, customer credit memo); its entries draw their
// numbers from the journal_dg number range.
const CreditDocumentType = "DG"

// DebitDocumentType is the journal document type a customer debit memo
// posts as, its own beside the invoice's DR so the ledger tells the two
// apart (ADR-0063 As built, T75j); its entries draw their numbers from the
// journal_dd number range.
const DebitDocumentType = "DD"

// documentTypes are the journal document type and header text each kind
// posts with.
var documentTypes = map[string]struct{ journal, text string }{
	KindInvoice:    {DocumentType, "Customer invoice "},
	KindCreditMemo: {CreditDocumentType, "Customer credit memo "},
	KindDebitMemo:  {DebitDocumentType, "Customer debit memo "},
}

// signed is an amount of a document with its kind's direction, as what
// the customer owes: negative for a credit memo. Events carry amounts so,
// as payables' do, and the posting's lines follow it.
func signed(v Invoice, amount money.Minor) money.Minor {
	if v.Kind == KindCreditMemo {
		return -amount
	}
	return amount
}

// documentKind checks the kind entered ("": an invoice) and the invoice a
// credit memo names: a known kind (422 receivables.unknown_kind); a
// reference only on a credit memo, never on an invoice or a debit memo (422 receivables.reference_not_allowed),
// to a posted invoice of the same company and customer in the memo's
// currency (422 receivables.invalid_reference_invoice), each naming the
// request's field. A debit memo another context enters from its document
// may name the posted invoice or credit memo it adds tax to (ADR-0063 As
// built V307b: sales' additional tax invoice, linked to the original);
// the API's request cannot, having no source. An invoice of a company the caller may not act in is
// refused as one that does not exist: the memo's company is the caller's
// (parties), so such an invoice is never the same company's.
func documentKind(ctx context.Context, tx pgx.Tx, in Input) (string, error) {
	kind := in.Kind
	if kind == "" {
		kind = KindInvoice
	}
	if _, ok := documentTypes[kind]; !ok {
		return "", problem.Invalid("receivables.unknown_kind", "kind", "The kind is invoice, credit_memo or debit_memo.")
	}
	if in.ReferenceInvoiceID == nil {
		return kind, nil
	}
	linked := kind == KindDebitMemo && in.Source != nil // ADR-0063 As built V307b
	if kind != KindCreditMemo && !linked {
		return "", problem.Invalid("receivables.reference_not_allowed", "reference_invoice_id",
			"An invoice or a debit memo credits none; a credit memo names the invoice it credits.")
	}
	ref, err := load(ctx, tx, *in.ReferenceInvoiceID, false)
	var p *problem.Problem
	switch {
	case errors.As(err, &p) && p.Status == 404:
	case err != nil:
		return "", err
	case (ref.Kind == KindInvoice || linked && ref.Kind == KindCreditMemo) && ref.Status == Posted && ref.CustomerID == in.CustomerID &&
		ref.LegalEntityID == in.LegalEntityID && ref.Currency == in.Currency:
		return kind, nil
	}
	return "", problem.Invalid("receivables.invalid_reference_invoice", "reference_invoice_id",
		"The reference is a posted invoice of this customer and company in the credit memo's currency.")
}

// creditedInvoice locks the invoice a credit memo names and refuses the
// memo when, with the posted credit memos naming the same invoice, it
// would credit more than that invoice's gross amount (ADR-0063 §7, plan
// default 5: the product owner's rule for supplier credit memos of
// 2026-11-10, mirrored; 422 receivables.credit_exceeds_invoice with the
// figures, the refusal payables gives: problem.CreditExceedsInvoice). It
// returns the invoice, nil for a memo naming none, which has no limit,
// and for an invoice.
//
// Customer down payments cleared against the invoice count as credited
// too (V005, invoiceTaken): a clearing takes back the down payment's tax
// as a memo does the invoice's.
//
// The invoice's row is read FOR UPDATE (ADR-0008), so another credit memo
// naming it waits for this posting to commit and then counts this one:
// the sum read here holds until then. The memo's own row is locked before
// its invoice's and nothing locks them the other way round, so the two
// never wait for each other in a cycle. Only posted memos count: a draft
// is checked when it posts; whether the invoice is paid plays no part,
// since the limit is its gross amount. The invoice was posted when the
// memo was entered but may have been reversed since (V001): a reversed
// invoice is credited no more (422 receivables.invalid_reference_invoice
// naming reference_invoice_id), and its reversal, which locks it too,
// refuses while a posted memo names it, so the two never both commit.
// The amounts are in one currency (documentKind) and none is negative, so
// the comparison subtracts and cannot overflow.
func creditedInvoice(ctx context.Context, tx pgx.Tx, v Invoice) (*Invoice, error) {
	if v.Kind != KindCreditMemo || v.ReferenceInvoiceID == nil { // a linked debit memo credits nothing (V307b)
		return nil, nil
	}
	ref, err := load(ctx, tx, *v.ReferenceInvoiceID, true)
	if err != nil {
		return nil, fmt.Errorf("receivables: lock invoice %s that %s credits: %w", *v.ReferenceInvoiceID, v.DocumentNumber, err)
	}
	if ref.Status != Posted {
		return nil, problem.Invalid("receivables.invalid_reference_invoice", "reference_invoice_id",
			"Customer invoice "+ref.DocumentNumber+", which the credit memo names, is "+ref.Status+"; a reversed invoice is credited no more.")
	}
	var credited money.Minor
	if err := tx.QueryRow(ctx, invoiceTaken, ref.ID).Scan(&credited); err != nil {
		return nil, fmt.Errorf("receivables: read the credits posted against invoice %s: %w", ref.ID, err)
	}
	if v.Gross <= ref.Gross-credited {
		return &ref, nil
	}
	return nil, problem.CreditExceedsInvoice("receivables.credit_exceeds_invoice", ref.ID, ref.DocumentNumber, v.DocumentNumber,
		problem.CreditFigures{Gross: ref.Gross, Credited: credited, Attempted: v.Gross, Currency: v.Currency, Exponent: v.Exponent})
}
