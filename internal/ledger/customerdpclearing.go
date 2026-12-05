package ledger

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A customer's down payment cleared against a final invoice (ADR-0037 As
// built V005; SAP F-39, from memory), whole or in part: one transfer
// entry debits the open special G/L item, which it clears, credits what
// stays open of it as a new special item, debits back the output tax the
// cleared part bore, since the invoice charges the whole tax, and credits
// the customer's ordinary account with the part cleared, tax included:
// an open item with the invoice's terms that nets against the invoice
// when the customer pays. Every amount is at the down payment's booked
// rate, so the transfer has no exchange difference.

// CustomerDownPaymentClearing is a clearing of a customer's down payment.
type CustomerDownPaymentClearing struct {
	LegalEntityID uuid.UUID
	CustomerID    uuid.UUID
	// DownPayment is the open special G/L item: the receipt entry's, or
	// the residual the latest clearing in force left. Received is the
	// entry that received the down payment and Cleared the earlier
	// clearings' entries still in force (LineNo unused): what of its tax
	// is left to take back.
	DownPayment ItemRef
	Received    ItemRef
	Cleared     []ItemRef
	// Invoice is the final invoice's customer item, whose account and
	// terms the credit takes.
	Invoice ItemRef
	// Amount is what is cleared, tax included, and Tax the output tax of
	// it taken back: all that is left when Amount is all that is left.
	Amount, Tax      money.Minor
	Currency         string
	DocumentType     string
	PostingDate      time.Time
	Reference        *string
	HeaderText       *string
	SourceContext    string
	SourceDocumentID uuid.UUID
}

// ClearedDownPayment is a clearing's entry and the special item it left
// open, nil when it cleared the down payment whole.
type ClearedDownPayment struct {
	Entry    Entry
	Residual *ItemRef
}

// downPaymentTaxLeft is what is left of a down payment's tax item: its
// account, code, jurisdiction and number in the receiving entry, and the
// base and tax not taken back yet, positive (the tax's group currency
// from the tax lines, which items do not carry). exists is false for a
// down payment received without a tax code.
type downPaymentTaxLeft struct {
	account        *uuid.UUID
	code, region   *string
	itemNo         int32
	baseTC, baseLC money.Minor
	tc, lc, gc     money.Minor
	exists         bool
}

// ClearCustomerDownPayment posts the transfer that clears the customer's
// down payment, whole or in part, against the final invoice and clears
// the special item with it. The down payment and the invoice are read
// under their entries' locks (loadItems): a special item cleared meanwhile
// is refused (409 ledger.item_already_cleared).
func (p Postings) ClearCustomerDownPayment(ctx context.Context, in CustomerDownPaymentClearing) (ClearedDownPayment, error) {
	tx, actor, err := reqctx.Request(ctx)
	if err != nil {
		return ClearedDownPayment{}, err
	}
	e := p.endpoints()
	le, err := e.legalEntity(ctx, in.LegalEntityID, "legal_entity_id")
	if err != nil {
		return ClearedDownPayment{}, err
	}
	items, err := loadItems(ctx, tx, []ItemRef{in.DownPayment, in.Invoice})
	if err != nil {
		return ClearedDownPayment{}, err
	}
	if err := checkCustomerClearing(in, items); err != nil {
		return ClearedDownPayment{}, err
	}
	left, err := taxLeft(ctx, tx, in.Received, in.Cleared)
	if err != nil {
		return ClearedDownPayment{}, err
	}
	lines, taxItems, err := customerClearingLines(in, items, left)
	if err != nil {
		return ClearedDownPayment{}, err
	}
	if err := notBeforeItems(items[:1], in.PostingDate, "posting_date"); err != nil {
		return ClearedDownPayment{}, err
	}
	if err := e.checkAccounts(ctx, tx, le.ID, lines, false); err != nil {
		return ClearedDownPayment{}, err
	}
	return postCustomerClearing(ctx, tx, actor, e, clearingPosting{le: le, in: in, items: items, lines: lines, taxItems: taxItems})
}

// clearingPosting is a checked clearing: its company, the down payment
// and the invoice, the lines and the tax item shares.
type clearingPosting struct {
	le       tenancy.Entity
	in       CustomerDownPaymentClearing
	items    []item
	lines    []Line
	taxItems []sourcedTaxItem
}

