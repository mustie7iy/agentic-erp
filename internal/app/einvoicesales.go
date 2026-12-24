package app

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/configuration"
	"github.com/mustie7iy/agentic-erp/internal/einvoicing"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
	"github.com/mustie7iy/agentic-erp/internal/taxfiling"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// einvoiceSales gives the einvoicing context the posted customer
// documents it renders (ADR-0061 §9, As built E2) over the published
// APIs of receivables (the document), the ledger (its tax codes'
// categories and rates, and its entry's tax items), tenancy and the
// configuration (the company and its postal address), tax filing (its
// FTA registration's number) and partner (the customer), each in the
// request's transaction, so einvoicing imports none of them.
type einvoiceSales struct{ keys *fieldcrypt.Keyring }

// einvoiceFinality gives receivables whether a customer document's
// e-invoice is final (einvoicing's published Final; ADR-0061 As built
// A005): receivables declares the port, einvoicing stays a leaf no
// context imports.
type einvoiceFinality struct{}

func (einvoiceFinality) Final(ctx context.Context, customerDocument uuid.UUID) (bool, error) {
	return einvoicing.Final(ctx, customerDocument)
}

// uaeAuthority is the authority of the registration a UAE tax invoice
// names (the UAE pack's FTA registration, T61g).
const uaeAuthority = "FTA"

// Issued lists the company's posted invoices, credit memos and
// additional tax invoices (V307b) dated in the period (receivables' published IssuedInvoices) and, where its
// down payment rule issues a tax invoice for an advance, its advances
// received in it (ReceivedAdvances; As built A005), by date.
func (einvoiceSales) Issued(ctx context.Context, company uuid.UUID, from, to time.Time) ([]einvoicing.Issued, error) {
	docs, err := receivables.IssuedInvoices(ctx, company, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]einvoicing.Issued, len(docs))
	for i, d := range docs {
		out[i] = einvoicing.Issued{ID: d.ID, Number: d.Number, Kind: d.Kind, IssueDate: d.InvoiceDate, CustomerID: d.CustomerID, Currency: d.Currency,
			Exponent: d.Exponent, Gross: d.Gross}
	}
	rule, err := advanceRule(ctx, company)
	if err != nil || rule == "" {
		return out, err
	}
	advances, err := receivables.ReceivedAdvances(ctx, company, from, to)
	for _, a := range advances {
		out = append(out, einvoicing.Issued{ID: a.ID, Number: a.Number, Kind: einvoicing.SaleDownPayment, IssueDate: a.ReceivedOn,
			CustomerID: a.CustomerID, Currency: a.Currency, Exponent: a.Exponent, Gross: a.Amount})
	}
	return out, err
}

// Hold holds the customer document FOR SHARE and returns its status
// (receivables.HoldInvoice).
func (einvoiceSales) Hold(ctx context.Context, id uuid.UUID) (string, error) {
	return receivables.HoldInvoice(ctx, id)
}

// advanceRule is how the company's down payment rule shows advances on
// the final invoice (config.AdvanceTaxInvoice.FinalInvoice), "" where it
// issues no tax invoice for an advance.
func advanceRule(ctx context.Context, company uuid.UUID) (string, error) {
	le, ok, err := tenancy.Directory{}.Entity(ctx, company)
	if err != nil || !ok {
		return "", err
	}
	doc, _, err := configuration.Settings{}.Document(ctx)
	if err != nil {
		return "", err
	}
	if co := doc.Company(le.Code); co != nil && co.TaxSettings.DownPayments != nil && co.TaxSettings.DownPayments.TaxInvoice != nil {
		return co.TaxSettings.DownPayments.TaxInvoice.FinalInvoice, nil
	}
	return "", nil
}

