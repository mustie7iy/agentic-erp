package receivables

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// DocumentType is the journal document type a customer invoice posts as
// (SAP's DR, customer invoice); its entries draw their numbers from the
// journal_dr number range.
const DocumentType = "DR"

// PostInvoice posts a draft invoice once (ADR-0063 §5, T75b): Dr the
// customer's reconciliation account in the company with the customer, the
// invoice's gross; Cr each item's account, its net, with the item's tax
// code and centers; Cr output tax, one line per code and component on the
// component's account, as the codes give it at the invoice date. The debit
// line is the customer's open item, and the ledger keeps the payment terms
// with it: the invoice's term, else the customer's in the company, counted
// from the invoice date.
//
// The invoice's row is read FOR UPDATE and only a draft posts (ADR-0008):
// a second post waits for the first and is then refused, 409
// receivables.invalid_status. The entry, the invoice's new status, its
// audit record and CustomerInvoicePosted are written in the request's
// transaction.
//
// A credit memo (T75d, ADR-0063 §7) posts the same way with the signs
// turned, as a DG entry: Cr the customer, Dr each item's account and
// output tax, at its own date's rates; its credit line is the customer's
// open credit item. One naming an invoice posts only within that
// invoice's gross amount, under that invoice's row lock (creditedInvoice).
// A debit memo (T75j) posts as an invoice does, as a DD entry.
func (e *Endpoints) PostInvoice(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, postingDate *time.Time) (Invoice, error) {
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
	if v.Status != Draft {
		return Invoice{}, problem.Conflict("receivables.invalid_status", "Customer invoice "+v.DocumentNumber+" is "+v.Status+"; only a draft is posted.")
	}
	le, _, err := e.LegalEntities.Entity(ctx, v.LegalEntityID) // a stored invoice's legal entity exists
	if err != nil {
		return Invoice{}, fmt.Errorf("receivables: company of customer invoice %s: %w", id, err)
	}
	date, err := e.postingDate(ctx, le, v, postingDate)
	if err != nil {
		return Invoice{}, err
	}
	customer, err := e.postableCustomer(ctx, v)
	if err != nil {
		return Invoice{}, err
	}
	credited, err := creditedInvoice(ctx, tx, v)
	if err != nil {
		return Invoice{}, err
	}
	in, err := e.posting(ctx, le, v, customer, credited, date)
	if err != nil {
		return Invoice{}, err
	}
	entry, err := e.Postings.Post(ctx, in)
	if err != nil {
		return Invoice{}, fmt.Errorf("receivables: post customer invoice %s: %w", v.DocumentNumber, err)
	}
	if err := markPosted(ctx, tx, p, v, entry, date, in.Terms); err != nil {
		return Invoice{}, err
	}
	posted, err := load(ctx, tx, id, false)
	if err != nil {
		return Invoice{}, err
	}
	return posted, recordPosted(ctx, posted, le, customer, entry, in.Terms)
}

// postingDate is the date an invoice posts on: the request's, else the
// one entered with the invoice, else the company's date now in its time
// zone (product owner 2026-10-31), never UTC's for a company that sets one.
func (e *Endpoints) postingDate(ctx context.Context, le tenancy.Entity, v Invoice, requested *time.Time) (time.Time, error) {
	switch {
	case requested != nil:
		return *requested, nil
	case v.PostingDate != nil:
		return *v.PostingDate, nil
	}
	day, err := config.DocumentDay(ctx, e.Settings, le.Code, clock.Now(e.Now))
	if err != nil {
		return time.Time{}, fmt.Errorf("receivables: posting date of customer invoice %s: %w", v.DocumentNumber, err)
	}
	return day.Date, nil
}

// postableCustomer is the invoice's customer with its data in the
// company, which a receivables document requires (ADR-0063 §3, plan
// default 2): one that is not active, no longer a customer, without
// company data there or blocked for posting is refused, 422
// receivables.customer_not_usable.
func (e *Endpoints) postableCustomer(ctx context.Context, v Invoice) (partner.Customer, error) {
	c, ok, err := e.CustomerData.Customer(ctx, v.CustomerID, v.LegalEntityID)
	if err != nil {
		return partner.Customer{}, fmt.Errorf("receivables: customer %s of invoice %s: %w", v.CustomerID, v.DocumentNumber, err)
	}
	why := c.Usable()
	if !ok { // a stored invoice's customer exists: business partners are never deleted
		why = "there is no business partner with this id"
	}
	if why != "" {
		return partner.Customer{}, problem.Unprocessable("receivables.customer_not_usable", "The invoice cannot be posted to its customer: "+why+".")
	}
	return c, nil
}

