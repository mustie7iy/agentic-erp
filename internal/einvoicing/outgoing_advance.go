package einvoicing

import (
	"context"
	"fmt"
	"maps"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The tax invoice of an advance and the final invoice after it (As built
// A005; packs/ae/TAX-PENDING-A005.md, unsigned). Where the company's down
// payment rule issues a tax invoice for an advance taxed at receipt
// (config.AdvanceTaxInvoice, its country pack's), a received down payment
// is rendered as a tax invoice (380) of one line, and the final invoice's
// e-invoice cites each advance cleared against it (IBG-03: its tax
// invoice's number and date) and shows them as the rule says: balance
// (the Ministry of Finance's e-invoicing guidelines v2.1, Appendix 5
// §17.1-§17.1.1: only what the advances left, each line of an advance's
// tax code reduced by its share, no paid amount) or paid_amount (§12.2
// items 9-10: the whole supply, the advances as the paid amount,
// IBT-113). Without a rule nothing changes.

// adjusted is a final invoice as its e-invoice states it under the
// advance rule: the sale, its paid amount, the advances' tax invoices it
// cites, and what keeps the advances from being shown.
type adjusted struct {
	sale    Sale
	prepaid money.Minor
	cited   []Cited
	found   []Finding
}

// withAdvances applies the advance rule to an invoice with advances
// cleared against it; any other sale is as it is.
func withAdvances(s Sale) adjusted {
	out := adjusted{sale: s}
	if s.Kind != saleInvoice || s.AdvanceRule == "" || len(s.Advances) == 0 {
		return out
	}
	seen := map[string]bool{}
	for _, a := range s.Advances {
		if !seen[a.Number] {
			seen[a.Number] = true
			date := a.Date
			out.cited = append(out.cited, Cited{Number: a.Number, Date: &date})
		}
	}
	if s.AdvanceRule == config.AdvancePaidAmount {
		for _, a := range s.Advances {
			out.prepaid += a.Amount // bounded by the invoice's gross (receivables.clearing_exceeds_invoice)
		}
		return out
	}
	out.sale, out.found = balance(s)
	return out
}

// codeAdvance is what the advances cleared under one tax code took: base
// and tax, in the document's and the company's currency.
type codeAdvance struct{ base, tax, localBase, localTax money.Minor }

// balance is the final invoice less the advances cleared against it: per
// tax code, their base and tax shared out over the invoice's lines of
// that code by the lines' net amounts and tax (money.ShareOut), so each
// line keeps its VAT treatment (§17.1.1) and the parts add up exactly;
// the totals and the amounts in the company's currency less theirs. An
// advance under a code the invoice cannot take it from is a finding, the
// sale then as it is.
func balance(s Sale) (Sale, []Finding) {
	byCode := map[string]codeAdvance{}
	var codes []string
	for _, a := range s.Advances {
		c, ok := byCode[a.TaxCode]
		if !ok {
			codes = append(codes, a.TaxCode)
		}
		// Each part is bounded by the invoice's (the clearings never exceed its gross).
		c.base, c.tax, c.localBase, c.localTax = c.base+a.Amount-a.Tax, c.tax+a.Tax, c.localBase+a.LocalBase, c.localTax+a.LocalTax
		byCode[a.TaxCode] = c
	}
	out := s
	out.Lines = append([]SaleLine(nil), s.Lines...)
	out.LocalCodes = maps.Clone(s.LocalCodes)
	var found []Finding
	for _, code := range codes {
		c := byCode[code]
		if f := deduct(&out, code, c); f != nil {
			found = append(found, *f)
			continue
		}
		out.Net, out.Tax, out.Gross = out.Net-c.base, out.Tax-c.tax, out.Gross-c.base-c.tax
		out.LocalTax = out.LocalTax.Abs() - c.localTax
		if l, ok := out.LocalCodes[code]; ok {
			out.LocalCodes[code] = LocalAmounts{Base: l.Base - c.localBase, Tax: l.Tax - c.localTax}
		}
	}
	if found != nil {
		return s, found
	}
	return out, nil
}

// deduct takes the advances of one code from the sale's lines of that
// code, or says why it cannot: no line of the code, or less net or tax on
// them than the advances took.
func deduct(s *Sale, code string, c codeAdvance) *Finding {
	var at []int
	var nets, taxes []money.Minor
	for i, l := range s.Lines {
		if l.TaxCode == code {
			at, nets, taxes = append(at, i), append(nets, l.Net), append(taxes, l.Tax)
		}
	}
	net, errNet := money.Sum(nets...)
	tax, errTax := money.Sum(taxes...)
	baseShares, taxShares := money.ShareOut(c.base, nets), money.ShareOut(c.tax, taxes)
	switch {
	case len(at) == 0, errNet != nil, errTax != nil, c.base > net, c.tax > tax, c.base > 0 && baseShares == nil, c.tax > 0 && taxShares == nil:
		return &Finding{Rule: "einvoicing.pint_ae.advance", Term: "IBG-25", Message: fmt.Sprintf(
			"the advances cleared under tax code %s (%s net, %s VAT) cannot be taken from the invoice's lines of that code (%s net, %s VAT): "+
				"the final invoice states only what they left, its lines keeping their VAT treatment", quoted(code),
			c.base.Plain(s.Exponent), c.tax.Plain(s.Exponent), net.Plain(s.Exponent), tax.Plain(s.Exponent))}
	}
	for k, i := range at {
		if baseShares != nil {
			s.Lines[i].Net -= baseShares[k]
		}
		if taxShares != nil {
			s.Lines[i].Tax -= taxShares[k]
		}
	}
	return nil
}

// Final says whether a customer document's e-invoice is valid, and so
// final, issued to the customer and the tax authority (receivables'
// EInvoices port: a final invoice's advances are not cleared or reset
// once its e-invoice states them, As built A005, and the invoice is
// corrected by a credit memo, not reversed, ADR-0063 As built V001). An
// invalid e-invoice was never issued.
func Final(ctx context.Context, customerDocument uuid.UUID) (bool, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return false, err
	}
	o, found, err := outgoingOf(ctx, tx, customerDocument)
	return found && o.Status == StatusValid, err
}
