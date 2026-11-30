package taxfiling_test

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/countrypack"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/taxfiling"
	"github.com/mustie7iy/agentic-erp/packs"
)

var update = flag.Bool("update", false, "rewrite testdata/faf_golden.csv from the file written (then check it by hand against Appendix 5)")

// The scene's UAE company (illustrative TRNs: 15 digits).
var aeCompany = fixture.Company{Code: "5000", Name: "Maple Gulf Trading", Country: "AE", Currency: "AED"}

const (
	sellerTRN   = "100234567800003"
	supplierTRN = "100555666700003"
	customerTRN = "100987654300003"
)

var auditPerms = []string{"tax.registration.read", "tax.audit_file.generate", "tax.audit_file.read", "receivables.invoice.read",
	"receivables.invoice.write", "receivables.invoice.post", "payables.invoice.read", "payables.invoice.capture", "payables.invoice.post",
	"platform.operation.read", "platform.operation.cancel"}

// ae is a tenant with Maple Gulf Trading (5000, AE, AED) on the UAE
// pack's tax codes and its FTA registration, a supplier and two customers
// of it, and the API with object storage.
type ae struct {
	f        fixture.Env
	le, reg  uuid.UUID
	store    blobstore.Dir
	supplier uuid.UUID
	customer uuid.UUID
	foreign  uuid.UUID
}

// aeCodes are the UAE pack's tax codes on 5000's accounts.
func aeCodes(t *testing.T) []config.TaxCode {
	t.Helper()
	lib, err := countrypack.LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	pack := lib.Get("AE", "2026.10")
	if pack == nil {
		t.Fatal("Get(AE, 2026.10): got nil, want the UAE pack")
	}
	accounts := map[string]string{"1300": "140000", "2300": "240000"}
	var codes []config.TaxCode
	for _, c := range pack.Tax.TaxCodes {
		c.Components = slices.Clone(c.Components)
		for i := range c.Components {
			c.Components[i].Account = accounts[c.Components[i].Account]
		}
		codes = append(codes, c)
	}
	return codes
}

func aeSetup(t *testing.T) *ae {
	t.Helper()
	receivables := config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true}
	f := fixture.NewWith(t, []fixture.Company{aeCompany}, func(doc *config.Config) {
		co := *doc.Company("2000")
		co.Code, co.Name, co.Currency, co.Country = aeCompany.Code, aeCompany.Name, aeCompany.Currency, aeCompany.Country
		co.ChartOfAccounts = append(slices.Clone(co.ChartOfAccounts), config.Account{Number: "240000", Name: "VAT payable", Type: config.Liability},
			receivables)
		co.TaxCodes = aeCodes(t)
		co.ManualEntryApprovalLimit, co.AutoPostLimit = "50000.00", "500000.00"
		co.TaxRegistrations = []config.TaxRegistration{{Code: "FTA_VAT", Authority: "FTA", Number: sellerTRN, ReturnType: "VAT201",
			Frequency: config.TaxQuarterly, FirstPeriodStart: "2026-01-01"}}
		doc.Companies = append(doc.Companies, co)
		doc.Company("2000").ChartOfAccounts = append(doc.Company("2000").ChartOfAccounts, receivables)
		doc.Packs = append(doc.Packs, config.PackAdoption{Company: "5000", Country: "AE", Version: "2026.10", AppliedOn: "2026-01-01"})
		for _, y := range fixture.Years() {
			for _, dt := range []string{"journal_dr", "journal_dg", "journal_dd"} {
				for _, co := range []string{"5000", "2000"} {
					doc.NumberRanges = append(doc.NumberRanges, config.NumberRange{Company: co, DocumentType: dt, FiscalYear: y, First: 100000, Last: 999999})
				}
			}
		}
	}, auditPerms...)
	s := &ae{f: f, store: blobstore.Dir{Root: t.TempDir()}}
	s.f.API = apitest.NewWith(t, func(c *app.Config) { c.Objects = s.store })
	pgtest.Scan(t, `SELECT id FROM tenancy.legal_entity WHERE tenant_id = $1 AND code = '5000'`, []any{f.Tenant.ID}, &s.le)
	pgtest.Scan(t, `SELECT id FROM tax.registration WHERE tenant_id = $1 AND code = 'FTA_VAT'`, []any{f.Tenant.ID}, &s.reg)
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), 'average', 'USD', 'AED', '2026-01-01', 3.6725, 'CBUAE', $2),
		       ($1, gen_random_uuid(), 'average', 'AED', 'EUR', '2026-01-01', 0.25, 'CBUAE', $2),
		       ($1, gen_random_uuid(), 'average', 'USD', 'EUR', '2026-01-01', 0.9, 'CBUAE', $2)`, f.Tenant.ID, f.Tenant.Human.ID)
	s.supplier = f.NewSupplier(t, "BP70000001")
	pgtest.Exec(t, `UPDATE partner.business_partner SET name = 'Gulf Office Supplies LLC', country_code = 'AE', version = version + 1 WHERE id = $1`, s.supplier)
	s.address(t, s.supplier, "AE", "AE-DU")
	s.taxID(t, s.supplier, supplierTRN)
	s.customer = s.newCustomer(t, "BP80000001", "Desert Rose Retail LLC", "AE", customerTRN)
	s.foreign = s.newCustomer(t, "BP80000002", "Acme, Inc.", "US", "")
	return s
}

// newCustomer inserts an active customer of 5000 on 120000 with NT30, its
// legal address in the country, and its UAE TRN (none for "").
func (s *ae) newCustomer(t *testing.T, number, name, country, trn string) uuid.UUID {
	t.Helper()
	ten, by := s.f.Tenant.ID, s.f.Tenant.Human.ID
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO partner.business_partner (tenant_id, id, number, kind, name, country_code, status, created_by, updated_by)
		VALUES ($1, $2, $3, 'organization', $4, $5, 'active', $6, $6)`, ten, id, number, name, country, by)
	pgtest.Exec(t, `INSERT INTO partner.partner_role (tenant_id, partner_id, role, created_by) VALUES ($1, $2, 'customer', $3)`, ten, id, by)
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, ten, id, s.le, s.f.Account(t, "5000", "120000"), by)
	s.address(t, id, country, "")
	if trn != "" {
		s.taxID(t, id, trn)
	}
	return id
}

