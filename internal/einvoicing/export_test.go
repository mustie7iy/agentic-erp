package einvoicing_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// foreignCustomer inserts an active customer of 5000 in India, its legal
// address in Mumbai, Maharashtra (MH), with no UAE TRN.
func (s *uae) foreignCustomer(t *testing.T) uuid.UUID {
	t.Helper()
	ten, by := s.f.Tenant.ID, s.f.Tenant.Human.ID
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO partner.business_partner (tenant_id, id, number, kind, name, country_code, status, created_by, updated_by)
		VALUES ($1, $2, 'BP80000009', 'organization', 'Mumbai Traders Pvt Ltd', 'IN', 'active', $3, $3)`, ten, id, by)
	pgtest.Exec(t, `INSERT INTO partner.partner_role (tenant_id, partner_id, role, created_by) VALUES ($1, $2, 'customer', $3)`, ten, id, by)
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, ten, id, s.le, s.f.Account(t, "5000", "120000"), by)
	pgtest.Exec(t, `INSERT INTO partner.address (tenant_id, id, partner_id, purpose, line1, city, region, country_code, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'legal', '12 Marine Drive', 'Mumbai', 'MH', 'IN', '2026-01-01', $3)`, ten, id, by)
	return id
}

// TestRenderExport (V022): a zero-rated invoice to a customer abroad is
// an export: valid with the exports flag (BTAE-02 00000001), the buyer's
// predefined electronic address 9900000099, no buyer TRN, and the goods
// delivered to its address.
func TestRenderExport(t *testing.T) {
	s := uaeSetup(t, dubai)
	invoice := s.posted(t, s.foreignCustomer(t), "", "AED", s.item("2000.00", "AED", "Z0"))
	got := s.render(t, 201, fmt.Sprintf(`{"customer_invoice_id": %q}`, invoice))
	check(t, "status, type code, flags, problems", words(got["status"], got["type_code"], got["transaction_type"], rulesOf(got)), "valid 380 00000001")
	d := s.content(t, got["id"].(string))
	check(t, "the buyer", words(d.Buyer.EndpointScheme, d.Buyer.Endpoint, d.Buyer.TRN == "", d.Buyer.Address.Country, d.Buyer.Address.Subentity), "0235 9900000099 true IN MH")
	if d.Delivery == nil {
		t.Fatal("the deliver-to address: got none, want the buyer's")
	}
	check(t, "the deliver-to address", words(d.Delivery.Line1, d.Delivery.City, d.Delivery.Subentity, d.Delivery.Country), "12 Marine Drive Mumbai MH IN")
	var event, audit string
	pgtest.Scan(t, `SELECT (SELECT payload->>'transaction_type' FROM einvoicing.outbox WHERE tenant_id = $1 AND aggregate_id = $2
			AND event_type = 'com.example.erp.einvoicing.outgoing_einvoice_rendered.v1'),
		(SELECT detail->>'transaction_type' FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2 AND action = 'einvoicing.outgoing.rendered')`,
		[]any{s.f.Tenant.ID, got["id"]}, &event, &audit)
	check(t, "the flags OutgoingEInvoiceRendered and its audit record carry", words(event, audit), "00000001 00000001")
}

// TestRenderCommercial (V022, A002): an invoice of out-of-scope items only
// is a commercial invoice 480, invalid naming the customer and its
// missing legal registration (IBT-047, IBR-136-AE); once the customer has
// one, rendered again it is valid and names it, here a passport with its
// issuing country, opened from its sealed row.
func TestRenderCommercial(t *testing.T) {
	s := uaeSetup(t, dubai)
	invoice := s.posted(t, s.customer, "", "AED", s.item("500.00", "AED", "OS"))
	got := s.render(t, 201, fmt.Sprintf(`{"customer_invoice_id": %q}`, invoice))
	check(t, "status, type code, flags, problems", words(got["status"], got["kind"], got["type_code"], got["transaction_type"], rulesOf(got)),
		"invalid invoice 480 00000000 einvoicing.pint_ae.buyer_legal_registration IBT-047")
	problems, _ := got["problems"].([]any)
	first, _ := problems[0].(map[string]any)
	if msg, _ := first["message"].(string); !strings.Contains(msg, "business partner BP80000001's legal_registration") {
		t.Errorf("the problem: got %q, want it to name business partner BP80000001 and legal_registration", msg)
	}
	pgtest.Exec(t, `INSERT INTO partner.legal_registration (tenant_id, partner_id, type, identifier_cipher, identifier_last4, passport_country, created_by, updated_by)
		VALUES ($1, $2, 'PAS', $3, '4567', 'IN', $4, $4)`, s.f.Tenant.ID, s.customer, apitest.Seal(t, s.f.Tenant.ID, "N1234567"), s.f.Tenant.Human.ID)
	got = s.render(t, 200, fmt.Sprintf(`{"customer_invoice_id": %q}`, invoice))
	check(t, "rendered again", words(got["status"], got["type_code"]), "valid 480")
	d := s.content(t, got["id"].(string))
	check(t, "the buyer's legal registration", fmt.Sprint(d.Buyer.Legal), "&{N1234567 PAS IN}")
}
