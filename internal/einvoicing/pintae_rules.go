package einvoicing

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// Finding is a mandatory field a rule found missing or malformed: the
// rule's code, the business term it checks and what is wrong.
type Finding struct {
	Rule    string `json:"rule"`
	Term    string `json:"term"`
	Message string `json:"message"`
}

// rule is one check of a Document (ADR-0061 §5's rule machinery, As built
// E2): the mandatory fields of an electronic tax invoice and credit note,
// as the UAE tax specialist listed them (po:2026-11-09, C3-C6), and the
// arithmetic that involves no tax rule. Each finds what is wrong, or
// nothing.
type rule struct {
	code, term string
	check      func(Document) []string
}

// Emirates are the PINT AE codes of the seven emirates, mandatory as a UAE
// address's country subdivision (IBT-039, IBT-054; IBR-128-AE, fatal, as
// the coordinator's plan records it from PINT AE Billing 1.0.4).
var Emirates = []string{"AUH", "DXB", "SHJ", "UAQ", "FUJ", "AJM", "RAK"}

// Categories are the VAT categories the format renders (UN/CEFACT 5305):
// standard, zero-rated, exempt, out of scope and reverse charge.
var Categories = []string{"S", "Z", "E", "O", "AE"}

// ExemptionReasons are PINT AE's exemption reason codes (IBT-186; code
// list AE-Exempt of PINT AE Billing 1.0.4, PDK 1.4.4, read 3 Dec 2026):
// the four exempt supplies of Federal Decree-Law No. 8 of 2017, Art. 46
// clauses 1-4 (financial services, residential buildings, bare land, local
// passenger transport).
var ExemptionReasons = []string{"DL8.46.1", "DL8.46.2", "DL8.46.3", "DL8.46.4"}

// rateless says whether a category states no VAT rate: exempt (E) and out
// of scope (O), on a line (ALIGNED-IBRP-E-05, -O-05) and in its subtotal
// (IBR-121-AE, ALIGNED-IBRP-O-11-AE).
func rateless(category string) bool { return category == "E" || category == "O" }

// The forms of a TRN (15 digits; ADR-0061 §5 C6), of the endpoint
// identifier (scheme 0235 and the TIN, the first ten digits of the TRN)
// and of BTAE-02's eight transaction type flags.
var (
	trnForm   = regexp.MustCompile(`^[0-9]{15}$`)
	tinForm   = regexp.MustCompile(`^[0-9]{10}$`)
	flagsForm = regexp.MustCompile(`^[01]{8}$`)
)

// EndpointScheme is the scheme of a UAE business's electronic address (C6).
const EndpointScheme = "0235"

func required(value, what string) []string {
	if value == "" {
		return []string{what + " is missing"}
	}
	return nil
}

