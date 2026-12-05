package einvoicing

import (
	"regexp"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// specCase is one business rule of PINT AE Billing 1.0.4 (PDK 1.4.4) that
// a document breaks: its id, what breaks it, and the ERP's rule that names
// it (ADR-0061 As built A001, the rule-by-rule table).
type specCase struct {
	id, rule string
	change   func(d *Document)
}

// legalOf sets a party's legal registration.
func legalOf(id, typ, agency string) *Legal { return &Legal{ID: id, Type: typ, Agency: agency} }

// specCases are the rules the ERP's Check encodes, one case per rule id.
var specCases = []specCase{
	{"IBR-150-AE", "einvoicing.pint_ae.seller_legal_registration", func(d *Document) { d.Seller.Legal = nil }},
	{"IBR-181-AE", "einvoicing.pint_ae.seller_legal_registration", func(d *Document) { d.Seller.Legal.Type = "" }},
	{"IBR-173-AE", "einvoicing.pint_ae.seller_legal_registration", func(d *Document) { d.Seller.Legal.Type = "CL" }},
	{"IBR-172-AE", "einvoicing.pint_ae.seller_legal_registration", func(d *Document) { d.Seller.Legal.Agency = "" }},
	{"IBR-012-AE", "einvoicing.pint_ae.seller_legal_registration", func(d *Document) { d.Seller.Legal = legalOf("N1", "PAS", "") }},
	{"IBR-013-AE", "einvoicing.pint_ae.seller_legal_registration", func(d *Document) { d.Seller.Legal = legalOf("N1", "PAS", "India") }},
	{"IBR-013-AE", "einvoicing.pint_ae.seller_legal_registration", func(d *Document) { d.Seller.Legal = legalOf("N1", "PAS", "UK") }},
	{"IBR-012-AE", "einvoicing.pint_ae.seller_legal_registration", func(d *Document) { d.Seller.Legal = legalOf("N1", "PAS", "XI") }},
	{"IBR-010-AE", "einvoicing.pint_ae.buyer_legal_registration", func(d *Document) { d.Buyer.Legal = legalOf("N2", "PAS", "1A") }},
	{"IBR-180-AE", "einvoicing.pint_ae.buyer_legal_registration", func(d *Document) { d.Buyer.Legal = legalOf("DED-9", "", "") }},
	{"IBR-183-AE", "einvoicing.pint_ae.buyer_legal_registration", func(d *Document) { d.Buyer.Legal = legalOf("DED-9", "XX", "") }},
	{"IBR-101-AE", "einvoicing.pint_ae.buyer_legal_registration", func(d *Document) { d.Buyer.Legal = legalOf("DED-9", "TL", " ") }},
	{"IBR-010-AE", "einvoicing.pint_ae.buyer_legal_registration", func(d *Document) { d.Buyer.Legal = legalOf("N2", "PAS", "") }},
	{"IBR-011-AE", "einvoicing.pint_ae.buyer_legal_registration", func(d *Document) { d.Buyer.Legal = legalOf("N2", "PAS", "in") }},
	{"IBR-136-AE", "einvoicing.pint_ae.buyer_legal_registration", func(d *Document) { d.TypeCode = TypeCommercialInvoice; d.Buyer.Legal = nil }},
	{"IBR-193-AE", "einvoicing.pint_ae.uuid", func(d *Document) { d.UUID = " " }},
	{"IBR-091", "einvoicing.pint_ae.currency_decimals", threeDecimals},
	{"IBR-123", "einvoicing.pint_ae.currency_decimals", threeDecimals},
	{"IBR-124", "einvoicing.pint_ae.currency_decimals", threeDecimals},
	{"IBR-125", "einvoicing.pint_ae.currency_decimals", threeDecimals},
	{"IBR-127-AE", "einvoicing.pint_ae.due_date", func(d *Document) { d.DueDate = nil }},
	{"IBR-159-AE", "einvoicing.pint_ae.exchange_rate", func(d *Document) { d.Exchange = nil }},
	{"IBR-153-AE", "einvoicing.pint_ae.exchange_rate", func(d *Document) { d.Exchange = &Exchange{Source: "AED", Target: "USD", Rate: "0.2723"} }},
	{"IBR-002-AE", "einvoicing.pint_ae.exchange_rate", func(d *Document) { d.Exchange = &Exchange{Source: "USD", Target: "AED", Rate: "3.6725001"} }},
	{"IBR-175-AE", "einvoicing.pint_ae.aed_total", func(d *Document) { d.AccountingTotal = nil }},
	{"IBR-001-AE", "einvoicing.pint_ae.credit_reason", func(d *Document) { credited(d, "CR-01") }},
	{"IBR-055-AE", "einvoicing.pint_ae.credited_invoice", func(d *Document) { credited(d, ReasonVolumeDiscount) }},
	{"IBR-132-AE", "einvoicing.pint_ae.seller", func(d *Document) { d.Seller.TRN, d.Seller.Endpoint = "200234567800003", "2002345678" }},
	{"IBR-192-AE", "einvoicing.pint_ae.payment_account", func(d *Document) { d.PaymentAccount = "" }},
	{"IBR-190-AE", "einvoicing.pint_ae.lines", func(d *Document) { d.Lines[0].Percent = "6" }},
	{"IBR-126-AE", "einvoicing.pint_ae.price", func(d *Document) { d.Lines[0].GrossPrice = nil }},
	{"IBR-087", "einvoicing.pint_ae.price", func(d *Document) { d.Lines[0].BaseQuantity = "0" }},
	{"IBR-088", "einvoicing.pint_ae.price", func(d *Document) { d.Lines[0].BaseUnit = "H87" }},
	{"IBR-028", "einvoicing.pint_ae.price", func(d *Document) { d.Lines[0].GrossPrice = ptr(money.Minor(-1)) }},
	{"ALIGNED-IBRP-004", "einvoicing.pint_ae.price", func(d *Document) { d.Lines[0].PriceDiscount = 1 }},
	{"IBR-147-AE", "einvoicing.pint_ae.price", func(d *Document) { d.Lines[0].Quantity = "2" }},
	{"IBR-104-AE", "einvoicing.pint_ae.line_aed", func(d *Document) { d.Lines[0].AccountingTax = nil }},
	{"IBR-163-AE", "einvoicing.pint_ae.line_aed", func(d *Document) {
		d.Lines[1].Category, d.Lines[1].Percent, d.Lines[1].ExemptionCode = "E", "", "DL8.46.3"
	}},
	{"IBR-165-AE", "einvoicing.pint_ae.line_aed", func(d *Document) { d.Lines[1].AccountingTax = ptr(money.Minor(1)) }},
	{"IBR-162-AE", "einvoicing.pint_ae.line_aed", func(d *Document) { d.Lines[0].Category = "AE" }},
	{"IBR-194-AE", "einvoicing.pint_ae.line_aed", func(d *Document) { d.Lines[1].AccountingAmount = nil }},
	{"ALIGNED-IBRP-S-09", "einvoicing.pint_ae.vat_breakdown", func(d *Document) { d.Subtotals[0].Tax += 3; d.Tax += 3 }},
	// A004: a reverse-charge (AE) line, the second line made one.
	{"IBR-166-AE", "einvoicing.pint_ae.reverse_charge", func(d *Document) { reverseCharged(d); d.Lines[1].GoodsType = "" }},
	{"IBR-006-AE", "einvoicing.pint_ae.reverse_charge", func(d *Document) { reverseCharged(d); d.Lines[1].GoodsType = "DL8.48.9.9" }},
	{"IBR-174-AE", "einvoicing.pint_ae.reverse_charge", func(d *Document) { reverseCharged(d); d.Lines[1].StandardScheme = "0088" }},
	{"IBR-174-AE", "einvoicing.pint_ae.reverse_charge", func(d *Document) { reverseCharged(d); d.Lines[1].StandardID = "" }},
	{"IBR-103-AE", "einvoicing.pint_ae.reverse_charge", func(d *Document) { reverseCharged(d); d.Buyer.TRN = "" }},
	{"ALIGNED-IBRP-AE-01-AE", "einvoicing.pint_ae.vat_breakdown", func(d *Document) { reverseCharged(d); d.Subtotals = d.Subtotals[:1] }},
	// Both subtotals gone: the lowest category, AE before S, is named, whatever the map's order.
	{"ALIGNED-IBRP-AE-01-AE", "einvoicing.pint_ae.vat_breakdown", func(d *Document) { reverseCharged(d); d.Subtotals = nil }},
	{"ALIGNED-IBRP-AE-05-AE", "einvoicing.pint_ae.lines", func(d *Document) { reverseCharged(d); d.Lines[1].Percent = "" }},
	{"ALIGNED-IBRP-AE-08-AE", "einvoicing.pint_ae.vat_breakdown", func(d *Document) { reverseCharged(d); d.Subtotals[1].Taxable++ }},
	{"ALIGNED-IBRP-AE-09-AE", "einvoicing.pint_ae.vat_breakdown", func(d *Document) { reverseCharged(d); d.Subtotals[1].Tax++; d.Tax++ }},
}

// reverseCharged makes the document's second line, zero-rated, a valid
// reverse-charge (AE) line at 0 (DRS; ADR-0061 As built A004): electronic
// devices (DL8.48.8.2) with their GTIN, its subtotal stating that the
// recipient accounts for the VAT.
func reverseCharged(d *Document) {
	d.Lines[1].Category, d.Lines[1].GoodsType, d.Lines[1].StandardID, d.Lines[1].StandardScheme = "AE", "DL8.48.8.2", "4006381333931", "0160"
	d.Subtotals[1].Category, d.Subtotals[1].ExemptionText = "AE", reverseChargeStatement
}

// threeDecimals makes the document one in a currency of three decimals.
func threeDecimals(d *Document) { d.Currency, d.Exponent = "KWD", 3 }

// credited makes the document a tax credit note naming an invoice, for the
// reason code.
func credited(d *Document, code string) {
	d.Kind, d.TypeCode, d.Reference, d.Reason = KindTaxCreditNote, TypeTaxCreditNote, "CI099999", &Reason{Code: code, Text: "Corrected"}
}

// TestSpecRules: a document breaking one business rule of PINT AE is found
// by the ERP's rule that encodes it, its message naming the rule's id, so
// "valid" means the specification's rules (ADR-0061 As built A001).
func TestSpecRules(t *testing.T) {
	for _, c := range specCases {
		t.Run(c.id, func(t *testing.T) {
			d := valid(t)
			d.Lines = append([]Line(nil), d.Lines...)
			d.Subtotals = append([]Subtotal(nil), d.Subtotals...)
			seller := *d.Seller.Legal
			d.Seller.Legal = &seller
			c.change(&d)
			var got []string
			for _, f := range Check(d) {
				got = append(got, f.Rule+": "+f.Message)
				if f.Rule == c.rule && strings.Contains(f.Message, c.id) {
					return
				}
			}
			t.Errorf("got %v, want %s naming %s", got, c.rule, c.id)
		})
	}
}

// TestLegalRegistrations: a seller's and a buyer's registration of each
// type they may name passes, and the seller's is rendered and read back
// with its type and agency.
func TestLegalRegistrations(t *testing.T) {
	for name, l := range map[string]*Legal{"a trade licence": legalOf("DED-1", "TL", "DET"), "an Emirates ID": legalOf("784-1", "EID", ""),
		"a passport": legalOf("N1", "PAS", "IN"), "a cabinet decision": legalOf("CD-1", "CD", "Cabinet")} {
		t.Run(name, func(t *testing.T) {
			d := valid(t)
			d.Seller.Legal, d.Buyer.Legal = l, l
			if f := Check(d); len(f) > 0 {
				t.Fatalf("Check: got %v, want none", f)
			}
			back, err := ParsePINTAE(RenderPINTAE(d), func(string) (int, bool) { return 2, true })
			if err != nil {
				t.Fatalf("ParsePINTAE: %v", err)
			}
			if got := words(*back.Seller.Legal, *back.Buyer.Legal); got != words(*l, *l) {
				t.Errorf("read back: got %s, want %s", got, words(*l, *l))
			}
		})
	}
	d := valid(t)
	d.Buyer.Legal = legalOf("CL-1", "CL", "")
	if f := Check(d); len(f) > 0 {
		t.Errorf("a buyer's CL: got %v, want none (IBR-183-AE's test lists CL)", f)
	}
	d.Seller.Legal = legalOf(" ", "TL", "DET")
	if f := strings.Join(sellerLegalRegistration(d), "; "); f != "the seller's legal registration identifier (IBT-030) is missing" {
		t.Errorf("a blank identifier: got %q, want IBT-030 missing", f)
	}
	if !strings.Contains(string(RenderPINTAE(valid(t))),
		`<cbc:CompanyID schemeAgencyID="TL" schemeAgencyName="Dubai Department of Economy and Tourism">DED-123456</cbc:CompanyID>`) {
		t.Error("the seller's legal registration is not rendered as cac:PartyLegalEntity/cbc:CompanyID with its type and authority")
	}
}

// TestSpecEdges: the posting's rate as BTAE-04 states it (six decimals,
// rounded, no trailing zeros; none for a rate not above zero), the total
// in AED unknown with a line's amount or beyond int64, a deemed supply
// needing no due date (IBR-127-AE), a volume discount's credit note naming
// no invoice passing (IBR-055-AE), and amounts beyond what the checks can
// round found rather than passed.
func TestSpecEdges(t *testing.T) {
	for in, want := range map[string]string{"3.672500000000": "3.6725", "1.234567890000": "1.234568", "1.000000000000": "1", "0": "", "-1": "", "x": ""} {
		t.Run("rate "+in, func(t *testing.T) {
			if got := calculationRate(in); got != want {
				t.Errorf("calculationRate(%s): got %q, want %q", in, got, want)
			}
		})
	}
	huge := money.Minor(1 << 62)
	for name, lines := range map[string][]Line{
		"a line without BTAE-10": {{AccountingAmount: ptr(money.Minor(1))}, {}},
		"a sum beyond int64":     {{AccountingAmount: &huge}, {AccountingAmount: &huge}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := accountingTotal(lines); got != nil {
				t.Errorf("accountingTotal: got %v, want none", *got)
			}
		})
	}
	for name, c := range map[string]struct {
		rule   func(Document) []string
		mutate func(*Document)
	}{
		"a deemed supply without a due date (IBR-127-AE)":     {dueDate, func(d *Document) { d.DueDate, d.TransactionType = nil, "01000000" }},
		"a volume discount naming no invoice (IBR-055-AE)":    {creditedInvoice, func(d *Document) { credited(d, ReasonVolumeDiscount); d.Reference = "" }},
		"a quantity not a number, which the lines rule names": {prices, func(d *Document) { d.Lines[0].Quantity = "one" }},
	} {
		t.Run(name, func(t *testing.T) {
			d := valid(t)
			c.mutate(&d)
			if f := c.rule(d); f != nil {
				t.Errorf("got %v, want none", f)
			}
		})
	}
	for name, s := range map[string]Subtotal{
		"a rate not a number":  {Category: "S", Percent: "five"},
		"amounts beyond int64": {Category: "S", Percent: "5", Taxable: huge, Tax: huge},
	} {
		t.Run("standardSubtotal: "+name, func(t *testing.T) {
			if standardSubtotal(s, 0) {
				t.Errorf("got it passed, want it refused (ALIGNED-IBRP-S-09)")
			}
		})
	}
	t.Run("sameCents beyond int64", func(t *testing.T) {
		if sameCents(money.Rat(huge, 0), money.Rat(huge, 0)) {
			t.Error("got amounts beyond int64 equal, want them refused")
		}
	})
}

