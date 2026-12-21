package einvoicing

import (
	"bytes"
	"encoding/xml"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// AccountingCurrency is the UAE's tax accounting currency (IBT-006): a
// document in another currency states its VAT in it too (IBT-111,
// BTAE-08; ADR-0061 §5 C5).
const AccountingCurrency = "AED"

// accountingCurrency is AccountingCurrency within the package.
const accountingCurrency = AccountingCurrency

// aedExponent is AED's minor-unit digits (ISO 4217: the fils, two; as
// ref.currency seeds it): the VAT and amounts a document states in AED
// (IBT-111, BTAE-08, BTAE-10) are written and read with them whatever the
// document's own currency's digits.
const aedExponent = 2

// RenderPINTAE writes the Document as UBL 2.1 XML in PINT AE's element
// order (ADR-0061 §9, As built E2): an Invoice for a tax invoice, a
// CreditNote for a tax credit note. The XML carries no time of rendering,
// so the same Document renders the same bytes. Only a Document that
// passes Check is rendered for keeping; RenderPINTAE itself checks
// nothing.
func RenderPINTAE(d Document) []byte {
	w := &ublWriter{exp: d.Exponent}
	root, ns, typeTag, lineTag, qtyTag := "Invoice", nsInvoice, "cbc:InvoiceTypeCode", "cac:InvoiceLine", "cbc:InvoicedQuantity"
	if d.Kind == KindTaxCreditNote {
		root, ns, typeTag, lineTag, qtyTag = "CreditNote", nsCreditNote, "cbc:CreditNoteTypeCode", "cac:CreditNoteLine", "cbc:CreditedQuantity"
	}
	w.buf.WriteString(xml.Header)
	w.open(root, "xmlns", ns, "xmlns:cac", nsCAC, "xmlns:cbc", nsCBC)
	w.text("cbc:CustomizationID", d.Customization)
	w.text("cbc:ProfileID", d.Profile)
	w.text("cbc:ProfileExecutionID", d.TransactionType)
	w.text("cbc:ID", d.Number)
	w.optional("cbc:UUID", d.UUID)
	w.text("cbc:IssueDate", d.IssueDate.Format(time.DateOnly))
	if d.DueDate != nil && d.Kind == KindTaxInvoice {
		w.text("cbc:DueDate", d.DueDate.Format(time.DateOnly))
	}
	w.text(typeTag, d.TypeCode)
	w.text("cbc:DocumentCurrencyCode", d.Currency)
	w.optional("cbc:TaxCurrencyCode", d.TaxCurrency)
	w.references(d)
	w.party("cac:AccountingSupplierParty", d.Seller)
	w.party("cac:AccountingCustomerParty", d.Buyer)
	w.delivery(d.Delivery)
	w.open("cac:PaymentMeans")
	w.text("cbc:PaymentMeansCode", d.PaymentMeans)
	if d.PaymentAccount != "" {
		w.open("cac:PayeeFinancialAccount")
		w.text("cbc:ID", d.PaymentAccount)
		w.close("cac:PayeeFinancialAccount")
	}
	w.close("cac:PaymentMeans")
	if x := d.Exchange; x != nil {
		w.open("cac:TaxExchangeRate")
		w.text("cbc:SourceCurrencyCode", x.Source)
		w.text("cbc:TargetCurrencyCode", x.Target)
		w.text("cbc:CalculationRate", x.Rate)
		w.close("cac:TaxExchangeRate")
	}
	w.taxTotals(d)
	w.totals(d)
	for _, l := range d.Lines {
		w.line(lineTag, qtyTag, d.Currency, l)
	}
	w.close(root)
	return w.buf.Bytes()
}

// citedOf is the preceding invoices a document cites (IBG-03): Cited,
// else its Reference alone, else none.
func citedOf(d Document) []Cited {
	switch {
	case len(d.Cited) > 0:
		return d.Cited
	case d.Reference != "":
		return []Cited{{Number: d.Reference}}
	}
	return nil
}

// ublWriter writes elements in order, escaping their text.
type ublWriter struct {
	buf bytes.Buffer
	exp int
}

func (w *ublWriter) open(tag string, attrs ...string) {
	w.buf.WriteString("<" + tag)
	for i := 0; i+1 < len(attrs); i += 2 {
		w.buf.WriteString(" " + attrs[i] + `="`)
		w.escape(attrs[i+1])
		w.buf.WriteString(`"`)
	}
	w.buf.WriteString(">")
}

func (w *ublWriter) close(tag string) { w.buf.WriteString("</" + tag + ">") }

// escape writes s as XML text; writing to a bytes.Buffer never fails.
func (w *ublWriter) escape(s string) { _ = xml.EscapeText(&w.buf, []byte(s)) }

func (w *ublWriter) text(tag, value string, attrs ...string) {
	w.open(tag, attrs...)
	w.escape(value)
	w.close(tag)
}

// present is the attribute pairs whose value is given: an empty attribute
// would be an empty field (IBR-079).
func present(pairs ...string) []string {
	var out []string
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			out = append(out, pairs[i], pairs[i+1])
		}
	}
	return out
}

