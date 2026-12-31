package taxfiling_test

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/countrypack"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/payables"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
	"github.com/mustie7iy/agentic-erp/internal/taxfiling"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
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
	revenue  uuid.UUID // 400000, which sales post to
	expense  uuid.UUID // 520000, which purchases post to
}

// aeCodes are the UAE pack's tax codes on 5000's accounts, and X10.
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
	// X10 is a tenant's own output code at 10%, a rate Appendix 3 does not
	// cover: its lines refuse the file.
	return append(codes, config.TaxCode{Code: "X10", Description: "Output tax 10%", Direction: "output", Kind: "standard", RatePercent: "10",
		Account: "240000"})
}

// aeSetup sets up the tenant; each mod changes 5000's configuration and
// the document last.
func aeSetup(t *testing.T, mods ...func(*config.Company, *config.Config)) *ae {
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
		// Company 1000 (USD) holds a CRA registration and an FTA tax
		// group's with 2000 (EUR): neither has an audit file.
		doc.Companies[0].TaxRegistrations = []config.TaxRegistration{gst(), {Code: "FTA_GROUP", Authority: "FTA", Number: "100200300045678",
			ReturnType: "VAT201", Frequency: config.TaxQuarterly, FirstPeriodStart: "2026-01-01", GroupMembers: []string{"2000"}}}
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
		for _, mod := range mods {
			mod(doc.Company("5000"), doc)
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
	s.revenue, s.expense = f.Account(t, "5000", "400000"), f.Account(t, "5000", "520000")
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
		VALUES ($1, $2, 'AE_VAT_TRN', $3, $4, right($5, 4), $6, $6)`, s.f.Tenant.ID, partner, apitest.Seal(t, s.f.Tenant.ID, trn),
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
			s.revenue, strings.ReplaceAll(f[1], "_", " "), f[0], currency, tax))
	}
	doc, tag := s.f.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{%s"legal_entity_id": %q, "customer_id": %q, "invoice_date": %q,
		"currency": %q, "items": [%s]}`, extra, s.le, customer, day, currency, strings.Join(lines, ", ")), "")
	s.f.Must(200, "POST", "/v1/customer-invoices/"+doc["id"].(string)+":post", fmt.Sprintf(`{"posting_date": %q}`, day), tag)
	return doc["id"].(string)
}

// purchase enters and posts a supplier invoice of 5000 in AED dated and
// posted on day, with items "amount description code" on 520000; it
// returns its id and version.
func (s *ae) purchase(t *testing.T, ref, day, gross, tax string, items ...string) (id, version string) {
	t.Helper()
	var lines []string
	for _, it := range items {
		f := strings.SplitN(it, " ", 3)
		lines = append(lines, fmt.Sprintf(`{"account_id": %q, "description": %q, "quantity": {"value": "1", "unit": "EA"}, "amount": {"amount": %q,
			"currency": "AED"}, "tax_code": %q}`, s.expense, strings.ReplaceAll(f[1], "_", " "), f[0], f[2]))
	}
	inv, tag := s.f.Must(201, "POST", "/v1/supplier-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "supplier_reference": %q,
		"invoice_date": %q, "gross_amount": {"amount": %q, "currency": "AED"}, "tax_amount": {"amount": %q, "currency": "AED"}, "items": [%s]}`,
		s.le, s.supplier, ref, day, gross, tax, strings.Join(lines, ", ")), "")
	_, tag = s.f.Must(200, "POST", "/v1/supplier-invoices/"+inv["id"].(string)+":post", fmt.Sprintf(`{"posting_date": %q}`, day), tag)
	return inv["id"].(string), tag
}

// books posts March 2026's documents: a supplier invoice of two lines at
// V5, and another reversed on the 20th; an AED invoice of a standard-rated
// line in Dubai and a zero-rated one; a USD export, zero-rated, to a
// customer whose name holds a comma; a USD invoice standard-rated in two
// emirates; and an AED credit memo crediting part of the first invoice's
// first line, reversed on the 25th.
func (s *ae) books(t *testing.T) {
	t.Helper()
	s.purchase(t, "INV-77", "2026-03-05", "3150.00", "150.00", "1000.00 Office_chairs V5", "2000.00 Desks V5")
	wrong, version := s.purchase(t, "INV-78", "2026-03-06", "525.00", "25.00", "500.00 Lamps V5")
	s.f.Must(200, "POST", "/v1/supplier-invoices/"+wrong+":reverse", `{"reason": "Invoiced twice", "posting_date": "2026-03-20"}`, version)
	s.sale(t, s.customer, "", "2026-03-13", "USD", "100.00 Chairs_for_Dubai S5@AE-DU", "300.00 Chairs_for_Abu_Dhabi S5@AE-AZ")
	invoice := s.sale(t, s.customer, "", "2026-03-10", "AED", "10000.00 Office_fit-out S5@AE-DU", "2000.00 Furniture_export_documents Z0")
	s.sale(t, s.foreign, "", "2026-03-12", "USD", "1000.00 =Export_of_chairs Z0")
	memo := s.sale(t, s.customer, fmt.Sprintf(`"kind": "credit_memo", "reference_invoice_id": %q, `, invoice), "2026-03-15", "AED",
		"1000.00 Fit-out_discount S5@AE-DU")
	_, tag := s.f.Must(200, "GET", "/v1/customer-invoices/"+memo, "", "")
	s.f.Must(200, "POST", "/v1/customer-invoices/"+memo+":reverse", `{"reason": "Discount withdrawn", "posting_date": "2026-03-25"}`, tag)
}

// proposal parks an entry of 5000 dated in March as the agent, which no
// person takes on: an agent's proposal (T64p), parked and never posted.
func (s *ae) proposal(t *testing.T) {
	t.Helper()
	s.f.Tenant.Grant(t, "ledger.entry.park", s.f.Tenant.Agent)
	s.f.Tenant.AllCompanies(t, s.f.Tenant.Agent)
	s.f.As(s.f.Tenant.Agent).Must(201, "POST", "/v1/parked-journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-18",
		"posting_date": "2026-03-18", "currency": "AED", "lines": [{"account_id": %q, "amount": {"amount": "75.00", "currency": "AED"}},
		{"account_id": %q, "amount": {"amount": "-75.00", "currency": "AED"}}]}`, s.le, s.expense, s.revenue), "")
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
// company row; the supplier invoice's two lines with V5 as SR, the
// reversed one's line as posted and its reversal's, negative, on the
// reversal's date; the invoice's lines as SR and ZR, the USD export's line
// with its foreign currency values and its customer's comma replaced, its
// description kept as text, the USD invoice's lines in two emirates each
// at its share of the whole base in AED, the credit memo's line
// negative and its reversal's positive on the 25th; the general ledger's
// lines by date, account and entry with each account's running balance;
// each table's totals row; an agent's proposal parked in March is in no
// table, being parked, not posted (T64p). The file is ready with its
// counts, its Operation succeeded, the writing audited and published once.
func TestAuditFileGolden(t *testing.T) {
	s := aeSetup(t)
	s.books(t)
	s.proposal(t)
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
		"ready 4 7 FAFv1.0.0")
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

