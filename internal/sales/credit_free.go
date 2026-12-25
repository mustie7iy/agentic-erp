package sales

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// kindField is a field of a new credit memo request: whether the client
// set it, whether the request's kind may name it and whether it must.
type kindField struct {
	name                   string
	set, allowed, required bool
}

// creditKind holds a request to its kind (V303): against a billing
// document it names neither a company, a customer nor a currency, which
// are the document's, and each item names its billing item and none of
// what an item without one names; without one it names no returns order
// but its company, customer and currency, and each item its description
// and account, a tax code and jurisdiction when it has them, and no
// billing item. What the other kind names is refused naming the field
// (422 sales.credit_memo_request_basis), what its own kind needs is
// required (422 request.validation_failed naming it).
func creditKind(in CreditInput) error {
	free := in.BillingDocumentID == nil
	// needs is a field the request's kind requires, may a field it allows, never one of the other kind.
	needs := func(name string, set, ofFree bool) kindField {
		return kindField{name: name, set: set, allowed: ofFree == free, required: ofFree == free}
	}
	may := func(name string, set, ofFree bool) kindField {
		return kindField{name: name, set: set, allowed: ofFree == free}
	}
	fields := []kindField{needs("legal_entity_id", in.LegalEntityID != nil, true), needs("customer_id", in.CustomerID != nil, true),
		needs("currency", in.Currency != nil, true), may("returns_order_id", in.ReturnsOrderID != nil, false)}
	for i, it := range in.Items {
		item := fmt.Sprintf("items[%d].", i)
		fields = append(fields, needs(item+"billing_item_no", it.BillingItemNo != nil, false),
			needs(item+"description", it.Description != nil, true), needs(item+"account_id", it.AccountID != nil, true),
			may(item+"tax_code", it.TaxCode != nil, true), may(item+"tax_jurisdiction", it.TaxJurisdiction != nil, true))
	}
	for _, f := range fields {
		switch {
		case f.set && !f.allowed && free:
			return problem.Invalid("sales.credit_memo_request_basis", f.name,
				"A credit memo request without a billing document names its company, customer and currency and, for each item, what it is for, its account and its tax code; not "+f.name+".")
		case f.set && !f.allowed:
			return problem.Invalid("sales.credit_memo_request_basis", f.name,
				"A credit memo request against a billing document credits its items, which name the company, customer, currency, account and tax code; not "+f.name+".")
		case !f.set && f.required:
			return problem.Unprocessable("request.validation_failed", "The request is not valid: "+f.name+" is required.",
				problem.FieldError{Field: f.name, Code: "required", Message: "required"})
		}
	}
	return nil
}

// requestFree creates a credit memo request without a billing document
// (V303): for the customer of a company the caller may act in, in the
// currency, as the amounts its items name with what each is for, its
// revenue account and its output tax code and jurisdiction, checked as a
// sales order's items are (freeLines). No sales order is locked: such a
// request is held to nothing another request asks for, its approval
// being its only limit. It is open, dated the company's date today and
// numbered from the company's credit_memo_request range; its audit record
// and CreditMemoRequestChanged (.v2 alone: .v1 names a billing document)
// are written in its transaction. Nothing is posted.
func (e *Endpoints) requestFree(ctx context.Context, tx pgx.Tx, p reqctx.Principal, in CreditInput) (CreditMemoRequest, error) {
	le, err := e.company(ctx, *in.LegalEntityID) // a request without a billing document names its company, customer and currency (creditKind)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	named, err := e.customer(ctx, le, *in.CustomerID)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	doc, err := e.document(ctx, tx, le, *in.CustomerID, *in.Currency)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	check := itemCheck{e: e, tx: tx, doc: doc, accounts: map[uuid.UUID]bool{}, codes: map[string]ledger.TaxCode{}}
	lines := make([]creditLine, len(in.Items))
	for i, a := range in.Items {
		if lines[i], err = check.freeLine(ctx, i, a); err != nil {
			return CreditMemoRequest{}, err
		}
	}
	number, err := e.number(ctx, le.ID, MemoRequestRange, doc.date)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	head := creditHead{legalEntity: le.ID, customer: *in.CustomerID, currency: in.Currency, number: number, date: doc.date}
	r, err := insertCredit(ctx, tx, p, head, in, lines)
	if err != nil {
		return CreditMemoRequest{}, err
	}
	return r, recordCredit(ctx, "sales.credit_memo_request.create", r, le, named.Number, nil)
}

// freeLine checks item i of a request without a billing document: what it
// is for, never white space alone; its amount, more than zero in the
// request's currency (422 sales.currency_mismatch,
// sales.amount_not_positive); its revenue account, postable in the
// company (itemCheck.account); and its tax code and jurisdiction, as a
// sales order item's are on the company's date today (itemCheck.tax): an
// output code with a rate then, no reverse-charge supply code, and the
// jurisdiction the code levies, a UAE item's defaulting to the seller's
// emirate. Each refusal names the item's field.
func (c itemCheck) freeLine(ctx context.Context, i int, a CreditAmount) (creditLine, error) {
	field := fmt.Sprintf("items[%d]", i)
	if err := problem.RequireText(field+".description", *a.Description); err != nil { // an item without a billing item names its description (creditKind)
		return creditLine{}, fmt.Errorf("sales: description of item %d of a credit memo request: %w", i+1, err)
	}
	net, err := creditNet(i, a, c.doc.currency, c.doc.exp)
	if err != nil {
		return creditLine{}, err
	}
	if err := c.account(ctx, i, *a.AccountID); err != nil {
		return creditLine{}, err
	}
	jurisdiction, _, err := c.tax(ctx, i, ItemInput{TaxCode: a.TaxCode, TaxJurisdiction: a.TaxJurisdiction})
	if err != nil {
		return creditLine{}, err
	}
	return creditLine{net: net, description: a.Description, account: a.AccountID, taxCode: a.TaxCode, jurisdiction: jurisdiction}, nil
}
