package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A down payment received from a customer (ADR-0037 As built V005; SAP
// F-29, from memory): the receipt a bank statement posted to a house
// bank's incoming payments clearing account is applied as an advance,
// not to items. One entry offsets the receipt, which it clears, and
// credits the customer's special G/L item A on the legal entity's
// customer_down_payment account net of tax, and the output tax the
// receipt includes, on its code and subdivision: the net is the code's
// base, as a supplier down payment's is (PayDownPayment). Every line is
// at the receipt's booked rate, as a receipt application's are, so the
// entry has no exchange difference.

// CustomerDownPayment is a receipt applied as a customer's down payment.
type CustomerDownPayment struct {
	LegalEntityID uuid.UUID
	CustomerID    uuid.UUID
	// ReceiptAccountID is the incoming payments clearing account the
	// receipt waits on, and Receipt the entry that posted it (LineNo
	// unused): its one line there, a credit, in Currency.
	ReceiptAccountID uuid.UUID
	Receipt          ItemRef
	Currency         string
	DocumentType     string
	PostingDate      time.Time
	// TaxCode is an output tax code of one component, or nil for no tax;
	// TaxJurisdiction the subdivision its component levies, where it
	// levies the line's; Tax the output tax the receipt includes.
	TaxCode          *string
	TaxJurisdiction  *string
	Tax              money.Minor
	Reference        *string
	HeaderText       *string
	SourceContext    string
	SourceDocumentID uuid.UUID
}

// ReceiveDownPayment posts the entry that applies the receipt as the
// customer's down payment and clears the receipt with it: Dr the receipt's
// account, Cr the customer down payment account (special G/L A) with the
// customer, net of tax, Cr output tax. The receipt must be open and in
// the down payment's currency; the special item is line 2 of the entry.
// The receipt is read under its entry's lock, taken before any number
// range (loadItems), so a receipt applied meanwhile is refused (409
// ledger.item_already_cleared).
func (p Postings) ReceiveDownPayment(ctx context.Context, in CustomerDownPayment) (Entry, error) {
	tx, actor, err := reqctx.Request(ctx)
	if err != nil {
		return Entry{}, err
	}
	e := p.endpoints()
	le, err := e.legalEntity(ctx, in.LegalEntityID, "legal_entity_id")
	if err != nil {
		return Entry{}, err
	}
	ref, err := receiptLine(ctx, tx, le.ID, ReceiptApplication{ReceiptAccountID: in.ReceiptAccountID, Receipt: in.Receipt})
	if err != nil {
		return Entry{}, err
	}
	items, err := loadItems(ctx, tx, []ItemRef{ref})
	if err != nil {
		return Entry{}, err
	}
	receipt := items[0]
	if err := checkReceipt(receipt); err != nil {
		return Entry{}, err
	}
	if receipt.currency != in.Currency {
		return Entry{}, problem.Unprocessable("ledger.mixed_items", "The receipt is in "+receipt.currency+", the down payment in "+in.Currency+".")
	}
	lines, err := customerDownPaymentLines(ctx, in, receipt)
	if err != nil {
		return Entry{}, err
	}
	if err := notBeforeItems(items, in.PostingDate, "posting_date"); err != nil {
		return Entry{}, err
	}
	if err := e.checkAccounts(ctx, tx, le.ID, lines, true); err != nil {
		return Entry{}, err
	}
	ledgers, err := itemLedgers(ctx, tx, items)
	if err != nil {
		return Entry{}, err
	}
	entry, err := e.post(ctx, tx, actor, draft{entity: le, ledgers: ledgers, documentType: in.DocumentType, documentDate: in.PostingDate,
		postingDate: in.PostingDate, currencyTC: in.Currency, currencyLC: receipt.currencyLC, currencyGC: receipt.currencyGC, rateTCLC: receipt.rateTCLC,
		rateLCGC: receipt.rateLCGC, reference: in.Reference, headerText: in.HeaderText, sourceContext: in.SourceContext,
		sourceDocumentID: &in.SourceDocumentID, lines: lines})
	if err != nil {
		return Entry{}, err
	}
	id, err := clearWithEntry(ctx, tx, actor, le.ID, in.PostingDate, entry, items, leadingLines(1))
	if err != nil {
		return Entry{}, err
	}
	return entry, errors.Join(
		audit.Add(ctx, audit.Entry{Action: "ledger.journal_entry.post", ObjectType: "ledger.journal_entry", ObjectID: entry.ID, Outcome: "succeeded",
			Detail: map[string]any{"document_number": entry.DocumentNumber, "fiscal_year": entry.FiscalYear, "lines": len(lines),
				"source_context": entry.SourceContext}}),
		audit.Add(ctx, audit.Entry{Action: "ledger.clearing.create", ObjectType: "ledger.clearing", ObjectID: id, Outcome: "succeeded",
			Detail: map[string]any{"items": 1, "clearing_entry_id": entry.ID, "document_number": entry.DocumentNumber}}))
}

// customerDownPaymentLines are the receipt's offset, the special G/L item
// net of tax and the output tax, the last two at the receipt's rate with
// the item taking what rounding leaves, so the entry balances in every
// currency.
func customerDownPaymentLines(ctx context.Context, in CustomerDownPayment, receipt item) ([]Line, error) {
	account, ok, err := Accounts{}.Determination(ctx, in.LegalEntityID, "customer_down_payment")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, problem.Unprocessable("ledger.no_customer_down_payment_account",
			"The legal entity has no customer_down_payment account in its account determination.")
	}
	amount := -receipt.tc // a receipt is a credit (checkReceipt)
	if in.Tax < 0 || in.Tax >= amount || (in.TaxCode == nil && (in.Tax != 0 || in.TaxJurisdiction != nil)) {
		return nil, problem.Unprocessable("ledger.invalid_down_payment",
			"A down payment's tax is 0 or more and less than the amount received, and without a tax code it has neither tax nor jurisdiction.")
	}
	special := SpecialDownPayment
	lines := []Line{{AccountID: receipt.account, TC: -receipt.tc, LC: -receipt.lc, GC: -receipt.gc, Text: in.HeaderText, TradingPartnerID: receipt.tradingPartner,
		offsets: true}}
	item := Line{AccountID: account, TC: -(amount - in.Tax), LC: receipt.lc, GC: receipt.gc, PartnerID: &in.CustomerID, SpecialGL: &special,
		TaxCode: in.TaxCode, TaxJurisdiction: in.TaxJurisdiction, Text: in.HeaderText}
	if in.TaxCode != nil && in.Tax != 0 {
		taxAccount, err := outputTaxAccount(ctx, in)
		if err != nil {
			return nil, err
		}
		// 0 < Tax < the receipt: the tax's amounts are a share of the
		// receipt's own, in range, and the item's are the rest.
		lc, gc, _ := receiptRate(receipt, in.Tax)
		item.LC, item.GC = receipt.lc+lc, receipt.gc+gc
		return append(lines, item, Line{AccountID: taxAccount, TC: -in.Tax, LC: -lc, GC: -gc, TaxCode: in.TaxCode, TaxJurisdiction: in.TaxJurisdiction,
			Text: in.HeaderText}), nil
	}
	return append(lines, item), nil
}

// outputTaxAccount is the account of the down payment's output tax code,
// one of a single component in force on the posting date, with the
// jurisdiction its component levies (TaxCode.RefuseItemJurisdiction).
func outputTaxAccount(ctx context.Context, in CustomerDownPayment) (uuid.UUID, error) {
	code, ok, err := Accounts{}.TaxCode(ctx, in.LegalEntityID, *in.TaxCode, in.PostingDate)
	if err != nil {
		return uuid.Nil, err
	}
	if !ok || code.Direction != "output" {
		return uuid.Nil, problem.Unprocessable("ledger.unknown_tax_code", "Tax code "+*in.TaxCode+" is not an output tax code of the legal entity on the posting date.")
	}
	if err := code.RefuseItemJurisdiction(in.TaxJurisdiction, "tax_jurisdiction", "ledger.jurisdiction_required", "ledger.jurisdiction_not_levied"); err != nil {
		return uuid.Nil, err
	}
	single, ok := code.Single()
	if !ok {
		return uuid.Nil, problem.Unprocessable("ledger.tax_code_components", "Tax code "+*in.TaxCode+" has components a down payment cannot post yet "+
			"(several, non-deductible or partly recoverable; T61d).")
	}
	return *single.AccountID, nil
}