// registration is the id of a registration by code.
func (s *ae) registration(t *testing.T, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	pgtest.Scan(t, `SELECT id FROM tax.registration WHERE tenant_id = $1 AND code = $2`, []any{s.f.Tenant.ID, code}, &id)
	return id
}

// fileStatus is a file's status and failure code as the database holds them.
func fileStatus(t *testing.T, id string) string {
	t.Helper()
	var status string
	var code *string
	pgtest.Scan(t, `SELECT status, failure_code FROM tax.audit_file WHERE id = $1`, []any{id}, &status, &code)
	if code != nil {
		return status + " " + *code
	}
	return status
}

// TestAuditFileRefused: a registration the caller does not see, one not
// with the FTA, one covering a company the caller may not act in, a
// period out of range, an agent and a server without object storage are
// refused, and nothing is queued.
func TestAuditFileRefused(t *testing.T) {
	s := aeSetup(t)
	body := func(reg uuid.UUID, from, to string) string {
		return fmt.Sprintf(`{"registration_id": %q, "from": %q, "to": %q}`, reg, from, to)
	}
	s.f.Problem(422, "request.reference_not_found", "POST", "/v1/tax-audit-files", body(uuid.New(), "2026-03-01", "2026-03-31"), "")
	s.f.Problem(422, "tax.audit_file_not_fta", "POST", "/v1/tax-audit-files", body(s.registration(t, "GST"), "2026-03-01", "2026-03-31"), "")
	us := s.f.As(s.f.Reader(t, "US only", s.f.US))
	us.Problem(403, "tax.registration_companies", "POST", "/v1/tax-audit-files", body(s.registration(t, "FTA_GROUP"), "2026-03-01", "2026-03-31"), "")
	us.Problem(403, "tax.registration_companies", "GET", "/v1/tax-audit-files?registration_id="+s.registration(t, "FTA_GROUP").String(), "", "")
	s.f.Problem(422, "request.validation_failed", "POST", "/v1/tax-audit-files", body(s.reg, "2026-03-31", "2026-03-01"), "")
	s.f.Problem(422, "request.validation_failed", "POST", "/v1/tax-audit-files", body(s.reg, "2026-01-01", "2027-01-07"), "")
	s.f.As(s.f.Tenant.Agent).Problem(403, "identity.agent_not_allowed", "POST", "/v1/tax-audit-files", body(s.reg, "2026-03-01", "2026-03-31"), "")
	s.f.As(s.f.Tenant.Agent).Problem(403, "identity.agent_not_allowed", "GET", "/v1/tax-audit-files?registration_id="+s.reg.String(), "", "")
	bare := s.f.Client
	bare.API = apitest.New(t)
	bare.Problem(503, "platform.unavailable", "POST", "/v1/tax-audit-files", body(s.reg, "2026-03-01", "2026-03-31"), "")
	var queued int
	pgtest.Scan(t, `SELECT count(*) FROM tax.audit_file WHERE tenant_id = $1`, []any{s.f.Tenant.ID}, &queued)
	want(t, "files queued", queued, 0)
}

