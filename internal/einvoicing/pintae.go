package einvoicing

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The PINT AE Billing identifiers the format renders and checks (ADR-0061
// §5 C1-C2, As built E2): the specification (IBT-024) and the business
// process (IBT-023), as the coordinator's plan records them from
// OpenPeppol's PINT AE Billing 1.0.4 (einvoicing-evatra.md, Facts).
const (
	PINTAECustomization = "urn:peppol:pint:billing-1@ae-1"
	PINTAEProfile       = "urn:peppol:bis:billing"
)

// The UBL 2.1 namespaces of the documents (ADR-0061 §5 C2: UBL 2.1 XML).
const (
	nsInvoice    = "urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"
	nsCreditNote = "urn:oasis:names:specification:ubl:schema:xsd:CreditNote-2" // #nosec G101 -- a UBL namespace, not a credential
	nsCAC        = "urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2"
	nsCBC        = "urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2"
)

// Kinds of an outgoing e-invoice and their PINT AE type codes (IBT-003;
// ADR-0061 §5 C4: 380 an invoice, 381 a credit note sent as a UBL
// CreditNote; As built V022: a commercial invoice 480 and credit note 81,
// of exempt and out-of-scope lines only, UNCL1001's subset of PINT AE
// Billing 1.0.4 and its BIS §1.5.1).
const (
	KindTaxInvoice           = "invoice"
	KindTaxCreditNote        = "credit_note"
	TypeTaxInvoice           = "380"
	TypeTaxCreditNote        = "381"
	TypeCommercialInvoice    = "480"
	TypeCommercialCreditNote = "81"
)

// typeCodes are the type codes of each kind: the tax document's first,
// then the commercial one's.
var typeCodes = map[string][]string{KindTaxInvoice: {TypeTaxInvoice, TypeCommercialInvoice},
	KindTaxCreditNote: {TypeTaxCreditNote, TypeCommercialCreditNote}}

// Document is an e-invoice as PINT AE's semantic model names it: the
// fields the ERP renders and the fields §5 reads of a received one, each
// commented with its business term. Amounts are minor units of Currency,
// whose minor-unit digits are Exponent; AccountingTax (IBT-111) is the
// VAT in the tax accounting currency (AED), nil when Currency is AED.
type Document struct {
	Kind            string
	TypeCode        string     // IBT-003
	Number          string     // IBT-001
	UUID            string     // BTAE-07, the document's unique identifier
	IssueDate       time.Time  // IBT-002
	DueDate         *time.Time // IBT-009, an invoice's
	Currency        string     // IBT-005
	TaxCurrency     string     // IBT-006, "" when Currency is AED
	Customization   string     // IBT-024
	Profile         string     // IBT-023
	TransactionType string     // BTAE-02, eight flags (Exports the last)
	Reference       string     // IBT-025, the invoice a credit note corrects (the first it cites)
	Cited           []Cited    // each IBG-03 a document states, by number once, Reference first; nil: Reference alone
	OrderReference  string     // IBT-013, a received document's purchase order
	Reason          *Reason    // BTAE-03, a credit note's
	Seller, Buyer   Party
	Delivery        *Address  // IBG-15, the deliver-to address (IBT-075 to IBT-080); nil for none
	PaymentMeans    string    // IBT-081
	PaymentAccount  string    // IBT-084, the account a credit transfer pays into
	Exchange        *Exchange // BTAE-04 with its currencies, a document not in AED's; nil for none
	Lines           []Line
	Subtotals       []Subtotal   // IBG-23
	Tax             money.Minor  // IBT-110
	AccountingTax   *money.Minor // IBT-111, in AccountingCurrency
	// AccountingCurrency is the currency IBT-111 is stated in, "" without it.
	AccountingCurrency string
	// AccountingTotal is the total with VAT in AED (BTAE-20) of a document
	// not in AED, in minor units of AED; nil when not stated.
	AccountingTotal *money.Minor
	LineTotal       money.Minor // IBT-106
	TaxExclusive    money.Minor // IBT-109
	TaxInclusive    money.Minor // IBT-112
	// Prepaid is the paid amount (IBT-113): the advances a final invoice
	// states as paid under the paid_amount reading (As built A005), 0
	// when none, which is not rendered.
	Prepaid  money.Minor
	Payable  money.Minor // IBT-115
	Exponent int
}

// Reason is a credit note's reason (BTAE-03): its code and its words.
type Reason struct{ Code, Text string }

// Exchange is the currency exchange rate of a document not in AED
// (BTAE-04, cac:TaxExchangeRate): from the document's currency (Source,
// IBR-153-AE) to the tax accounting currency (Target), at Rate, a decimal
// of at most six places (IBR-002-AE).
type Exchange struct{ Source, Target, Rate string }

// CreditReasons are PINT AE's credit note reason codes (BTAE-03; IBR-001-AE
// of PINT AE Billing 1.0.4, PDK 1.4.4, read 3 Dec 2026): Federal Decree-Law
// No. 8 of 2017, Art. 61(1) clauses a-e (the supply cancelled, its tax
// treatment changed, its consideration altered, goods returned, tax charged
// in error) and a volume discount.
var CreditReasons = []string{"DL8.61.1.A", "DL8.61.1.B", "DL8.61.1.C", "DL8.61.1.D", "DL8.61.1.E", ReasonVolumeDiscount}

// ReasonVolumeDiscount is the credit note reason of a volume discount
// (BTAE-03 VD), the one reason a tax credit note may name no preceding
// invoice for (IBR-055-AE; OpenPeppol PINT AE Billing, AE specific rules
// and business process, as the coordinator's research of 21 Nov read
// them; po:2026-11-21): a discount earned over a period's purchases
// corrects no one invoice.
const ReasonVolumeDiscount = "VD"

// Cited is a preceding invoice reference (IBG-03): the invoice's number
// (IBT-025) and, when the document states it, its issue date (IBT-026),
// which tells invoices of one number apart.
type Cited struct {
	Number string
	Date   *time.Time
}

// commercial is whether the document is a commercial invoice or credit
// note (480, 81; As built V022).
func (d Document) commercial() bool {
	return d.TypeCode == TypeCommercialInvoice || d.TypeCode == TypeCommercialCreditNote
}

// exports is whether BTAE-02's eighth flag, exports, is set.
func (d Document) exports() bool { return len(d.TransactionType) == 8 && d.TransactionType[7] == '1' }

// volumeDiscount is whether the document is a credit note for a volume
// discount (BTAE-03 VD).
func (d Document) volumeDiscount() bool {
	return d.Kind == KindTaxCreditNote && d.Reason != nil && d.Reason.Code == ReasonVolumeDiscount
}

// Party is the seller (IBG-04) or the buyer (IBG-07): its electronic
// address (IBT-034/IBT-049, with its scheme), name (IBT-027/IBT-044), VAT
// TRN (IBT-031/IBT-048), postal address and legal registration
// (IBT-030/IBT-047; nil for none), and the ERP's number of it, which no
// term holds and nothing renders: a customer's business partner number,
// named by the findings about what its master data lacks ("" for none,
// and in a parsed document).
type Party struct {
	EndpointScheme, Endpoint string
	Name                     string
	TRN                      string
	Address                  Address
	Legal                    *Legal
	Number                   string
}

// Legal is a party's legal registration (IBT-030, IBT-047): its identifier,
// its type (BTAE-15, BTAE-16: TL a trade licence, EID an Emirates ID, PAS
// a passport, CD a cabinet decision) and the agency the type names (a
// licence's issuing authority, BTAE-12/BTAE-11; a passport's issuing
// country, BTAE-18/BTAE-19), as PINT AE Billing 1.0.4's syntax binding
// places them: cac:PartyLegalEntity/cbc:CompanyID, its @schemeAgencyID and
// @schemeAgencyName (ADR-0061 As built A001).
type Legal struct{ ID, Type, Agency string }

// Address is a party's postal address (IBG-05/IBG-08): line 1 and 2, city,
// post code, country subdivision (the emirate's code, IBT-039/IBT-054) and
// country code.
type Address struct {
	Line1, Line2, City, PostalCode, Subentity, Country string
}

// Line is an invoice line (IBG-25): its id (IBT-126), quantity and unit
// (IBT-129, IBT-130), net amount (IBT-131), net price (IBT-146), item name
// and description (IBT-153, IBT-154), VAT category and rate (IBT-151,
// IBT-152; no rate for E and O, ALIGNED-IBRP-E-05, -O-05) and an exempt
// line's exemption reason code (IBT-186, IBR-167-AE); a received line
// names its order line (IBT-132) if any.
type Line struct {
	ID                string
	OrderLine         string // IBT-132, a received line's order line
	Quantity, Unit    string
	Net, Price        money.Minor
	Name, Description string
	Category, Percent string
	ExemptionCode     string // IBT-186
	// GoodsType is a reverse-charge line's type of goods (BTAE-09,
	// cac:CommodityClassification/cbc:NatureCode; IBR-166-AE), StandardID
	// its item's standard identifier (IBT-157) and StandardScheme that
	// identifier's scheme (0160, GTIN; IBR-174-AE); "" when not stated
	// (ADR-0061 As built A004).
	GoodsType, StandardID, StandardScheme string
	// BaseQuantity and BaseUnit are the quantity the price is for (IBT-149,
	// IBT-150), GrossPrice the price before the price discount (IBT-148;
	// nil when not stated) and PriceDiscount that discount (IBT-147).
	BaseQuantity, BaseUnit string
	GrossPrice             *money.Minor
	PriceDiscount          money.Minor
	// AccountingTax is the line's VAT in AED (BTAE-08) and
	// AccountingAmount its amount with VAT in AED (BTAE-10), both of
	// IBG-39 and in minor units of AED (accountingCurrency) whatever the
	// document's currency; nil when the document does not state them.
	AccountingTax, AccountingAmount *money.Minor
}

// Subtotal is the VAT of one category and rate (IBG-23): taxable amount
// (IBT-116), tax (IBT-117), category (IBT-118), rate (IBT-119) and the
// exemption reason text (IBT-120), which a reverse-charge subtotal states
// (reverseChargeStatement).
type Subtotal struct {
	Category, Percent string
	Taxable, Tax      money.Minor
	ExemptionText     string
}

// errDTD refuses a document declaring a DTD: no entity is ever expanded
// (ADR-0061 §5).
var errDTD = errors.New("the document declares a DTD")

// ParsePINTAE reads a PINT AE invoice or credit note into a Document
// (ADR-0061 §5): parsed strictly, refusing any DTD, so no entity is
// expanded, its amounts in the minor units of its currency, whose digits
// exponent gives (false: an unknown currency). It reads what the format
// renders; what is missing stays empty for the rules (Check) to name. A
// field it cannot read is a *FieldError naming its business term.
func ParsePINTAE(content []byte, exponent func(string) (int, bool)) (Document, error) {
	u, err := decodeUBL(content)
	if err != nil {
		return Document{}, err
	}
	return u.document(exponent)
}

// FieldError is a field of a PINT AE document that could not be read: its
// business term, and whether it is an amount with more decimals than its
// currency's minor unit (Precision) rather than malformed (ADR-0061 §5:
// einvoicing.amount_precision and einvoicing.missing_field).
type FieldError struct {
	Term      string
	Currency  string // an amount's currency, for Precision
	Precision bool
	Err       error
}

func (e *FieldError) Error() string { return "einvoicing: PINT AE " + e.Term + ": " + e.Err.Error() }

func (e *FieldError) Unwrap() error { return e.Err }

// decodeUBL reads the XML into its UBL binding, refusing a DTD first.
func decodeUBL(content []byte) (ublDocument, error) {
	if err := noDirectives(content); err != nil {
		return ublDocument{}, err
	}
	var u ublDocument
	d := xml.NewDecoder(bytes.NewReader(content))
	d.Strict = true
	if err := d.Decode(&u); err != nil {
		return ublDocument{}, fmt.Errorf("einvoicing: parse PINT AE: %w", err)
	}
	return u, nil
}

// noDirectives refuses a document with a directive (<!DOCTYPE ...>) before
// it is decoded.
func noDirectives(content []byte) error {
	d := xml.NewDecoder(bytes.NewReader(content))
	d.Strict = true
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("einvoicing: parse PINT AE: %w", err)
		}
		if _, ok := t.(xml.Directive); ok {
			return errDTD
		}
	}
}
