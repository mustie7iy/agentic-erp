package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
	"github.com/mustie7iy/agentic-erp/internal/tax"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The tax of the memos credit and debit memo requests post, by the
// company's country's rules (config.MemoTax, from its country pack; the
// product owner's direction of 2026-12-23 for the UAE and Canada, to be
// confirmed by the tax adviser; ADR-0067 As built V307b, V303b, V302b).
// Without rules a request posts and is cancelled as V302, V303 and V307
// built it.

// TaxReports tells whether a tax return reports a journal entry's tax: a
// return prepared, approved or filed claims one of its tax items (ledger
// context).
type TaxReports interface {
	Reported(ctx context.Context, fiscalYear int16, entry uuid.UUID) (bool, error)
}

// EInvoices tells whether a customer document was issued as an e-invoice:
// a valid one was rendered for it, ready to be given to the customer
// (einvoicing context, ADR-0061 As built E2).
type EInvoices interface {
	Rendered(ctx context.Context, customerInvoice uuid.UUID) (bool, error)
}

// memoRules are the company's memo rules and the company, nil rules for
// none.
func (e *Endpoints) memoRules(ctx context.Context, legalEntity uuid.UUID) (*config.MemoTax, tenancy.Entity, error) {
	le, _, err := e.LegalEntities.Entity(ctx, legalEntity) // a stored document's legal entity exists
	if err != nil {
		return nil, tenancy.Entity{}, fmt.Errorf("sales: company %s: %w", legalEntity, err)
	}
	doc, _, err := e.Settings.Document(ctx)
	if err != nil {
		return nil, tenancy.Entity{}, fmt.Errorf("sales: memo rules of company %s: %w", le.Code, err)
	}
	if co := doc.Company(le.Code); co != nil {
		return co.TaxSettings.Memos, le, nil
	}
	return nil, le, nil
}

// taxedItem is an item as the manual-review guard reads it: its tax code
// and jurisdiction.
type taxedItem struct {
	code, jurisdiction *string
}

// manualReview refuses a request an item of which is taxed in a
// jurisdiction the rules leave to a person (config.MemoTax.ManualReview:
// Quebec's QST, the provincial sales taxes of British Columbia,
// Saskatchewan and Manitoba), by the item's own jurisdiction or one its
// code's components levy on the date: 409 sales.memo_tax_manual_review,
// naming the request and the item. The rules are never applied to such a
// tax automatically (product owner 2026-12-23): a person enters what is
// needed in receivables.
func (e *Endpoints) manualReview(ctx context.Context, rules *config.MemoTax, le uuid.UUID, number string, date time.Time, items []taxedItem) error {
	if rules == nil || len(rules.ManualReview) == 0 {
		return nil
	}
	for i, it := range items {
		where, err := e.reviewedIn(ctx, rules, le, date, it)
		if err != nil {
			return fmt.Errorf("sales: tax of item %d of %s: %w", i+1, number, err)
		}
		if where != "" {
			return problem.Conflict("sales.memo_tax_manual_review", fmt.Sprintf("Credit memo request %s: item %d is taxed in %s, whose tax the "+
				"company's memo rules do not decide (%s); a person handles it by hand, entering the documents needed in accounts receivable.",
				number, i+1, where, rules.Source))
		}
	}
	return nil
}

// reviewedIn is the jurisdiction left to a person that the item is taxed
// in, its own or one its code's components levy on the date; "" for none.
func (e *Endpoints) reviewedIn(ctx context.Context, rules *config.MemoTax, le uuid.UUID, date time.Time, it taxedItem) (string, error) {
	if it.jurisdiction != nil && rules.ReviewedBy(*it.jurisdiction) {
		return *it.jurisdiction, nil
	}
	if it.code == nil {
		return "", nil
	}
	code, _, err := e.Accounts.TaxCode(ctx, le, *it.code, date)
	if err != nil {
		return "", fmt.Errorf("sales: tax code %s: %w", *it.code, err)
	}
	for _, c := range code.Components {
		if rules.ReviewedBy(c.Jurisdiction) {
			return c.Jurisdiction, nil
		}
	}
	return "", nil
}