// postCustomerClearing posts the transfer with the invoice's terms on its
// credit and clears the down payment with it.
func postCustomerClearing(ctx context.Context, tx pgx.Tx, actor reqctx.Principal, e *Endpoints, c clearingPosting) (ClearedDownPayment, error) {
	in, items, lines := c.in, c.items, c.lines
	ledgers, err := itemLedgers(ctx, tx, items[:1])
	if err != nil {
		return ClearedDownPayment{}, err
	}
	terms, err := itemTerms(ctx, tx, []ItemRef{in.Invoice})
	if err != nil {
		return ClearedDownPayment{}, err
	}
	dp := items[0]
	entry, err := e.post(ctx, tx, actor, draft{entity: c.le, ledgers: ledgers, documentType: in.DocumentType, documentDate: in.PostingDate,
		postingDate: in.PostingDate, sourcedItems: c.taxItems, currencyTC: in.Currency, currencyLC: dp.currencyLC, currencyGC: dp.currencyGC,
		rateTCLC: dp.rateTCLC, rateLCGC: dp.rateLCGC, reference: in.Reference, headerText: in.HeaderText, sourceContext: in.SourceContext,
		sourceDocumentID: &in.SourceDocumentID, lines: lines})
	if err != nil {
		return ClearedDownPayment{}, err
	}
	if err := keepTerms(ctx, tx, entry, terms[in.Invoice]); err != nil {
		return ClearedDownPayment{}, err
	}
	id, err := clearWithEntry(ctx, tx, actor, in.LegalEntityID, in.PostingDate, entry, items[:1], leadingLines(1))
	if err != nil {
		return ClearedDownPayment{}, err
	}
	out := ClearedDownPayment{Entry: entry}
	if lines[1].SpecialGL != nil {
		out.Residual = &ItemRef{FiscalYear: entry.FiscalYear, EntryID: entry.ID, LineNo: 2}
	}
	return out, errors.Join(
		audit.Add(ctx, audit.Entry{Action: "ledger.journal_entry.post", ObjectType: "ledger.journal_entry", ObjectID: entry.ID, Outcome: "succeeded",
			Detail: map[string]any{"document_number": entry.DocumentNumber, "fiscal_year": entry.FiscalYear, "lines": len(lines),
				"source_context": entry.SourceContext}}),
		audit.Add(ctx, audit.Entry{Action: "ledger.clearing.create", ObjectType: "ledger.clearing", ObjectID: id, Outcome: "succeeded",
			Detail: map[string]any{"items": 1, "clearing_entry_id": entry.ID, "document_number": entry.DocumentNumber}}))
}

// checkCustomerClearing requires the first item to be an open down
// payment of the customer (special G/L A) that the shared item check
// passes, in the clearing's currency, and the second the customer's own
// item on a customer reconciliation account of the legal entity in that
// currency: the invoice's, open or not.
func checkCustomerClearing(in CustomerDownPaymentClearing, items []item) error {
	dp, invoice := items[0], items[1]
	if dp.found && dp.recon && (dp.special == nil || *dp.special != SpecialDownPayment || dp.partner == nil || *dp.partner != in.CustomerID) {
		return problem.Unprocessable("ledger.not_a_down_payment", "The item is not a down payment of the customer (special G/L A).",
			problem.FieldError{Field: "down_payment", Code: "not_a_down_payment", Message: "a down payment of the invoice's customer"})
	}
	plain := dp
	plain.special = nil // the shared check refuses special items: here it is the point
	if err := checkItem(0, plain, &in.LegalEntityID, uuid.Nil, problem.FieldError{Field: "down_payment", Code: "not_an_open_item",
		Message: "a down payment of the invoice's customer"}); err != nil {
		return err
	}
	if !invoice.found || !invoice.recon || invoice.special != nil || invoice.partner == nil || *invoice.partner != in.CustomerID ||
		invoice.legalEntity != in.LegalEntityID {
		return problem.Unprocessable("ledger.not_the_customers_item", "The invoice's item is not the customer's own on a customer reconciliation account.",
			problem.FieldError{Field: "invoice", Code: "not_the_customers_item", Message: "the final invoice's customer item"})
	}
	if dp.currency != in.Currency || invoice.currency != in.Currency {
		return problem.Unprocessable("ledger.mixed_items", "The down payment and the invoice are both in the clearing's currency, "+in.Currency+".")
	}
	return nil
}

// DownPaymentTaxLeft is what is left of a customer down payment's output
// tax in the company's currency as booked, positive: the tax item of the
// entry that received it, received, less what the clearings in force,
// whose entries cleared names (LineNo unused), took back of it; zero for
// one received without a tax code. The credit exposure counts a received
// advance at the gross amount received with it (ADR-0063 As built A011),
// from the computation a clearing takes the tax back by (taxLeft). The
// entries are the caller's to name: their tax items never change, so the
// answer depends on nothing else. Company access is the caller's to
// check, as it holds the down payment that names the entries; the
// tenant's is the transaction's (row-level security).
func (TaxItems) DownPaymentTaxLeft(ctx context.Context, received ItemRef, cleared []ItemRef) (money.Minor, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return 0, err
	}
	left, err := taxLeft(ctx, tx, received, cleared)
	return left.lc, err
}

