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

// uaeAuthority is the authority of the registration a UAE tax invoice
// names (the UAE pack's FTA registration, T61g).
const uaeAuthority = "FTA"

// Issued lists the company's posted invoices and credit memos dated in
// the period (receivables' published IssuedInvoices).
func (einvoiceSales) Issued(ctx context.Context, company uuid.UUID, from, to time.Time) ([]einvoicing.Issued, error) {
	docs, err := receivables.IssuedInvoices(ctx, company, from, to)
	out := make([]einvoicing.Issued, len(docs))
	for i, d := range docs {
		out[i] = einvoicing.Issued{ID: d.ID, Number: d.Number, Kind: d.Kind, IssueDate: d.InvoiceDate, CustomerID: d.CustomerID, Currency: d.Currency,
			Exponent: d.Exponent, Gross: d.Gross}
	}
	return out, err
}

// Hold holds the customer document FOR SHARE and returns its status
// (receivables.HoldInvoice).
func (einvoiceSales) Hold(ctx context.Context, id uuid.UUID) (string, error) {
	return receivables.HoldInvoice(ctx, id)
}

func (s einvoiceSales) Sale(ctx context.Context, id uuid.UUID) (einvoicing.Sale, bool, error) {
	v, err := receivables.GetInvoice(ctx, id)
	if err != nil {
		if problem.From(err).Status == http.StatusNotFound {
			return einvoicing.Sale{}, false, nil
		}
		return einvoicing.Sale{}, false, err
	}
	le, ok, err := tenancy.Directory{}.Entity(ctx, v.LegalEntityID)
	if err != nil || !ok {
		return einvoicing.Sale{}, false, err
	}
	out := einvoicing.Sale{ID: v.ID, Number: v.DocumentNumber, Kind: v.Kind, Status: v.Status, CompanyID: v.LegalEntityID, CustomerID: v.CustomerID,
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
	return out, true, nil
}

// saleLines are the document's items with their codes' categories and
// rates on its date, each code read once, and the exemption reason the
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
				if c, _, err = (ledger.Accounts{}).TaxCode(ctx, v.LegalEntityID, *it.TaxCode, v.InvoiceDate); err != nil {
					return nil, err
				}
				codes[*it.TaxCode] = c // a code without a rate that day is the zero TaxCode: no category, which the rules name
			}
			l.TaxCode, l.Category, l.Exemption = *it.TaxCode, c.Category, exemptions[*it.TaxCode]
			if len(c.Components) == 1 {
				l.Percent = c.Components[0].RatePct
			}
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