// The supplier's choice on a credit memo request against a billing
// document where the company's memo rules leave the tax of a price
// reduction optional (config.PriceReductionOptional, Canada; V303b):
// credit the tax the invoice bore, the default, or the net amount alone.
const (
	CreditWithTax    = "with_tax"
	CreditWithoutTax = "without_tax"
)

// requestRules checks what a new request names for the memo rules
// (V303b): its event date not after the request's date (422
// sales.event_after_request naming event_date), and a tax choice only on
// a credit memo request of a company whose rules leave the tax optional
// (422 sales.credit_tax_not_optional naming credit_tax), one of the two
// (422 request.validation_failed). creditKind already refused a choice on
// a request without a billing document.
func requestRules(rules *config.MemoTax, in CreditInput, date time.Time) error {
	if in.EventDate != nil && in.EventDate.After(date) {
		return problem.Invalid("sales.event_after_request", "event_date",
			"The event a request answers comes no later than the request, dated "+date.Format(time.DateOnly)+".")
	}
	if in.CreditTax == nil {
		return nil
	}
	if rules == nil || rules.PriceReduction != config.PriceReductionOptional || in.Kind != CreditRequest {
		return problem.Invalid("sales.credit_tax_not_optional", "credit_tax",
			"Whether a credit takes its tax is chosen only on a credit memo request of a company whose memo rules leave it optional.")
	}
	if *in.CreditTax != CreditWithTax && *in.CreditTax != CreditWithoutTax {
		return problem.Unprocessable("request.validation_failed", "The request is not valid: credit_tax is with_tax or without_tax.",
			problem.FieldError{Field: "credit_tax", Code: "invalid", Message: "with_tax or without_tax"})
	}
	return nil
}

// freeRules checks a new request without a billing document for the
// company's memo rules (requestRules) and gives the account a goodwill
// credit's items take (goodwillAccount), nil without rules.
func (e *Endpoints) freeRules(ctx context.Context, legalEntity uuid.UUID, in CreditInput, date time.Time) (*uuid.UUID, error) {
	rules, _, err := e.memoRules(ctx, legalEntity)
	if err != nil {
		return nil, err
	}
	if err := requestRules(rules, in, date); err != nil {
		return nil, err
	}
	return e.goodwillAccount(ctx, rules, legalEntity, in.Kind)
}

// goodwillAccount is the account a goodwill credit naming no invoice
// posts to under the company's memo rules (V303b): the company's
// goodwill_expense account, which configuration requires with the rules;
// nil for a company without rules or a debit memo request, whose items
// name their accounts.
func (e *Endpoints) goodwillAccount(ctx context.Context, rules *config.MemoTax, le uuid.UUID, kind string) (*uuid.UUID, error) {
	if rules == nil || kind != CreditRequest {
		return nil, nil
	}
	id, found, err := e.Accounts.Determination(ctx, le, "goodwill_expense")
	if err != nil {
		return nil, fmt.Errorf("sales: goodwill expense account of company %s: %w", le, err)
	}
	if !found { // configuration requires the key with the rules (config.validator.accountDetermination)
		return nil, fmt.Errorf("sales: company %s has memo rules and no goodwill_expense account", le)
	}
	return &id, nil
}

// taxDeadline is the date a posted request's tax document was due by
// under the company's memo rules (V303b, V302b): its event date, else its
// request date, plus the rules' day count; nil without rules, without a
// day count (Canada: a reasonable time) or for a document that bears no
// tax. Posting later is allowed and shown (tax_document_late), never
// refused.
func taxDeadline(rules *config.MemoTax, r CreditMemoRequest, tax money.Minor) *time.Time {
	if rules == nil || rules.CreditNoteDays == 0 || tax == 0 {
		return nil
	}
	from := r.RequestDate
	if r.EventDate != nil {
		from = *r.EventDate
	}
	d := from.AddDate(0, 0, rules.CreditNoteDays)
	return &d
}

