package einvoicing

import (
	"regexp"
	"slices"
	"strings"
)

// The types of a legal registration (BTAE-15, BTAE-16) and what each party
// may name (OpenPeppol PINT AE Billing 1.0.4, PDK 1.4.4, AE specific
// rules, read 3 Dec 2026): a seller TL, EID, PAS or CD (IBR-173-AE); a
// buyer those or CL (IBR-183-AE's test lists CL beside them, which its
// message does not name; ADR-0061 As built A001).
const (
	legalTradeLicence = "TL"
	legalPassport     = "PAS"
)

var (
	sellerLegalTypes = []string{legalTradeLicence, "EID", legalPassport, "CD"}
	buyerLegalTypes  = []string{legalTradeLicence, "CL", "EID", legalPassport, "CD"}
	// isoCountry is the form of a passport's issuing country (BTAE-18,
	// BTAE-19: ISO 3166-1 alpha-2, IBR-011-AE, IBR-013-AE).
	isoCountry = regexp.MustCompile(`^[A-Z]{2}$`)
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
	case l.Type == legalTradeLicence && strings.TrimSpace(l.Agency) == "":
		out = append(out, whose+" trade licence names its authority ("+t.authority+", "+t.authorityRule+")")
	case l.Type == legalPassport && !isoCountry.MatchString(l.Agency):
		out = append(out, whose+" passport names its issuing country, an ISO 3166 code ("+t.country+", "+t.countryRule+"), not "+quoted(l.Agency))
	}
	return out
}