// taxLeft reads the down payment's tax item from the entry that received
// it (one: its code has a single component, ReceiveDownPayment; codes of
// several would need one row each here), less what the clearings in force,
// cleared, took back of its base and tax: a
// zero-rated or exempt down payment, or one whose tax rounded to nothing,
// has an item with a base and no tax line, and its base is taken back too.
func taxLeft(ctx context.Context, tx pgx.Tx, received ItemRef, cleared []ItemRef) (downPaymentTaxLeft, error) {
	years, entries := []int16{received.FiscalYear}, []uuid.UUID{received.EntryID}
	for _, c := range cleared {
		years, entries = append(years, c.FiscalYear), append(entries, c.EntryID)
	}
	var left downPaymentTaxLeft
	err := tx.QueryRow(ctx, `SELECT i.account_id, i.code, i.jurisdiction, -sum(i.base_tc), -sum(i.base_lc), -sum(i.tax_tc), -sum(i.tax_lc),
			(SELECT -coalesce(sum(l.amount_gc), 0) FROM ledger.journal_line l JOIN ledger.ledger g ON g.tenant_id = l.tenant_id AND g.id = l.ledger_id
			 AND g.is_leading WHERE (l.fiscal_year, l.journal_entry_id) IN (SELECT * FROM unnest($1::smallint[], $2::uuid[])) AND l.tax_code IS NOT NULL
			 AND l.special_gl IS NULL),
			(SELECT min(r.item_no) FROM ledger.tax_item r WHERE r.fiscal_year = $4 AND r.journal_entry_id = $3)
		FROM ledger.tax_item i WHERE (i.fiscal_year, i.journal_entry_id) IN (SELECT * FROM unnest($1::smallint[], $2::uuid[]))
		GROUP BY i.account_id, i.code, i.jurisdiction`, years, entries, received.EntryID, received.FiscalYear).Scan(
		&left.account, &left.code, &left.region, &left.baseTC, &left.baseLC, &left.tc, &left.lc, &left.gc, &left.itemNo)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return downPaymentTaxLeft{}, nil // received without a tax code
	case err != nil:
		return downPaymentTaxLeft{}, fmt.Errorf("ledger: the tax left of down payment entry %s: %w", received.EntryID, err)
	}
	left.exists = true
	return left, nil
}

// customerClearingLines are the transfer's lines: the down payment's
// offset first (clearWithEntry clears it with line 1), what stays open of
// it, the tax taken back and the customer's credit, which balances them
// in every currency; and the tax item the tax line reverses a share of.
func customerClearingLines(in CustomerDownPaymentClearing, items []item, left downPaymentTaxLeft) ([]Line, []sourcedTaxItem, error) {
	dp := items[0]
	open := -dp.tc // the special item is a credit, net of tax
	net := in.Amount - in.Tax
	whole := net == open
	if in.Amount <= 0 || in.Tax < 0 || in.Tax > left.tc || net <= 0 || net > open || whole && in.Tax != left.tc {
		return nil, nil, problem.Unprocessable("ledger.invalid_down_payment",
			"A clearing takes more than zero of the down payment, at most what is open of it, and of its tax at most what is left, all of it when it takes all.")
	}
	special := SpecialDownPayment
	lines := []Line{{AccountID: dp.account, TC: -dp.tc, LC: -dp.lc, GC: -dp.gc, PartnerID: dp.partner, SpecialGL: &special, Text: in.HeaderText,
		TradingPartnerID: dp.tradingPartner, offsets: true}}
	// What is cleared of the item at its booked rate: all of it, else its
	// share; 0 < net <= open, so each share is in range.
	netLC, netGC := dp.lc, dp.gc
	if !whole {
		netLC, netGC, _ = receiptRate(dp, -net)
		lines = append(lines, Line{AccountID: dp.account, TC: dp.tc + net, LC: dp.lc - netLC, GC: dp.gc - netGC, PartnerID: dp.partner,
			SpecialGL: &special, Text: in.HeaderText, TradingPartnerID: dp.tradingPartner})
	}
	var taxItems []sourcedTaxItem
	var taxLC, taxGC money.Minor
	if in.Tax > 0 {
		taxLC, taxGC = left.lc, left.gc
		if in.Tax != left.tc {
			taxLC, taxGC, _ = receiptRate(item{tc: left.tc, lc: left.lc, gc: left.gc}, in.Tax) // 0 < Tax < left: a share, in range
		}
		lines = append(lines, Line{AccountID: *left.account, TC: in.Tax, LC: taxLC, GC: taxGC, TaxCode: left.code, TaxJurisdiction: left.region,
			Text: in.HeaderText})
	}
	if left.exists {
		// The base taken back: what is left of it with the rest, else the
		// part's net at the item's booked rate.
		baseTC, baseLC := left.baseTC, left.baseLC
		if !whole {
			baseTC, baseLC = net, -netLC
		}
		taxItems = []sourcedTaxItem{{year: in.Received.FiscalYear, entry: in.Received.EntryID, itemNo: left.itemNo, baseTC: baseTC, taxTC: in.Tax,
			baseLC: baseLC, taxLC: taxLC}}
	}
	// The credit balances the lines: the cleared net and its tax, shares
	// of amounts posted, so in range.
	credit := Line{AccountID: items[1].account, TC: -in.Amount, LC: netLC - taxLC, GC: netGC - taxGC, PartnerID: &in.CustomerID,
		Text: in.HeaderText}
	return append(lines, credit), taxItems, nil
}
