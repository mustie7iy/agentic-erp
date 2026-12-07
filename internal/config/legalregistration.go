package config

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mustie7iy/agentic-erp/internal/platform/iso3166"
)

// LegalRegistration is the company's legal registration as its e-invoices
// name it (OpenPeppol PINT AE Billing 1.0.4: the seller legal registration
// identifier IBT-030 with its type BTAE-15 and, by type, the authority
// BTAE-12 or the passport's issuing country BTAE-18; IBR-150-AE,
// IBR-181-AE, IBR-173-AE, IBR-172-AE, IBR-012-AE; ADR-0061 As built A001).
// A company's own master data, held beside its postal address: optional
// here, as a document that needs it is kept invalid naming it rather than
// a configuration refused.
type LegalRegistration struct {
	// Type is the registration's kind as PINT AE codes it: TL a
	// commercial or trade licence, EID an Emirates ID, PAS a passport, CD
	// a cabinet decision.
	Type string `yaml:"type" json:"type"`
	// Identifier is the registration's number.
	Identifier string `yaml:"identifier" json:"identifier"`
	// Authority is the name of the authority that issued it (BTAE-12),
	// required for a trade licence (IBR-172-AE) and optional for an
	// Emirates ID or a cabinet decision; a passport names its issuing
	// country instead.
	Authority string `yaml:"authority,omitempty" json:"authority,omitempty"`
	// PassportCountry is a passport's issuing country (BTAE-18, ISO 3166
	// two letters), required for a passport (IBR-012-AE, IBR-013-AE) and
	// refused for any other type.
	PassportCountry string `yaml:"passport_country,omitempty" json:"passport_country,omitempty"`
}

// Agency is the agency an e-invoice names beside the identifier
// (@schemeAgencyName): a passport's issuing country (BTAE-18), any other
// type's authority (BTAE-12), "" for none.
func (r LegalRegistration) Agency() string {
	if r.Type == LegalPassport {
		return r.PassportCountry
	}
	return r.Authority
}

// The types of a seller's legal registration (PINT AE BTAE-15; IBR-173-AE).
const (
	LegalTradeLicence  = "TL"
	LegalEmiratesID    = "EID"
	LegalPassport      = "PAS"
	LegalCabinetDecree = "CD"
)

// LegalClientID is the further type a buyer may name (BTAE-16; IBR-183-AE's
// test lists it, its message does not, and the specification defines it
// nowhere: ADR-0061 As built A001, A002); a seller may not.
const LegalClientID = "CL"

// LegalTypes are the types IBR-173-AE allows a seller in the UAE; the
// e-invoice's check reads them too.
func LegalTypes() []string {
	return []string{LegalTradeLicence, LegalEmiratesID, LegalPassport, LegalCabinetDecree}
}

// LegalParty is whose legal registration is checked: the types the party
// may name and the business terms and rules a finding cites.
type LegalParty struct {
	Types                 []string
	TypeTerm, CountryTerm string // BTAE-15 and BTAE-18 for a seller, BTAE-16 and BTAE-19 for a buyer
	CountryRule           string // IBR-013-AE for a seller, IBR-011-AE for a buyer
}

// SellerLegal is the seller's legal registration (IBT-030): the company's.
func SellerLegal() LegalParty {
	return LegalParty{Types: LegalTypes(), TypeTerm: "BTAE-15", CountryTerm: "BTAE-18", CountryRule: "IBR-013-AE"}
}

// BuyerLegal is the buyer's legal registration (IBT-047): a business
// partner's (ADR-0061 As built A002), which may also be CL (IBR-183-AE's
// test lists it).
func BuyerLegal() LegalParty {
	return LegalParty{Types: append(LegalTypes(), LegalClientID), TypeTerm: "BTAE-16", CountryTerm: "BTAE-19", CountryRule: "IBR-011-AE"}
}

// The longest identifier and authority name a registration holds: PINT
// AE bounds neither, so they are a trade register's numbers and an
// authority's name with room to spare.
const (
	MaxLegalIdentifier = 100
	MaxLegalAuthority  = 200
)

// LegalFinding is what Check finds wrong with one field of a legal
// registration: the field (type, identifier, authority or
// passport_country) and why.
type LegalFinding struct{ Field, Message string }

// Check checks a legal registration as the party may name it: a known
// type, an identifier and, by type, the authority or the passport's
// issuing country, each text printable within its bound. The company's
// configuration and a business partner's registration are checked by it
// alike (ADR-0061 As built A001, A002).
func (r LegalRegistration) Check(party LegalParty) []LegalFinding {
	var out []LegalFinding
	if !slices.Contains(party.Types, r.Type) {
		out = append(out, LegalFinding{"type", fmt.Sprintf("type %q is not one of %s (PINT AE %s)", r.Type, strings.Join(party.Types, ", "), party.TypeTerm)})
	}
	out = append(out, legalText("identifier", r.Identifier, true, MaxLegalIdentifier)...)
	out = append(out, legalText("authority", r.Authority, r.Type == LegalTradeLicence, MaxLegalAuthority)...)
	switch {
	case r.Type == LegalPassport && r.Authority != "":
		out = append(out, LegalFinding{"authority", "a passport names its issuing country (passport_country), not an authority"})
	case r.Type == LegalPassport && !iso3166.Valid(r.PassportCountry):
		out = append(out, LegalFinding{"passport_country", fmt.Sprintf("a passport names its issuing country, an ISO 3166-1 alpha-2 code (PINT AE %s, %s)",
			party.CountryTerm, party.CountryRule)})
	case r.Type != LegalPassport && r.PassportCountry != "":
		out = append(out, LegalFinding{"passport_country", "only a passport (type PAS) names an issuing country"})
	}
	return out
}

// legalRegistration checks the company's legal registration when it has
// one, as the seller's (Check).
func (v *validator) legalRegistration(p string, r *LegalRegistration) {
	if r == nil {
		return
	}
	for _, f := range r.Check(SellerLegal()) {
		v.err(p+".legal_registration."+f.Field, "%s", f.Message)
	}
}

// legalText checks one text of the registration: given when required, no
// blank around it, printable, and within its bound.
func legalText(field, s string, required bool, limit int) []LegalFinding {
	switch n := utf8.RuneCountInString(s); {
	case s == "" && required:
		return []LegalFinding{{field, field + " is required"}}
	case strings.TrimSpace(s) != s || strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0:
		return []LegalFinding{{field, "must have no blank around it and only printable characters"}}
	case n > limit:
		return []LegalFinding{{field, fmt.Sprintf("is at most %d characters, not %d", limit, n)}}
	}
	return nil
}