func (s *ae) address(t *testing.T, partner uuid.UUID, country, region string) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO partner.address (tenant_id, id, partner_id, purpose, line1, city, region, country_code, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'legal', '1 Main Street', 'City', nullif($3, ''), $4, '2026-01-01', $5)`,
		s.f.Tenant.ID, partner, region, country, s.f.Tenant.Human.ID)
}

func (s *ae) taxID(t *testing.T, partner uuid.UUID, trn string) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO partner.tax_identifier (tenant_id, partner_id, scheme, value_cipher, value_fingerprint, value_last4, created_by, updated_by)
		VALUES ($1, $2, 'AE_TRN', $3, $4, right($5, 4), $6, $6)`, s.f.Tenant.ID, partner, apitest.Seal(t, s.f.Tenant.ID, trn),
		apitest.Fingerprint(t, s.f.Tenant.ID, trn), trn, s.f.Tenant.Human.ID)
}

// sale enters and posts a customer document of 5000: extra its kind's
// fields, dated and posted on day, in the currency, with items "amount
// description code[@emirate]"; it returns its id.
func (s *ae) sale(t *testing.T, customer uuid.UUID, extra, day, currency string, items ...string) string {
	t.Helper()
	var lines []string
	for _, it := range items {
		f := strings.SplitN(it, " ", 3)
		code, emirate, onLine := strings.Cut(f[2], "@")
		tax := fmt.Sprintf(`, "tax_code": %q`, code)
		if onLine {
			tax += fmt.Sprintf(`, "tax_jurisdiction": %q`, emirate)
		}
		lines = append(lines, fmt.Sprintf(`{"account_id": %q, "description": %q, "net_amount": {"amount": %q, "currency": %q}%s}`,
			s.f.Account(t, "5000", "400000"), strings.ReplaceAll(f[1], "_", " "), f[0], currency, tax))
	}
	doc, tag := s.f.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{%s"legal_entity_id": %q, "customer_id": %q, "invoice_date": %q,
		"currency": %q, "items": [%s]}`, extra, s.le, customer, day, currency, strings.Join(lines, ", ")), "")
	s.f.Must(200, "POST", "/v1/customer-invoices/"+doc["id"].(string)+":post", fmt.Sprintf(`{"posting_date": %q}`, day), tag)
	return doc["id"].(string)
}

// purchase enters and posts a supplier invoice of 5000 in AED dated and
// posted on day, with items "amount description code" on 520000.
func (s *ae) purchase(t *testing.T, ref, day, gross, tax string, items ...string) {
	t.Helper()
	var lines []string
	for _, it := range items {
		f := strings.SplitN(it, " ", 3)
		lines = append(lines, fmt.Sprintf(`{"account_id": %q, "description": %q, "quantity": {"value": "1", "unit": "EA"}, "amount": {"amount": %q,
			"currency": "AED"}, "tax_code": %q}`, s.f.Account(t, "5000", "520000"), strings.ReplaceAll(f[1], "_", " "), f[0], f[2]))
	}
	inv, tag := s.f.Must(201, "POST", "/v1/supplier-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "supplier_reference": %q,
		"invoice_date": %q, "gross_amount": {"amount": %q, "currency": "AED"}, "tax_amount": {"amount": %q, "currency": "AED"}, "items": [%s]}`,
		s.le, s.supplier, ref, day, gross, tax, strings.Join(lines, ", ")), "")
	s.f.Must(200, "POST", "/v1/supplier-invoices/"+inv["id"].(string)+":post", fmt.Sprintf(`{"posting_date": %q}`, day), tag)
}