// optional writes the element only when it has a value.
func (w *ublWriter) optional(tag, value string) {
	if value != "" {
		w.text(tag, value)
	}
}

func (w *ublWriter) amount(tag string, m money.Minor, currency string) {
	w.text(tag, m.Plain(w.exp), "currencyID", currency)
}

// aed writes an amount stated in AED, with AED's digits.
func (w *ublWriter) aed(tag string, m money.Minor) {
	w.text(tag, m.Plain(aedExponent), "currencyID", accountingCurrency)
}

func (w *ublWriter) party(tag string, p Party) {
	w.open(tag)
	w.open("cac:Party")
	w.text("cbc:EndpointID", p.Endpoint, "schemeID", p.EndpointScheme)
	w.address("cac:PostalAddress", p.Address)
	if p.TRN != "" {
		w.open("cac:PartyTaxScheme")
		w.text("cbc:CompanyID", p.TRN)
		w.taxScheme()
		w.close("cac:PartyTaxScheme")
	}
	w.open("cac:PartyLegalEntity")
	w.text("cbc:RegistrationName", p.Name)
	if l := p.Legal; l != nil {
		w.text("cbc:CompanyID", l.ID, present("schemeAgencyID", l.Type, "schemeAgencyName", l.Agency)...)
	}
	w.close("cac:PartyLegalEntity")
	w.close("cac:Party")
	w.close(tag)
}

// references writes a credit note's reason (BTAE-03), the preceding
// invoices the document cites (IBG-03) and the total with VAT in AED
// (BTAE-20), in UBL's order.
func (w *ublWriter) references(d Document) {
	if d.Reason != nil {
		w.open("cac:DiscrepancyResponse")
		w.text("cbc:ResponseCode", d.Reason.Code)
		w.text("cbc:Description", d.Reason.Text)
		w.close("cac:DiscrepancyResponse")
	}
	for _, c := range citedOf(d) {
		w.open("cac:BillingReference")
		w.open("cac:InvoiceDocumentReference")
		w.text("cbc:ID", c.Number)
		if c.Date != nil {
			w.text("cbc:IssueDate", c.Date.Format(time.DateOnly))
		}
		w.close("cac:InvoiceDocumentReference")
		w.close("cac:BillingReference")
	}
	if d.AccountingTotal != nil {
		w.open("cac:AdditionalDocumentReference")
		w.text("cbc:ID", accountingCurrency)
		w.text("cbc:DocumentTypeCode", aedTotal)
		w.text("cbc:DocumentDescription", d.AccountingTotal.Plain(aedExponent))
		w.close("cac:AdditionalDocumentReference")
	}
}

// aedTotal is the document type code of the additional document reference
// that states the total with VAT in AED (BTAE-20; its cbc:ID the currency
// code AED), as PINT AE Billing 1.0.4's syntax binding names it.
const aedTotal = "aedtotal-incl-vat"

// delivery writes the deliver-to address (IBG-13, IBG-15), if any.
func (w *ublWriter) delivery(a *Address) {
	if a == nil {
		return
	}
	w.open("cac:Delivery")
	w.open("cac:DeliveryLocation")
	w.address("cac:Address", *a)
	w.close("cac:DeliveryLocation")
	w.close("cac:Delivery")
}

// address writes a postal address (IBG-05, IBG-08) or a deliver-to one
// (IBG-15): UBL names their parts alike.
func (w *ublWriter) address(tag string, a Address) {
	w.open(tag)
	w.optional("cbc:StreetName", a.Line1)
	w.optional("cbc:AdditionalStreetName", a.Line2)
	w.optional("cbc:CityName", a.City)
	w.optional("cbc:PostalZone", a.PostalCode)
	w.optional("cbc:CountrySubentity", a.Subentity)
	w.open("cac:Country")
	w.text("cbc:IdentificationCode", a.Country)
	w.close("cac:Country")
	w.close(tag)
}

func (w *ublWriter) taxScheme() {
	w.open("cac:TaxScheme")
	w.text("cbc:ID", "VAT")
	w.close("cac:TaxScheme")
}

// taxCategory writes a category with its rate (IBT-118/IBT-119, or a
// line's IBT-151/IBT-152 under tag), none for a category without one (E
// and O: ALIGNED-IBRP-E-05, -O-05, IBR-121-AE, ALIGNED-IBRP-O-11-AE), and
// a line's exemption reason code (IBT-186, IBR-167-AE) and a subtotal's
// exemption reason text (IBT-120, a reverse-charge subtotal's statement)
// in UBL's order.
func (w *ublWriter) taxCategory(tag, category, percent, exemption, reason string) {
	w.open(tag)
	w.text("cbc:ID", category)
	w.optional("cbc:Percent", percent)
	w.optional("cbc:TaxExemptionReasonCode", exemption)
	w.optional("cbc:TaxExemptionReason", reason)
	w.taxScheme()
	w.close(tag)
}

