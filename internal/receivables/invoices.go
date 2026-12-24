package receivables

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Amount is an API amount: a decimal string and its currency.
type Amount struct{ Value, Currency string }

// ItemInput is an invoice item as a client sends it.
type ItemInput struct {
	Description *string
	AccountID   uuid.UUID
	Net         Amount
	TaxCode     *string
	// TaxJurisdiction is the subdivision the item's tax is levied in (the
	// emirate, AE-DU), with a code that levies its lines' subdivision.
	TaxJurisdiction *string
	// GoodsType and GTIN are the type of goods (BTAE-09) and the item's
	// GTIN (IBT-157) of a supply under the domestic reverse charge, with a
	// reverse-charge supply code only (reverseChargeGoods).
	GoodsType, GTIN              *string
	CostCenterID, ProfitCenterID *uuid.UUID
	// ItemKey is the key of the sales order item a billing document's item
	// bills, which sales gives the invoice it posts as and the credit
	// memos it enters (ADR-0075 As built V158): the item's revenue line
	// carries it in its profitability segment. The API's request cannot
	// set it.
	ItemKey *string
	// Tax is the item's tax as a context that enters a credit memo in
	// process gives it (sales' credit memo request, T85d): its share of
	// the tax the credited invoice's item bore, so a document credited in
	// parts gives back exactly the tax it bore (ADR-0063, As built T85d).
	// nil: calculated from the item's tax code (§4). The API's request
	// cannot set it.
	Tax *money.Minor
}

// Input is a customer invoice as a client sends it.
type Input struct {
	LegalEntityID uuid.UUID
	CustomerID    uuid.UUID
	// Kind is invoice ("" too) or credit_memo; ReferenceInvoiceID the
	// posted invoice a credit memo credits, nil for none.
	Kind               string
	ReferenceInvoiceID *uuid.UUID
	InvoiceDate        time.Time
	PostingDate        *time.Time
	Currency           string
	// PaymentTermCode is the payment term the invoice is to post with; nil:
	// the customer's in the company when it posts.
	PaymentTermCode *string
	Items           []ItemInput
	// Source is the document of another context the invoice is entered
	// from (a billing document of sales, T79b); nil for an invoice a person
	// enters.
	Source *Source
	// TaxDate is the date of supply the source document gives (a billing
	// document's, ADR-0067 As built V294), which decides the tax rates and
	// the return period, on or before InvoiceDate; nil: the invoice date
	// (§4). Only an invoice entered from a source document gives one: the
	// API's request cannot.
	TaxDate *time.Time
	// SoldToID is the party the source document sold to when another,
	// CustomerID, pays it: a billing document's order's customer when the
	// order names another payer (ADR-0067 As built V251 billing). The
	// invoice's tax checks, its e-invoice buyer and the customer its
	// revenue is analysed by stay that party's (Invoice.SoldTo); its open
	// item is the payer's. nil, or CustomerID itself: the customer. Only
	// an invoice entered from a source document gives one.
	SoldToID *uuid.UUID
}

// soldTo is the sold-to party the invoice's row keeps: the one given when
// it is another than the customer, else none (customer_invoice_sold_to).
func (in Input) soldTo() *uuid.UUID {
	if in.SoldToID == nil || *in.SoldToID == in.CustomerID {
		return nil
	}
	return in.SoldToID
}

// taxDay is the input's tax date: the one given, else its invoice date.
func (in Input) taxDay() time.Time {
	if in.TaxDate != nil {
		return *in.TaxDate
	}
	return in.InvoiceDate
}

// givenTaxDate refuses a tax date only a caller can give wrongly: one
// without a source document, or after the invoice date
// (customer_invoice_tax_date). It is a caller's error, not a client's.
func givenTaxDate(in Input) error {
	if in.soldTo() != nil && in.Source == nil {
		return fmt.Errorf("receivables: sold-to party %s given for an invoice without a source document, which only a source document's invoice names", *in.SoldToID)
	}
	if in.TaxDate != nil && (in.Source == nil || in.TaxDate.After(in.InvoiceDate)) {
		return fmt.Errorf("receivables: tax date %s given for an invoice dated %s, which only a source document's invoice on or after it gives",
			in.TaxDate.Format(time.DateOnly), in.InvoiceDate.Format(time.DateOnly))
	}
	return nil
}