// Sale is the customer invoice or credit memo, else the down payment,
// with the id (found false for neither).
func (s einvoiceSales) Sale(ctx context.Context, id uuid.UUID) (einvoicing.Sale, bool, error) {
	v, err := receivables.GetInvoice(ctx, id)
	if err != nil {
		if problem.From(err).Status == http.StatusNotFound {
			return s.advanceSale(ctx, id)
		}
		return einvoicing.Sale{}, false, err
	}
	le, ok, err := tenancy.Directory{}.Entity(ctx, v.LegalEntityID)
	if err != nil || !ok {
		return einvoicing.Sale{}, false, err
	}
	// The buyer is the party sold to, its customer unless another pays it,
	// as before the payer was split off (ADR-0067 As built V251 billing:
	// a question for the tax adviser).
	out := einvoicing.Sale{ID: v.ID, Number: v.DocumentNumber, Kind: v.Kind, Status: v.Status, CompanyID: v.LegalEntityID, CustomerID: v.SoldTo(),
		IssueDate: v.InvoiceDate, DueDate: v.NetDueDate, Currency: v.Currency, Exponent: v.Exponent, Net: v.Net, Tax: v.Tax, Gross: v.Gross,
		ReferenceNumber: v.ReferenceInvoiceNumber, SourceID: v.SourceDocumentID, SourceNumber: v.SourceDocumentNumber,
		LocalCurrency: le.LocalCurrency, Location: le.CountryCode}
	if out.Lines, err = saleLines(ctx, v, le.Code); err != nil {
		return einvoicing.Sale{}, false, err
	}
	if v.EntryID != nil {
		if out.LocalTax, out.LocalCodes, err = localTax(ctx, *v.EntryID); err != nil {
			return einvoicing.Sale{}, false, err
		}
		entry, err := ledger.GetEntry(ctx, *v.EntryID)
		if err != nil {
			return einvoicing.Sale{}, false, fmt.Errorf("app: e-invoice sale %s: entry %s: %w", id, *v.EntryID, err)
		}
		out.Rate = entry.RateTCLC // BTAE-04 of a document not in AED (ADR-0061 As built A001)
	}
	if out.AdvanceRule, err = advanceRule(ctx, v.LegalEntityID); err != nil {
		return einvoicing.Sale{}, false, err
	}
	if out.AdvanceRule == "" || v.Kind != receivables.KindInvoice {
		return out, true, nil
	}
	cleared, err := receivables.ClearedAdvances(ctx, v.ID, false)
	if err != nil {
		return einvoicing.Sale{}, false, err
	}
	if out.Advances, err = advancesOf(ctx, cleared, true); err != nil {
		return einvoicing.Sale{}, false, err
	}
	return out, true, nil
}

// Advances are the advances cleared against the invoice, read under its
// row lock (receivables.ClearedAdvances), without their amounts in the
// company's currency, which the comparison they serve does not need.
func (einvoiceSales) Advances(ctx context.Context, invoice uuid.UUID) ([]einvoicing.Advance, error) {
	cleared, err := receivables.ClearedAdvances(ctx, invoice, true)
	if err != nil {
		return nil, err
	}
	return advancesOf(ctx, cleared, false)
}

// advancesOf are the clearings as the e-invoice reads them and, with
// local, each one's base and tax in the company's currency, as its entry
// posted them (the clearing's output tax items, magnitudes).
func advancesOf(ctx context.Context, cleared []receivables.ClearedAdvance, local bool) ([]einvoicing.Advance, error) {
	out := make([]einvoicing.Advance, len(cleared))
	for i, c := range cleared {
		out[i] = einvoicing.Advance{Number: c.DownPayment, Date: c.ReceivedOn, TaxCode: deref(c.TaxCode), Amount: c.Amount, Tax: c.Tax}
		if !local {
			continue
		}
		_, codes, err := localTax(ctx, c.EntryID)
		if err != nil {
			return nil, err
		}
		l := codes[out[i].TaxCode]
		out[i].LocalBase, out[i].LocalTax = l.Base, l.Tax
	}
	return out, nil
}

