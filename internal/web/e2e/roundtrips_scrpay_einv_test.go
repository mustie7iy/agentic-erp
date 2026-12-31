package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/einvoicing"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/secrets/vaulttest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Lane scrpay's round trips of the e-invoices area (PO 2026-12-22): the
// documents received fetched, entered again, linked and dismissed; an
// outgoing e-invoice's tax data document sent again and withdrawn. What
// the providers would have done before is written as the e-invoicing
// context keeps it (its own tests run the providers' stand-ins).

const (
	gulfTRN         = "100555555500003" // the supplier's TRN, which its e-invoices state as the seller's
	gulfParticipant = "0235:1002345678" // company 2000's participant at the providers
)

// einvScene is a tenant whose approver works company 2000's e-invoices:
// three documents received and held (one the supplier's invoice a person
// entered by hand, one unreadable, one sent twice), a provider's
// connector to fetch from, and two outgoing e-invoices transmitted through
// Evatra, one whose tax data document failed and one approved.
type einvScene struct {
	stack
	f                      fixture.Env
	link, retry, dismiss   uuid.UUID
	outFailed, outApproved uuid.UUID
	fetchConnector, evatra uuid.UUID
	objects                blobstore.Store
	manualNumber           string // the invoice a person entered by hand from the document GOI-LINK
}

func newEInvScene(t *testing.T) einvScene {
	t.Helper()
	f := fixture.New(t, append([]string{"tenancy.org.read", "einvoicing.einvoice.read", "einvoicing.einvoice.manage", "einvoicing.outgoing.read",
		"einvoicing.outgoing.send", "integration.connector.read", "platform.operation.read", "receivables.invoice.read"}, fixture.InvoicePermissions...)...)
	s := einvScene{f: f, objects: blobstore.Dir{Root: t.TempDir()}}
	s.fetchConnector = s.connector(t, "Gulf provider", map[string]any{"adapter": "standin", "base_url": "https://provider.invalid", "format": "pint_ae",
		"participants": map[string]string{"2000": gulfParticipant}}, "provider")
	s.evatra = s.connector(t, "Evatra", map[string]any{"adapter": "evatra", "environment": "stage", "company_id": "C-2000", "format": "pint_ae",
		"participants": map[string]string{"2000": gulfParticipant}}, "evatra")
	s.link = s.held(t, "GOI-LINK", einvoicing.RenderPINTAE(gulfInvoice("GOI-LINK")))
	s.retry = s.held(t, "GOI-BAD", []byte("not XML"))
	s.dismiss = s.held(t, "GOI-TWICE", einvoicing.RenderPINTAE(gulfInvoice("GOI-TWICE")))
	pgtest.Exec(t, `INSERT INTO partner.tax_identifier (tenant_id, partner_id, scheme, value_cipher, value_fingerprint, value_last4, created_by, updated_by)
		VALUES ($1, $2, 'AE_VAT_TRN', $3, $4, '0003', $5, $5)`, f.Tenant.ID, f.Supplier, apitest.Seal(t, f.Tenant.ID, gulfTRN),
		apitest.Fingerprint(t, f.Tenant.ID, gulfTRN), f.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), 'average', 'AED', 'EUR', '2026-01-01', 0.25, 'ECB', $2)`, f.Tenant.ID, f.Tenant.Human.ID)
	manual, _ := f.Must(201, "POST", "/v1/supplier-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "supplier_reference": "GOI-LINK",
		"invoice_date": "2026-03-10", "gross_amount": {"amount": "1050.00", "currency": "AED"}, "tax_amount": {"amount": "50.00", "currency": "AED"},
		"items": [{"account_id": %q, "description": "Oak desks", "quantity": {"value": "4", "unit": "EA"}, "amount": {"amount": "1000.00", "currency": "AED"}}]}`,
		f.DE, f.Supplier, f.Account(t, "2000", "520000")), "")
	s.manualNumber = fmt.Sprint(manual["document_number"])
	customer := f.Customer(t, "BP-GULF-1", "Gulf Buyer LLC")
	s.outFailed = s.outgoing(t, customer, "CI-OUT-1", "TDD_FAILED")
	s.outApproved = s.outgoing(t, customer, "CI-OUT-2", "TDD_APPROVED")
	s.stack = stackWith(t, f.Tenant, f.Approver, func(cfg *app.Config) { cfg.Objects = s.objects })
	return s
}