var rules = []rule{
	{"einvoicing.pint_ae.specification", "IBT-024", func(d Document) []string {
		return mismatch(d.Customization, PINTAECustomization, "the specification identifier")
	}},
	{"einvoicing.pint_ae.profile", "IBT-023", func(d Document) []string {
		return mismatch(d.Profile, PINTAEProfile, "the business process")
	}},
	{"einvoicing.pint_ae.type_code", "IBT-003", typeCode},
	{"einvoicing.pint_ae.number", "IBT-001", func(d Document) []string { return required(d.Number, "the document number") }},
	{"einvoicing.pint_ae.uuid", "BTAE-07", uuidRule},
	{"einvoicing.pint_ae.currency_decimals", "IBT-005", currencyDecimals},
	{"einvoicing.pint_ae.due_date", "IBT-009", dueDate},
	{"einvoicing.pint_ae.transaction_type", "BTAE-02", func(d Document) []string {
		switch {
		case !flagsForm.MatchString(d.TransactionType):
			return []string{"the transaction type is not eight flags of 0 or 1"}
		case d.commercial() && d.TransactionType[1:4] != "000":
			return []string{"a commercial invoice or credit note is no deemed supply, margin scheme or summary invoice (IBR-157-AE)"}
		}
		return nil
	}},
	{"einvoicing.pint_ae.tax_currency", "IBT-006", taxCurrency},
	{"einvoicing.pint_ae.exchange_rate", "BTAE-04", exchangeRate},
	{"einvoicing.pint_ae.aed_total", "BTAE-20", accountingTotalRule},
	{"einvoicing.pint_ae.credited_invoice", "IBT-025", creditedInvoice},
	{"einvoicing.pint_ae.credit_reason", "BTAE-03", creditReason},
	{"einvoicing.pint_ae.seller", "IBG-04", func(d Document) []string { return party(d.Seller, "the seller's", true) }},
	{"einvoicing.pint_ae.seller_legal_registration", "IBT-030", sellerLegalRegistration},
	{"einvoicing.pint_ae.buyer", "IBG-07", buyerParty},
	{"einvoicing.pint_ae.buyer_legal_registration", "IBT-047", buyerLegalRegistration},
	{"einvoicing.pint_ae.delivery", "IBG-13", delivery},
	{"einvoicing.pint_ae.payment_means", "IBT-081", func(d Document) []string { return required(d.PaymentMeans, "the payment means") }},
	{"einvoicing.pint_ae.payment_account", "IBT-084", paymentAccount},
	{"einvoicing.pint_ae.lines", "IBG-25", lines},
	{"einvoicing.pint_ae.price", "IBG-29", prices},
	{"einvoicing.pint_ae.line_aed", "BTAE-08", lineVATInAED},
	{"einvoicing.pint_ae.line_aed", "BTAE-10", lineAmountInAED},
	{"einvoicing.pint_ae.exemption_reason", "IBT-186", exemptionReasons},
	{"einvoicing.pint_ae.reverse_charge", "BTAE-09", reverseChargeGoods},
	{"einvoicing.pint_ae.reverse_charge", "IBT-157", reverseChargeItem},
	{"einvoicing.pint_ae.reverse_charge", "IBT-048", reverseChargeBuyer},
	{"einvoicing.pint_ae.type_categories", "IBT-151", typeCategories},
	{"einvoicing.pint_ae.totals", "IBG-22", totals},
	{"einvoicing.pint_ae.vat_breakdown", "IBG-23", breakdown},
}

// Check runs every rule on the Document, in order, and returns what they
// found; none: the document may be rendered as valid.
func Check(d Document) []Finding {
	var out []Finding
	for _, r := range rules {
		for _, m := range r.check(d) {
			out = append(out, Finding{Rule: r.code, Term: r.term, Message: m})
		}
	}
	return out
}

func mismatch(got, want, what string) []string {
	if got != want {
		return []string{fmt.Sprintf("%s is %q, not %s", what, got, want)}
	}
	return nil
}

// typeCode checks the type code against the kind: an invoice is a tax
// invoice 380 or a commercial invoice 480, a credit note a tax credit note
// 381 or a commercial one 81 (As built V022).
func typeCode(d Document) []string {
	codes, ok := typeCodes[d.Kind]
	switch {
	case !ok:
		return []string{"the document is neither an invoice nor a credit note"}
	case !slices.Contains(codes, d.TypeCode):
		return []string{fmt.Sprintf("the type code is %s, not %s", quoted(d.TypeCode), strings.Join(codes, " or "))}
	}
	return nil
}

func taxCurrency(d Document) []string {
	if d.Currency == accountingCurrency {
		if d.TaxCurrency != "" || d.AccountingTax != nil {
			return []string{"a document in AED states no separate tax accounting currency"}
		}
		return nil
	}
	if d.TaxCurrency != accountingCurrency || d.AccountingTax == nil || d.AccountingCurrency != accountingCurrency {
		return []string{"a document in " + d.Currency + " states its tax accounting currency AED and its VAT in AED (IBT-111)"}
	}
	return nil
}