// Source names the document an invoice came from, by id and by the number
// its own context gave it (ADR-0063 §2; ADR-0067 §9). A context that
// enters invoices in process sets it; the API's request cannot.
type Source struct {
	ID     uuid.UUID
	Number string
}

// columns are the source as the invoice's row keeps it: both, or neither
// for an invoice without one (customer_invoice_source).
func (s *Source) columns() (*uuid.UUID, *string) {
	if s == nil {
		return nil, nil
	}
	return &s.ID, &s.Number
}

// checked is an input that passed validation: its company, its customer
// as the partner context names it, its kind and its items with their tax.
type checked struct {
	le              tenancy.Entity
	customer        partner.Named
	kind            string
	exp             int
	items           []Item
	net, tax, gross money.Minor
}

// errTooLarge refuses an invoice whose amounts are out of range.
func errTooLarge() *problem.Problem {
	return problem.Unprocessable("receivables.amount_too_large", "The invoice's amounts, or the tax on them, are too large.")
}

// CreateInvoice enters a customer invoice as a draft, numbered from the
// company's customer_invoice range of the invoice date's fiscal year, and
// publishes CustomerInvoiceChanged with its audit record. Nothing is
// posted. An invoice another context enters in process names the
// document it came from (Input.Source), once per document
// (customer_invoice_source_once).
func (e *Endpoints) CreateInvoice(ctx context.Context, in Input) (Invoice, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Invoice{}, err
	}
	c, err := e.validate(ctx, tx, in)
	if err != nil {
		return Invoice{}, err
	}
	year, err := e.Calendar.FiscalYear(ctx, in.LegalEntityID, in.InvoiceDate)
	if err != nil {
		return Invoice{}, fmt.Errorf("receivables: fiscal year of %s: %w", in.InvoiceDate.Format(time.DateOnly), err)
	}
	number, err := e.Numbers.Next(ctx, in.LegalEntityID, NumberRange, year)
	if err != nil {
		return Invoice{}, fmt.Errorf("receivables: number a customer invoice: %w", err)
	}
	id := uuid.Must(uuid.NewV7())
	sourceID, sourceNumber := in.Source.columns()
	if _, err := tx.Exec(ctx, `INSERT INTO receivables.customer_invoice (tenant_id, id, document_number, legal_entity_id, customer_id, kind, invoice_date,
			posting_date, currency, net_amount, tax_amount, gross_amount, status, created_by, updated_by, payment_term_code, reference_invoice_id,
			source_document_id, source_document_number, tax_date, sold_to_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $14, $15, $16, $17, $18, $19, $20)`,
		p.TenantID, id, number, in.LegalEntityID, in.CustomerID, c.kind, in.InvoiceDate, in.PostingDate, in.Currency, c.net, c.tax, c.gross,
		Draft, p.ID, in.PaymentTermCode, in.ReferenceInvoiceID, sourceID, sourceNumber, in.TaxDate, in.soldTo()); err != nil {
		return Invoice{}, fmt.Errorf("receivables: insert customer invoice %s: %w", id, err)
	}
	if err := insertItems(ctx, tx, p.TenantID, id, c.items); err != nil {
		return Invoice{}, err
	}
	v, err := load(ctx, tx, id, false)
	if err != nil {
		return Invoice{}, err
	}
	return v, recordEntry(ctx, v, c)
}

