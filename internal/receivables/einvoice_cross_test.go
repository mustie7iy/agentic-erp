package receivables_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// buyerTRN is the customer's UAE TRN (illustrative: 15 digits).
const buyerTRN = "100987654300003"

// einvoiceEnv is advanceEnv for a company that can render UAE e-invoices:
// its postal address in Dubai and trade licence (A001), E0 with an
// exemption reason (V029), the API with object storage, and the customer
// in Dubai with its TRN.
func einvoiceEnv(t *testing.T) discountEnv {
	t.Helper()
	e := advanceEnv(t, &advanceRule, func(c *config.Company) {
		c.PostalAddress = &config.PostalAddress{Line1: "Office 1201, Gulf Tower", City: "Dubai", Region: "AE-DU", CountryCode: "AE"}
		c.LegalRegistration = &config.LegalRegistration{Type: config.LegalTradeLicence, Identifier: "DED-123456",
			Authority: "Dubai Department of Economy and Tourism"}
		for i := range c.TaxCodes {
			if c.TaxCodes[i].Code == "E0" {
				c.TaxCodes[i].ExemptionReason = "DL8.46.3"
			}
		}
	})
	store := blobstore.Dir{Root: t.TempDir()}
	e.API = apitest.NewWith(t, func(c *app.Config) { c.Objects = store })
	for _, p := range []string{"einvoicing.outgoing.read", "einvoicing.outgoing.render"} {
		e.Tenant.Grant(t, p, e.Tenant.Human)
	}
	ten, by := e.Tenant.ID, e.Tenant.Human.ID
	pgtest.Exec(t, `UPDATE partner.business_partner SET country_code = 'AE', version = version + 1 WHERE tenant_id = $1 AND id = $2`, ten, e.customer)
	pgtest.Exec(t, `INSERT INTO partner.address (tenant_id, id, partner_id, purpose, line1, city, region, country_code, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'legal', 'Shop 4, Al Wasl Road', 'Dubai', 'AE-DU', 'AE', '2026-01-01', $3)`, ten, e.customer, by)
	pgtest.Exec(t, `INSERT INTO partner.tax_identifier (tenant_id, partner_id, scheme, value_cipher, value_fingerprint, value_last4, created_by, updated_by)
		VALUES ($1, $2, 'AE_VAT_TRN', $3, $4, right($5, 4), $6, $6)`, ten, e.customer, apitest.Seal(t, ten, buyerTRN), apitest.Fingerprint(t, ten, buyerTRN),
		buyerTRN, by)
	return e
}

// rendered renders the customer invoice's e-invoice and answers its
// status, type code and the rules it breaks.
func (e discountEnv) rendered(t *testing.T, invoice map[string]any, code int) string {
	t.Helper()
	got, _ := e.Must(code, "POST", "/v1/outgoing-e-invoices", fmt.Sprintf(`{"customer_invoice_id": "%v"}`, invoice["id"]), "")
	out := fmt.Sprint(got["status"], " ", got["type_code"])
	for _, p := range got["problems"].([]any) {
		out += " " + p.(map[string]any)["rule"].(string)
	}
	return out
}

// TestFinalInvoiceOfAnAdvanceRendered (batch 113F's integration, V005 ×
// A001 and A002): a final invoice cleared against a received advance
// renders as any invoice, the clearing changing nothing it reads. Of
// standard-rated items it is a valid tax invoice 380, its buyer named by
// TRN with no legal registration; of exempt items only it is a commercial
// invoice 480, invalid until the customer holds a legal registration
// (IBR-136-AE), then valid.
func TestFinalInvoiceOfAnAdvanceRendered(t *testing.T) {
	for _, c := range []struct {
		name, code, emirate, advance, want, registered string
		amount                                         int64
	}{
		{"standard-rated", "S5", "AE-DU", "10500.00", "valid 380", "", 1050000},
		{"exempt", "E0", "", "10000.00", "invalid 480 einvoicing.pint_ae.buyer_legal_registration", "valid 480", 1000000},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := einvoiceEnv(t)
			dp := e.received(t, e.requested(t, e.advance(c.advance, c.code, c.emirate)), e.receipt(t, c.amount, "2026-03-20").ID)
			item := strings.Replace(e.item("20000.00", c.code, c.emirate), "{", `{"description": "Office chairs", `, 1) // IBG-25 names the item
			invoice := e.invoiced(t, "2026-03-24", item)
			if got := e.clear(t, dp, invoice, ""); got["status"] != "cleared" {
				t.Fatalf("the advance: got %v, want cleared against the final invoice", got["status"])
			}
			if got := e.rendered(t, invoice, 201); got != c.want {
				t.Errorf("the final invoice's e-invoice: got %s, want %s", got, c.want)
			}
			if c.registered == "" {
				return
			}
			pgtest.Exec(t, `INSERT INTO partner.legal_registration (tenant_id, partner_id, type, identifier_cipher, identifier_last4, authority,
				created_by, updated_by) VALUES ($1, $2, 'TL', $3, '7890', 'Dubai Department of Economy and Tourism', $4, $4)`,
				e.Tenant.ID, e.customer, apitest.Seal(t, e.Tenant.ID, "DED-567890"), e.Tenant.Human.ID)
			if got := e.rendered(t, invoice, 200); got != c.registered {
				t.Errorf("rendered again with the customer's registration: got %s, want %s", got, c.registered)
			}
		})
	}
}

// TestIssuedInvoiceNotReversed (V001 × ADR-0061 §9): an invoice whose
// e-invoice was rendered valid, issued, is not reversed but credited
// (409 receivables.invoice_not_reversible); one whose e-invoice is
// invalid was never issued and is reversed, and is not rendered again.
func TestIssuedInvoiceNotReversed(t *testing.T) {
	for _, c := range []struct {
		name, code, emirate, rendered string
		status                        int
	}{
		{"issued", "S5", "AE-DU", "valid 380", 409},
		{"invalid", "E0", "", "invalid 480 einvoicing.pint_ae.buyer_legal_registration", 200},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := einvoiceEnv(t)
			item := strings.Replace(e.item("2000.00", c.code, c.emirate), "{", `{"description": "Office chairs", `, 1)
			invoice := e.invoiced(t, "2026-03-24", item)
			if got := e.rendered(t, invoice, 201); got != c.rendered {
				t.Fatalf("the e-invoice: got %s, want %s", got, c.rendered)
			}
			path := fmt.Sprintf("/v1/customer-invoices/%v:reverse", invoice["id"])
			if c.status == 409 {
				p := e.Problem(409, "receivables.invoice_not_reversible", "POST", path, reverseBecause, `"2"`)
				if detail, _ := p["detail"].(string); !strings.Contains(detail, "e-invoice was issued") {
					t.Errorf("detail: got %q, want it to say the e-invoice was issued", detail)
				}
				return
			}
			got, _ := e.Must(200, "POST", path, reverseBecause, `"2"`)
			if got["status"] != "reversed" {
				t.Errorf("the invoice whose e-invoice is invalid: got %v, want reversed", got["status"])
			}
			e.Problem(409, "einvoicing.document_not_posted", "POST", "/v1/outgoing-e-invoices", fmt.Sprintf(`{"customer_invoice_id": "%v"}`, invoice["id"]), "")
		})
	}
}