func creditReason(d Document) []string {
	if d.Kind != KindTaxCreditNote {
		if d.Reason != nil {
			return []string{"a tax invoice carries no credit note reason"}
		}
		return nil
	}
	if d.Reason == nil || d.Reason.Code == "" || d.Reason.Text == "" {
		return []string{"the credit note's reason, its code and words, is missing"}
	}
	return creditReasonCode(d.Reason)
}

// creditedInvoice checks the preceding invoice a credit note names
// (IBR-055-AE): one, unless its reason is a volume discount (VD), which
// names none.
func creditedInvoice(d Document) []string {
	switch {
	case d.Kind != KindTaxCreditNote:
		return nil
	case !d.volumeDiscount():
		return required(d.Reference, "the invoice the credit note corrects")
	case d.Reference != "" || len(d.Cited) > 0:
		return []string{"a credit note for a volume discount (VD) names no preceding invoice (IBR-055-AE)"}
	}
	return nil
}

// party checks a party's mandatory fields: its name, TRN, electronic
// address (scheme 0235 and a ten-digit TIN; the seller's the first ten
// digits of its TRN), address line 1, city, country and, in the UAE, the
// emirate. A buyer abroad is foreignBuyer's.
func party(p Party, whose string, seller bool) []string {
	var out []string
	out = append(out, required(p.Name, whose+" name")...)
	switch {
	case !trnForm.MatchString(p.TRN):
		out = append(out, whose+" TRN is missing or not 15 digits")
	case !aeTRN.MatchString(p.TRN):
		out = append(out, whose+" TRN does not start with 1 and end with 03 (IBR-132-AE)")
	}
	switch {
	case !endpoint(p):
		out = append(out, whose+" electronic address is not scheme 0235 with a ten-digit TIN")
	case seller && trnForm.MatchString(p.TRN) && p.Endpoint != p.TRN[:10]:
		out = append(out, whose+" electronic address is not the first ten digits of its TRN")
	}
	out = append(out, street(p.Address, whose)...)
	if p.Address.Country != "AE" {
		out = append(out, whose+" country is "+quoted(p.Address.Country)+", not AE")
	} else if !slices.Contains(Emirates, p.Address.Subentity) {
		out = append(out, whose+" emirate is "+quoted(p.Address.Subentity)+", not one of AUH, DXB, SHJ, UAQ, FUJ, AJM, RAK")
	}
	return out
}

// endpoint says whether a party's electronic address is scheme 0235 with
// ten digits: a TIN, or an export's 9900000099.
func endpoint(p Party) bool {
	return p.EndpointScheme == EndpointScheme && tinForm.MatchString(p.Endpoint)
}

// street names what an address lacks of its line 1 and city.
func street(a Address, whose string) []string {
	return append(required(a.Line1, whose+" address line 1"), required(a.City, whose+" city")...)
}

// buyerParty checks the buyer: party's checks in the UAE; abroad, an
// export (BTAE-02's exports flag; As built V022), foreignBuyer's.
func buyerParty(d Document) []string {
	if d.exports() {
		return foreignBuyer(d.Buyer)
	}
	return party(d.Buyer, "the buyer's", false)
}

// foreignBuyer checks an export's buyer: its name, an electronic address
// of scheme 0235 and ten digits (BIS §1.5.3's 9900000099 for one not on
// Peppol, IBR-149-AE), no TRN required (IBR-135-AE), address line 1, city
// and country subdivision (IBR-144-AE), and a country other than the UAE.
func foreignBuyer(p Party) []string {
	const whose = "the buyer's"
	out := required(p.Name, whose+" name")
	if !endpoint(p) {
		out = append(out, whose+" electronic address is not scheme 0235 with ten digits")
	}
	out = append(out, street(p.Address, whose)...)
	out = append(out, required(p.Address.Subentity, whose+" country subdivision")...)
	if p.Address.Country == "" || p.Address.Country == "AE" {
		out = append(out, "an export's buyer is abroad: its country is "+quoted(p.Address.Country))
	}
	return out
}