func (w *ublWriter) taxTotals(d Document) {
	w.open("cac:TaxTotal")
	w.amount("cbc:TaxAmount", d.Tax, d.Currency)
	for _, s := range d.Subtotals {
		w.open("cac:TaxSubtotal")
		w.amount("cbc:TaxableAmount", s.Taxable, d.Currency)
		w.amount("cbc:TaxAmount", s.Tax, d.Currency)
		w.taxCategory("cac:TaxCategory", s.Category, s.Percent, "", s.ExemptionText)
		w.close("cac:TaxSubtotal")
	}
	w.close("cac:TaxTotal")
	if d.AccountingTax != nil {
		w.open("cac:TaxTotal")
		w.aed("cbc:TaxAmount", *d.AccountingTax)
		w.close("cac:TaxTotal")
	}
}

func (w *ublWriter) totals(d Document) {
	w.open("cac:LegalMonetaryTotal")
	w.amount("cbc:LineExtensionAmount", d.LineTotal, d.Currency)
	w.amount("cbc:TaxExclusiveAmount", d.TaxExclusive, d.Currency)
	w.amount("cbc:TaxInclusiveAmount", d.TaxInclusive, d.Currency)
	if d.Prepaid != 0 {
		w.amount("cbc:PrepaidAmount", d.Prepaid, d.Currency)
	}
	w.amount("cbc:PayableAmount", d.Payable, d.Currency)
	w.close("cac:LegalMonetaryTotal")
}

func (w *ublWriter) line(tag, quantityTag, currency string, l Line) {
	w.open(tag)
	w.text("cbc:ID", l.ID)
	w.text(quantityTag, l.Quantity, "unitCode", l.Unit)
	w.amount("cbc:LineExtensionAmount", l.Net, currency)
	w.open("cac:Item")
	w.text("cbc:Description", l.Description)
	w.text("cbc:Name", l.Name)
	w.item(l)
	w.taxCategory("cac:ClassifiedTaxCategory", l.Category, l.Percent, l.ExemptionCode, "")
	w.close("cac:Item")
	w.price(l, currency)
	w.lineInAED(l)
	w.close(tag)
}

// item writes what identifies a reverse-charge line's item, in UBL's
// order after its name: its standard identifier (IBT-157) with its scheme
// and its type of goods (BTAE-09) as the commodity classification's
// nature code (PINT AE's binding; ADR-0061 As built A004). A line stating
// neither writes nothing.
func (w *ublWriter) item(l Line) {
	if l.StandardID != "" {
		w.open("cac:StandardItemIdentification")
		w.text("cbc:ID", l.StandardID, present("schemeID", l.StandardScheme)...)
		w.close("cac:StandardItemIdentification")
	}
	if l.GoodsType != "" {
		w.open("cac:CommodityClassification")
		w.text("cbc:NatureCode", l.GoodsType)
		w.close("cac:CommodityClassification")
	}
}

// price writes the line's price details (IBG-29): the net price (IBT-146),
// the quantity it is for (IBT-149, IBT-150) and the price discount
// (IBT-147) with the gross price (IBT-148) it is taken from, in UBL's
// order (IBR-126-AE).
func (w *ublWriter) price(l Line, currency string) {
	w.open("cac:Price")
	w.amount("cbc:PriceAmount", l.Price, currency)
	if l.BaseQuantity != "" {
		w.text("cbc:BaseQuantity", l.BaseQuantity, present("unitCode", l.BaseUnit)...)
	}
	if l.GrossPrice != nil {
		w.open("cac:AllowanceCharge")
		w.text("cbc:ChargeIndicator", "false") // IBR-083: a price states a discount, never a charge
		w.amount("cbc:Amount", l.PriceDiscount, currency)
		w.amount("cbc:BaseAmount", *l.GrossPrice, currency)
		w.close("cac:AllowanceCharge")
	}
	w.close("cac:Price")
}

// lineInAED writes the line's amount with VAT in AED (BTAE-10) and its VAT
// in AED (BTAE-08) where PINT AE Billing 1.0.4's syntax binding places
// them: cac:ItemPriceExtension's cbc:Amount and cac:TaxTotal/cbc:TaxAmount.
func (w *ublWriter) lineInAED(l Line) {
	if l.AccountingAmount == nil && l.AccountingTax == nil {
		return
	}
	w.open("cac:ItemPriceExtension")
	if l.AccountingAmount != nil {
		w.aed("cbc:Amount", *l.AccountingAmount)
	}
	if l.AccountingTax != nil {
		w.open("cac:TaxTotal")
		w.aed("cbc:TaxAmount", *l.AccountingTax)
		w.close("cac:TaxTotal")
	}
	w.close("cac:ItemPriceExtension")
}