// gulfInvoice is the supplier's PINT AE tax invoice to company 2000,
// issued on 2026-03-10: one standard-rated line of AED 1,000.00 with 50.00
// VAT.
func gulfInvoice(number string) einvoicing.Document {
	party := func(name, trn, street string) einvoicing.Party {
		return einvoicing.Party{EndpointScheme: einvoicing.EndpointScheme, Endpoint: trn[:10], Name: name, TRN: trn,
			Address: einvoicing.Address{Line1: street, City: "Dubai", Subentity: "DXB", Country: "AE"}}
	}
	return einvoicing.Document{Kind: einvoicing.KindTaxInvoice, TypeCode: einvoicing.TypeTaxInvoice, Number: number,
		IssueDate: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), Currency: "AED", Customization: einvoicing.PINTAECustomization,
		Profile: einvoicing.PINTAEProfile, TransactionType: "00000000",
		Seller: party("Gulf Office Interiors", gulfTRN, "Sheikh Zayed Road"), Buyer: party("Acme GmbH", "100234567800003", "Gulf Tower"),
		PaymentMeans: "30", Lines: []einvoicing.Line{{ID: "1", Quantity: "4", Unit: "C62", Net: 100000, Price: 25000, Name: "Desk",
			Description: "Oak desk", Category: "S", Percent: "5"}},
		Subtotals: []einvoicing.Subtotal{{Category: "S", Percent: "5", Taxable: 100000, Tax: 5000}}, Tax: 5000, LineTotal: 100000,
		TaxExclusive: 100000, TaxInclusive: 105000, Payable: 105000, Exponent: 2}
}

// connector adds an active e-invoicing provider's connector.
func (s einvScene) connector(t *testing.T, name string, settings map[string]any, secret string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO integration.connector (tenant_id, id, kind, name, settings, secret_ref, status, created_by, updated_by)
		VALUES ($1, $2, 'einvoice_provider', $3, $4, $5, 'active', $6, $6)`,
		s.f.Tenant.ID, id, name, settings, vaulttest.TenantRef(s.f.Tenant.ID, secret), s.f.Tenant.Human.ID)
	return id
}

// held keeps the message's bytes and records it as a fetch holds a
// document addressed to company 2000 that needs an order: received,
// processed, then held.
func (s einvScene) held(t *testing.T, message string, content []byte) uuid.UUID {
	t.Helper()
	sum := sha256.Sum256(content)
	ref := blobstore.Key(s.f.Tenant.ID, blobstore.KindDocuments, hex.EncodeToString(sum[:]))
	if err := s.objects.Put(context.Background(), ref, content, blobstore.PutOptions{ContentType: "application/xml"}); err != nil {
		t.Fatal(err)
	}
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO einvoicing.einvoice (tenant_id, id, connector_id, message_id, legal_entity_id, status, sha256, size, content_ref,
		fetch_operation_id, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, 'received', $6, $7, $8, gen_random_uuid(), $9, $9)`,
		s.f.Tenant.ID, id, s.fetchConnector, message, s.f.DE, sum[:], len(content), ref, s.f.Tenant.Human.ID)
	pgtest.Exec(t, `UPDATE einvoicing.einvoice SET processed_at = now(), processed_fetch_operation_id = fetch_operation_id, validated_against = $2,
		document_number = message_id, document_kind = 'invoice', issue_date = '2026-03-10', currency = 'AED', gross_amount = 105000,
		version = version + 1 WHERE id = $1`, id, einvoicing.PINTAERelease)
	pgtest.Exec(t, `UPDATE einvoicing.einvoice SET status = 'held', problem_code = 'payables.capture_needs_order',
		problem_detail = 'The invoice names no purchase order of the company.', entry_at = now(), entry_fetch_operation_id = fetch_operation_id,
		version = version + 1 WHERE id = $1`, id)
	return id
}

// outgoing records company 2000's e-invoice of a customer invoice,
// transmitted through Evatra, its tax data document in the status.
func (s einvScene) outgoing(t *testing.T, customer uuid.UUID, number, taxData string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO einvoicing.outgoing_einvoice (tenant_id, id, legal_entity_id, customer_invoice_id, customer_invoice_number, customer_id,
		kind, type_code, issue_date, currency, net_amount, tax_amount, gross_amount, specification, status, created_by, updated_by, sha256, size, content_ref)
		VALUES ($1, $2, $3, gen_random_uuid(), $4, $5, 'invoice', '380', '2026-03-24', 'AED', 100000, 5000, 105000, 'pint', 'valid', $6, $6,
		'\x`+fmt.Sprintf("%064x", 1)+`'::bytea, 10, 'k')`, s.f.Tenant.ID, id, s.f.DE, number, customer, s.f.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO einvoicing.outgoing_submission (tenant_id, id, outgoing_einvoice_id, legal_entity_id, connector_id, operation_id, filename,
		business_type, status, tracking_id, submitted_at, completed_at, tax_data_status, tax_data_at, requested_by, created_by, updated_by)
		VALUES ($1, gen_random_uuid(), $2, $3, $4, gen_random_uuid(), $5, 'B2B', 'completed', 'TRK-'||$5, now(), now(), $6, now(), $7, $7, $7)`,
		s.f.Tenant.ID, id, s.f.DE, s.evatra, number, taxData, s.f.Tenant.Human.ID)
	return id
}