// late tells whether a posted request's tax document was posted after the
// date it was due by under the memo rules (taxDeadline): a warning, never
// a refusal.
func (r CreditMemoRequest) late() bool {
	return r.TaxDocumentDeadline != nil && r.PostingDate != nil && r.PostingDate.After(*r.TaxDocumentDeadline)
}

// debitDates are the tax dates a debit memo request posts with under the
// company's memo rules (V302b): the original supply's date, the billing
// document's posting date (its invoice's date), nil for a new supply
// naming no billing document; the date its tax codes' rates are read on,
// the original supply's for a price increase where the rules say so (the
// UAE), else its own document date (Canada: the date the extra amount is
// paid or falls due, whichever is earlier, which is never after the
// debit's date, its due date coming no earlier and payment being unknown
// when it posts; a new supply's own date in both); and the tax reporting
// period, the month of its document date, the date it posts on, whose
// return reports it.
type debitDates struct {
	original *time.Time
	rate     time.Time
	period   string
}

// debitDatesOf are the request's debit dates posting on date, nil but for
// a debit memo request under memo rules.
func debitDatesOf(rules *config.MemoTax, r CreditMemoRequest, b *BillingDocument, date time.Time) *debitDates {
	if rules == nil || r.Kind != DebitRequest {
		return nil
	}
	d := &debitDates{rate: date, period: date.Format("2006-01")}
	if b != nil {
		d.original = b.PostingDate // a posted billing document names its posting date (billing_document_posted)
		if rules.IncreaseRateDate == config.RateDateOriginalSupply {
			d.rate = *b.PostingDate
		}
	}
	return d
}

// taxesOn is each item's output tax at the rates of the date, the
// calculator's (internal/tax) over the request's coded items, rounded as
// the company's tax settings say, as receivables calculates a document's
// (ADR-0063 §4); an item without a code bears none. A code that is not an
// output code of the company with a rate on the date is refused (422
// sales.unknown_tax_code naming the request and the item): the original
// supply's rate is not guessed (V302b).
func (e *Endpoints) taxesOn(ctx context.Context, le tenancy.Entity, r CreditMemoRequest, date time.Time) ([]money.Minor, error) {
	v, err := e.valuation(ctx, le)
	if err != nil {
		return nil, err
	}
	doc := tax.Document{Company: le.Code, TaxDate: date, Currency: r.Currency, Codes: map[string]tax.Code{}, Rounding: v.rounding}
	var coded []int
	for i, it := range r.Items {
		if it.TaxCode == nil {
			continue
		}
		t, ok, err := e.Accounts.TaxCode(ctx, le.ID, *it.TaxCode, date)
		if err != nil {
			return nil, fmt.Errorf("sales: tax code %s of credit memo request %s: %w", *it.TaxCode, r.DocumentNumber, err)
		}
		if !ok || t.Direction != config.TaxOutput {
			return nil, problem.Unprocessable("sales.unknown_tax_code", fmt.Sprintf("Tax code %s of item %d of debit memo request %s is not an output "+
				"tax code of the legal entity on %s, the date whose rate the debit takes.", *it.TaxCode, it.ItemNo, r.DocumentNumber,
				date.Format(time.DateOnly)))
		}
		doc.Codes[t.Code] = t.Calculable()
		doc.Lines = append(doc.Lines, tax.Line{Amount: it.Net, Code: t.Code})
		coded = append(coded, i)
	}
	out := make([]money.Minor, len(r.Items))
	if len(coded) == 0 {
		return out, nil
	}
	res, err := tax.Calculate(doc)
	if err != nil { // the codes were read on the date with their rates: only the range is expected
		return nil, fmt.Errorf("sales: output tax of debit memo request %s on %s: %w", r.DocumentNumber, date.Format(time.DateOnly), err)
	}
	for j, i := range coded {
		for _, c := range res.Lines[j].Components {
			out[i] += c.Tax // each component's tax is below the item's amount
		}
	}
	return out, nil
}