// TestAuditFileFails: the writer fails a file, and its Operation with the
// problem, when a line's code is not in Appendix 3 (X10), when a company
// of the registration does not keep its books in AED, when its requester
// was blocked since, and when its Operation was cancelled (which stays
// cancelled); each failure is audited, nothing is published and no file is
// written. TestAuditFileUnmappedLine reads the refusals' detail.
func TestAuditFileFails(t *testing.T) {
	for name, c := range map[string]struct {
		before func(t *testing.T, s *ae) (op map[string]any, file string)
		want   string
	}{
		"a code Appendix 3 does not cover": {before: func(t *testing.T, s *ae) (map[string]any, string) {
			t.Helper()
			s.sale(t, s.customer, "", "2026-03-10", "AED", "100.00 Chairs X10")
			return s.generate(t)
		}, want: "failed tax.audit_file_tax_code_unmapped"},
		"a company not in AED": {before: func(t *testing.T, s *ae) (map[string]any, string) {
			t.Helper()
			op, _ := s.f.Must(202, "POST", "/v1/tax-audit-files", fmt.Sprintf(`{"registration_id": %q, "from": "2026-03-01", "to": "2026-03-31"}`,
				s.registration(t, "FTA_GROUP")), "")
			return op, strings.TrimPrefix(op["resource"].(string), "/v1/tax-audit-files/")
		}, want: "failed tax.audit_file_aed_unknown"},
		"the requester blocked": {before: func(t *testing.T, s *ae) (map[string]any, string) {
			t.Helper()
			op, file := s.generate(t)
			pgtest.Exec(t, `UPDATE identity.principal SET status = 'blocked', version = version + 1 WHERE id = $1`, s.f.Tenant.Human.ID)
			return op, file
		}, want: "failed identity.principal_blocked"},
		"the operation cancelled": {before: func(t *testing.T, s *ae) (map[string]any, string) {
			t.Helper()
			op, file := s.generate(t)
			s.f.Must(200, "POST", "/v1/operations/"+op["id"].(string)+":cancel", "", fmt.Sprintf(`"%v"`, op["version"]))
			return op, file
		}, want: "failed tax.audit_file_cancelled"},
	} {
		t.Run(name, func(t *testing.T) {
			s := aeSetup(t)
			op, file := c.before(t, s)
			s.round(t)
			want(t, "the file", fileStatus(t, file), c.want)
			var status string
			var problemCode *string
			pgtest.Scan(t, `SELECT status, error->>'code' FROM platform.operation WHERE id = $1`, []any{op["id"]}, &status, &problemCode)
			code := strings.TrimPrefix(c.want, "failed ")
			if code == "tax.audit_file_cancelled" {
				want(t, "its operation", status, "cancelled")
			} else {
				want(t, "its operation", fmt.Sprint(status, " ", *problemCode), "failed "+code)
			}
			var audited int
			pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'tax.audit_file.fail' AND object_id = $2`,
				[]any{s.f.Tenant.ID, file}, &audited)
			want(t, "audited", audited, 1)
			want(t, "published", len(apitest.Published(t, s.f.Tenant, outbox.Event{Context: "tax", Name: "tax_audit_file_generated"})), 0)
		})
	}
}

// TestAuditFileUnmappedLine: a line without a tax code, or with one
// that neither Appendix 3 nor OS covers (X10), fails the file naming the
// document, the line and the code.
func TestAuditFileUnmappedLine(t *testing.T) {
	for name, c := range map[string]struct{ code, want string }{
		"no code":            {"", " line 1 has no tax code"},
		"a code not covered": {`, "tax_code": "X10"`, " line 1 has tax code X10, which Appendix 3 does not cover"},
	} {
		t.Run(name, func(t *testing.T) {
			s := aeSetup(t)
			doc, tag := s.f.Must(201, "POST", "/v1/customer-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q,
				"invoice_date": "2026-03-10", "currency": "AED", "items": [{"account_id": %q, "description": "Not covered",
				"net_amount": {"amount": "100.00", "currency": "AED"}%s}]}`, s.le, s.customer, s.revenue, c.code), "")
			s.f.Must(200, "POST", "/v1/customer-invoices/"+doc["id"].(string)+":post", `{"posting_date": "2026-03-10"}`, tag)
			op, file := s.generate(t)
			s.round(t)
			want(t, "the file", fileStatus(t, file), "failed tax.audit_file_tax_code_unmapped")
			got, _ := s.f.Must(200, "GET", "/v1/operations/"+op["id"].(string), "", "")
			if detail := fmt.Sprint(got["error"]); !strings.Contains(detail, doc["document_number"].(string)+c.want) {
				t.Errorf("the operation's error: got %s, want it to contain %q", detail, doc["document_number"].(string)+c.want)
			}
		})
	}
}