// recipient is the party the document's supply is made to, whose tax
// registration a supply under the reverse charge needs: its sold-to
// party when another pays it, else its customer, as before the payer was
// split off (ADR-0067 As built V251 billing: whose registration counts
// when the two differ is the tax adviser's to confirm). A stored
// document's sold-to party exists: business partners are never deleted.
func (e *Endpoints) recipient(ctx context.Context, v Invoice, customer partner.Customer) (partner.Customer, error) {
	if v.SoldToID == nil {
		return customer, nil
	}
	c, _, err := e.CustomerData.Customer(ctx, *v.SoldToID, v.LegalEntityID)
	if err != nil {
		return partner.Customer{}, fmt.Errorf("receivables: sold-to party %s of invoice %s: %w", *v.SoldToID, v.DocumentNumber, err)
	}
	return c, nil
}

// posting is the entry the document posts on the date, with the terms its
// open item keeps: every amount in its kind's direction (signed), so a
// credit memo credits the customer and debits its items' accounts and
// output tax, and a debit memo posts as an invoice does, as its own
// journal document type (documentTypes). credited is the invoice a credit
// memo names, nil for none.
func (e *Endpoints) posting(ctx context.Context, le tenancy.Entity, v Invoice, customer partner.Customer, credited *Invoice, date time.Time) (ledger.Posting, error) {
	terms, err := e.invoiceTerms(ctx, v, customer, credited)
	if err != nil {
		return ledger.Posting{}, err
	}
	taxLines, err := e.taxLines(ctx, le, v, customer)
	if err != nil {
		return ledger.Posting{}, err
	}
	types := documentTypes[v.Kind] // a stored document's kind is one of them (customer_invoice_kind_check)
	text, documentType := types.text+v.DocumentNumber, types.journal
	lines := make([]ledger.PostingLine, 0, 1+len(v.Items)+len(taxLines))
	lines = append(lines, ledger.PostingLine{AccountID: customer.ReconciliationID, Amount: signed(v, v.Gross), PartnerID: &v.CustomerID, Text: &text})
	soldTo := v.SoldTo() // revenue is analysed by the party sold to, the payer's being the open item (ADR-0067 As built V251 billing)
	for _, it := range v.Items {
		lines = append(lines, ledger.PostingLine{AccountID: it.AccountID, Amount: -signed(v, it.Net), TaxCode: it.TaxCode,
			TaxJurisdiction: it.TaxJurisdiction, Text: it.Description, CostCenterID: it.CostCenterID, ProfitCenterID: it.ProfitCenterID,
			Profitability: &ledger.Characteristics{CustomerID: &soldTo, ItemKey: it.ItemKey}})
	}
	// The tax date, the invoice date unless its source document gave a
	// date of supply (ADR-0063 §4, ADR-0067 As built V294): the ledger
	// derives the entry's tax items from its lines at that date's rates and
	// holds the tax lines to them (ADR-0049 §7). It is the document's, not
	// a person's choice, so a date in a period a return already reports
	// makes a late item of that period (ADR-0049 P7), as an invoice's does.
	return ledger.Posting{LegalEntityID: v.LegalEntityID, DocumentType: documentType, DocumentDate: v.InvoiceDate, PostingDate: date,
		TaxDate: &v.TaxDate, Currency: v.Currency, Reference: &v.DocumentNumber, HeaderText: &text, SourceContext: "receivables",
		SourceDocumentID: v.ID, Lines: append(lines, taxLines...), Terms: terms}, nil
}