// TestRoundTripsOfReceivedEInvoices: a fetch asked of the provider's
// connector (a choice of connectors alone); the unreadable document
// entered again and still held (a button); the hand-entered invoice's
// document linked to it (refused first for a number no invoice has);
// the document sent twice dismissed with a reason (refused first without
// one).
func TestRoundTripsOfReceivedEInvoices(t *testing.T) {
	endToEnd(t)
	s := newEInvScene(t)
	v := visiting(t, s.stack)
	fetches := func(t *testing.T) string {
		t.Helper()
		var n int
		pgtest.Scan(t, `SELECT count(*) FROM platform.operation WHERE tenant_id = $1`, []any{s.f.Tenant.ID}, &n)
		return fmt.Sprintf("operations=%d", n)
	}
	before := fetches(t)
	roundTrip(t, v, trip{route: "POST /e-invoices/fetch", page: ui.EInvoicesPath, form: "einvoices-fetch",
		right: map[string]string{ui.FieldEInvConnector: s.fetchConnector.String()},
		read:  fetches, want: "operations=" + fmt.Sprint(must1(t, before)+1), done: "The fetch is queued.",
		list: ui.EInvoicesPath + "?status=held", shown: []string{"GOI-LINK"}})
	doc := func(id uuid.UUID, names ...string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return apiFields(t, s.stack, s.f.Tenant.Human, "/v1/e-invoices/"+id.String(), names...)
		}
	}
	roundTrip(t, v, trip{route: "POST /e-invoices/{id}/retry", page: ui.EInvoicePath(s.retry.String()), form: "einvoice-retry",
		read: doc(s.retry, "status", "problem_code"), want: "status=held problem_code=einvoicing.unreadable",
		done: "The e-invoice is still held", shown: []string{"einvoicing.unreadable"},
		list: ui.EInvoicesPath + "?status=held", listed: []string{"GOI-BAD"}})
	roundTrip(t, v, trip{route: "POST /e-invoices/{id}/link", page: ui.EInvoicePath(s.link.String()), form: "einvoice-link",
		wrong: map[string]string{ui.FieldEInvInvoice: "M-NONE-9"}, field: ui.FieldEInvInvoice, right: map[string]string{ui.FieldEInvInvoice: s.manualNumber},
		read: doc(s.link, "status", "resolution", "supplier_invoice_number"), want: "status=entered resolution=linked supplier_invoice_number=" + s.manualNumber,
		done: "The e-invoice is linked", shown: []string{s.manualNumber},
		list: ui.EInvoicesPath + "?status=entered", listed: []string{"GOI-LINK"}})
	roundTrip(t, v, trip{route: "POST /e-invoices/{id}/dismiss", page: ui.EInvoicePath(s.dismiss.String()), form: "einvoice-dismiss",
		wrong: map[string]string{ui.FieldComment: ""}, field: ui.FieldComment, right: map[string]string{ui.FieldComment: "Sent twice by the supplier"},
		read: doc(s.dismiss, "status", "dismissal_reason"), want: "status=dismissed dismissal_reason=Sent twice by the supplier",
		done: "The e-invoice is dismissed.", shown: []string{"Sent twice by the supplier"},
		list: ui.EInvoicesPath + "?status=dismissed", listed: []string{"GOI-TWICE"}})
}

// must1 is the count a fetches reading says.
func must1(t *testing.T, reading string) int {
	t.Helper()
	var n int
	if _, err := fmt.Sscanf(reading, "operations=%d", &n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestRoundTripsOfTaxDataRequests: the failed tax data document sent
// again and the approved one withdrawn, each a button on its e-invoice's
// page.
func TestRoundTripsOfTaxDataRequests(t *testing.T) {
	endToEnd(t)
	s := newEInvScene(t)
	v := visiting(t, s.stack)
	request := func(id uuid.UUID) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			_, body := apiRead(t, s.stack, s.f.Tenant.Human, "/v1/outgoing-e-invoices/"+id.String())
			tr, _ := body["transmission"].(map[string]any) // none: the request is nil
			return fmt.Sprintf("tax_data_request=%v", tr["tax_data_request"])
		}
	}
	roundTrip(t, v, trip{route: "POST /outgoing-e-invoices/{id}/retry-tax-data", page: ui.OutgoingEInvoicePath(s.outFailed.String()), form: "outgoing-retry",
		read: request(s.outFailed), want: "tax_data_request=retry", done: "The request to send the tax data document again is queued.",
		shown: []string{"CI-OUT-1"}, list: ui.OutgoingEInvoicesPath, listed: []string{"CI-OUT-1"}})
	roundTrip(t, v, trip{route: "POST /outgoing-e-invoices/{id}/withdraw-tax-data", page: ui.OutgoingEInvoicePath(s.outApproved.String()),
		form: "outgoing-withdraw", read: request(s.outApproved), want: "tax_data_request=withdraw",
		done: "The request to withdraw the tax data document is queued.", shown: []string{"CI-OUT-2"},
		list: ui.OutgoingEInvoicesPath, listed: []string{"CI-OUT-2"}})
}

// TestEInvoicesInTheBrowser: the received documents' list, a held
// document with its ways out, the outgoing list and an e-invoice with its
// transmission, in English, French and right to left at a desktop's and
// a phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func TestEInvoicesInTheBrowser(t *testing.T) {
	s := newEInvScene(t)
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{ui.EInvoicesPath, ui.EInvoicePath(s.link.String()), ui.OutgoingEInvoicesPath, ui.OutgoingEInvoicePath(s.outFailed.String())}
	for _, l := range []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}} {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}