// TestAuditFileReads: the files of a registration newest first, by
// status, in pages; a file of a registration a caller may not see is not
// found, and has no content; a file not ready has none.
func TestAuditFileReads(t *testing.T) {
	s := aeSetup(t)
	s.books(t)
	_, first := s.generate(t)
	s.round(t)
	_, second := s.generate(t)
	list := func(query string) string {
		page, _ := s.f.Must(200, "GET", "/v1/tax-audit-files?registration_id="+s.reg.String()+query, "", "")
		var ids []string
		for _, it := range page["items"].([]any) {
			ids = append(ids, it.(map[string]any)["id"].(string))
		}
		return strings.Join(ids, " ")
	}
	want(t, "newest first", list(""), second+" "+first)
	want(t, "ready", list("&status=ready"), first)
	want(t, "queued", list("&status=queued"), second)
	page, _ := s.f.Must(200, "GET", "/v1/tax-audit-files?page_size=1&registration_id="+s.reg.String(), "", "")
	next, _ := s.f.Must(200, "GET", "/v1/tax-audit-files?page_size=1&registration_id="+s.reg.String()+"&page_token="+page["next_page_token"].(string), "", "")
	want(t, "the second page", next["items"].([]any)[0].(map[string]any)["id"], any(first))
	got, _ := s.f.Must(200, "GET", "/v1/tax-audit-files/"+first, "", "")
	var name string
	pgtest.Scan(t, `SELECT display_name FROM identity.principal WHERE id = $1`, []any{s.f.Tenant.Human.ID}, &name)
	want(t, "its requester", fmt.Sprint(got["requested_by"], " ", got["requested_by_name"]), s.f.Tenant.Human.ID.String()+" "+name)
	s.f.Problem(409, "tax.audit_file_not_ready", "GET", "/v1/tax-audit-files/"+second+"/content", "", "")
	us := s.f.As(s.f.Reader(t, "US only", s.f.US))
	us.Problem(404, "request.not_found", "GET", "/v1/tax-audit-files/"+first, "", "")
	us.Problem(404, "request.not_found", "GET", "/v1/tax-audit-files/"+first+"/content", "", "")
	s.f.Problem(404, "request.not_found", "GET", "/v1/tax-audit-files/"+uuid.NewString(), "", "")
}