// invoiceTerms are the payment terms the document's open item keeps: the
// term entered with it, else the customer's in the company, counted from
// the invoice date (ADR-0063 §5). A credit memo entered without a term
// that names an invoice (credited) keeps that invoice's term from that
// invoice's date, so the credit is due when its invoice is and ages with
// it (ADR-0063 §7; as a supplier credit memo keeps its invoice's terms).
// Each names a configured term: one entered was checked, the customer's
// is held by a foreign key, a posted invoice's was one of these, and
// terms are never removed.
func (e *Endpoints) invoiceTerms(ctx context.Context, v Invoice, customer partner.Customer, credited *Invoice) (*ledger.ItemTerms, error) {
	code, baseline := customer.PaymentTermCode, v.InvoiceDate
	switch {
	case v.PaymentTermCode != nil:
		code = *v.PaymentTermCode
	case credited != nil:
		code, baseline = *credited.PaymentTermCode, credited.InvoiceDate // a posted invoice names its term (customer_invoice_posted)
	}
	term, ok, err := e.Terms.PaymentTerm(ctx, code)
	if err == nil && !ok {
		err = fmt.Errorf("payment term %s is not configured", code)
	}
	if err != nil {
		return nil, fmt.Errorf("receivables: payment terms of customer invoice %s: %w", v.DocumentNumber, err)
	}
	t := &ledger.ItemTerms{PaymentTermCode: code, BaselineDate: baseline, NetDays: term.NetDays}
	for _, d := range term.Discounts {
		t.Discounts = append(t.Discounts, ledger.Discount{Days: d.Days, Percent: d.Percent})
	}
	return t, nil
}

// taxLines credit the invoice's output tax, or debit a credit memo's: one
// line per code, jurisdiction and component with tax, on the component's
// account with the code and the jurisdiction (taxGroups). The tax is calculated again as
// it was when the invoice was entered, on its tax date; when the
// codes no longer give the tax entered (a rate recorded or withdrawn for
// the date since), the invoice is refused, 409 receivables.tax_changed: a
// draft is not changed in the first version, so it is entered again. A
// credit memo entered from a source document posts the tax it was entered
// with, shared out among the components (given, shareGiven); the ledger
// holds it to its codes' rates within a minor unit per line (ADR-0049 §7).
// A reverse-charge supply posts only to a registered customer
// (registeredRecipient), checked on the codes read here: the party sold
// to, which is the customer unless another pays (recipient).
func (e *Endpoints) taxLines(ctx context.Context, le tenancy.Entity, v Invoice, customer partner.Customer) ([]ledger.PostingLine, error) {
	c, err := e.calculate(ctx, le, v.Currency, v.TaxDate, v.Items)
	if err != nil {
		return nil, err
	}
	to, err := e.recipient(ctx, v, customer)
	if err != nil {
		return nil, err
	}
	if err := registeredRecipient(v, to, c.codes); err != nil {
		return nil, err
	}
	if given(v) {
		if err := c.shareGiven(v); err != nil {
			return nil, err
		}
		return c.lines(v)
	}
	for j, i := range c.coded {
		tax, err := c.itemTax(j)
		if err != nil {
			return nil, err
		}
		if tax != v.Items[i].Tax {
			return nil, problem.Conflict("receivables.tax_changed", fmt.Sprintf("Item %d's tax code %s now gives %s %s of tax on the invoice date; "+
				"the invoice was entered with %s. Enter the invoice again.", v.Items[i].ItemNo, *v.Items[i].TaxCode, tax.Plain(v.Exponent), v.Currency,
				v.Items[i].Tax.Plain(v.Exponent)))
		}
	}
	return c.lines(v)
}

// lines are the output tax lines of the calculated tax, per code and
// component with tax, in the calculator's order.
func (c calculated) lines(v Invoice) ([]ledger.PostingLine, error) {
	var lines []ledger.PostingLine
	for _, g := range taxGroups(c, v.Items) {
		if g.tax == 0 { // a zero-rated or exempt code: its base carries the code, and no tax posts
			continue
		}
		account := componentAccount(c.codes[g.code], g.component)
		if account == nil {
			return nil, problem.Unprocessable("receivables.no_tax_account", "Component "+g.component+" of tax code "+g.code+
				" has no account its tax posts to in the company's configuration.")
		}
		lines = append(lines, ledger.PostingLine{AccountID: *account, Amount: -signed(v, g.tax), TaxCode: &g.code, TaxJurisdiction: g.jurisdiction})
	}
	return lines, nil
}

// taxGroup is the tax of a code's component in a jurisdiction, nil for a
// code that levies none on its lines: the sum of the items' shares.
type taxGroup struct {
	code, component string
	jurisdiction    *string
	tax             money.Minor
}