// insertItems writes an invoice's items, by number: a new invoice's, or
// a draft's again (V002), each written over the item of its number. An
// item's key is written with a new item only: only a document another
// context entered carries keys (V158), and such a draft is never changed
// (receivables.entered_from_source), so the application holds no UPDATE
// of the column (000617's grant).
func insertItems(ctx context.Context, tx pgx.Tx, tenant, invoice uuid.UUID, items []Item) error {
	n := len(items)
	nos, descriptions, accounts, nets := make([]int32, n), make([]*string, n), make([]uuid.UUID, n), make([]money.Minor, n)
	codes, taxes, costCenters, profitCenters := make([]*string, n), make([]money.Minor, n), make([]*uuid.UUID, n), make([]*uuid.UUID, n)
	jurisdictions, goods, gtins, keys := make([]*string, n), make([]*string, n), make([]*string, n), make([]*string, n)
	for i, it := range items {
		nos[i], descriptions[i], accounts[i], nets[i] = it.ItemNo, it.Description, it.AccountID, it.Net
		codes[i], taxes[i], costCenters[i], profitCenters[i] = it.TaxCode, it.Tax, it.CostCenterID, it.ProfitCenterID
		jurisdictions[i], goods[i], gtins[i], keys[i] = it.TaxJurisdiction, it.GoodsType, it.GTIN, it.ItemKey
	}
	if _, err := tx.Exec(ctx, `INSERT INTO receivables.customer_invoice_item (tenant_id, customer_invoice_id, item_no, description, account_id,
			net_amount, tax_code, tax_amount, cost_center_id, profit_center_id, tax_jurisdiction, goods_type, gtin, item_key)
		SELECT $1, $2, n, d, ac, na, tc, ta, cc, pc, tj, gt, gi, ik
		FROM unnest($3::int[], $4::text[], $5::uuid[], $6::bigint[], $7::text[], $8::bigint[], $9::uuid[], $10::uuid[], $11::text[], $12::text[],
			$13::text[], $14::text[]) AS x(n, d, ac, na, tc, ta, cc, pc, tj, gt, gi, ik)
		ON CONFLICT (tenant_id, customer_invoice_id, item_no) DO UPDATE SET description = EXCLUDED.description, account_id = EXCLUDED.account_id,
			net_amount = EXCLUDED.net_amount, tax_code = EXCLUDED.tax_code, tax_amount = EXCLUDED.tax_amount, cost_center_id = EXCLUDED.cost_center_id,
			profit_center_id = EXCLUDED.profit_center_id, tax_jurisdiction = EXCLUDED.tax_jurisdiction, goods_type = EXCLUDED.goods_type,
			gtin = EXCLUDED.gtin`,
		tenant, invoice, nos, descriptions, accounts, nets, codes, taxes, costCenters, profitCenters, jurisdictions, goods, gtins, keys); err != nil {
		return fmt.Errorf("receivables: write items of customer invoice %s: %w", invoice, err)
	}
	return nil
}

// recordEntry adds the audit record of an invoice's entry and publishes
// CustomerInvoiceChanged in the same transaction (ADR-0007, ADR-0011):
// its status before is null, as it had none. The event names the customer
// by id and number, never by name (product owner, 2026-11-05), and
// carries the totals, not the items; a credit memo's are negative
// (signed).
func recordEntry(ctx context.Context, v Invoice, c checked) error {
	const action = "receivables.customer_invoice.create"
	amount := func(m money.Minor) any { return money.EventAmount(signed(v, m), v.Currency, v.Exponent) }
	payload := map[string]any{"customer_invoice_id": v.ID, "document_number": v.DocumentNumber, "legal_entity_id": v.LegalEntityID,
		"legal_entity_code": c.le.Code, "customer_id": v.CustomerID, "customer_number": c.customer.Number, "kind": v.Kind,
		"reference_invoice_id": v.ReferenceInvoiceID, "reference_invoice_number": v.ReferenceInvoiceNumber, "invoice_date": v.InvoiceDate.Format(time.DateOnly), "net_amount": amount(v.Net),
		"tax_amount": amount(v.Tax), "gross_amount": amount(v.Gross), "status": v.Status, "status_before": nil, "version": v.Version}
	detail := map[string]any{"document_number": v.DocumentNumber, "customer_id": v.CustomerID, "kind": v.Kind, "status": v.Status,
		"gross_amount": amount(v.Gross), "items": len(v.Items)}
	if err := audit.Record(ctx, action, "receivables.customer_invoice", v.ID, detail,
		outbox.Event{Context: "receivables", Name: "customer_invoice_changed", AggregateType: "receivables.customer_invoice", AggregateID: v.ID,
			Payload: payload}); err != nil {
		return fmt.Errorf("receivables: record %s of customer invoice %s: %w", action, v.ID, err)
	}
	return nil
}

