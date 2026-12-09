package db

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// legalRegistration inserts a legal registration of the partner with the
// columns of set changed (migration 000575; ADR-0061 As built A002).
func legalRegistration(f fixture, partner uuid.UUID, set map[string]any) stmt {
	row := map[string]any{"tenant_id": f.tenant, "type": "TL", "identifier_last4": "4567", "authority": "Dubai DET", "passport_country": nil}
	for k, v := range set {
		row[k] = v
	}
	return step(`INSERT INTO partner.legal_registration (tenant_id, partner_id, type, identifier_cipher, identifier_last4, authority, passport_country,
			created_by, updated_by) VALUES ($1, $2, $3, '\x01'::bytea, $4, $5, $6, $7, $7)`,
		row["tenant_id"], partner, row["type"], row["identifier_last4"], row["authority"], row["passport_country"], f.actor)
}

// TestLegalRegistrationRules: every rule the database enforces on a
// partner's legal registration (A002, 000575): one of PINT AE's types
// (BTAE-16), the identifier's last four characters, an authority of 1 to
// 200 characters, a passport's country of two capitals; a trade licence
// names its authority, a passport its country and no authority, no other
// type a country; one per partner of the tenant; replaced, never
// deleted; and a tenant's rows are its own.
func TestLegalRegistrationRules(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name string
		set  map[string]any
		then []stmt
		want string // empty: allowed
	}{
		{"a trade licence", nil, nil, ""},
		{"a passport", map[string]any{"type": "PAS", "authority": nil, "passport_country": "IN"}, nil, ""},
		{"an Emirates ID without authority", map[string]any{"type": "EID", "authority": nil}, nil, ""},
		{"a client ID", map[string]any{"type": "CL", "authority": nil}, nil, ""},
		{"replaced, the version raised", nil, []stmt{step(`UPDATE partner.legal_registration SET type = 'CD', identifier_last4 = '9', version = version + 1`)}, ""},
		{"an unknown type", map[string]any{"type": "XX"}, nil, "legal_registration_type_check"},
		{"no last characters", map[string]any{"identifier_last4": ""}, nil, "legal_registration_last4_check"},
		{"five last characters", map[string]any{"identifier_last4": "12345"}, nil, "legal_registration_last4_check"},
		{"an empty authority", map[string]any{"type": "EID", "authority": ""}, nil, "legal_registration_authority_check"},
		{"an authority over 200 characters", map[string]any{"authority": strings.Repeat("a", 201)}, nil, "legal_registration_authority_check"},
		{"a passport's country in lower case", map[string]any{"type": "PAS", "authority": nil, "passport_country": "in"}, nil,
			"legal_registration_passport_country_check"},
		{"a trade licence without authority", map[string]any{"authority": nil}, nil, "legal_registration_by_type"},
		{"a passport without its country", map[string]any{"type": "PAS", "authority": nil}, nil, "legal_registration_by_type"},
		{"a passport with an authority", map[string]any{"type": "PAS", "passport_country": "IN"}, nil, "legal_registration_by_type"},
		{"a country on an Emirates ID", map[string]any{"type": "EID", "authority": nil, "passport_country": "AE"}, nil, "legal_registration_by_type"},
		{"a second registration", nil, []stmt{step(`INSERT INTO partner.legal_registration (tenant_id, partner_id, type, identifier_cipher, identifier_last4,
			created_by, updated_by) SELECT tenant_id, partner_id, 'EID', identifier_cipher, '1', created_by, created_by FROM partner.legal_registration`)},
			"legal_registration_pkey"},
		{"another tenant's row", map[string]any{"tenant_id": id()}, nil, "row-level security"},
		{"a registration deleted", nil, []stmt{step(`DELETE FROM partner.legal_registration`)}, "permission denied"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			err := asApp(t, f.tenant, func(tx pgx.Tx) error {
				return all(tx, append([]stmt{legalRegistration(f, f.supplier, c.set)}, c.then...)...)
			})
			if c.want == "" {
				if err != nil {
					t.Fatalf("got %v, want it allowed", err)
				}
				return
			}
			failsWith(t, err, c.want)
		})
	}
	t.Run("an unknown partner", func(t *testing.T) {
		f := newFixture(t)
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error { return all(tx, legalRegistration(f, id(), nil)) }),
			"legal_registration_tenant_id_partner_id_fkey")
	})
}

// TestLegalRegistrationDownRefused (000575): the down refuses, rather than
// drops, a partner's legal registration, which the previous version
// cannot hold (06 §6.4).
func TestLegalRegistrationDownRefused(t *testing.T) {
	need(t)
	f := newFixture(t)
	downRefused(t, migrationNamed(t, "000575_partner_legal_registration").Down, f.tenant, []stmt{legalRegistration(f, f.supplier, nil)},
		"business partners' legal registrations exist")
}