// delivery checks an export's deliver-to address (IBG-13): stated, and
// outside the UAE with its line 1, city, subdivision and country
// (IBR-152-AE, IBR-057).
func delivery(d Document) []string {
	if !d.exports() {
		return nil
	}
	if d.Delivery == nil {
		return []string{"an export states its deliver-to address"}
	}
	if d.Delivery.Country == "AE" {
		return nil // IBR-152-AE asks the address of goods delivered abroad
	}
	const whose = "the deliver-to"
	out := street(*d.Delivery, whose)
	out = append(out, required(d.Delivery.Subentity, whose+" country subdivision")...)
	return append(out, required(d.Delivery.Country, whose+" country")...)
}

func quoted(s string) string {
	if s == "" {
		return "missing"
	}
	return fmt.Sprintf("%q", s)
}

// lines checks each line: an id, a positive quantity with its unit, a name
// and description, a category the format renders with its rate as fits
// says, and amounts not below zero.
func lines(d Document) []string {
	if len(d.Lines) == 0 {
		return []string{"the document has no line"}
	}
	var out []string
	for i, l := range d.Lines {
		at := fmt.Sprintf("line %d: ", i+1)
		if l.ID == "" || l.Unit == "" || money.PositiveQuantity(l.Quantity) != nil {
			out = append(out, at+"its id, quantity or unit is missing")
		}
		if l.Name == "" || l.Description == "" {
			out = append(out, at+"its item name or description is missing")
		}
		if !slices.Contains(Categories, l.Category) {
			out = append(out, at+"its VAT category is "+quoted(l.Category)+", not one of S, Z, E, O, AE")
		} else if !fits(l.Category, l.Percent) {
			out = append(out, at+"its VAT rate "+quoted(l.Percent)+" does not fit category "+l.Category+" ("+rateRule(l.Category)+")")
		}
		if l.Net < 0 || l.Price < 0 {
			out = append(out, at+"an amount is below zero")
		}
	}
	return out
}

// rateRule names the rule a line's rate breaks for its category.
func rateRule(category string) string {
	if category == "S" {
		return "IBR-190-AE: standard-rated at 5"
	}
	return aligned(category, "05")
}

// fits reports whether a rate fits its category: none for E and O
// (ALIGNED-IBRP-E-05, -O-05); 5 for S (IBR-190-AE), zero for Z
// (ALIGNED-IBRP-Z-05) and not below zero for AE, whose line states the
// rate the recipient accounts for (ALIGNED-IBRP-AE-05-AE).
func fits(category, percent string) bool {
	if rateless(category) {
		return percent == ""
	}
	r, err := money.ParseDecimalRat(percent)
	switch {
	case err != nil:
		return false
	case category == "S":
		return r.Cmp(standardRate) == 0
	case category == "Z":
		return r.Sign() == 0
	}
	return r.Sign() >= 0
}

// exemptionReasons checks each line's exemption reason code (IBT-186): an
// exempt line names one of PINT AE's (IBR-167-AE, ExemptionReasons), and
// no other line names any.
func exemptionReasons(d Document) []string {
	var out []string
	for i, l := range d.Lines {
		switch {
		case l.Category == "E" && !slices.Contains(ExemptionReasons, l.ExemptionCode):
			out = append(out, fmt.Sprintf("line %d: an exempt line names its exemption reason code, one of %s (IBR-167-AE), not %s",
				i+1, strings.Join(ExemptionReasons, ", "), quoted(l.ExemptionCode)))
		case l.Category != "E" && l.ExemptionCode != "":
			out = append(out, fmt.Sprintf("line %d: only an exempt line names an exemption reason code", i+1))
		}
	}
	return out
}