// advanceSale is a received down payment as its tax invoice renders it
// (ADR-0061 As built A005): one line, its amount net of tax under its
// code, dated and due on its receipt's posting date, its VAT in the
// company's currency as the receipt's entry posted it; found false for
// no down payment with the id. One not received is answered with its
// status, which the render refuses.
func (s einvoiceSales) advanceSale(ctx context.Context, id uuid.UUID) (einvoicing.Sale, bool, error) {
	d, err := receivables.GetDownPayment(ctx, id)
	if err != nil {
		if problem.From(err).Status == http.StatusNotFound {
			return einvoicing.Sale{}, false, nil
		}
		return einvoicing.Sale{}, false, err
	}
	le, ok, err := tenancy.Directory{}.Entity(ctx, d.LegalEntityID)
	if err != nil || !ok {
		return einvoicing.Sale{}, false, err
	}
	out := einvoicing.Sale{ID: d.ID, Number: d.DocumentNumber, Kind: einvoicing.SaleDownPayment, Status: d.Status, CompanyID: d.LegalEntityID,
		CustomerID: d.CustomerID, Currency: d.Currency, Exponent: d.Exponent, Net: d.Amount - d.TaxAmount, Tax: d.TaxAmount, Gross: d.Amount,
		LocalCurrency: le.LocalCurrency, Location: le.CountryCode}
	if out.AdvanceRule, err = advanceRule(ctx, d.LegalEntityID); err != nil {
		return einvoicing.Sale{}, false, err
	}
	if d.EntryID == nil || d.PostingDate == nil || (d.Status != receivables.DownPaymentReceived && d.Status != receivables.DownPaymentCleared) {
		return out, true, nil // requested, cancelled or reversed: refused by its status
	}
	out.Status, out.IssueDate, out.DueDate = "posted", *d.PostingDate, d.PostingDate
	text := "Advance payment " + d.DocumentNumber
	if d.Reference != nil {
		text += ", " + *d.Reference
	}
	line := einvoicing.SaleLine{No: 1, Description: text, Net: out.Net, Tax: out.Tax}
	if err := codeOf(ctx, &line, d.LegalEntityID, le.Code, deref(d.TaxCode), *d.PostingDate); err != nil {
		return einvoicing.Sale{}, false, err
	}
	out.Lines = []einvoicing.SaleLine{line}
	if out.LocalTax, out.LocalCodes, err = localTax(ctx, *d.EntryID); err != nil {
		return einvoicing.Sale{}, false, err
	}
	entry, err := ledger.GetEntry(ctx, *d.EntryID)
	if err != nil {
		return einvoicing.Sale{}, false, fmt.Errorf("app: e-invoice of down payment %s: entry %s: %w", d.DocumentNumber, *d.EntryID, err)
	}
	out.Rate = entry.RateTCLC
	return out, true, nil
}

// codeOf gives an advance's line its tax code's category and rate on the
// day and the exemption reason the company's configuration names for it,
// as saleLines gives an invoice's items.
func codeOf(ctx context.Context, l *einvoicing.SaleLine, company uuid.UUID, companyCode, taxCode string, day time.Time) error {
	exemptions, err := exemptionReasons(ctx, companyCode)
	if err != nil {
		return err
	}
	c, _, err := (ledger.Accounts{}).TaxCode(ctx, company, taxCode, day)
	if err != nil {
		return err
	}
	coded(l, taxCode, c, exemptions)
	return nil
}

// coded gives the line the tax code, its category, its rate when it has
// one component, and its exemption reason.
func coded(l *einvoicing.SaleLine, taxCode string, c ledger.TaxCode, exemptions map[string]string) {
	l.TaxCode, l.Category, l.Exemption = taxCode, c.Category, exemptions[taxCode]
	if len(c.Components) == 1 {
		l.Percent = c.Components[0].RatePct
	}
}

// saleLines are the document's items with their codes' categories and
// rates on its tax date (its invoice date unless billing gave a date of
// supply, V294), the rates its tax was posted at, each code read once, and the exemption reason the
// company's configuration names for an exempt code (IBT-186, config
// TaxCode.ExemptionReason; ADR-0061 As built V029).
func saleLines(ctx context.Context, v receivables.Invoice, company string) ([]einvoicing.SaleLine, error) {
	exemptions, err := exemptionReasons(ctx, company)
	if err != nil {
		return nil, err
	}
	codes := map[string]ledger.TaxCode{}
	out := make([]einvoicing.SaleLine, len(v.Items))
	for i, it := range v.Items {
		l := einvoicing.SaleLine{No: it.ItemNo, Net: it.Net, Tax: it.Tax}
		if it.Description != nil {
			l.Description = *it.Description
		}
		if it.GoodsType != nil && it.GTIN != nil { // both or neither (customer_invoice_item_reverse_charge)
			l.GoodsType, l.GTIN = *it.GoodsType, *it.GTIN
		}
		if it.TaxCode != nil {
			c, ok := codes[*it.TaxCode]
			if !ok {
				if c, _, err = (ledger.Accounts{}).TaxCode(ctx, v.LegalEntityID, *it.TaxCode, v.TaxDate); err != nil {
					return nil, err
				}
				codes[*it.TaxCode] = c // a code without a rate that day is the zero TaxCode: no category, which the rules name
			}
			coded(&l, *it.TaxCode, c, exemptions)
		}
		out[i] = l
	}
	return out, nil
}

