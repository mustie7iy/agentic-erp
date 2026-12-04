package einvoicing

import (
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// abroad is a buyer in Oman with an Omani VAT number, which is no UAE TRN.
func abroad() Buyer {
	return Buyer{Number: "BP2", Name: "Muscat Trading", TRN: "OM1100012345",
		Address: &Address{Line1: "Way 3109", City: "Muscat", Subentity: "MA", Country: "OM"}}
}

// roundTrip renders the document and checks that it parses back as itself
// and passes the rules.
func roundTrip(t *testing.T, d Document) string {
	t.Helper()
	content := RenderPINTAE(d)
	back, err := ParsePINTAE(content, currency.SeededExponent)
	if err != nil {
		t.Fatalf("ParsePINTAE: %v", err)
	}
	if f := Check(back); len(f) > 0 {
		t.Errorf("Check of the parsed document: got %v, want none", f)
	}
	if got := RenderPINTAE(back); string(got) != string(content) {
		t.Errorf("rendered again after parsing: got\n%s\nwant\n%s", got, content)
	}
	return string(content)
}

// TestExport (V022): an invoice to a buyer abroad is an export: the
// exports flag (BTAE-02), the predefined electronic address 9900000099 of
// a buyer not on Peppol, no buyer TRN, and the buyer's address as the
// deliver-to address; it passes the rules, renders and parses back.
func TestExport(t *testing.T) {
	d, found := buildDocument(sale(), seller(), abroad(), nil)
	if len(found) > 0 {
		t.Fatalf("findings: got %v, want none", found)
	}
	if f := Check(d); len(f) > 0 {
		t.Fatalf("Check: got %v, want none", f)
	}
	if got, want := words(d.TypeCode, d.TransactionType, d.Buyer.Endpoint, d.Buyer.TRN == "", d.Delivery != nil && *d.Delivery == d.Buyer.Address),
		"380 00000001 9900000099 true true"; got != want {
		t.Errorf("the export: got %s, want %s", got, want)
	}
	content := roundTrip(t, d)
	for _, want := range []string{
		`<cbc:ProfileExecutionID>00000001</cbc:ProfileExecutionID>`,
		`<cbc:EndpointID schemeID="0235">9900000099</cbc:EndpointID>`,
		`<cac:Delivery><cac:DeliveryLocation><cac:Address><cbc:StreetName>Way 3109</cbc:StreetName><cbc:CityName>Muscat</cbc:CityName>` +
			`<cbc:CountrySubentity>MA</cbc:CountrySubentity><cac:Country><cbc:IdentificationCode>OM</cbc:IdentificationCode></cac:Country></cac:Address>` +
			`</cac:DeliveryLocation></cac:Delivery><cac:PaymentMeans>`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("the XML lacks %s", want)
		}
	}
	// Received is the UAE buyer's reading: an export's buyer is abroad and
	// names no UAE TRN, so no company of the ERP is its buyer.
	if _, r := Received([]byte(content), currency.SeededExponent); r == nil || !strings.Contains(r.Detail, "IBT-048") {
		t.Errorf("received: got %v, want IBT-048 missing", r)
	}
	if strings.Contains(content, "OM1100012345") {
		t.Error("the XML states the buyer's foreign VAT number as its TRN, want none")
	}
	t.Run("delivered in the UAE", func(t *testing.T) {
		in := d
		at := Address{Line1: "Jebel Ali", City: "Dubai", Country: "AE"}
		in.Delivery = &at
		if f := Check(in); len(f) > 0 {
			t.Errorf("Check: got %v, want none (IBR-152-AE asks the address of goods delivered abroad)", f)
		}
	})
	t.Run("a buyer in the UAE", func(t *testing.T) {
		home, _ := buildDocument(sale(), seller(), buyer(), nil)
		if got := words(home.TransactionType, home.Buyer.Endpoint, home.Delivery == nil); got != "00000000 1009876543 true" {
			t.Errorf("got %s, want 00000000 1009876543 true", got)
		}
	})
}

// outOfScope is an AED sale of out-of-scope and exempt items only.
func outOfScope(kind string) Sale {
	s := mixed()
	s.Kind, s.Lines = kind, s.Lines[2:]
	s.Net, s.Tax, s.Gross = 60000, 0, 60000
	return s
}