// typeCategories checks the lines' categories against the type code: a tax
// invoice or tax credit note (380, 381) has a line that is neither exempt
// nor out of scope (IBR-151-AE: a document of such lines only is no tax
// invoice, Art. 65(1) of the Decree-Law asking one for a taxable supply);
// a commercial one (480, 81) has exempt, out-of-scope or zero-rated lines
// only (IBR-122-AE).
func typeCategories(d Document) []string {
	if d.commercial() {
		if slices.ContainsFunc(d.Lines, func(l Line) bool { return !rateless(l.Category) && l.Category != "Z" }) {
			return []string{"a commercial invoice or credit note has exempt (E), out-of-scope (O) or zero-rated (Z) lines only (IBR-122-AE)"}
		}
		return nil
	}
	if slices.ContainsFunc(d.Lines, func(l Line) bool { return !rateless(l.Category) }) || len(d.Lines) == 0 {
		return nil
	}
	return []string{"a tax invoice or tax credit note has a line that is neither exempt (E) nor out of scope (O) (IBR-151-AE)"}
}

// totals checks the arithmetic that involves no tax rule: the lines sum to
// the net total, net and VAT to the gross, which less the paid amount
// (IBT-113, a final invoice's advances under the paid_amount reading, As
// built A005) is what is payable.
func totals(d Document) []string {
	nets := make([]money.Minor, len(d.Lines))
	for i, l := range d.Lines {
		nets[i] = l.Net
	}
	sum, err := money.Sum(nets...)
	if err != nil || sum != d.LineTotal || d.LineTotal != d.TaxExclusive {
		return []string{"the lines' net amounts do not add up to the net total"}
	}
	gross, err := money.Sum(d.TaxExclusive, d.Tax)
	if err != nil || gross != d.TaxInclusive {
		return []string{"the net total and the VAT do not add up to the gross total"}
	}
	if d.Prepaid < 0 {
		return []string{"the paid amount (IBT-113) is below zero"}
	}
	if payable, err := money.Sum(d.TaxInclusive, -d.Prepaid); err != nil || payable != d.Payable {
		return []string{"the gross total less the paid amount (IBT-113) is not the amount payable"}
	}
	return nil
}

// breakdown checks the VAT per category and rate: one subtotal for each
// category and rate the lines name, its taxable amount theirs, a
// standard-rated one's VAT its taxable amount at its rate within 0.02
// (ALIGNED-IBRP-S-09), and the subtotals' VAT the document's.
func breakdown(d Document) []string {
	taxable := map[[2]string][]money.Minor{}
	for _, l := range d.Lines {
		k := [2]string{l.Category, l.Percent}
		taxable[k] = append(taxable[k], l.Net)
	}
	taxes := make([]money.Minor, len(d.Subtotals))
	for i, s := range d.Subtotals {
		taxes[i] = s.Tax
		k := [2]string{s.Category, s.Percent}
		want, ok := taxable[k]
		got, err := money.Sum(want...)
		if !ok || err != nil || got != s.Taxable {
			return []string{fmt.Sprintf("the subtotal of category %s at %s is not its lines' net amounts (%s)", s.Category, s.Percent, aligned(s.Category, "08"))}
		}
		if s.Category != "S" && s.Tax != 0 {
			return []string{fmt.Sprintf("the subtotal of category %s states VAT, which only a standard-rated subtotal does (%s)", s.Category, aligned(s.Category, "09"))}
		}
		if s.Category == "S" && !standardSubtotal(s, d.Exponent) {
			return []string{fmt.Sprintf("the standard-rated subtotal's VAT is not its taxable amount at %s%% within 0.02 (ALIGNED-IBRP-S-09)", s.Percent)}
		}
		delete(taxable, k)
	}
	if len(taxable) > 0 {
		k := slices.MinFunc(slices.Collect(maps.Keys(taxable)), func(a, b [2]string) int { return strings.Compare(a[0]+" "+a[1], b[0]+" "+b[1]) })
		return []string{fmt.Sprintf("the lines of category %s at %s have no subtotal (%s)", k[0], k[1], aligned(k[0], "01"))}
	}
	if total, err := money.Sum(taxes...); err != nil || total != d.Tax {
		return []string{"the subtotals' VAT does not add up to the document's"}
	}
	return nil
}