// emptyElement is an element with no content or an empty attribute
// (IBR-079: a document has no empty elements).
var emptyElement = regexp.MustCompile(`<([a-z]+:[A-Za-z]+)[^>]*></[a-z]+:[A-Za-z]+>|<[a-z]+:[A-Za-z]+/>|=""`)

// TestRenderedTerms: a tax invoice in USD carries the terms A001 added
// where PINT AE Billing 1.0.4's syntax binding places them, in UBL's
// order, and no empty element (IBR-079); a credit note in AED likewise
// states no exchange rate or total in AED.
func TestRenderedTerms(t *testing.T) {
	d := valid(t)
	xml := string(RenderPINTAE(d))
	for _, want := range []string{
		`<cbc:ID>CI100001</cbc:ID><cbc:UUID>` + d.UUID + `</cbc:UUID><cbc:IssueDate>`,
		`</cbc:TaxCurrencyCode><cac:AdditionalDocumentReference><cbc:ID>AED</cbc:ID><cbc:DocumentTypeCode>aedtotal-incl-vat</cbc:DocumentTypeCode>` +
			`<cbc:DocumentDescription>11384.75</cbc:DocumentDescription></cac:AdditionalDocumentReference><cac:AccountingSupplierParty>`,
		`<cbc:PaymentMeansCode>30</cbc:PaymentMeansCode><cac:PayeeFinancialAccount><cbc:ID>AE070331234567890123456</cbc:ID></cac:PayeeFinancialAccount></cac:PaymentMeans>`,
		`<cac:TaxExchangeRate><cbc:SourceCurrencyCode>USD</cbc:SourceCurrencyCode><cbc:TargetCurrencyCode>AED</cbc:TargetCurrencyCode>` +
			`<cbc:CalculationRate>3.6725</cbc:CalculationRate></cac:TaxExchangeRate><cac:TaxTotal>`,
		`<cac:Price><cbc:PriceAmount currencyID="USD">2000.00</cbc:PriceAmount><cbc:BaseQuantity unitCode="C62">1</cbc:BaseQuantity>` +
			`<cac:AllowanceCharge><cbc:ChargeIndicator>false</cbc:ChargeIndicator><cbc:Amount currencyID="USD">0.00</cbc:Amount>` +
			`<cbc:BaseAmount currencyID="USD">2000.00</cbc:BaseAmount></cac:AllowanceCharge></cac:Price>`,
		`<cac:ItemPriceExtension><cbc:Amount currencyID="AED">7712.25</cbc:Amount><cac:TaxTotal><cbc:TaxAmount currencyID="AED">367.25</cbc:TaxAmount>` +
			`</cac:TaxTotal></cac:ItemPriceExtension>`,
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("the XML lacks %s", want)
		}
	}
	if m := emptyElement.FindString(xml); m != "" {
		t.Errorf("an empty element: %s (IBR-079)", m)
	}
	credit := sale()
	credit.Kind, credit.Currency, credit.ReferenceNumber, credit.LocalCodes = saleCreditMemo, "AED", ptr("CI099999"), nil
	note, _ := buildDocument(credit, seller(), buyer(), &Reason{Code: "DL8.61.1.C", Text: "Price reduced"})
	if f := Check(note); len(f) > 0 {
		t.Fatalf("Check of the credit note: got %v, want none", f)
	}
	x := string(RenderPINTAE(note))
	for _, absent := range []string{"TaxExchangeRate", aedTotal} {
		if strings.Contains(x, absent) {
			t.Errorf("a credit note in AED: got %s, want none", absent)
		}
	}
	if m := emptyElement.FindString(x); m != "" {
		t.Errorf("a credit note in AED: got the empty element %s, want none (IBR-079)", m)
	}
}
