package einvoicing

import (
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/iso3166"
)

// The types of a legal registration (BTAE-15, BTAE-16) and what each party
// may name (OpenPeppol PINT AE Billing 1.0.4, PDK 1.4.4, AE specific
// rules, read 3 Dec 2026): a seller TL, EID, PAS or CD (IBR-173-AE); a
// buyer those or CL (IBR-183-AE's test lists CL beside them, which its
// message does not name; ADR-0061 As built A001).
// The configuration holds the types (config.LegalTypes); a passport's
// issuing country is one of ISO 3166-1's (iso3166, IBR-011-AE, IBR-013-AE).
var (
	sellerLegalTypes = config.SellerLegal().Types
	buyerLegalTypes  = config.BuyerLegal().Types
)

// legalTerms are the business terms and rules of one party's legal
// registration, named in what a check finds.
type legalTerms struct {
	id, typ, authority, country string   // IBT-030 or IBT-047; BTAE-15/16; BTAE-12/11; BTAE-18/19
	types                       []string // the types the party may name
	typeRule, authorityRule     string   // IBR-181/173-AE or IBR-180/183-AE; IBR-172-AE or IBR-101-AE
	countryRule                 string   // IBR-012/013-AE or IBR-010/011-AE
}

var (
	sellerLegal = legalTerms{id: "IBT-030", typ: "BTAE-15", authority: "BTAE-12", country: "BTAE-18", types: sellerLegalTypes,
		typeRule: "IBR-181-AE, IBR-173-AE", authorityRule: "IBR-172-AE", countryRule: "IBR-012-AE, IBR-013-AE"}
	buyerLegal = legalTerms{id: "IBT-047", typ: "BTAE-16", authority: "BTAE-11", country: "BTAE-19", types: buyerLegalTypes,
		typeRule: "IBR-180-AE, IBR-183-AE", authorityRule: "IBR-101-AE", countryRule: "IBR-010-AE, IBR-011-AE"}
)

// sellerLegalRegistration checks the seller's legal registration: a seller
// addressed by scheme 0235, as every UAE seller is (C6), names it
// (IBR-150-AE), and it is as legalRegistration checks it.
func sellerLegalRegistration(d Document) []string {
	if d.Seller.Legal == nil {
		return []string{"the seller's legal registration identifier (IBT-030) is missing: a seller addressed by scheme 0235 names it (IBR-150-AE); " +
			"configure the company's legal_registration"}
	}
	return legalRegistration(*d.Seller.Legal, "the seller's", sellerLegal)
}

// buyerLegalRegistration checks the buyer's legal registration: a
// commercial invoice or credit note (480, 81) names it (IBR-136-AE), and
// one named is as legalRegistration checks it (IBR-180-AE, IBR-183-AE,
// IBR-101-AE, IBR-010-AE, IBR-011-AE; As built A001, A002). The finding
// names the customer by its number when the document knows it.
func buyerLegalRegistration(d Document) []string {
	if d.Buyer.Legal != nil {
		return legalRegistration(*d.Buyer.Legal, "the buyer's", buyerLegal)
	}
	if !d.commercial() {
		return nil
	}
	whose := "the customer's"
	if d.Buyer.Number != "" {
		whose = "business partner " + d.Buyer.Number + "'s"
	}
	return []string{"the buyer's legal registration identifier (IBT-047) is missing: a commercial invoice or credit note (480, 81) names it " +
		"(IBR-136-AE); record " + whose + " legal_registration"}
}

// legalRegistration checks a party's legal registration: its identifier,
// a type the party may name, a trade licence's authority, and a
// passport's issuing country as an ISO 3166 code.
func legalRegistration(l Legal, whose string, t legalTerms) []string {
	var out []string
	if strings.TrimSpace(l.ID) == "" {
		out = append(out, whose+" legal registration identifier ("+t.id+") is missing")
	}
	if !slices.Contains(t.types, l.Type) {
		out = append(out, whose+" legal registration type ("+t.typ+") is "+quoted(l.Type)+", not one of "+strings.Join(t.types, ", ")+
			" ("+t.typeRule+")")
	}
	switch {
	case l.Type == config.LegalTradeLicence && strings.TrimSpace(l.Agency) == "":
		out = append(out, whose+" trade licence names its authority ("+t.authority+", "+t.authorityRule+")")
	case l.Type == config.LegalPassport && !iso3166.Valid(l.Agency):
		out = append(out, whose+" passport names its issuing country, an ISO 3166 code ("+t.country+", "+t.countryRule+"), not "+quoted(l.Agency))
	}
	return out
}