// validate checks an invoice or credit memo for entry: a legal entity the
// caller may act in, a customer that may be invoiced there, a known
// currency and kind, the invoice a credit memo names, at least
// one item, each a positive net amount in that currency on a postable
// account with the centers the ledger asks for, and output tax codes in
// force on the invoice date, whose tax it calculates, each item naming
// the jurisdiction its code levies exactly where the code levies its
// lines' subdivision; the totals add up.
func (e *Endpoints) validate(ctx context.Context, tx pgx.Tx, in Input) (checked, error) {
	var c checked
	var err error
	if c.le, c.customer, err = e.parties(ctx, in); err != nil {
		return checked{}, err
	}
	if c.exp, err = currency.Exponent(ctx, tx, in.Currency, problem.Invalid("receivables.unknown_currency", "currency", "The currency is not known.")); err != nil {
		return checked{}, fmt.Errorf("receivables: currency %s: %w", in.Currency, err)
	}
	if err := e.knownTerm(ctx, in.PaymentTermCode); err != nil {
		return checked{}, err
	}
	if c.kind, err = documentKind(ctx, tx, in); err != nil {
		return checked{}, err
	}
	if len(in.Items) == 0 {
		return checked{}, problem.Invalid("receivables.items_required", "items", "A customer invoice has at least one item.")
	}
	for i, it := range in.Items {
		item, err := e.item(ctx, c.le, in.Currency, c.exp, i, it)
		if err != nil {
			return checked{}, err
		}
		c.items = append(c.items, item)
	}
	if err := e.assignments(ctx, in, c); err != nil {
		return checked{}, err
	}
	if err := givenTaxDate(in); err != nil {
		return checked{}, err
	}
	if err := e.outputTax(ctx, c.le, in.Currency, in.taxDay(), c.items); err != nil {
		return checked{}, err
	}
	if err := givenTax(in, c.items); err != nil {
		return checked{}, err
	}
	return c, c.total()
}

// knownTerm refuses a payment term entered that is not configured (422
// receivables.unknown_payment_term naming payment_term_code); nil: none
// entered, the customer's applies when the invoice posts.
func (e *Endpoints) knownTerm(ctx context.Context, code *string) error {
	if code == nil {
		return nil
	}
	_, ok, err := e.Terms.PaymentTerm(ctx, *code)
	if err != nil {
		return fmt.Errorf("receivables: payment term %s: %w", *code, err)
	}
	if !ok {
		return problem.Invalid("receivables.unknown_payment_term", "payment_term_code", "Payment term "+*code+" is not configured.")
	}
	return nil
}

// total adds the items' net and tax up to the invoice's, and these to its
// gross, exactly in minor units; out of range, 422.
func (c *checked) total() error {
	nets, taxes := make([]money.Minor, len(c.items)), make([]money.Minor, len(c.items))
	for i, it := range c.items {
		nets[i], taxes[i] = it.Net, it.Tax
	}
	var err error
	if c.net, err = money.Sum(nets...); err == nil {
		if c.tax, err = money.Sum(taxes...); err == nil {
			c.gross, err = money.Sum(c.net, c.tax)
		}
	}
	if err != nil { // money.Sum's only error is the range
		return errTooLarge()
	}
	return nil
}

// parties resolves the legal entity, which the caller must be allowed to
// act in, and the customer: a business partner that may be posted as a
// customer there (active, with the customer role and, since T74a, not
// blocked for posting in the company), as the ledger checks a line on a
// customer reconciliation account. Its company data is required when the
// invoice posts, not when it is entered (ADR-0063 §3).
func (e *Endpoints) parties(ctx context.Context, in Input) (tenancy.Entity, partner.Named, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return tenancy.Entity{}, partner.Named{}, fmt.Errorf("receivables: company access: %w", err)
	}
	le, err := tenancy.Accessible(ctx, e.LegalEntities, access, in.LegalEntityID, "legal_entity_id")
	if err != nil {
		return tenancy.Entity{}, partner.Named{}, fmt.Errorf("receivables: legal entity of a customer invoice: %w", err)
	}
	names, err := e.Partners.Names(ctx, []uuid.UUID{in.CustomerID})
	if err != nil {
		return tenancy.Entity{}, partner.Named{}, fmt.Errorf("receivables: customer %s: %w", in.CustomerID, err)
	}
	named, ok := names[in.CustomerID]
	if !ok {
		return tenancy.Entity{}, partner.Named{}, problem.ReferenceNotFound("customer_id", "business partner", "no business partner with this id")
	}
	why, err := e.Customers.PostingBlock(ctx, in.CustomerID, le.ID, customerRole)
	if err != nil {
		return tenancy.Entity{}, partner.Named{}, fmt.Errorf("receivables: may customer %s be invoiced: %w", in.CustomerID, err)
	}
	if why != "" {
		return tenancy.Entity{}, partner.Named{}, problem.Invalid("receivables.customer_not_usable", "customer_id", "The customer cannot be invoiced: "+why+".")
	}
	return le, named, nil
}