// debitLinked links a debit memo request's debit memo to the invoice of
// the billing document it corrects under memo rules (V302b): it names
// that invoice (reference_invoice_id, rendered in the UAE as a tax
// invoice citing it, ADR-0061 As built V307b) and each coded item bears
// the tax of its code at the debit's rate date (dates.rate: the original
// supply's in the UAE), given to receivables, which posts it on the
// debit's own date, so the return of its period reports it. The ledger
// holds that tax to the rate on the posting date within a minor unit a
// line, so a rate changed since the supply refuses the posting (422
// ledger.output_tax_mismatch), an accepted limit. A request without a
// billing document, a new supply, is left to receivables' calculation on
// its own date. A debit dated before the supply it corrects is refused
// (422 sales.debit_before_supply naming posting_date), and an item taxed
// in a jurisdiction the rules leave to a person (reviewItems).
func (e *Endpoints) debitLinked(ctx context.Context, rules *config.MemoTax, r CreditMemoRequest, b *BillingDocument, dates *debitDates,
	in *receivables.Input) error {
	if dates == nil || b == nil {
		return nil
	}
	if in.PostingDate.Before(*dates.original) {
		return problem.Invalid("sales.debit_before_supply", "posting_date", "Debit memo request "+r.DocumentNumber+" corrects the supply of billing document "+
			b.DocumentNumber+" of "+dates.original.Format(time.DateOnly)+" and is dated no earlier.")
	}
	if err := e.reviewItems(ctx, rules, r, dates.rate); err != nil {
		return err
	}
	le, _, err := e.LegalEntities.Entity(ctx, r.LegalEntityID) // a stored document's legal entity exists
	if err != nil {
		return fmt.Errorf("sales: company of debit memo request %s: %w", r.ID, err)
	}
	taxes, err := e.taxesOn(ctx, le, r, dates.rate)
	if err != nil {
		return err
	}
	in.ReferenceInvoiceID = b.InvoiceID
	for i := range in.Items {
		if in.Items[i].TaxCode != nil {
			in.Items[i].Tax = &taxes[i]
		}
	}
	return nil
}

// choiceStands refuses a posting of a request whose tax choice the
// company's memo rules no longer leave optional, a later pack version
// having changed them since the request was entered (409
// sales.credit_tax_not_optional): the choice is read where the rules
// allow it, at entry (requestRules) and at posting, never applied under
// rules that forbid it (V303b).
func choiceStands(rules *config.MemoTax, r CreditMemoRequest) error {
	if r.CreditTax == nil || (rules != nil && rules.PriceReduction == config.PriceReductionOptional) {
		return nil
	}
	return problem.Conflict("sales.credit_tax_not_optional", "Credit memo request "+r.DocumentNumber+" chose whether its credit takes its tax, which "+
		"the company's memo rules no longer leave optional: reject it and enter it again.")
}

// reviewItems refuses a posting the memo rules decide (a linked debit, a
// credit choosing its tax) whose request item is taxed in a jurisdiction
// the rules leave to a person (manualReview), on the date its codes are
// read on.
func (e *Endpoints) reviewItems(ctx context.Context, rules *config.MemoTax, r CreditMemoRequest, date time.Time) error {
	items := make([]taxedItem, len(r.Items))
	for i, it := range r.Items {
		items[i] = taxedItem{code: it.TaxCode, jurisdiction: it.TaxJurisdiction}
	}
	return e.manualReview(ctx, rules, r.LegalEntityID, r.DocumentNumber, date, items)
}
