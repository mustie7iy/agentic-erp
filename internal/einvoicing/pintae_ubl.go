package einvoicing

import (
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// ublDocument is a UBL 2.1 Invoice or CreditNote as PINT AE's syntax
// binding places the fields Document holds (ADR-0061 §5 C3, C5; the
// paths of BTAE-02, BTAE-03 and the endpoints from memory, for the
// specialist: ADR-0061 As built E2; IBT-026 and each line's BTAE-08 and
// BTAE-10 likewise, As built batch 88). Elements are matched by local name;
// the root's namespace says which document it is. A credit note's
// CreditNoteTypeCode and CreditNoteLine land in the same fields.
type ublDocument struct {
	XMLName         xml.Name
	Customization   string          `xml:"CustomizationID"`
	Profile         string          `xml:"ProfileID"`
	ProfileExec     string          `xml:"ProfileExecutionID"`
	ID              string          `xml:"ID"`
	UUID            string          `xml:"UUID"`
	IssueDate       string          `xml:"IssueDate"`
	DueDate         string          `xml:"DueDate"`
	InvoiceType     string          `xml:"InvoiceTypeCode"`
	CreditNoteType  string          `xml:"CreditNoteTypeCode"`
	Currency        string          `xml:"DocumentCurrencyCode"`
	TaxCurrency     string          `xml:"TaxCurrencyCode"`
	Discrepancy     *ublReason      `xml:"DiscrepancyResponse"`
	BillingRefs     []ublBillingRef `xml:"BillingReference>InvoiceDocumentReference"`
	OrderRef        string          `xml:"OrderReference>ID"`
	AdditionalRefs  []ublDocRef     `xml:"AdditionalDocumentReference"`
	Seller          ublParty        `xml:"AccountingSupplierParty>Party"`
	Buyer           ublParty        `xml:"AccountingCustomerParty>Party"`
	Delivery        *ublAddr        `xml:"Delivery>DeliveryLocation>Address"`
	PaymentMeans    string          `xml:"PaymentMeans>PaymentMeansCode"`
	PaymentAccount  string          `xml:"PaymentMeans>PayeeFinancialAccount>ID"`
	Exchange        *ublExchange    `xml:"TaxExchangeRate"`
	TaxTotals       []ublTaxTot     `xml:"TaxTotal"`
	Totals          ublTotals       `xml:"LegalMonetaryTotal"`
	InvoiceLines    []ublLine       `xml:"InvoiceLine"`
	CreditNoteLines []ublLine       `xml:"CreditNoteLine"`
}

// ublBillingRef is a preceding invoice reference (IBG-03): its number
// (IBT-025) and issue date (IBT-026).
type ublBillingRef struct {
	ID        string `xml:"ID"`
	IssueDate string `xml:"IssueDate"`
}

// ublDocRef is an additional document reference (IBG-24): the one of type
// aedtotal-incl-vat states the total with VAT in AED (BTAE-20).
type ublDocRef struct {
	ID          string `xml:"ID"`
	Type        string `xml:"DocumentTypeCode"`
	Description string `xml:"DocumentDescription"`
}

// ublExchange is the currency exchange rate (BTAE-04) with its currencies.
type ublExchange struct {
	Source string `xml:"SourceCurrencyCode"`
	Target string `xml:"TargetCurrencyCode"`
	Rate   string `xml:"CalculationRate"`
}

type ublReason struct {
	Code string `xml:"ResponseCode"`
	Text string `xml:"Description"`
}

type ublParty struct {
	Endpoint ublID     `xml:"EndpointID"`
	Address  ublAddr   `xml:"PostalAddress"`
	TRN      string    `xml:"PartyTaxScheme>CompanyID"`
	Name     string    `xml:"PartyLegalEntity>RegistrationName"`
	Legal    *ublLegal `xml:"PartyLegalEntity>CompanyID"`
}

// ublLegal is a party's legal registration (IBT-030, IBT-047) with its
// type (BTAE-15, BTAE-16) and agency (BTAE-12, BTAE-18; BTAE-11, BTAE-19).
type ublLegal struct {
	Type   string `xml:"schemeAgencyID,attr"`
	Agency string `xml:"schemeAgencyName,attr"`
	ID     string `xml:",chardata"`
}

type ublID struct {
	Scheme string `xml:"schemeID,attr"`
	Value  string `xml:",chardata"`
}

type ublAddr struct {
	Line1      string `xml:"StreetName"`
	Line2      string `xml:"AdditionalStreetName"`
	City       string `xml:"CityName"`
	PostalCode string `xml:"PostalZone"`
	Subentity  string `xml:"CountrySubentity"`
	Country    string `xml:"Country>IdentificationCode"`
}

type ublAmount struct {
	Currency string `xml:"currencyID,attr"`
	Value    string `xml:",chardata"`
}

type ublTaxTot struct {
	Amount    ublAmount   `xml:"TaxAmount"`
	Subtotals []ublSubtot `xml:"TaxSubtotal"`
}

type ublSubtot struct {
	Taxable  ublAmount `xml:"TaxableAmount"`
	Tax      ublAmount `xml:"TaxAmount"`
	Category string    `xml:"TaxCategory>ID"`
	Percent  string    `xml:"TaxCategory>Percent"`
	Reason   string    `xml:"TaxCategory>TaxExemptionReason"`
}

type ublTotals struct {
	LineTotal    ublAmount `xml:"LineExtensionAmount"`
	TaxExclusive ublAmount `xml:"TaxExclusiveAmount"`
	TaxInclusive ublAmount `xml:"TaxInclusiveAmount"`
	Prepaid      ublAmount `xml:"PrepaidAmount"`
	Payable      ublAmount `xml:"PayableAmount"`
}

type ublQuantity struct {
	Unit  string `xml:"unitCode,attr"`
	Value string `xml:",chardata"`
}

type ublLine struct {
	ID          string      `xml:"ID"`
	OrderLine   string      `xml:"OrderLineReference>LineID"`
	Invoiced    ublQuantity `xml:"InvoicedQuantity"`
	Credited    ublQuantity `xml:"CreditedQuantity"`
	Net         ublAmount   `xml:"LineExtensionAmount"`
	Description string      `xml:"Item>Description"`
	Name        string      `xml:"Item>Name"`
	Category    string      `xml:"Item>ClassifiedTaxCategory>ID"`
	Percent     string      `xml:"Item>ClassifiedTaxCategory>Percent"`
	Exemption   string      `xml:"Item>ClassifiedTaxCategory>TaxExemptionReasonCode"`
	StandardID  ublID       `xml:"Item>StandardItemIdentification>ID"`
	GoodsType   string      `xml:"Item>CommodityClassification>NatureCode"`
	Price       ublAmount   `xml:"Price>PriceAmount"`
	BaseQty     ublQuantity `xml:"Price>BaseQuantity"`
	// PriceAllowances are the price's discounts (IBT-147 with the gross
	// price IBT-148); PINT AE allows one (IBR-111).
	PriceAllowances []ublPriceAllowance `xml:"Price>AllowanceCharge"`
	// The line's VAT in AED (BTAE-08) and amount with VAT in AED
	// (BTAE-10), where PINT AE Billing 1.0.4's syntax binding places them
	// (ADR-0061 As built A001). LegacyTax is BTAE-08 at the line's own
	// cac:TaxTotal, where the ERP rendered it before A001 and suppliers'
	// documents may still state it: read when the binding's path is empty.
	AccountingTax    ublAmount `xml:"ItemPriceExtension>TaxTotal>TaxAmount"`
	LegacyTax        ublAmount `xml:"TaxTotal>TaxAmount"`
	AccountingAmount ublAmount `xml:"ItemPriceExtension>Amount"`
}

// ublPriceAllowance is a price discount (IBT-147) and the gross price it is
// taken from (IBT-148).
type ublPriceAllowance struct {
	Discount ublAmount `xml:"Amount"`
	Gross    ublAmount `xml:"BaseAmount"`
}

// amounts parses a document's amounts, each in the document's currency,
// with at most exp decimals (fewer are an XML Schema decimal's, padded):
// an amount in another currency or not a decimal is a malformed field, one
// of more decimals a field of too much precision (FieldError.Precision).
type amounts struct {
	currency string
	exp      int
	err      error
}

func (a *amounts) of(v ublAmount, term string) money.Minor {
	if a.err != nil || v.Value == "" {
		return 0
	}
	if v.Currency != a.currency {
		a.err = &FieldError{Term: term, Err: fmt.Errorf("in %q, not the document's %s", v.Currency, a.currency)}
		return 0
	}
	m, err := parseAmount(v.Value, a.exp)
	if err != nil {
		a.err = &FieldError{Term: term, Currency: a.currency, Precision: errors.Is(err, errPrecision), Err: err}
	}
	return m
}

// xsdDecimal checks an XML Schema decimal (a leading sign, digits, a
// point; not the trailing sign money's grammar also reads) and answers it
// trimmed.
func xsdDecimal(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if _, err := money.ParseDecimalRat(s); err != nil || strings.HasSuffix(s, "-") {
		return "", fmt.Errorf("%q is not a decimal", raw)
	}
	return s, nil
}

// errPrecision is an amount with more decimals than its currency's minor
// unit, zeros included (ADR-0061 §5: einvoicing.amount_precision).
var errPrecision = errors.New("more decimals than the currency's minor unit")

// parseAmount reads an XML Schema decimal amount (digits, a sign, at most
// exp decimals; fewer are padded) into minor units.
func parseAmount(raw string, exp int) (money.Minor, error) {
	s, err := xsdDecimal(raw)
	if err != nil {
		return 0, err
	}
	if _, frac, _ := strings.Cut(s, "."); len(frac) > exp {
		return 0, fmt.Errorf("amount %q: %w", raw, errPrecision)
	}
	m, err := money.ParseDecimal(s, exp)
	if err != nil {
		return 0, fmt.Errorf("amount %q: %w", raw, err)
	}
	return m, nil
}

// distinctRefs are the invoices IBG-03 states, their numbers trimmed,
// each number once, in their order, blanks left out: a number repeated or
// an empty reference beside one names that one invoice, with the first
// date stated for it (IBT-026). A date that is not one is a malformed
// field.
func distinctRefs(refs []ublBillingRef) ([]Cited, error) {
	var out []Cited
	at := map[string]int{}
	for _, r := range refs {
		number := strings.TrimSpace(r.ID)
		if number == "" {
			continue
		}
		var date *time.Time
		if s := strings.TrimSpace(r.IssueDate); s != "" {
			d, err := time.Parse(time.DateOnly, s)
			if err != nil {
				return nil, &FieldError{Term: "IBT-026", Err: err}
			}
			date = &d
		}
		i, ok := at[number]
		switch {
		case !ok:
			at[number] = len(out)
			out = append(out, Cited{Number: number, Date: date})
		case out[i].Date == nil:
			out[i].Date = date
		}
	}
	return out, nil
}

// document turns the UBL into a Document.
func (u ublDocument) document(exponent func(string) (int, bool)) (Document, error) {
	exp, ok := exponent(u.Currency)
	if !ok {
		return Document{}, &FieldError{Term: "IBT-005", Err: fmt.Errorf("unknown currency %q", u.Currency)}
	}
	d := Document{Number: u.ID, UUID: u.UUID, Currency: u.Currency, TaxCurrency: u.TaxCurrency, Customization: u.Customization, Profile: u.Profile,
		TransactionType: u.ProfileExec, OrderReference: u.OrderRef, Seller: u.Seller.party(), Buyer: u.Buyer.party(),
		PaymentMeans: u.PaymentMeans, PaymentAccount: u.PaymentAccount, Exponent: exp}
	if x := u.Exchange; x != nil {
		d.Exchange = &Exchange{Source: x.Source, Target: x.Target, Rate: strings.TrimSpace(x.Rate)}
	}
	if u.Delivery != nil {
		a := u.Delivery.address()
		d.Delivery = &a
	}
	var err error
	if d.Cited, err = distinctRefs(u.BillingRefs); err != nil {
		return Document{}, err
	}
	if len(d.Cited) > 0 {
		d.Reference = d.Cited[0].Number
	}
	d.Kind, d.TypeCode = KindTaxInvoice, u.InvoiceType
	lines := u.InvoiceLines
	if u.XMLName.Space == nsCreditNote {
		d.Kind, d.TypeCode, lines = KindTaxCreditNote, u.CreditNoteType, u.CreditNoteLines
	}
	if u.Discrepancy != nil {
		d.Reason = &Reason{Code: u.Discrepancy.Code, Text: u.Discrepancy.Text}
	}
	if d.IssueDate, d.DueDate, err = u.dates(); err != nil {
		return Document{}, err
	}
	a := &amounts{currency: u.Currency, exp: exp}
	d.Lines = make([]Line, len(lines))
	aed := &amounts{currency: accountingCurrency, exp: aedExponent}
	for i, l := range lines {
		d.Lines[i] = l.line(a, aed, d.Kind)
	}
	d.AccountingTotal = u.accountingTotal(aed)
	if aed.err != nil {
		return Document{}, aed.err
	}
	if err := u.taxes(&d, a, exponent); err != nil {
		return Document{}, err
	}
	d.LineTotal, d.TaxExclusive = a.of(u.Totals.LineTotal, "IBT-106"), a.of(u.Totals.TaxExclusive, "IBT-109")
	d.TaxInclusive, d.Payable = a.of(u.Totals.TaxInclusive, "IBT-112"), a.of(u.Totals.Payable, "IBT-115")
	d.Prepaid = a.of(u.Totals.Prepaid, "IBT-113")
	return d, a.err
}

// dates parses the issue date and, when given, the due date.
func (u ublDocument) dates() (time.Time, *time.Time, error) {
	issued, err := time.Parse(time.DateOnly, u.IssueDate)
	if err != nil {
		return time.Time{}, nil, &FieldError{Term: "IBT-002", Err: err}
	}
	if u.DueDate == "" {
		return issued, nil, nil
	}
	due, err := time.Parse(time.DateOnly, u.DueDate)
	if err != nil {
		return time.Time{}, nil, &FieldError{Term: "IBT-009", Err: err}
	}
	return issued, &due, nil
}

// taxes reads the tax totals: the one in the document's currency with its
// subtotals (IBT-110, IBG-23), and the one in another currency, the tax
// accounting currency's (IBT-111), when the document is not in it.
func (u ublDocument) taxes(d *Document, a *amounts, exponent func(string) (int, bool)) error {
	for _, t := range u.TaxTotals {
		if t.Amount.Currency == d.Currency {
			d.Tax = a.of(t.Amount, "IBT-110")
			for _, s := range t.Subtotals {
				d.Subtotals = append(d.Subtotals, Subtotal{Category: s.Category, Percent: s.Percent,
					Taxable: a.of(s.Taxable, "IBT-116"), Tax: a.of(s.Tax, "IBT-117"), ExemptionText: s.Reason})
			}
			continue
		}
		exp, ok := exponent(t.Amount.Currency)
		if !ok {
			return &FieldError{Term: "IBT-111", Err: fmt.Errorf("unknown currency %q", t.Amount.Currency)}
		}
		other := &amounts{currency: t.Amount.Currency, exp: exp}
		tax := other.of(t.Amount, "IBT-111")
		if other.err != nil {
			return other.err
		}
		d.AccountingTax, d.AccountingCurrency = &tax, t.Amount.Currency
	}
	return nil
}

// accountingTotal reads the total with VAT in AED (BTAE-20), the
// description of the additional document reference of type
// aedtotal-incl-vat, as an amount in AED; nil when none states it.
func (u ublDocument) accountingTotal(aed *amounts) *money.Minor {
	for _, r := range u.AdditionalRefs {
		if strings.TrimSpace(r.Type) == aedTotal {
			return aed.lenient(ublAmount{Currency: accountingCurrency, Value: r.Description}, "BTAE-20")
		}
	}
	return nil
}

func (p ublParty) party() Party {
	out := Party{EndpointScheme: p.Endpoint.Scheme, Endpoint: p.Endpoint.Value, Name: p.Name, TRN: p.TRN, Address: p.Address.address()}
	if l := p.Legal; l != nil {
		out.Legal = &Legal{ID: l.ID, Type: l.Type, Agency: l.Agency}
	}
	return out
}

func (a ublAddr) address() Address {
	return Address(a)
}

// line reads a line, its amounts in the document's currency (a) and its
// BTAE-08 and BTAE-10 in AED (aed), each nil when not stated.
func (l ublLine) line(a, aed *amounts, kind string) Line {
	q := l.Invoiced
	if kind == KindTaxCreditNote {
		q = l.Credited
	}
	tax := l.AccountingTax
	if strings.TrimSpace(tax.Value) == "" {
		tax = l.LegacyTax
	}
	out := Line{ID: l.ID, OrderLine: l.OrderLine, Quantity: q.Value, Unit: q.Unit, Net: a.of(l.Net, "IBT-131"), Price: a.of(l.Price, "IBT-146"),
		Name: l.Name, Description: l.Description, Category: l.Category, Percent: l.Percent, ExemptionCode: l.Exemption,
		GoodsType: l.GoodsType, StandardID: l.StandardID.Value, StandardScheme: l.StandardID.Scheme,
		BaseQuantity: l.BaseQty.Value, BaseUnit: l.BaseQty.Unit,
		AccountingTax: aed.stated(tax, "BTAE-08"), AccountingAmount: aed.stated(l.AccountingAmount, "BTAE-10")}
	if len(l.PriceAllowances) > 0 {
		p := l.PriceAllowances[0]
		out.GrossPrice = a.lenient(p.Gross, "IBT-148")
		if discount := a.lenient(p.Discount, "IBT-147"); discount != nil {
			out.PriceDiscount = *discount
		}
	}
	return out
}

// lenient reads an amount the ERP does not need from what it receives
// (BTAE-20, a price's gross price and discount): nil when the document
// leaves it out or states it in a form or precision the ERP cannot read,
// so that it never refuses a received document, which the provider has
// validated (ADR-0061 As built A001). What the ERP renders is read back
// and checked, so a term it fails to write is still found by Check.
func (a *amounts) lenient(v ublAmount, term string) *money.Minor {
	own := &amounts{currency: a.currency, exp: a.exp}
	m := own.stated(v, term)
	if own.err != nil {
		return nil
	}
	return m
}

// stated is an amount the document may leave out: nil when it does.
func (a *amounts) stated(v ublAmount, term string) *money.Minor {
	if strings.TrimSpace(v.Value) == "" {
		return nil
	}
	m := a.of(v, term)
	return &m
}
