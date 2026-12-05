package einvoicing_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// licensed gives the customer a trade licence as its legal registration,
// with its authority (A002; illustrative).
func (s *uae) licensed(t *testing.T, customer uuid.UUID) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO partner.legal_registration (tenant_id, partner_id, type, identifier_cipher, identifier_last4, authority, created_by, updated_by)
		VALUES ($1, $2, 'TL', $3, '7890', 'Dubai Department of Economy and Tourism', $4, $4)`, s.f.Tenant.ID, customer,
		apitest.Seal(t, s.f.Tenant.ID, "DED-567890"), s.f.Tenant.Human.ID)
}

// TestRenderForARegisteredBuyer (batch 113F's integration, A002 × V022,
// V029 and A004): to customers holding a legal registration, an export
// (zero-rated, to a customer abroad) and a supply under the domestic
// reverse charge alone (DRS, category AE) stay valid tax invoices 380
// naming none, and an invoice of exempt lines only, no tax invoice (IBR-151-AE),
// is a valid commercial invoice 480 naming it (IBR-136-AE, IBT-047): only
// a 480 or 81 carries the buyer's registration (ADR-0061 As built A002,
// decision 4).
func TestRenderForARegisteredBuyer(t *testing.T) {
	s := uaeSetup(t, dubai, exemptReason, withDRS(t))
	abroad := s.foreignCustomer(t)
	s.licensed(t, abroad)
	s.licensed(t, s.customer)
	for _, c := range []struct {
		name, invoice, want, legal string
	}{
		{"an export", s.posted(t, abroad, "", "AED", s.item("2000.00", "AED", "Z0")), "valid 380 00000001", "<nil>"},
		{"a reverse-charge supply", s.posted(t, s.customer, "", "AED", s.reverseChargeItem("4000.00")), "valid 380 00000000", "<nil>"},
		{"an exempt supply", s.posted(t, s.customer, "", "AED", s.item("300.00", "AED", "E0")), "valid 480 00000000",
			"&{DED-567890 TL Dubai Department of Economy and Tourism}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := *s
			in.f.Client = s.f.In(t) // a failed call stops this case, not its parent
			got := in.render(t, 201, fmt.Sprintf(`{"customer_invoice_id": %q}`, c.invoice))
			check(t, "status, type code, flags, problems", words(got["status"], got["type_code"], got["transaction_type"], rulesOf(got)), c.want)
			check(t, "the buyer's legal registration", fmt.Sprint(in.content(t, got["id"].(string)).Buyer.Legal), c.legal)
		})
	}
}