// taxGroups adds the items' tax up per code, jurisdiction and component,
// in the order the items first name a code in a jurisdiction, each code's
// components in theirs: for a code without jurisdictions, the
// calculator's items. An invoice's tax is its code's, rounded as the
// company's settings say and shared out over the items, so a code's tax
// in an emirate is its items' shares there, and the emirates' add up to
// the invoice's exactly (ADR-0063 §4 As built). The ledger holds each
// group's tax lines to its base lines within a minor unit per base line
// (ADR-0049 §7), which the shares keep: each is its item's exact tax
// rounded down or up (money.Allocate).
func taxGroups(c calculated, items []Item) []taxGroup {
	var groups []taxGroup
	at := map[[3]string]int{}
	for j, i := range c.coded {
		it := items[i]
		for _, p := range c.res.Lines[j].Components {
			key := [3]string{p.Code, p.Key}
			if it.TaxJurisdiction != nil {
				key[2] = *it.TaxJurisdiction
			}
			k, ok := at[key]
			if !ok {
				k, at[key] = len(groups), len(groups)
				groups = append(groups, taxGroup{code: p.Code, component: p.Key, jurisdiction: it.TaxJurisdiction})
			}
			groups[k].tax += p.Tax // within the invoice's tax, which adds up in range (itemTax)
		}
	}
	return groups
}

// componentAccount is the account the code's component posts its tax to,
// nil when the configuration gives it none.
func componentAccount(code ledger.TaxCode, component string) *uuid.UUID {
	var account *uuid.UUID
	for _, c := range code.Components {
		if c.Key == component {
			account = c.AccountID
		}
	}
	return account
}

// markPosted moves the invoice from draft to posted with its entry, the
// date it posted on, the term it posted with and its net due date.
// PostInvoice holds the row's lock and read it as a draft; the database
// refuses a change of any other (customer_invoice_posted_once).
func markPosted(ctx context.Context, tx pgx.Tx, p reqctx.Principal, v Invoice, entry ledger.Entry, date time.Time, terms *ledger.ItemTerms) error {
	if _, err := tx.Exec(ctx, `UPDATE receivables.customer_invoice SET status = 'posted', posting_date = $2, payment_term_code = $3, net_due_date = $4,
			journal_entry_year = $5, journal_entry_id = $6, version = version + 1, updated_by = $7
		WHERE id = $1`, v.ID, date, terms.PaymentTermCode, terms.NetDueDate(), entry.FiscalYear, entry.ID, p.ID); err != nil {
		return fmt.Errorf("receivables: mark customer invoice %s posted: %w", v.ID, err)
	}
	return nil
}

// recordPosted adds the audit record of the posting and publishes
// CustomerInvoicePosted in the same transaction (ADR-0007, ADR-0011). The
// event names the customer by id and number, never by name (product
// owner, 2026-11-05), and carries the totals, not the items; a credit
// memo's are negative (signed).
func recordPosted(ctx context.Context, v Invoice, le tenancy.Entity, customer partner.Customer, entry ledger.Entry, terms *ledger.ItemTerms) error {
	const action = "receivables.customer_invoice.post"
	amount := func(m money.Minor) any { return money.EventAmount(signed(v, m), v.Currency, v.Exponent) }
	payload := map[string]any{"customer_invoice_id": v.ID, "document_number": v.DocumentNumber, "legal_entity_id": v.LegalEntityID,
		"legal_entity_code": le.Code, "customer_id": v.CustomerID, "customer_number": customer.Number, "kind": v.Kind,
		"reference_invoice_id": v.ReferenceInvoiceID, "reference_invoice_number": v.ReferenceInvoiceNumber, "invoice_date": v.InvoiceDate.Format(time.DateOnly), "posting_date": v.PostingDate.Format(time.DateOnly),
		"net_amount": amount(v.Net), "tax_amount": amount(v.Tax), "gross_amount": amount(v.Gross),
		"payment_term_code": terms.PaymentTermCode, "net_due_date": terms.NetDueDate().Format(time.DateOnly),
		"journal_entry_id": entry.ID, "journal_entry_year": entry.FiscalYear, "journal_entry_number": entry.DocumentNumber,
		"status": v.Status, "status_before": Draft, "version": v.Version}
	detail := map[string]any{"document_number": v.DocumentNumber, "customer_id": v.CustomerID, "kind": v.Kind, "status": v.Status, "status_before": Draft,
		"posting_date": v.PostingDate.Format(time.DateOnly), "gross_amount": amount(v.Gross), "journal_entry_id": entry.ID,
		"journal_entry_number": entry.DocumentNumber}
	if err := audit.Record(ctx, action, "receivables.customer_invoice", v.ID, detail,
		outbox.Event{Context: "receivables", Name: "customer_invoice_posted", AggregateType: "receivables.customer_invoice", AggregateID: v.ID,
			Payload: payload}); err != nil {
		return fmt.Errorf("receivables: record %s of customer invoice %s: %w", action, v.ID, err)
	}
	return nil
}
