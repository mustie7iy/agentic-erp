package config

import (
	"github.com/mustie7iy/agentic-erp/internal/platform/iso3166"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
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
// test lists it, ADR-0061 As built A001); a seller may not.
const LegalClientID = "CL"

// LegalTypes are the types IBR-173-AE allows a seller in the UAE; the
// e-invoice's check reads them too.
func LegalTypes() []string {
	return []string{LegalTradeLicence, LegalEmiratesID, LegalPassport, LegalCabinetDecree}
}

// The longest identifier and authority name the configuration holds:
// PINT AE bounds neither, so they are a trade register's numbers and an
// authority's name with room to spare.
const (
	maxLegalIdentifier = 100
	maxLegalAuthority  = 200
)

// legalRegistration checks the company's legal registration when it has
// one: a known type, an identifier and, by type, the authority or the
// passport's issuing country, each text printable within its bound.
func (v *validator) legalRegistration(p string, r *LegalRegistration) {
	if r == nil {
		return
	}
	p += ".legal_registration"
	if !slices.Contains(LegalTypes(), r.Type) {
		v.err(p+".type", "type %q is not one of %s (PINT AE BTAE-15)", r.Type, strings.Join(LegalTypes(), ", "))
	}
	v.legalText(p+".identifier", r.Identifier, true, maxLegalIdentifier)
	v.legalText(p+".authority", r.Authority, r.Type == LegalTradeLicence, maxLegalAuthority)
	switch {
	case r.Type == LegalPassport && r.Authority != "":
		v.err(p+".authority", "a passport names its issuing country (passport_country), not an authority")
	case r.Type == LegalPassport && !iso3166.Valid(r.PassportCountry):
		v.err(p+".passport_country", "a passport names its issuing country, an ISO 3166-1 alpha-2 code (PINT AE BTAE-18, IBR-013-AE)")
	case r.Type != LegalPassport && r.PassportCountry != "":
		v.err(p+".passport_country", "only a passport (type PAS) names an issuing country")
	}
}

// legalText checks one text of the registration: given when required, no
// blank around it, printable, and within its bound.
func (v *validator) legalText(path, s string, required bool, limit int) {
	switch n := utf8.RuneCountInString(s); {
	case s == "" && required:
		v.err(path, "%s is required", path[strings.LastIndex(path, ".")+1:])
	case strings.TrimSpace(s) != s || strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0:
		v.err(path, "must have no blank around it and only printable characters")
	case n > limit:
		v.err(path, "is at most %d characters, not %d", limit, n)
	}
}
