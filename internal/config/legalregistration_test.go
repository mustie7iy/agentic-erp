package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// licence is a valid trade licence.
func licence() *LegalRegistration {
	return &LegalRegistration{Type: LegalTradeLicence, Identifier: "DED-123456", Authority: "Dubai Department of Economy and Tourism"}
}

// TestLegalRegistrationValidation: a registration is optional; one given
// has a PINT AE type and an identifier, a trade licence its authority, a
// passport its issuing country and no authority, and texts printable
// within their bounds (ADR-0061 As built A001).
func TestLegalRegistrationValidation(t *testing.T) {
	for _, c := range []struct {
		name   string
		mutate func(r *LegalRegistration) *LegalRegistration
		want   []string // the error paths below companies[1000].legal_registration
	}{
		{"none", func(*LegalRegistration) *LegalRegistration { return nil }, nil},
		{"a trade licence", func(r *LegalRegistration) *LegalRegistration { return r }, nil},
		{"an Emirates ID without authority", func(r *LegalRegistration) *LegalRegistration {
			return &LegalRegistration{Type: LegalEmiratesID, Identifier: "784-1980-1234567-1"}
		}, nil},
		{"a cabinet decision with its authority", func(r *LegalRegistration) *LegalRegistration { r.Type = LegalCabinetDecree; return r }, nil},
		{"a passport", func(*LegalRegistration) *LegalRegistration {
			return &LegalRegistration{Type: LegalPassport, Identifier: "N1234567", PassportCountry: "IN"}
		}, nil},
		{"at the bounds", func(r *LegalRegistration) *LegalRegistration {
			r.Identifier, r.Authority = strings.Repeat("é", 100), strings.Repeat("ق", 200)
			return r
		}, nil},
		{"an unknown type", func(r *LegalRegistration) *LegalRegistration { r.Type = "CL"; return r }, []string{"type"}},
		{"no identifier", func(r *LegalRegistration) *LegalRegistration { r.Identifier = ""; return r }, []string{"identifier"}},
		{"a blank around the identifier", func(r *LegalRegistration) *LegalRegistration { r.Identifier = " DED-1"; return r }, []string{"identifier"}},
		{"a control character", func(r *LegalRegistration) *LegalRegistration { r.Authority = "Dubai\tDET"; return r }, []string{"authority"}},
		{"too long", func(r *LegalRegistration) *LegalRegistration {
			r.Identifier, r.Authority = strings.Repeat("9", 101), strings.Repeat("a", 201)
			return r
		}, []string{"identifier", "authority"}},
		{"a trade licence without authority", func(r *LegalRegistration) *LegalRegistration { r.Authority = ""; return r }, []string{"authority"}},
		{"a passport with an authority", func(*LegalRegistration) *LegalRegistration {
			return &LegalRegistration{Type: LegalPassport, Identifier: "N1234567", Authority: "Passport office", PassportCountry: "IN"}
		}, []string{"authority"}},
		{"a passport without its country", func(*LegalRegistration) *LegalRegistration {
			return &LegalRegistration{Type: LegalPassport, Identifier: "N1234567", PassportCountry: "india"}
		}, []string{"passport_country"}},
		{"a passport's country not in ISO 3166-1", func(*LegalRegistration) *LegalRegistration {
			return &LegalRegistration{Type: LegalPassport, Identifier: "N1234567", PassportCountry: "UK"}
		}, []string{"passport_country"}},
		{"an issuing country on a licence", func(r *LegalRegistration) *LegalRegistration { r.PassportCountry = "AE"; return r }, []string{"passport_country"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			doc := fixture(t)
			doc.Companies[0].LegalRegistration = c.mutate(licence())
			var want []string
			for _, k := range c.want {
				want = append(want, "companies[1000].legal_registration."+k)
			}
			if got := errorPaths(Validate(doc, currency.Seeded())); !slices.Equal(got, want) {
				t.Errorf("errors: got %v, want %v", got, want)
			}
		})
	}
}

// TestLegalRegistrationTier: adding, changing or removing the company's
// legal registration is operational, as its postal address is: it posts
// nothing.
func TestLegalRegistrationTier(t *testing.T) {
	without := fixture(t)
	with := fixture(t)
	with.Companies[0].LegalRegistration = licence()
	renewed := fixture(t)
	renewed.Companies[0].LegalRegistration = licence()
	renewed.Companies[0].LegalRegistration.Identifier = "DED-654321"
	every := []string{"companies[1000].legal_registration.authority", "companies[1000].legal_registration.identifier",
		"companies[1000].legal_registration.type"}
	for _, c := range []struct {
		name     string
		old, new *Config
		paths    []string
	}{
		{"added", without, with, every},
		{"changed", with, renewed, []string{"companies[1000].legal_registration.identifier"}},
		{"removed", with, without, every},
	} {
		t.Run(c.name, func(t *testing.T) {
			changes, err := Diff(c.old, c.new)
			if err != nil {
				t.Fatalf("diff: %v", err)
			}
			var paths []string
			for _, ch := range changes {
				paths = append(paths, ch.Path)
				if ch.Tier != TierOperational {
					t.Errorf("%s: tier %v, want %v", ch.Path, ch.Tier, TierOperational)
				}
			}
			if !slices.Equal(paths, c.paths) {
				t.Errorf("changes: got %v, want %v", paths, c.paths)
			}
		})
	}
}

// TestLegalRegistrationAgency: an e-invoice names a passport's issuing
// country beside its number, and any other type's authority.
func TestLegalRegistrationAgency(t *testing.T) {
	passport := LegalRegistration{Type: LegalPassport, Identifier: "N1234567", PassportCountry: "IN"}
	if got := passport.Agency() + " " + licence().Agency(); got != "IN Dubai Department of Economy and Tourism" {
		t.Errorf("got %q, want the passport's country and the licence's authority", got)
	}
}
