package einvoicing

import (
	"slices"
	"strconv"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The values E2 renders that no ERP field supplies (ADR-0061 As built
// E2, decided by default and listed for the tax specialist):
const (
	// noTransactionFlags is BTAE-02 with all eight flags unset: none of
	// the special cases (free zone, deemed supply, margin scheme, summary
	// or continuous supply, agent billing, e-commerce, exports) is
	// rendered by E2.
	noTransactionFlags = "00000000"
	// exportFlags is BTAE-02 with its eighth flag, exports, set (PINT AE
	// Billing 1.0.4, its syntax binding; As built V022): a buyer whose address is
	// outside the UAE.
	exportFlags = "00000001"
	// exportEndpoint is the electronic address of a buyer abroad who is not
	// on Peppol (scheme 0235, BIS §1.5.3's predefined 9900000099, which
	// IBR-149-AE lets pass; As built V022): the ERP holds no buyer's
	// Peppol address, so every export names it.
	exportEndpoint = "9900000099"
	// creditTransfer is the payment means (IBT-081, UNCL 4461 code 30,
	// credit transfer, from memory): customers pay the company's house
	// bank accounts.
	creditTransfer = "30"
	// oneUnit is each line's quantity and unit (IBT-129, IBT-130; UN/ECE
	// Recommendation 20 C62, "one", from memory): a customer invoice's
	// items carry a net amount but no quantity, and the ERP's units are
	// not mapped to Recommendation 20 (ADR-0061 Gaps).
	oneUnit, oneUnitCode = "1", "C62"
	// gtinScheme is the scheme of a GTIN as an item's standard identifier
	// (IBT-157; ICD 0160, GS1 GTIN, the scheme IBR-174-AE asks for on a
	// reverse-charge line).
	gtinScheme = "0160"
	// reverseChargeStatement is what a reverse-charge (AE) subtotal states
	// as its exemption reason (IBT-120): the statement a tax invoice of a
	// supply under the reverse charge carries, "that the Recipient is
	// required to account for Tax, and a reference to the relevant
	// provision of the Decree-Law" (Executive Regulation Art. 59(1)(l),
	// read 2026-12-05; Cabinet Decision No. 153 of 2025 Art. 2(3)(b)(3)).
	// The wording is the ERP's, pending the tax adviser
	// (packs/ae/TAX-PENDING-A004.md; ADR-0061 As built A004).
	reverseChargeStatement = "Reverse charge: the recipient is required to account for the VAT under Article 48 of Federal Decree-Law No. 8 of 2017"
)

// emirates maps the ISO 3166-2 codes of the emirates, which addresses and
// the emirate guard name (AE-DU; ADR-0049 §7 As built, confirmed by the
// tax specialist), to PINT AE's codes (Emirates). An address whose region
// already holds a PINT AE code keeps it.
var emirates = map[string]string{"AE-AZ": "AUH", "AE-DU": "DXB", "AE-SH": "SHJ", "AE-UQ": "UAQ", "AE-FU": "FUJ", "AE-AJ": "AJM", "AE-RK": "RAK"}

func emirate(region string) string {
	if code, ok := emirates[strings.ToUpper(strings.TrimSpace(region))]; ok {
		return code
	}
	return strings.ToUpper(strings.TrimSpace(region))
}

// buildDocument is the PINT AE document of a posted customer document
// (ADR-0061 §9: from its items and tax codes, no second mapping), a
// received advance's a tax invoice and a final invoice's after the
// advances cleared against it as the company's rule says (As built A005),
// and what the seller or buyer lacks that the Document cannot show.
func buildDocument(s Sale, seller Seller, buyer Buyer, reason *Reason) (Document, []Finding) {
	adj := withAdvances(s) // a final invoice after advances (As built A005)
	s = adj.sale
	d := Document{Kind: KindTaxInvoice, TypeCode: TypeTaxInvoice, Number: s.Number, UUID: s.ID.String(), IssueDate: s.IssueDate, DueDate: s.DueDate,
		Currency: s.Currency, Customization: PINTAECustomization, Profile: PINTAEProfile, TransactionType: noTransactionFlags,
		Reason: reason, PaymentMeans: creditTransfer, PaymentAccount: seller.Account, Tax: s.Tax, LineTotal: s.Net, TaxExclusive: s.Net,
		TaxInclusive: s.Gross, Payable: s.Gross, Exponent: s.Exponent}
	if s.Kind == saleCreditMemo {
		d.Kind, d.TypeCode, d.DueDate = KindTaxCreditNote, TypeTaxCreditNote, nil
	}
	if s.ReferenceNumber != nil {
		d.Reference = *s.ReferenceNumber
	}
	d.Cited, d.Prepaid, d.Payable = adj.cited, adj.prepaid, s.Gross-adj.prepaid // the paid amount at most the gross (withAdvances)
	if s.Currency != accountingCurrency {
		lc := s.LocalTax.Abs()
		d.TaxCurrency, d.AccountingTax, d.AccountingCurrency = accountingCurrency, &lc, accountingCurrency
		if rate := calculationRate(s.Rate); rate != "" {
			d.Exchange = &Exchange{Source: s.Currency, Target: accountingCurrency, Rate: rate}
		}
	}
	d.Seller = Party{Name: seller.Name, TRN: seller.TRN, Address: address(seller.Address), Legal: seller.Legal}
	d.Buyer = Party{Name: buyer.Name, TRN: buyer.TRN, Address: address(buyer.Address), Number: buyer.Number}
	found := adj.found
	if seller.Member {
		found = append(found, Finding{Rule: "einvoicing.pint_ae.seller", Term: "IBT-034", Message: "the company's VAT TRN is its tax group's, " +
			"so its own TIN, the electronic address, is not recorded"})
	} else {
		d.Seller.EndpointScheme, d.Seller.Endpoint = EndpointScheme, tin(seller.TRN)
	}
	addressed(&d)
	if buyer.Blocked {
		found = append(found, Finding{Rule: "einvoicing.pint_ae.buyer", Term: "IBG-07", Message: "the customer's personal data is blocked"})
	}
	d.Lines, d.Subtotals = linesOf(s)
	if !slices.ContainsFunc(d.Lines, func(l Line) bool { return !rateless(l.Category) }) {
		d.TypeCode = typeCodes[d.Kind][1] // IBR-151-AE: exempt and out-of-scope lines only make a commercial document, 480 or 81
		// IBR-136-AE: a commercial document names the buyer's legal
		// registration; a tax invoice, which needs none, carries no one's
		// identity document (As built A002).
		d.Buyer.Legal = buyer.Legal
	}
	inAED(d.Lines, s)
	if s.Currency != accountingCurrency {
		d.AccountingTotal = accountingTotal(d.Lines)
	}
	return d, found
}

// calculationRate is the posting's exchange rate as BTAE-04 states it: at
// most six decimals (IBR-002-AE), rounded to nearest with halves away from
// zero, without trailing zeros (3.672500000000 is 3.6725); "" for none or
// one that is not a positive decimal, which the rules name.
func calculationRate(rate string) string {
	r, err := money.ParseDecimalRat(rate)
	if err != nil || r.Sign() <= 0 {
		return ""
	}
	return plainPercent(r.FloatString(6))
}

// accountingTotal is the document's total with VAT in AED (BTAE-20): its
// lines' amounts with VAT in AED (BTAE-10), which add up to the posting's
// base and VAT in AED; nil when a line's is not known or they overflow
// (the rules name a missing BTAE-20).
func accountingTotal(lines []Line) *money.Minor {
	amounts := make([]money.Minor, len(lines))
	for i, l := range lines {
		if l.AccountingAmount == nil {
			return nil
		}
		amounts[i] = *l.AccountingAmount
	}
	total, err := money.Sum(amounts...)
	if err != nil {
		return nil
	}
	return &total
}

// addressed gives the buyer its electronic address: in the UAE, scheme
// 0235 and its TIN (C6); abroad, an export (As built V022), the
// predefined address of a buyer not on Peppol, no TRN (IBR-135-AE: an
// export's buyer names none; a foreign VAT number is no UAE TRN), the
// exports flag, and the goods delivered to the buyer's address (IBG-13,
// IBR-152-AE: a customer's address is its only one the ERP holds for it).
func addressed(d *Document) {
	if a := d.Buyer.Address; a.Country == "" || a.Country == "AE" {
		d.Buyer.EndpointScheme, d.Buyer.Endpoint = EndpointScheme, tin(d.Buyer.TRN)
		return
	}
	delivery := d.Buyer.Address
	d.TransactionType, d.Delivery = exportFlags, &delivery
	d.Buyer.EndpointScheme, d.Buyer.Endpoint, d.Buyer.TRN = EndpointScheme, exportEndpoint, ""
}

// inAED gives each line its VAT in AED (BTAE-08) and its amount with VAT
// in AED (BTAE-10; IBG-39, which PINT AE lists on every line, IBR-194-AE,
// as the coordinator's research of 21 Nov read the AE rules;
// po:2026-11-21): in a document in AED, its own tax and net plus tax; in
// another currency, each code's local base and tax as the posting
// converted them (Sale.LocalCodes) shared out among the code's lines by
// their net and their tax (money.ShareOut), so the lines' VAT in AED adds
// up to the entry's, IBT-111, exactly. An exempt line (E) states no VAT
// in AED (IBR-163-AE); a zero-rated or reverse-charge one states 0
// (IBR-162-AE, IBR-165-AE), its tax being 0. A line whose code has no
// local amounts keeps neither, which the rules name (line_aed).
func inAED(lines []Line, s Sale) {
	byCode := map[string][]int{}
	for i, it := range s.Lines {
		byCode[it.TaxCode] = append(byCode[it.TaxCode], i)
	}
	for code, at := range byCode {
		nets, taxes := make([]money.Minor, len(at)), make([]money.Minor, len(at))
		for k, i := range at {
			nets[k], taxes[k] = s.Lines[i].Net, s.Lines[i].Tax
		}
		if s.Currency != accountingCurrency {
			local, ok := s.LocalCodes[code]
			if !ok {
				continue
			}
			nets, taxes = shared(local.Base, nets), shared(local.Tax, taxes)
		}
		for k, i := range at {
			tax, amount := taxes[k], nets[k]+taxes[k] // a line's net and tax in AED: within the entry's bigint amounts
			if lines[i].Category != "E" {
				lines[i].AccountingTax = &tax
			}
			lines[i].AccountingAmount = &amount
		}
	}
}

// shared is total shared out by the weights (money.ShareOut), all zero
// when they weigh nothing.
func shared(total money.Minor, weights []money.Minor) []money.Minor {
	if out := money.ShareOut(total, weights); out != nil {
		return out
	}
	return make([]money.Minor, len(weights))
}

// tin is the first ten digits of a TRN, the TIN of the electronic address
// (ADR-0061 §5 C6); "" for no TRN.
func tin(trn string) string {
	if len(trn) < 10 {
		return ""
	}
	return trn[:10]
}

func address(a *Address) Address {
	if a == nil {
		return Address{}
	}
	out := *a
	if out.Country == "AE" {
		out.Subentity = emirate(out.Subentity)
	}
	return out
}

// linesOf is the document's lines, one per item at its net amount (an
// exempt one with its code's exemption reason, IBT-186; a reverse-charge
// one with its goods type, BTAE-09, and its GTIN, IBT-157 of scheme 0160,
// its subtotal stating that the recipient accounts for the VAT, IBT-120),
// and its VAT per
// category and rate in the order the lines first name them (one subtotal
// for all exempt lines and one for all out-of-scope lines, which state no
// rate: ALIGNED-IBRP-E-01, -O-01), each the items' net amounts and the
// tax receivables gave them. The sums are bounded: a posted document's items add up to its net and its tax
// (receivables' totals, customer_invoice's bigint columns), so a part of
// them cannot overflow.
func linesOf(s Sale) ([]Line, []Subtotal) {
	lines := make([]Line, len(s.Lines))
	var subtotals []Subtotal
	at := map[[2]string]int{}
	for i, it := range s.Lines {
		percent, exemption := plainPercent(it.Percent), ""
		if rateless(it.Category) { // E and O state no rate (ALIGNED-IBRP-E-05, -O-05)
			percent = ""
		}
		if it.Category == "E" {
			exemption = it.Exemption
		}
		scheme := ""
		if it.GTIN != "" {
			scheme = gtinScheme
		}
		gross := it.Net // no price discount: the gross price is the net price (IBT-148, IBR-126-AE)
		lines[i] = Line{ID: strconv.Itoa(int(it.No)), Quantity: oneUnit, Unit: oneUnitCode, Net: it.Net, Price: it.Net,
			BaseQuantity: oneUnit, BaseUnit: oneUnitCode, GrossPrice: &gross,
			Name: it.Description, Description: it.Description, Category: it.Category, Percent: percent, ExemptionCode: exemption,
			GoodsType: it.GoodsType, StandardID: it.GTIN, StandardScheme: scheme}
		k := [2]string{it.Category, percent}
		j, ok := at[k]
		if !ok {
			j = len(subtotals)
			at[k] = j
			subtotals = append(subtotals, Subtotal{Category: it.Category, Percent: percent})
			if it.Category == reverseChargeCategory {
				subtotals[j].ExemptionText = reverseChargeStatement
			}
		}
		subtotals[j].Taxable += it.Net // bounded by the document's net (above)
		subtotals[j].Tax += it.Tax     // bounded by the document's tax
	}
	return lines, subtotals
}

// plainPercent writes a rate without trailing zeros: "5.000000" is "5",
// "2.500000" is "2.5"; "" stays "".
func plainPercent(p string) string {
	if !strings.Contains(p, ".") {
		return p
	}
	return strings.TrimSuffix(strings.TrimRight(p, "0"), ".")
}