// registered is buyer with a trade licence, the legal registration a
// commercial document names (As built A002).
func registered() Buyer {
	b := buyer()
	b.Legal = &Legal{ID: "DED-7654321", Type: "TL", Agency: "Dubai Department of Economy and Tourism"}
	return b
}

// TestCommercial (V022, A002): a customer document of exempt and
// out-of-scope lines only is a commercial invoice 480 or credit note 81,
// which names the buyer's legal registration (IBR-136-AE): without it the
// rules name the customer and the field, so it stays invalid; with it it
// passes the rules, renders the registration with its type and authority
// and parses back.
func TestCommercial(t *testing.T) {
	for _, c := range []struct{ kind, want string }{{saleInvoice, TypeCommercialInvoice}, {saleCreditMemo, TypeCommercialCreditNote}} {
		t.Run(c.want, func(t *testing.T) {
			s := outOfScope(c.kind)
			var reason *Reason
			if c.kind == saleCreditMemo {
				s.ReferenceNumber, s.DueDate, reason = ptr("CI100001"), nil, &Reason{Code: "DL8.61.1.D", Text: "Returned"}
			}
			d, found := buildDocument(s, seller(), buyer(), reason)
			if len(found) > 0 {
				t.Fatalf("findings: got %v, want none", found)
			}
			f := Check(d)
			if got, want := words(d.TypeCode, len(f)), c.want+" 1"; got != want {
				t.Fatalf("type code and findings: got %s %v, want %s", got, f, want)
			}
			if got, want := words(f[0].Rule, f[0].Term), "einvoicing.pint_ae.buyer_legal_registration IBT-047"; got != want {
				t.Errorf("finding: got %s, want %s", got, want)
			}
			if !strings.Contains(f[0].Message, "business partner BP1's legal_registration") {
				t.Errorf("finding: got %q, want it to name business partner BP1 and legal_registration", f[0].Message)
			}
			d, _ = buildDocument(s, seller(), registered(), reason)
			if f := Check(d); len(f) > 0 {
				t.Fatalf("Check with the registration: got %v, want none", f)
			}
			content := roundTrip(t, d)
			if _, r := Received([]byte(content), currency.SeededExponent); r != nil {
				t.Errorf("received: got %v, want it read", r)
			}
			if !strings.Contains(content, "TypeCode>"+c.want+"</") {
				t.Errorf("the XML lacks type code %s", c.want)
			}
			want := `<cac:PartyLegalEntity><cbc:RegistrationName>Desert Rose</cbc:RegistrationName><cbc:CompanyID schemeAgencyID="TL" ` +
				`schemeAgencyName="Dubai Department of Economy and Tourism">DED-7654321</cbc:CompanyID></cac:PartyLegalEntity>`
			if !strings.Contains(content, want) {
				t.Errorf("the XML lacks the buyer's registration %s", want)
			}
		})
	}
	t.Run("a tax invoice names no buyer's registration", func(t *testing.T) {
		d, _ := buildDocument(sale(), seller(), registered(), nil)
		if got := words(d.TypeCode, d.Buyer.Legal == nil); got != "380 true" {
			t.Errorf("got %s, want 380 true (only a 480 or 81 needs it, IBR-136-AE)", got)
		}
	})
	t.Run("a zero-rated line makes it a tax invoice", func(t *testing.T) {
		s := outOfScope(saleInvoice)
		s.Lines = append(s.Lines, SaleLine{No: 6, Description: "Export freight", Net: 1000, TaxCode: "Z0", Category: "Z", Percent: "0.000000"})
		d, _ := buildDocument(s, seller(), buyer(), nil)
		if d.TypeCode != TypeTaxInvoice {
			t.Errorf("got %s, want 380", d.TypeCode)
		}
	})
	t.Run("a commercial invoice with a zero-rated line passes", func(t *testing.T) {
		d, _ := buildDocument(outOfScope(saleInvoice), seller(), registered(), nil)
		zero := money.Minor(0)
		d.Lines[0].Category, d.Lines[0].Percent, d.Lines[0].ExemptionCode, d.Lines[0].AccountingTax = "Z", "0", "", &zero // a zero-rated line's VAT in AED (IBR-165-AE)
		d.Subtotals = []Subtotal{{Category: "Z", Percent: "0", Taxable: 30000}, {Category: "E", Taxable: 20000}, {Category: "O", Taxable: 10000}}
		if f := Check(d); len(f) > 0 {
			t.Errorf("Check: got %v, want none (IBR-122-AE allows E, O and Z)", f)
		}
	})
}