// exemptionReasons are the exemption reason codes the active
// configuration names for the company's tax codes, by code. Seller reads
// the active configuration too: a second read of one row in the request's
// transaction per render, accepted rather than widen einvoicing's Sales
// interface to carry the document between them.
func exemptionReasons(ctx context.Context, company string) (map[string]string, error) {
	doc, _, err := configuration.Settings{}.Document(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if co := doc.Company(company); co != nil {
		for _, t := range co.TaxCodes {
			if t.ExemptionReason != "" {
				out[t.Code] = t.ExemptionReason
			}
		}
	}
	return out, nil
}

// localTax is the VAT the entry's output tax items carry in the company's
// currency, as the posting converted it, in all and per code (its base
// once, the first component's; its tax over its components), as
// magnitudes: bounded, as the entry's tax lines in that currency balance
// against its receivable line, a bigint.
func localTax(ctx context.Context, entry uuid.UUID) (money.Minor, map[string]einvoicing.LocalAmounts, error) {
	items, err := (ledger.TaxItems{}).Of(ctx, entry)
	var lc money.Minor
	codes := map[string]einvoicing.LocalAmounts{}
	for _, t := range items {
		if t.Direction == "output" {
			lc += t.TaxLC // bounded by the entry's receivable line (above)
			c, seen := codes[t.Code]
			if !seen {
				c.Base = t.BaseLC.Abs()
			}
			c.Tax += t.TaxLC.Abs() // bounded likewise
			codes[t.Code] = c
		}
	}
	return lc, codes, err
}

func (s einvoiceSales) Seller(ctx context.Context, company uuid.UUID, day time.Time) (einvoicing.Seller, error) {
	le, ok, err := tenancy.Directory{}.Entity(ctx, company)
	if err != nil || !ok {
		return einvoicing.Seller{}, err
	}
	out := einvoicing.Seller{Company: einvoicing.Company{ID: le.ID, Code: le.Code, Name: le.Name}}
	doc, _, err := configuration.Settings{}.Document(ctx)
	if err != nil {
		return einvoicing.Seller{}, err
	}
	if co := doc.Company(le.Code); co != nil {
		if a := co.PostalAddress; a != nil {
			out.Address = &einvoicing.Address{Line1: a.Line1, Line2: a.Line2, City: a.City, PostalCode: a.PostalCode, Subentity: a.Region, Country: a.CountryCode}
		}
		out.Legal = legalOf(co.LegalRegistration)
		out.Account = co.HouseBank.IBAN // IBT-084: customers pay the main house bank (ADR-0061 As built A001)
	}
	out.TRN, out.Member, _, err = taxfiling.InvoiceNumbers{Keys: s.keys}.Number(ctx, company, uaeAuthority, day) // none: TRN "", which the rules name
	return out, err
}

// legalOf is the company's or a customer's legal registration as an
// e-invoice names it (ADR-0061 As built A001, A002); nil for none.
func legalOf(r *config.LegalRegistration) *einvoicing.Legal {
	if r == nil {
		return nil
	}
	return &einvoicing.Legal{ID: r.Identifier, Type: r.Type, Agency: r.Agency()}
}

func (s einvoiceSales) Buyer(ctx context.Context, customer uuid.UUID, day time.Time) (einvoicing.Buyer, bool, error) {
	p, ok, err := partner.InvoiceParties{Keys: s.keys}.Party(ctx, customer, partner.UAETaxRegistration, day)
	if err != nil || !ok {
		return einvoicing.Buyer{}, false, err
	}
	out := einvoicing.Buyer{Number: p.Number, Name: p.Name, TRN: p.TaxID, Legal: legalOf(p.Legal), Blocked: p.Blocked}
	if a := p.Address; a != nil {
		out.Address = &einvoicing.Address{Line1: a.Line1, Line2: deref(a.Line2), City: a.City, PostalCode: deref(a.PostalCode),
			Subentity: deref(a.Region), Country: a.CountryCode}
	}
	return out, true, nil
}

func (s einvoiceSales) Customers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]einvoicing.CustomerName, error) {
	named, err := partner.Payees{Keys: s.keys}.Names(ctx, ids)
	out := make(map[uuid.UUID]einvoicing.CustomerName, len(named))
	for id, n := range named {
		out[id] = einvoicing.CustomerName{Number: n.Number, Name: n.Name}
	}
	return out, err
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