// books posts March 2026's documents: a supplier invoice of two lines at
// V5; an AED invoice of a standard-rated line in Dubai and a zero-rated
// one; a USD export, zero-rated, to a customer whose name holds a comma;
// and an AED credit memo crediting part of the invoice's first line.
func (s *ae) books(t *testing.T) {
	t.Helper()
	s.purchase(t, "INV-77", "2026-03-05", "3150.00", "150.00", "1000.00 Office_chairs V5", "2000.00 Desks V5")
	invoice := s.sale(t, s.customer, "", "2026-03-10", "AED", "10000.00 Office_fit-out S5@AE-DU", "2000.00 Furniture_export_documents Z0")
	s.sale(t, s.foreign, "", "2026-03-12", "USD", "1000.00 =Export_of_chairs Z0")
	s.sale(t, s.customer, fmt.Sprintf(`"kind": "credit_memo", "reference_invoice_id": %q, `, invoice), "2026-03-15", "AED",
		"1000.00 Fit-out_discount S5@AE-DU")
}

// writer is the audit file writer on the package's database, its day
// 2026-04-02 in Dubai.
func (s *ae) writer(t *testing.T) *taxfiling.AuditFileWriter {
	t.Helper()
	pages, err := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	if err != nil {
		t.Fatal(err)
	}
	e := app.TaxAuditFiles(app.Config{Pages: pages, FieldKeys: apitest.FieldKeys(), Objects: s.store,
		Now: func() time.Time { return time.Date(2026, 4, 2, 6, 0, 0, 0, time.UTC) }})
	e.Product = "agentic-erp test"
	return &taxfiling.AuditFileWriter{Endpoints: e, Requesters: identity.Actors{}, Pool: pgtest.Pool(t), AppRole: "erp_app", WorkerRole: "erp_worker"}
}

func (s *ae) round(t *testing.T) {
	t.Helper()
	if _, err := s.writer(t).RunOnce(context.Background()); err != nil {
		t.Fatalf("a writer's round: %v", err)
	}
}

// generate asks for March's file and returns its Operation and the file's id.
func (s *ae) generate(t *testing.T) (op map[string]any, file string) {
	t.Helper()
	op, _ = s.f.Must(202, "POST", "/v1/tax-audit-files", fmt.Sprintf(`{"registration_id": %q, "from": "2026-03-01", "to": "2026-03-31"}`, s.reg), "")
	return op, strings.TrimPrefix(op["resource"].(string), "/v1/tax-audit-files/")
}

// content downloads a file.
func (s *ae) content(t *testing.T, id string) string {
	t.Helper()
	rec := s.f.API.Do(apitest.Req{Method: "GET", Path: "/v1/tax-audit-files/" + id + "/content", Tenant: s.f.Tenant.ID, As: s.f.Tenant.Human})
	if rec.Code != 200 {
		t.Fatalf("content: got %d %s, want 200", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// TestAuditFileGolden (T65g, ADR-0061 As built T65g): March's file of a
// small UAE company is, byte for byte, testdata/faf_golden.csv, which was
// checked by hand against Appendix 5 of the FTA's specification: the
// company row; the supplier invoice's two lines with V5 as SR; the
// invoice's lines as SR and ZR, the USD export's line with its foreign
// currency values and its customer's comma replaced, its description kept
// as text, and the credit memo's line negative; the general ledger's
// lines by date, account and entry with each account's running balance;
// each table's totals row. The file is ready with its counts, its
// Operation succeeded, the writing audited and published once.
func TestAuditFileGolden(t *testing.T) {
	s := aeSetup(t)
	s.books(t)
	op, id := s.generate(t)
	want(t, "the operation", fmt.Sprint(op["kind"], " ", op["status"]), "tax.audit_file queued")
	queued, _ := s.f.Must(200, "GET", "/v1/tax-audit-files/"+id, "", "")
	want(t, "queued", fmt.Sprint(queued["status"], " ", queued["registration_code"], " ", queued["companies"]),
		fmt.Sprintf("queued FTA_VAT [map[company_code:5000 legal_entity_id:%s]]", s.le))
	s.round(t)
	got := s.content(t, id)
	golden := filepath.Join("testdata", "faf_golden.csv")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	wantFile, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(wantFile) {
		t.Errorf("the file:\n%s\nwant testdata/faf_golden.csv:\n%s", got, wantFile)
	}
	ready, _ := s.f.Must(200, "GET", "/v1/tax-audit-files/"+id, "", "")
	want(t, "ready", fmt.Sprint(ready["status"], " ", ready["purchase_lines"], " ", ready["supply_lines"], " ", ready["format_version"]),
		"ready 2 4 FAFv1.0.0")
	want(t, "its size", ready["size_bytes"], any(float64(len(got))))
	done, _ := s.f.Must(200, "GET", "/v1/operations/"+op["id"].(string), "", "")
	want(t, "the operation once written", fmt.Sprint(done["status"], " ", done["resource"]), "succeeded /v1/tax-audit-files/"+id)
	events := apitest.Published(t, s.f.Tenant, outbox.Event{Context: "tax", Name: "tax_audit_file_generated"})
	if len(events) != 1 {
		t.Fatalf("events: got %d, want 1", len(events))
	}
	if strings.Contains(fmt.Sprint(events[0]), "Desert") || strings.Contains(fmt.Sprint(events[0]), sellerTRN) {
		t.Errorf("the event: got %v, want no name and no TRN", events[0])
	}
}
