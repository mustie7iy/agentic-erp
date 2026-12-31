package partner_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// licensed is a supplier's body with a trade licence as its legal
// registration (ADR-0061 As built A002).
func (e env) licensed(name string) string {
	return strings.Replace(e.supplier(name, 0), `"reason"`, `"legal_registration": {"type": "TL", "identifier": "DED-1234567",
		"authority": "Dubai Department of Economy and Tourism"}, "reason"`, 1)
}

// invoiceParty is the partner as a tax invoice names it.
func (e env) invoiceParty(t *testing.T, pid string) partner.InvoiceParty {
	t.Helper()
	var out partner.InvoiceParty
	if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) (err error) {
		out, _, err = partner.InvoiceParties{Keys: apitest.FieldKeys()}.Party(ctx, uuid.MustParse(pid), "AE_VAT_TRN", e.day)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// legalOf is the partner's legal registration as its read shows it:
// "type last4 authority country", "" for none.
func legalOf(p map[string]any) string {
	l, ok := p["legal_registration"].(map[string]any)
	if !ok {
		return ""
	}
	return fmt.Sprint(l["type"], " ", l["identifier_last4"], " ", l["authority"], " ", l["passport_country"])
}

// TestLegalRegistration (A002): a partner is created with a legal
// registration and given another by an approved update change; its reads
// show the type, the identifier's last four characters and the authority
// or the passport's country, never the identifier, nor does its change,
// an event or an audit record; a tax invoice reads it in clear.
func TestLegalRegistration(t *testing.T) {
	e := setup(t)
	p, c := e.create(t, e.licensed("Desert Rose"))
	if got, want := legalOf(p), "TL 4567 Dubai Department of Economy and Tourism <nil>"; got != want {
		t.Errorf("created: got %q, want %q", got, want)
	}
	e.mustApply(t, id(c))
	if got, want := fmt.Sprint(e.invoiceParty(t, id(p)).Legal), "&{TL DED-1234567 Dubai Department of Economy and Tourism }"; got != want {
		t.Errorf("as a tax invoice names it: got %s, want %s", got, want)
	}
	change, _ := e.Must(201, "POST", "/v1/partner-changes", e.update(id(p), `{"legal_registration": {"type": "PAS", "identifier": "n 1234 567",
		"passport_country": "IN"}}`), "")
	if got, _ := e.Must(200, "GET", "/v1/business-partners/"+id(p), "", ""); legalOf(got) != legalOf(p) {
		t.Errorf("pending: got %q, want the registration unchanged, %q", legalOf(got), legalOf(p))
	}
	e.mustApply(t, id(change))
	got, tag := e.Must(200, "GET", "/v1/business-partners/"+id(p), "", "")
	if want := "PAS 4567 <nil> IN"; legalOf(got) != want {
		t.Errorf("replaced: got %q, want %q", legalOf(got), want)
	}
	if tag != `"3"` {
		t.Errorf("the partner's version: got %s, want \"3\" (created, approved, updated)", tag)
	}
	if got, want := fmt.Sprint(e.invoiceParty(t, id(p)).Legal), "&{PAS N1234567  IN}"; got != want {
		t.Errorf("replaced, as a tax invoice names it (upper case without white space): got %s, want %s", got, want)
	}
	var version int
	pgtest.Scan(t, `SELECT version FROM partner.legal_registration WHERE partner_id = $1`, []any{id(p)}, &version)
	if version != 2 {
		t.Errorf("the registration's version: got %d, want 2", version)
	}
	updated := e.events(t, "business_partner_updated")
	if len(updated) != 1 || fmt.Sprint(updated[0]["changed_fields"]) != "[legal_registration]" {
		t.Errorf("BusinessPartnerUpdated: got %v, want one naming legal_registration", updated)
	}
	var leaked int
	pgtest.Scan(t, `SELECT (SELECT count(*) FROM partner.outbox WHERE tenant_id = $1 AND payload::text ~* 'DED-1234567|N1234567|n 1234 567')
		+ (SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND detail::text ~* 'DED-1234567|N1234567|n 1234 567')
		+ (SELECT count(*) FROM partner.partner_change WHERE tenant_id = $1 AND payload::text ~* 'DED-1234567|N1234567|n 1234 567')`,
		[]any{e.ten.ID}, &leaked)
	if leaked != 0 {
		t.Errorf("events, audit records and changes naming the identifier: got %d, want 0", leaked)
	}
	read, _ := e.Must(200, "GET", "/v1/partner-changes/"+id(change), "", "")
	if l := fmt.Sprint(read["payload"]); strings.Contains(l, "cipher") || !strings.Contains(l, "identifier_last4:4567") {
		t.Errorf("the change as read: got %s, want the last four characters and no sealed value", l)
	}
}

// TestLegalRegistrationRefused (A002): a registration is checked as the
// company's own is, on creation and in an update change alike, each
// refusal naming its field.
func TestLegalRegistrationRefused(t *testing.T) {
	e := setup(t)
	p := e.active(t, "Muster", 0)
	for _, c := range []struct{ name, registration, field string }{
		{"an unknown type", `{"type": "XX", "identifier": "1"}`, "type"},
		{"a blank around the identifier", `{"type": "EID", "identifier": " 784"}`, "identifier"},
		{"a trade licence without its authority", `{"type": "TL", "identifier": "DED-1"}`, "authority"},
		{"a passport with an authority", `{"type": "PAS", "identifier": "N1", "authority": "Office", "passport_country": "IN"}`, "authority"},
		{"a passport without its country", `{"type": "PAS", "identifier": "N1"}`, "passport_country"},
		{"a passport's country not in ISO 3166-1", `{"type": "PAS", "identifier": "N1", "passport_country": "UK"}`, "passport_country"},
		{"a country on an Emirates ID", `{"type": "EID", "identifier": "784", "passport_country": "AE"}`, "passport_country"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := e.in(t)
			body := strings.Replace(e.supplier("N", 0), `"reason"`, `"legal_registration": `+c.registration+`, "reason"`, 1)
			got := e.Problem(422, "partner.invalid_legal_registration", "POST", "/v1/business-partners", body, "")
			if f := fieldOf(got); f != "legal_registration."+c.field {
				t.Errorf("on creation: got field %s, want legal_registration.%s", f, c.field)
			}
			got = e.Problem(422, "partner.invalid_legal_registration", "POST", "/v1/partner-changes",
				e.update(id(p), `{"legal_registration": `+c.registration+`}`), "")
			if f := fieldOf(got); f != "payload.legal_registration."+c.field {
				t.Errorf("in a change: got field %s, want payload.legal_registration.%s", f, c.field)
			}
		})
	}
	t.Run("an identifier in Arabic script is kept whole", func(t *testing.T) {
		e := e.in(t)
		p, _ := e.create(t, strings.Replace(e.supplier("N", 0), `"reason"`, `"legal_registration": {"type": "TL", "identifier": "رخصة 123",
			"authority": "Dubai DET"}, "reason"`, 1))
		if got, want := legalOf(p), "TL ة123 Dubai DET <nil>"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("a client ID and a cabinet decision pass", func(t *testing.T) {
		e := e.in(t)
		e.Must(201, "POST", "/v1/partner-changes", e.update(id(p), `{"legal_registration": {"type": "CL", "identifier": "CL-1"}}`), "")
		q := e.active(t, "Q", 0)
		e.Must(201, "POST", "/v1/partner-changes", e.update(id(q), `{"legal_registration": {"type": "CD", "identifier": "CD-1", "authority": "Cabinet"}}`), "")
	})
}

// fieldOf is the field a problem's first error names.
func fieldOf(problem map[string]any) any {
	errs, _ := problem["errors"].([]any)
	if len(errs) == 0 {
		return nil
	}
	return errs[0].(map[string]any)["field"]
}

// TestLegalRegistrationPrivacy (A002, ADR-0079 §11-§12): while the
// partner's personal data is blocked its registration's last four
// characters are masked to a caller without partner.privacy.read_blocked
// and a tax invoice does not open it; a deletion run blanks the
// identifier and its last four characters, in the registration and in
// its changes, keeping the type and the passport's country.
func TestLegalRegistrationPrivacy(t *testing.T) {
	e := privacyEnv(t)
	body := strings.Replace(e.supplier("Layla Haddad", 0), `"reason"`, `"legal_registration": {"type": "EID", "identifier": "784-1980-1234567-1"},
		"reason"`, 1)
	p, c := e.create(t, body)
	e.mustApply(t, id(c))
	e.blockPersonal(t, p)
	got, _ := e.Must(200, "GET", "/v1/business-partners/"+id(p), "", "")
	if want := "EID " + partner.MaskedLast4 + " <nil> <nil>"; legalOf(got) != want {
		t.Errorf("blocked: got %q, want %q", legalOf(got), want)
	}
	if l := e.invoiceParty(t, id(p)).Legal; l != nil {
		t.Errorf("blocked, as a tax invoice names it: got %v, want none opened", l)
	}
	if skip := e.blank(t, p, blockedAt(t, p)); skip != "" {
		t.Fatalf("blanked: got skipped %q", skip)
	}
	got, _ = e.Must(200, "GET", "/v1/business-partners/"+id(p), "", "")
	if want := "EID " + partner.DeletedLast4 + " <nil> <nil>"; legalOf(got) != want {
		t.Errorf("blanked: got %q, want %q", legalOf(got), want)
	}
	var opened string
	if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
		var sealed []byte
		pgtest.Scan(t, `SELECT identifier_cipher FROM partner.legal_registration WHERE partner_id = $1`, []any{id(p)}, &sealed)
		var err error
		opened, err = apitest.FieldKeys().Open(ctx, e.ten.ID, sealed)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if want := strings.ToUpper(partner.DeletedText); opened != want {
		t.Errorf("the sealed identifier, blanked: got %q, want %q", opened, want)
	}
	var left int
	pgtest.Scan(t, `SELECT count(*) FROM partner.partner_change WHERE partner_id = $1 AND payload::text ~ '4567|cipher'`, []any{id(p)}, &left)
	if left != 0 {
		t.Errorf("changes still naming the identifier: got %d, want 0", left)
	}
}

// TestLegalRegistrationUnreadable (A002): a registration whose sealed
// identifier does not open fails the tax invoice's read with the partner
// named, rather than naming the buyer without it.
func TestLegalRegistrationUnreadable(t *testing.T) {
	ten := pgtest.NewTenant(t)
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO partner.business_partner (tenant_id, id, number, kind, name, country_code, status, created_by, updated_by)
		VALUES ($1, $2, 'BP1', 'organization', 'Desert Rose', 'AE', 'active', $3, $3)`, ten.ID, id, ten.Human.ID)
	pgtest.Exec(t, `INSERT INTO partner.legal_registration (tenant_id, partner_id, type, identifier_cipher, identifier_last4, authority, created_by, updated_by)
		VALUES ($1, $2, 'TL', '\x00', '4567', 'Dubai DET', $3, $3)`, ten.ID, id, ten.Human.ID)
	err := apitest.InRequest(t, ten, ten.Human, func(ctx context.Context) error {
		_, _, err := partner.InvoiceParties{Keys: apitest.FieldKeys()}.Party(ctx, id, "AE_VAT_TRN", time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
		return err
	})
	if want := "open the legal registration of business partner " + id.String(); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got %v, want an error containing %q", err, want)
	}
}