// item checks one item: a net amount in the invoice's currency with its
// minor-unit digits, more than zero, on an account postable in the legal
// entity. Its tax code and jurisdiction are checked with the tax
// (outputTax).
func (e *Endpoints) item(ctx context.Context, le tenancy.Entity, code string, exp, i int, it ItemInput) (Item, error) {
	field := fmt.Sprintf("items[%d]", i)
	if it.Net.Currency != code {
		return Item{}, problem.Invalid("receivables.currency_mismatch", field+".net_amount.currency", "Every amount of an invoice is in its currency, "+code+".")
	}
	net, err := currency.ParseAmount(it.Net.Value, code, exp, field+".net_amount.amount")
	if err != nil {
		return Item{}, fmt.Errorf("receivables: net amount of item %d: %w", i+1, err)
	}
	if net <= 0 {
		return Item{}, problem.Invalid("receivables.amount_not_positive", field+".net_amount.amount",
			"An item's net amount is more than zero: the kind of the document gives its direction.")
	}
	ok, err := e.Accounts.IsPostable(ctx, le.ID, it.AccountID)
	if err != nil {
		return Item{}, fmt.Errorf("receivables: account of item %d: %w", i+1, err)
	}
	if !ok {
		return Item{}, problem.Invalid("receivables.account_not_postable", field+".account_id", "The account cannot be posted in this legal entity.")
	}
	return Item{ItemNo: int32(i + 1), Description: it.Description, AccountID: it.AccountID, Net: net, TaxCode: it.TaxCode,
		TaxJurisdiction: it.TaxJurisdiction, GoodsType: it.GoodsType, GTIN: it.GTIN, CostCenterID: it.CostCenterID, ProfitCenterID: it.ProfitCenterID,
		ItemKey: it.ItemKey}, nil
}

// assignments checks the items' centers against the ledger as the posting
// will on the invoice's posting date, else its invoice date (ADR-0050 §6):
// an item without a cost center takes its account's default. The posting
// checks them again.
func (e *Endpoints) assignments(ctx context.Context, in Input, c checked) error {
	items := make([]ledger.ItemAssignment, len(c.items))
	for i, it := range c.items {
		items[i] = ledger.ItemAssignment{Index: i, AccountID: it.AccountID, CostCenterID: it.CostCenterID, ProfitCenterID: it.ProfitCenterID}
	}
	date := in.InvoiceDate
	if in.PostingDate != nil {
		date = *in.PostingDate
	}
	// The ledger's refusal names the items' own fields (items[i].…).
	if err := e.Accounts.CheckAssignments(ctx, c.le.ID, date, items, true); err != nil {
		return fmt.Errorf("receivables: check the items' assignments: %w", err)
	}
	return nil
}

// givenTax sets the tax of each item whose tax its input gives
// (ItemInput.Tax), in place of what its code gives. Only a credit memo
// or debit memo entered from a source document and naming the document it
// corrects gives a tax: a credit memo request's credit (T85d), whose
// items' taxes are shares of the tax that invoice bore, and the
// additional tax invoice restoring a cancelled credit (V307b), which
// gives back the tax the credit memo took off, at its rate. The tax is
// zero or more, and zero on an item without a tax code; such a debit memo
// gives every coded item's tax. Anything else is a caller's error, not a
// client's: the API's request cannot give a tax.
func givenTax(in Input, items []Item) error {
	linked := in.Source != nil && in.Kind == KindDebitMemo && in.ReferenceInvoiceID != nil
	for i, it := range in.Items {
		if it.Tax == nil {
			if linked && it.TaxCode != nil { // such a memo bears what it is given (given), never a tax left at zero unasked
				return fmt.Errorf("receivables: item %d of a debit memo entered from a source document for the document it corrects gives no tax", i+1)
			}
			continue
		}
		if in.Source == nil || in.Kind == KindInvoice || in.Kind == "" || in.ReferenceInvoiceID == nil {
			return fmt.Errorf("receivables: item %d gives its tax, which only a memo entered from a source document for the document it corrects does", i+1)
		}
		if *it.Tax < 0 || it.TaxCode == nil && *it.Tax != 0 {
			return fmt.Errorf("receivables: item %d gives a tax of %d minor units, which its tax code cannot bear", i+1, *it.Tax)
		}
		items[i].Tax = *it.Tax
	}
	return nil
}
