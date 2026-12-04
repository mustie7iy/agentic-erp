package einvoicing

import (
	"strings"
	"testing"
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
	{"IBR-180-AE", "einvoicing.pint_ae.buyer", func(d *Document) { d.Buyer.Legal = legalOf("DED-9", "", "") }},
	{"IBR-183-AE", "einvoicing.pint_ae.buyer", func(d *Document) { d.Buyer.Legal = legalOf("DED-9", "XX", "") }},
	{"IBR-101-AE", "einvoicing.pint_ae.buyer", func(d *Document) { d.Buyer.Legal = legalOf("DED-9", "TL", " ") }},
	{"IBR-010-AE", "einvoicing.pint_ae.buyer", func(d *Document) { d.Buyer.Legal = legalOf("N2", "PAS", "") }},
	{"IBR-011-AE", "einvoicing.pint_ae.buyer", func(d *Document) { d.Buyer.Legal = legalOf("N2", "PAS", "in") }},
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
	if !strings.Contains(string(RenderPINTAE(valid(t))),
		`<cbc:CompanyID schemeAgencyID="TL" schemeAgencyName="Dubai Department of Economy and Tourism">DED-123456</cbc:CompanyID>`) {
		t.Error("the seller's legal registration is not rendered as cac:PartyLegalEntity/cbc:CompanyID with its type and authority")
	}
}
