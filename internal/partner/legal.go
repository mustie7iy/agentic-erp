package partner

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A business partner's legal registration (ADR-0061 As built A002): what
// a UAE commercial invoice or credit note names as the buyer's (PINT AE
// Billing 1.0.4, IBT-047 with its type BTAE-16, IBR-136-AE). It is the
// partner's general data, as its tax identifiers are: set at creation or
// by an approved update change, replaced and never removed, checked as the
// company's own registration is (config.LegalRegistration.Check), and its
// identifier sealed (ADR-0018: a national identifier when the partner is
// a person), shown by its last four characters only, masked while the
// partner's personal data is blocked and blanked by a deletion run
// (ADR-0079 §11, §12). Events and audit records name the field changed,
// never its value.

// LegalRegistration is a row of partner.legal_registration, masked: the
// identifier's last four characters stand for it.
type LegalRegistration struct {
	Type            string  `json:"type"`
	IdentifierLast4 string  `json:"identifier_last4"`
	Authority       *string `json:"authority"`
	PassportCountry *string `json:"passport_country"`
}

// sealedLegal is a legal registration as a change payload holds it.
type sealedLegal struct {
	Type             string  `json:"type"`
	IdentifierCipher []byte  `json:"identifier_cipher"`
	IdentifierLast4  string  `json:"identifier_last4"`
	Authority        *string `json:"authority,omitempty"`
	PassportCountry  *string `json:"passport_country,omitempty"`
}

// legalIn is the registration a request gives, nil for none.
func legalIn(in gen.OptPartnerLegalRegistrationInput) *config.LegalRegistration {
	r, ok := in.Get()
	if !ok {
		return nil
	}
	return &config.LegalRegistration{Type: r.Type, Identifier: r.Identifier, Authority: r.Authority.Value, PassportCountry: r.PassportCountry.Value}
}

// legalToAPI is the registration as the partner's representation shows it.
func legalToAPI(l *LegalRegistration) gen.OptPartnerLegalRegistration {
	if l == nil {
		return gen.OptPartnerLegalRegistration{}
	}
	return gen.NewOptPartnerLegalRegistration(gen.PartnerLegalRegistration{Type: l.Type, IdentifierLast4: l.IdentifierLast4,
		Authority: apitypes.OptString(l.Authority), PassportCountry: apitypes.OptString(l.PassportCountry)})
}

// sealLegal checks a registration as a buyer's (field names the request's
// field) and seals its identifier; nil for none.
func sealLegal(ctx context.Context, keys *fieldcrypt.Keyring, tenant uuid.UUID, field string, r *config.LegalRegistration) (*sealedLegal, error) {
	if r == nil {
		return nil, nil
	}
	if found := r.Check(config.BuyerLegal()); len(found) > 0 {
		return nil, problem.Invalid("partner.invalid_legal_registration", field+"."+found[0].Field, found[0].Message)
	}
	cipher, err := keys.Seal(ctx, tenant, r.Identifier)
	if err != nil {
		return nil, fmt.Errorf("partner: seal a legal registration: %w", err)
	}
	return &sealedLegal{Type: r.Type, IdentifierCipher: cipher, IdentifierLast4: fieldcrypt.Last4(r.Identifier),
		Authority: optional(r.Authority), PassportCountry: optional(r.PassportCountry)}, nil
}

// optional is nil for "", else the text.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// putLegal records the partner's legal registration, replacing the one it
// has; nil changes nothing.
func putLegal(ctx context.Context, tx pgx.Tx, p reqctx.Principal, partnerID uuid.UUID, l *sealedLegal) error {
	if l == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO partner.legal_registration AS l (tenant_id, partner_id, type, identifier_cipher, identifier_last4, authority,
			passport_country, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)
		ON CONFLICT (tenant_id, partner_id) DO UPDATE SET type = EXCLUDED.type, identifier_cipher = EXCLUDED.identifier_cipher,
			identifier_last4 = EXCLUDED.identifier_last4, authority = EXCLUDED.authority, passport_country = EXCLUDED.passport_country,
			version = l.version + 1, updated_by = EXCLUDED.updated_by`,
		p.TenantID, partnerID, l.Type, l.IdentifierCipher, l.IdentifierLast4, l.Authority, l.PassportCountry, p.ID)
	if err != nil {
		return fmt.Errorf("partner: put the legal registration of business partner %s: %w", partnerID, err)
	}
	return nil
}

// legalRow is a sealed row of partner.legal_registration as a tax invoice
// reads it; every field nil for none.
type legalRow struct {
	typ, authority, country *string
	cipher                  []byte
}

// open is the partner's legal registration in clear, as a tax invoice
// names it; nil for none.
func (l legalRow) open(ctx context.Context, keys *fieldcrypt.Keyring, tenant, partnerID uuid.UUID) (*config.LegalRegistration, error) {
	if l.typ == nil {
		return nil, nil
	}
	id, err := keys.Open(ctx, tenant, l.cipher)
	if err != nil {
		return nil, fmt.Errorf("partner: open the legal registration of business partner %s: %w", partnerID, err)
	}
	out := &config.LegalRegistration{Type: *l.typ, Identifier: id}
	if l.authority != nil {
		out.Authority = *l.authority
	}
	if l.country != nil {
		out.PassportCountry = *l.country
	}
	return out, nil
}