// TestAuditFileStored: the content is refused when the store holds other
// bytes under the file's key, or does not answer, or the server has no
// store.
func TestAuditFileStored(t *testing.T) {
	s := aeSetup(t)
	_, id := s.generate(t)
	s.round(t)
	var key string
	pgtest.Scan(t, `SELECT object_key FROM tax.audit_file WHERE id = $1`, []any{id}, &key)
	s.content(t, id)
	if err := os.WriteFile(filepath.Join(s.store.Root, filepath.FromSlash(key)), []byte("other bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.f.Problem(409, "tax.audit_file_changed", "GET", "/v1/tax-audit-files/"+id+"/content", "", "")
	broken := s.f.Client
	broken.API = apitest.NewWith(t, func(c *app.Config) { c.Objects = failingStore{Store: s.store, get: errors.New("down")} })
	broken.Problem(503, "platform.unavailable", "GET", "/v1/tax-audit-files/"+id+"/content", "", "")
	bare := s.f.Client
	bare.API = apitest.New(t)
	bare.Problem(503, "platform.unavailable", "GET", "/v1/tax-audit-files/"+id+"/content", "", "")
}

// failingStore is an object store whose writes or reads fail.
type failingStore struct {
	blobstore.Store
	put, get error
}

func (s failingStore) Put(ctx context.Context, key string, content []byte, opts blobstore.PutOptions) error {
	if s.put != nil {
		return s.put
	}
	return s.Store.Put(ctx, key, content, opts)
}

func (s failingStore) Get(ctx context.Context, key string) ([]byte, string, error) {
	if s.get != nil {
		return nil, "", s.get
	}
	return s.Store.Get(ctx, key)
}

// noParties is the audit file's sources reading no business partner.
type noParties struct{ taxfiling.AuditSources }

func (noParties) Parties(context.Context, []uuid.UUID, time.Time) (map[uuid.UUID]taxfiling.AuditParty, error) {
	return map[uuid.UUID]taxfiling.AuditParty{}, nil
}

// TestAuditFileWriterWaits: the store not taking the file and a partner
// not read leave the file queued, which the next round writes once they
// answer; the sources leave out an id that names no partner.
func TestAuditFileWriterWaits(t *testing.T) {
	s := aeSetup(t)
	s.books(t)
	_, id := s.generate(t)
	down := errors.New("store down")
	for name, change := range map[string]func(w *taxfiling.AuditFileWriter){
		"the store refusing the file": func(w *taxfiling.AuditFileWriter) { w.Endpoints.Objects = failingStore{Store: s.store, put: down} },
		"a partner not found":         func(w *taxfiling.AuditFileWriter) { w.Endpoints.Sources = noParties{w.Endpoints.Sources} },
	} {
		t.Run(name, func(t *testing.T) {
			w := s.writer(t)
			change(w)
			if _, err := w.RunOnce(context.Background()); err == nil {
				t.Error("got no error, want the round to fail")
			}
			want(t, "the file", fileStatus(t, id), taxfiling.AuditFileQueued)
		})
	}
	s.round(t)
	want(t, "once they answer", fileStatus(t, id), taxfiling.AuditFileReady)
	err := apitest.InRequest(t, s.f.Tenant, s.f.Tenant.Human, func(ctx context.Context) error {
		got, err := s.writer(t).Endpoints.Sources.Parties(ctx, []uuid.UUID{uuid.New()}, time.Now())
		want(t, "an id of no partner", len(got), 0)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// loseCommit begins the tenant's transactions so that their commit is
// lost, as when the acknowledgement of a commit never came.
func loseCommit(t *testing.T) database.BeginFunc {
	t.Helper()
	pool := pgtest.Pool(t)
	return func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
		tx, err := pool.Begin(ctx, s)
		if err != nil || s.TenantID == uuid.Nil {
			return tx, err
		}
		return &pgtest.FailingTx{Tx: tx, FailCommit: true}, nil
	}
}

// TestAuditFileWriterRunTwice: a round whose commit is lost after it
// wrote the file leaves the file queued; the next round builds the same
// bytes, finds them under their key and records the file ready, once,
// with one event
// and its Operation succeeded once (ADR-0012: idempotent work); a further
// round finds nothing to do.
func TestAuditFileWriterRunTwice(t *testing.T) {
	s := aeSetup(t)
	s.books(t)
	_, id := s.generate(t)
	lost := s.writer(t)
	lost.Begin = loseCommit(t)
	if _, err := lost.RunOnce(context.Background()); !errors.Is(err, pgtest.ErrInjected) {
		t.Fatalf("the lost commit: got %v, want the injected failure", err)
	}
	want(t, "after the lost commit", fileStatus(t, id), taxfiling.AuditFileQueued)
	s.round(t)
	s.round(t)
	want(t, "after two more rounds", fileStatus(t, id), taxfiling.AuditFileReady)
	want(t, "events", len(apitest.Published(t, s.f.Tenant, outbox.Event{Context: "tax", Name: "tax_audit_file_generated"})), 1)
	want(t, "operations completed", len(apitest.Published(t, s.f.Tenant, outbox.Event{Context: "platform", Name: "operation_completed"})), 1)
	files, err := filepath.Glob(filepath.Join(s.store.Root, "tenants", s.f.Tenant.ID.String(), blobstore.KindTaxAuditFiles, "*.csv"))
	if err != nil || len(files) != 1 {
		t.Errorf("objects: got %v, %v, want the one file", files, err)
	}
}

// failing begins the tenant's transactions so that statement failAt fails.
func failing(t *testing.T, failAt int, count *int) database.BeginFunc {
	t.Helper()
	pool := pgtest.Pool(t)
	return func(ctx context.Context, s database.Scope) (pgx.Tx, error) {
		tx, err := pool.Begin(ctx, s)
		if err != nil {
			return nil, err
		}
		return &pgtest.FailingTx{Tx: tx, FailAt: failAt, Count: count}, nil
	}
}

// TestAuditFileWriterDatabaseFailures: each of a round's statements
// failing in turn fails the round and leaves the file queued, until a
// round that fails none writes it; so with a file the writer fails; the
// tenants not listed fail the round too; a stopped writer returns.
func TestAuditFileWriterDatabaseFailures(t *testing.T) {
	for name, c := range map[string]struct {
		post func(t *testing.T, s *ae)
		want string
	}{
		"written": {post: func(t *testing.T, s *ae) {
			t.Helper()
			s.books(t)
		}, want: taxfiling.AuditFileReady},
		"failed": {post: func(t *testing.T, s *ae) {
			t.Helper()
			s.sale(t, s.customer, "", "2026-03-10", "AED", "100.00 Chairs X10")
		},
			want: "failed tax.audit_file_tax_code_unmapped"},
	} {
		t.Run(name, func(t *testing.T) {
			s := aeSetup(t)
			c.post(t, s)
			_, id := s.generate(t)
			done := false
			for failAt := 1; failAt <= 200 && !done; failAt++ {
				count := 0
				w := s.writer(t)
				w.Begin = failing(t, failAt, &count)
				_, err := w.RunOnce(context.Background())
				if err != nil && !errors.Is(err, pgtest.ErrInjected) {
					t.Fatalf("statement %d: got %v, want the injected failure", failAt, err)
				}
				done = err == nil && count < failAt && fileStatus(t, id) == c.want
			}
			if !done {
				t.Fatal("still failing after 200 statements")
			}
		})
	}
	s := aeSetup(t)
	w := s.writer(t)
	w.Begin = func(context.Context, database.Scope) (pgx.Tx, error) { return nil, pgtest.ErrInjected }
	if _, err := w.RunOnce(context.Background()); !errors.Is(err, pgtest.ErrInjected) {
		t.Errorf("no transaction: got %v, want the injected failure", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.writer(t).Run(ctx) // returns once the context has ended
}

// TestAuditFileDatabaseFailures calls every audit file handler outside a
// unit of work and with each of its database statements failing in turn.
func TestAuditFileDatabaseFailures(t *testing.T) {
	s := aeSetup(t)
	_, ready := s.generate(t)
	s.round(t)
	h := s.writer(t).Endpoints
	id := uuid.MustParse(ready)
	calls := map[string]func(ctx context.Context) error{
		"generate": func(ctx context.Context) error {
			_, err := h.GenerateTaxAuditFile(ctx, &gen.TaxAuditFileGenerate{RegistrationID: s.reg, From: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
				To: time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)}, gen.GenerateTaxAuditFileParams{})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetTaxAuditFile(ctx, gen.GetTaxAuditFileParams{ID: id})
			return err
		},
		"list": func(ctx context.Context) error {
			_, err := h.ListTaxAuditFiles(ctx, gen.ListTaxAuditFilesParams{RegistrationID: s.reg})
			return err
		},
		"content": func(ctx context.Context) error {
			_, err := h.GetTaxAuditFileContent(ctx, gen.GetTaxAuditFileContentParams{ID: id})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got no error, want one")
			}
			apitest.EveryFailure(t, s.f.Tenant, s.f.Tenant.Human, name, call)
		})
	}
	people := *h
	people.People = noPeople{}
	if err := apitest.InRequest(t, s.f.Tenant, s.f.Tenant.Human, func(ctx context.Context) error {
		_, err := people.GetTaxAuditFile(ctx, gen.GetTaxAuditFileParams{ID: id})
		return err
	}); !errors.Is(err, pgtest.ErrInjected) {
		t.Errorf("names not read: got %v, want the injected failure", err)
	}
	entities := *h
	entities.LegalEntities = noEntities{}
	if err := apitest.InRequest(t, s.f.Tenant, s.f.Tenant.Human, func(ctx context.Context) error {
		_, err := entities.GetTaxAuditFile(ctx, gen.GetTaxAuditFileParams{ID: id})
		return err
	}); err == nil {
		t.Error("a company not held: got no error, want one")
	}
	if err := apitest.InRequest(t, s.f.Tenant, s.f.Tenant.Human, func(ctx context.Context) error {
		_, err := h.ListTaxAuditFiles(ctx, gen.ListTaxAuditFilesParams{RegistrationID: s.reg, PageSize: gen.NewOptInt32(0)})
		return err
	}); problem.From(err).Code != "request.invalid_page_size" {
		t.Errorf("a page size of 0: got %v, want request.invalid_page_size", err)
	}
}

type noPeople struct{}

func (noPeople) PersonNames(context.Context, []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, pgtest.ErrInjected
}

// noEntities is a tenancy context that holds no company, or cannot be read.
type noEntities struct{ err error }

func (x noEntities) Entity(context.Context, uuid.UUID) (tenancy.Entity, bool, error) {
	return tenancy.Entity{}, false, x.err
}

func (x noEntities) EntityByCode(context.Context, string) (tenancy.Entity, bool, error) {
	return tenancy.Entity{}, false, x.err
}

// TestAuditFileReversalLater: a supplier invoice dated in February and
// reversed in March is in February's file as posted, without its
// reversal, and March's lists its reversal alone, negative, on the
// reversal's date (ADR-0061 As built T65g, default 19).
func TestAuditFileReversalLater(t *testing.T) {
	s := aeSetup(t)
	id, version := s.purchase(t, "INV-90", "2026-02-20", "525.00", "25.00", "500.00 Lamps V5")
	s.f.Must(200, "POST", "/v1/supplier-invoices/"+id+":reverse", `{"reason": "Invoiced twice", "posting_date": "2026-03-10"}`, version)
	rows := func(from, to string) string {
		op, _ := s.f.Must(202, "POST", "/v1/tax-audit-files", fmt.Sprintf(`{"registration_id": %q, "from": %q, "to": %q}`, s.reg, from, to), "")
		s.round(t)
		var got []string
		for _, line := range strings.Split(s.content(t, strings.TrimPrefix(op["resource"].(string), "/v1/tax-audit-files/")), "\r\n") {
			if f := strings.Split(line, ","); len(f) == 15 && f[4] == "INV-90" { // the supplier table's rows
				got = append(got, f[3]+" "+f[9]+" "+f[10])
			}
		}
		return strings.Join(got, ", ")
	}
	want(t, "February's file", rows("2026-02-01", "2026-02-28"), "20-02-2026 500.00 25.00")
	want(t, "March's file", rows("2026-03-01", "2026-03-31"), "10-03-2026 -500.00 -25.00")
}

// TestAuditReadsOutsideARequest: the reads an audit file is built from
// refuse to run outside a unit of work.
func TestAuditReadsOutsideARequest(t *testing.T) {
	ctx, day := context.Background(), time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	for name, read := range map[string]func() error{
		"the leading ledger's lines": func() error {
			return ledger.Archive{}.LeadingLines(ctx, nil, day, day, func(ledger.AuditLine) error { return nil })
		},
		"entries' tax items": func() error {
			_, err := ledger.TaxItems{}.OfEntries(ctx, nil)
			return err
		},
		"posted supplier documents": func() error {
			_, err := payables.Invoices{}.Posted(ctx, uuid.New(), day, day)
			return err
		},
		"reversed supplier documents": func() error {
			_, err := payables.Invoices{}.Reversed(ctx, uuid.New(), 2026, day)
			return err
		},
		"reversed customer documents": func() error {
			_, err := receivables.ReversedInvoices(ctx, uuid.New(), day, day)
			return err
		},
		"posted customer documents": func() error {
			_, err := receivables.PostedInvoices(ctx, uuid.New(), day, day)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := read(); err == nil {
				t.Error("got no error, want one")
			}
		})
	}
}

// alteredSources is the audit file's sources listing a case's purchases,
// supplies or ledger lines instead, where it gives them.
type alteredSources struct {
	taxfiling.AuditSources
	purchases, supplies []taxfiling.TaxDocument
	ledger              []taxfiling.LedgerLine
}

func (a *alteredSources) Purchases(ctx context.Context, company uuid.UUID, from, to time.Time) ([]taxfiling.TaxDocument, error) {
	if a.purchases != nil {
		return a.purchases, nil
	}
	return a.AuditSources.Purchases(ctx, company, from, to)
}

func (a *alteredSources) Supplies(ctx context.Context, company uuid.UUID, from, to time.Time) ([]taxfiling.TaxDocument, error) {
	if a.supplies != nil {
		return a.supplies, nil
	}
	return a.AuditSources.Supplies(ctx, company, from, to)
}

func (a *alteredSources) Ledger(ctx context.Context, companies []uuid.UUID, from, to time.Time, fn func(taxfiling.LedgerLine) error) error {
	if a.ledger == nil {
		return a.AuditSources.Ledger(ctx, companies, from, to, fn)
	}
	for _, line := range a.ledger {
		if err := fn(line); err != nil {
			return err
		}
	}
	return nil
}

// march10 is the day the altered documents and lines are dated on.
var march10 = time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)

// document is a document of 5000 dated 10 March, without tax items, with
// one line of the net amount, no tax, at the tax code.
func document(partner uuid.UUID, currency string, net money.Minor, code string) taxfiling.TaxDocument {
	var none money.Minor
	return taxfiling.TaxDocument{ID: uuid.New(), Number: "X-" + code, DocumentNumber: "X-" + code, Date: march10, PartnerID: partner,
		Currency: currency, Exponent: 2, Lines: []taxfiling.TaxDocumentLine{{No: 1, Description: "Line", Net: net, Tax: &none, Code: code}}}
}

// ledgerLine is a line of 5000's journal entry number on the account,
// posted on 10 March, of the amount, with the partner if any.
func (s *ae) ledgerLine(number, account string, amount money.Minor, partner *uuid.UUID) taxfiling.LedgerLine {
	return taxfiling.LedgerLine{AuditLine: ledger.AuditLine{LegalEntityID: s.le, FiscalYear: 2026, PostingDate: march10, DocumentNumber: number,
		DocType: "DR", AccountNumber: account, AccountName: "Account " + account, PartnerID: partner, AmountLocal: amount},
		SourceType: taxfiling.SourceJournal}
}

// TestAuditFileWriterRefuses: what the file cannot hold (a document's
// values in AED not known; a table's totals, an account's running balance
// or an amount out of the file's range) fails the file with the problem,
// logged and shown on the file; what the writer cannot read (the
// registration's number, a company, a ledger line's partner) leaves the
// file queued and fails the round; a ledger line's partner of a country
// already named is written with its name.
func TestAuditFileWriterRefuses(t *testing.T) {
	huge := money.Minor(math.MaxInt64/2 + 1)
	other, err := fieldcrypt.NewLocalMaster("test", []byte(strings.Repeat("o", 32)))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		change func(s *ae, w *taxfiling.AuditFileWriter, src *alteredSources)
		want   string
	}{
		"a document's values in AED not known": {change: func(s *ae, _ *taxfiling.AuditFileWriter, src *alteredSources) {
			src.supplies = []taxfiling.TaxDocument{document(s.customer, "USD", 10000, "Z0")}
		}, want: "failed tax.audit_file_aed_unknown"},
		"the purchase listing's totals out of range": {change: func(s *ae, _ *taxfiling.AuditFileWriter, src *alteredSources) {
			src.purchases = []taxfiling.TaxDocument{document(s.supplier, "AED", huge, "V5"), document(s.supplier, "AED", huge, "V5")}
		}, want: "failed tax.audit_file_amount_not_representable"},
		"the supply listing's totals out of range": {change: func(s *ae, _ *taxfiling.AuditFileWriter, src *alteredSources) {
			src.supplies = []taxfiling.TaxDocument{document(s.customer, "AED", huge, "Z0"), document(s.customer, "AED", huge, "Z0")}
		}, want: "failed tax.audit_file_amount_not_representable"},
		"the general ledger's totals out of range": {change: func(s *ae, _ *taxfiling.AuditFileWriter, src *alteredSources) {
			src.ledger = []taxfiling.LedgerLine{s.ledgerLine("100000", "400000", huge, nil), s.ledgerLine("100001", "520000", huge, nil)}
		}, want: "failed tax.audit_file_amount_not_representable"},
		"an account's running balance out of range": {change: func(s *ae, _ *taxfiling.AuditFileWriter, src *alteredSources) {
			src.ledger = []taxfiling.LedgerLine{s.ledgerLine("100000", "400000", huge, nil), s.ledgerLine("100001", "400000", huge, nil)}
		}, want: "failed tax.audit_file_amount_not_representable"},
		"an amount past the file's digits": {change: func(s *ae, _ *taxfiling.AuditFileWriter, src *alteredSources) {
			src.ledger = []taxfiling.LedgerLine{s.ledgerLine("100000", "400000", huge, nil)}
		}, want: "failed tax.audit_file_amount_not_representable"},
		"a ledger line's partner not found": {change: func(s *ae, _ *taxfiling.AuditFileWriter, src *alteredSources) {
			nobody := uuid.New()
			src.ledger = []taxfiling.LedgerLine{s.ledgerLine("100000", "400000", 100, &nobody)}
		}, want: taxfiling.AuditFileQueued},
		"the registration's number not opened": {change: func(_ *ae, w *taxfiling.AuditFileWriter, _ *alteredSources) {
			w.Endpoints.Keys = &fieldcrypt.Keyring{Masters: []fieldcrypt.Master{other}, AppRole: "erp_app"}
		}, want: taxfiling.AuditFileQueued},
		"a company not found": {change: func(_ *ae, w *taxfiling.AuditFileWriter, _ *alteredSources) {
			w.Endpoints.LegalEntities = noEntities{}
		}, want: taxfiling.AuditFileQueued},
		"a ledger line's partner of a country named": {change: func(s *ae, _ *taxfiling.AuditFileWriter, src *alteredSources) {
			src.purchases = []taxfiling.TaxDocument{document(s.supplier, "AED", 10000, "V5")}
			src.ledger = []taxfiling.LedgerLine{s.ledgerLine("100000", "400000", 100, &s.customer), s.ledgerLine("100000", "520000", -100, nil)}
		}, want: taxfiling.AuditFileReady},
	} {
		t.Run(name, func(t *testing.T) {
			s := aeSetup(t)
			_, id := s.generate(t)
			w := s.writer(t)
			var logged strings.Builder
			w.Log = slog.New(slog.NewTextHandler(&logged, nil))
			src := &alteredSources{AuditSources: w.Endpoints.Sources}
			c.change(s, w, src)
			w.Endpoints.Sources = src
			_, err := w.RunOnce(context.Background())
			want(t, "the file", fileStatus(t, id), c.want)
			switch c.want {
			case taxfiling.AuditFileQueued:
				if err == nil {
					t.Error("the round: got no error, want one")
				}
			case taxfiling.AuditFileReady:
				if got := s.content(t, id); !strings.Contains(got, ",Desert Rose Retail LLC,") {
					t.Errorf("the file: got\n%s\nwant the ledger line's partner named", got)
				}
			default:
				code := strings.TrimPrefix(c.want, "failed ")
				if !strings.Contains(logged.String(), "code="+code) {
					t.Errorf("the log: got %q, want the failure with %s", logged.String(), code)
				}
				got, _ := s.f.Must(200, "GET", "/v1/tax-audit-files/"+id, "", "")
				want(t, "its failure code", got["failure_code"], any(code))
			}
		})
	}
}
