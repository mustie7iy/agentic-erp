package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/analytics/extract"
	"github.com/mustie7iy/agentic-erp/internal/analytics/reader"
	"github.com/mustie7iy/agentic-erp/internal/analytics/store"
	"github.com/mustie7iy/agentic-erp/internal/analytics/wire"
	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore/blobstoretest"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// direct is the reader in-process: parity is about the plans and the
// reader's SQL; TestClient covers the transport.
type direct struct{ r *reader.Reader }

func (d direct) Query(ctx context.Context, req wire.Request) (*wire.Result, error) {
	return d.r.Query(ctx, req)
}

// parity is a tenant with data in both companies and two ledgers, its
// store extracted, and both paths over it.
type parity struct {
	fixture.Env
	db       analytics.Source
	src      *store.Source
	parallel uuid.UUID
	asOf     time.Time // the manifest's
	r        *reader.Reader
	objects  blobstore.Store
}

var parityPerms = []string{"ledger.entry.post", "ledger.entry.read", "ledger.account.read", "payables.invoice.read", "procurement.order.read",
	"partner.supplier.read", "tenancy.org.read", "analytics.query.run", "config.change.read", "config.change.propose", "config.change.activate", "platform.operation.read",
	"cash.forecast.read", "sales.order.read", "sales.billing.read", "procurement.contract.read", "ledger.cost_center.read",
	"ledger.cost_center.change", "controlling.plan.read", "controlling.plan.write", "ledger.period.read", "materials.material.read", "materials.material.write",
	"tenancy.org.manage", "inventory.movement.post", "inventory.valuation.read", "inventory.valuation.write", "inventory.stock.read"}

// cashPort is the cash context as erp-server wires it into the analytics
// context, the database path's and the extract's.
func cashPort(t *testing.T) app.AnalyticsCash {
	t.Helper()
	pool := pgtest.Pool(t)
	return app.NewAnalyticsCash(app.Config{Pool: pool, Consistent: pool, AppRole: "erp_app"})
}

// post posts a journal entry in le debiting debit and crediting credit,
// the partner on the credit line, in ledger (nil: the leading one).
func (p parity) post(t *testing.T, le uuid.UUID, company, cur, date, debit, credit, amount string, partner *uuid.UUID, ledger *uuid.UUID) (string, string) {
	t.Helper()
	extra, onCredit := "", ""
	if ledger != nil {
		extra = fmt.Sprintf(`"ledger_id": %q, `, ledger)
	}
	if partner != nil {
		onCredit = fmt.Sprintf(`, "partner_id": %q`, partner)
	}
	je, tag := p.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{%s"legal_entity_id": %q, "document_date": %q, "posting_date": %q, "currency": %q,
		"lines": [{"account_id": %q, "amount": {"amount": %q, "currency": %q}},
		{"account_id": %q, "amount": {"amount": "-%s", "currency": %q}%s}]}`,
		extra, le, date, date, cur, p.Account(t, company, debit), amount, cur, p.Account(t, company, credit), amount, cur, onCredit), "")
	return je["id"].(string), tag
}

// dubaiSale gives company 2000 S5, the UAE's standard rate levied in the
// emirate each line names (ADR-0049 §7), and posts a sale under it in
// Dubai, its revenue and tax lines naming AE-DU, so the tax jurisdiction
// dimension has a value beside the lines without one.
func (p parity) dubaiSale(t *testing.T) {
	t.Helper()
	doc := parityDoc(t)
	co := doc.Company("2000")
	co.ChartOfAccounts = append(co.ChartOfAccounts, config.Account{Number: "240000", Name: "Output tax", Type: config.Liability})
	fixture.TaxCodes(t, p.Tenant, doc, fixture.UAEStandard("240000"))
	p.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-04-14", "posting_date": "2026-04-14", "currency": "EUR",
		"lines": [{"account_id": %q, "amount": {"amount": "210.00", "currency": "EUR"}},
		{"account_id": %q, "amount": {"amount": "-200.00", "currency": "EUR"}, "tax_code": "S5", "tax_jurisdiction": "AE-DU"},
		{"account_id": %q, "amount": {"amount": "-10.00", "currency": "EUR"}, "tax_code": "S5", "tax_jurisdiction": "AE-DU"}]}`,
		p.DE, p.Account(t, "2000", "100000"), p.Account(t, "2000", "400000"), p.Account(t, "2000", "240000")), "")
}

// centerReposting gives company 2000 segment SEG1, profit center PC10 and
// cost center CC100 (fixture.Centers) and reposts on 16 April 50.00 of
// 610000's expenses to CC100, its profit center and segment derived from
// it, and 25.00 of 400000's revenue to PC10, as a controller's manual
// reposting does (ADR-0050 §5): the metrics' totals stay as they were,
// and the centers have values beside the lines without one.
func (p parity) centerReposting(t *testing.T) {
	t.Helper()
	p.Controller(t)
	c := p.Centers(t)
	line := func(account, amount, extra string) string {
		return fmt.Sprintf(`{"account_id": %q, "amount": {"amount": %q, "currency": "EUR"}%s}`, p.Account(t, "2000", account), amount, extra)
	}
	p.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-04-16", "posting_date": "2026-04-16", "currency": "EUR",
		"lines": [%s, %s, %s, %s]}`, p.DE, line("610000", "50.00", fmt.Sprintf(`, "cost_center_id": %q`, c.Cost)), line("610000", "-50.00", ""),
		line("400000", "-25.00", fmt.Sprintf(`, "profit_center_id": %q`, c.Profit)), line("400000", "25.00", "")), "")
}

// order inserts a purchase order of le with one item, and a removed one.
func (p parity) order(t *testing.T, le, supplier uuid.UUID, company, cur, date, quantity string, price int64) {
	t.Helper()
	po := uuid.New()
	pgtest.Exec(t, `INSERT INTO procurement.purchase_order (tenant_id, id, document_number, legal_entity_id, supplier_id, currency, order_date,
		payment_term_code, status, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, 'NT30', 'draft', $8, $8)`,
		p.Tenant.ID, po, po.String()[:10], le, supplier, cur, date, p.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO procurement.purchase_order_item (tenant_id, purchase_order_id, item_no, description, quantity, uom_code, unit_price, account_id)
		VALUES ($1, $2, 10, 'Paper', $3::numeric, 'EA', $4, $5), ($1, $2, 20, 'Toner', 2, 'EA', 1999, $6)`,
		p.Tenant.ID, po, quantity, price, p.Account(t, company, "610000"), p.Account(t, company, "520000"))
	pgtest.Exec(t, `INSERT INTO procurement.purchase_order_item (tenant_id, purchase_order_id, item_no, description, quantity, uom_code, unit_price, account_id, is_removed)
		VALUES ($1, $2, 30, 'Gone', 1, 'EA', 5000, $3, true)`, p.Tenant.ID, po, p.Account(t, company, "610000"))
}

// invoice inserts a supplier invoice of le in status.
func (p parity) invoice(t *testing.T, le, supplier uuid.UUID, cur, date, status string, gross int64) {
	t.Helper()
	id := uuid.New()
	pgtest.Exec(t, `INSERT INTO payables.supplier_invoice (tenant_id, id, document_number, legal_entity_id, supplier_id, supplier_reference,
		invoice_date, currency, gross_amount, tax_amount, status, source, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $3, $6, $7, $8, 0, $9, 'manual', $10, $10)`,
		p.Tenant.ID, id, id.String()[:10], le, supplier, date, cur, gross, status, p.Tenant.Human.ID)
}

// parityDoc is the fixture's document with a local-GAAP ledger 2L kept
// by company 2000 (ADR-0045).
func parityDoc(t *testing.T) *config.Config {
	t.Helper()
	doc := fixture.Document(t)
	parityLedgers(doc)
	return doc
}

// parityLedgers gives company 2000 the local-GAAP ledger 2L beside 0L,
// the tenant the cash actuals' liquidity items and both companies the
// stock's valuation class.
func parityLedgers(doc *config.Config) {
	doc.Ledgers = []config.Ledger{{Code: "0L", Name: "Leading ledger", AccountingPrinciple: "IFRS"}, {Code: "2L", Name: "Local GAAP", AccountingPrinciple: "HGB"}}
	doc.Company("2000").Ledgers = []string{"0L", "2L"}
	fixture.CashItems(doc)
	fixture.Inventory(doc)
}

// setupParity seeds the tenant: revenue, expenses and supplier items in
// both companies, one item cleared by a reversal, a parallel ledger's
// entry, a customer, orders, invoices and bank statement lines classified
// three ways; then extracts its store.
func setupParity(t *testing.T) parity {
	t.Helper()
	// Company 2000 keeps a local-GAAP ledger 2L beside 0L (ADR-0045), its
	// periods opened with 0L's: every posting of 2000 is copied into it.
	p := parity{Env: fixture.NewWith(t, nil, parityLedgers, parityPerms...)}
	ten := p.Tenant
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), 'average', 'USD', 'EUR', '2025-01-01', 0.9, 'ECB', $2)`, ten.ID, ten.Human.ID)
	pgtest.Scan(t, `SELECT id FROM ledger.ledger WHERE tenant_id = $1 AND code = '2L'`, []any{ten.ID}, &p.parallel)
	customer := p.Customer(t, "BP80000001", "A Customer")

	p.post(t, p.DE, "2000", "EUR", "2026-03-05", "610000", "211000", "120.00", &p.Supplier, nil)
	p.post(t, p.DE, "2000", "EUR", "2026-03-20", "100000", "400000", "500.00", nil, nil)
	p.post(t, p.DE, "2000", "EUR", "2026-07-02", "100000", "400000", "75.25", nil, nil)
	id, tag := p.post(t, p.DE, "2000", "EUR", "2026-05-02", "520000", "211000", "30.00", &p.Vendor, nil)
	p.Must(200, "POST", "/v1/journal-entries/"+id+":reverse", `{"posting_date": "2026-05-03"}`, tag)
	p.post(t, p.US, "1000", "USD", "2026-08-10", "510000", "211000", "45.50", &p.Supplier, nil)
	p.post(t, p.US, "1000", "USD", "2026-02-11", "100000", "400000", "800.00", nil, nil)
	p.post(t, p.DE, "2000", "EUR", "2026-03-05", "610000", "100000", "999.00", nil, &p.parallel)
	p.dubaiSale(t)
	p.centerReposting(t)
	p.order(t, p.DE, p.Supplier, "2000", "EUR", "2026-03-01", "2.5", 1234)
	p.order(t, p.DE, p.Vendor, "2000", "EUR", "2026-09-15", "1", 10000)
	p.order(t, p.US, p.Supplier, "1000", "USD", "2026-04-04", "0.333333", 999)
	p.invoice(t, p.DE, p.Supplier, "EUR", "2026-03-06", "parked", 14280)
	p.invoice(t, p.DE, p.Vendor, "EUR", "2026-06-30", "rejected", 5000)
	p.invoice(t, p.US, p.Supplier, "USD", "2026-08-11", "parked", 4550)
	p.sales(t, customer)
	p.spend(t)
	p.plans(t)
	p.stock(t)
	p.places(t)
	p.Statement(t, p.DE, fixture.StatementLine{ValueDate: "2026-03-31", Amount: 50000}, fixture.StatementLine{ValueDate: "2026-04-02", Amount: -1500, Rule: "NCHG"},
		fixture.StatementLine{ValueDate: "2026-07-15", Amount: -20000})
	p.Statement(t, p.US, fixture.StatementLine{ValueDate: "2026-02-10", Amount: 10000}, fixture.StatementLine{ValueDate: "2026-08-20", Amount: -4500})
	p.snapshots(t)

	p.extract(t)
	srv := httptest.NewServer(p.API.Handler)
	t.Cleanup(srv.Close)
	p.db = analytics.Source{API: &apitools.Client{BaseURL: srv.URL, Token: p.API.Issuer.Token(t, ten.ID, ten.Human.Subject, nil), HTTP: srv.Client()},
		Cash: cashPort(t), Centers: true, Groups: true}
	return p
}

// spend writes posted supplier documents in both companies (T91b): in
// each an invoice with an item on a purchase order made on a contract and
// an item on an account and cost center of its own; 2000's also a credit
// memo, a subsequent credit on an order made on no contract, a parked
// invoice and a reversed one, which are in no spend.
func (p parity) spend(t *testing.T) {
	t.Helper()
	for _, c := range []struct {
		le            uuid.UUID
		company, cur  string
		date, number  string
		onOrder, free int64
	}{{p.DE, "2000", "EUR", "2026-03-06", "CT-2000", 10000, 4000}, {p.US, "1000", "USD", "2026-08-12", "CT-1000", 7000, 3000}} {
		center := p.CostCenter(t, c.le, "1000")
		contract := p.Contract(t, c.le, p.Supplier, c.cur, c.number)
		office, paper := p.Account(t, c.company, "520000"), p.Account(t, c.company, "610000")
		order := p.ContractOrder(t, c.le, p.Supplier, &contract, c.cur, "2026-02-01", paper, &center)
		p.SupplierDocument(t, c.le, p.Supplier, "invoice", "posted", c.cur, c.date,
			fixture.InvoiceItem{Net: c.onOrder, Order: &order}, fixture.InvoiceItem{Net: c.free, Account: &office, CostCenter: &center},
			// An item removed while the document was parked, in no spend, and
			// one on an item its order no longer has, under the order's contract.
			fixture.InvoiceItem{Net: 77700, Account: &office, Removed: true}, fixture.InvoiceItem{Net: 800, Order: &order, OrderItem: 20})
	}
	office, paper := p.Account(t, "2000", "520000"), p.Account(t, "2000", "610000")
	free := p.ContractOrder(t, p.DE, p.Vendor, nil, "EUR", "2026-02-01", paper, nil)
	p.SupplierDocument(t, p.DE, p.Vendor, "credit_memo", "posted", "EUR", "2026-05-10", fixture.InvoiceItem{Net: 1500, Account: &office})
	p.SupplierDocument(t, p.DE, p.Vendor, "subsequent_credit", "posted", "EUR", "2026-05-11", fixture.InvoiceItem{Net: 500, Order: &free})
	p.SupplierDocument(t, p.DE, p.Vendor, "invoice", "parked", "EUR", "2026-05-12", fixture.InvoiceItem{Net: 99900, Account: &office})
	p.SupplierDocument(t, p.DE, p.Vendor, "invoice", "reversed", "EUR", "2026-05-13", fixture.InvoiceItem{Net: 88800, Account: &office})
}

// plans gives both companies a plan of 2026 in category PLAN and 2000 one
// in FC (T56i3): 2000's cost centers CC100 (its first line replaced by a
// second batch) and 1000 and profit center PC10, 1000's cost center 1000
// and profit center PCUS.
func (p parity) plans(t *testing.T) {
	t.Helper()
	center := func(le uuid.UUID, code string) uuid.UUID {
		var id uuid.UUID
		pgtest.Scan(t, `SELECT id FROM ledger.cost_center WHERE tenant_id = $1 AND legal_entity_id = $2 AND code = $3`, []any{p.Tenant.ID, le, code}, &id)
		return id
	}
	var pc10 uuid.UUID
	pgtest.Scan(t, `SELECT id FROM ledger.profit_center WHERE tenant_id = $1 AND code = 'PC10'`, []any{p.Tenant.ID}, &pc10)
	pcus := p.ForeignProfitCenter(t)
	cc100, de1000, us1000 := center(p.DE, "CC100"), center(p.DE, "1000"), center(p.US, "1000")
	acct := p.Account
	p.Plan(t, "PLAN", p.DE, 2026, "b1", fixture.PlanLine(cc100, false, acct(t, "2000", "610000"), 4, "40.00", "EUR"),
		fixture.PlanLine(de1000, false, acct(t, "2000", "520000"), 3, "15.00", "EUR"), fixture.PlanLine(pc10, true, acct(t, "2000", "400000"), 4, "-30.00", "EUR"))
	p.Plan(t, "PLAN", p.DE, 2026, "b2", fixture.PlanLine(cc100, false, acct(t, "2000", "610000"), 4, "50.00", "EUR"))
	p.Plan(t, "FC", p.DE, 2026, "f1", fixture.PlanLine(cc100, false, acct(t, "2000", "610000"), 4, "45.00", "EUR"))
	p.Plan(t, "PLAN", p.US, 2026, "b1", fixture.PlanLine(us1000, false, acct(t, "1000", "510000"), 8, "60.00", "USD"),
		fixture.PlanLine(pcus, true, acct(t, "1000", "400000"), 2, "-500.00", "USD"))
}

// stock values materials in a plant of each company and enters their
// stock: in 2000's P1 4 brackets (EA) at a moving price of 2.50 and
// 1.234567 kilograms of steel at a standard price of 0.10 EUR, worth 0.12;
// in 1000's plant of the same code 3 bolts (EA) at 1.00 USD (ADR-0044 As
// built, inventory metrics). Each material is then issued to a cost
// center, one base unit at 1.00, on 2 March 2026, and the issue reversed
// on 1 April (V552); the bracket's value is raised by an invoice
// difference of 1.00 on 2 March and lowered by a price change of 1.00
// back to 2.50 on 1 April (V549). All of them net to nothing, so the
// stock now and as at any later day is unchanged, while both paths read
// the month's issues and consumption and both kinds of revaluation.
//
// They are written as rows alone (pgtest.Unguarded): posted through the
// API, each would post an expense of the day the test runs, which the
// fiscal years of the tests' expenses do not hold. The issues predate the
// initial entries, posted on the test's day, so the stock as at a day
// between is negative: only the net is meant.
func (p parity) stock(t *testing.T) {
	t.Helper()
	de, deStore := p.Plant(t, p.DE, "P1")
	us, usStore := p.Plant(t, p.US, "P1")
	p.Stock(t, p.DE, de, deStore, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average", Price: "2.50",
		Currency: "EUR", Quantity: "4"})
	p.Stock(t, p.DE, de, deStore, fixture.StockItem{Description: "Steel", Unit: "KG", Group: "STEEL", Control: "standard", Price: "0.10",
		Currency: "EUR", Quantity: "1.234567"})
	p.Stock(t, p.US, us, usStore, fixture.StockItem{Description: "Bolt", Unit: "EA", Group: "FASTENERS", Control: "standard", Price: "1.00",
		Currency: "USD", Quantity: "3"})
	pgtest.Unguarded(t, `WITH v AS (
			SELECT v.tenant_id, v.id, v.legal_entity_id, v.material_id, v.plant_id, s.storage_location_id, v.currency, m.base_uom_code, k.type, k.day, k.sign,
				md5(v.id::text || k.type)::uuid AS doc
			FROM inventory.valuation v JOIN inventory.stock s ON s.tenant_id = v.tenant_id AND s.material_id = v.material_id AND s.plant_id = v.plant_id
			JOIN materials.material m ON m.tenant_id = v.tenant_id AND m.id = v.material_id
			CROSS JOIN (VALUES ('201', DATE '2026-03-02', -1), ('202', DATE '2026-04-01', 1)) k(type, day, sign)
			WHERE v.tenant_id = $1),
		d AS (INSERT INTO inventory.material_document (tenant_id, id, legal_entity_id, fiscal_year, number, movement_type, posting_date, currency,
				reversal_of_id, created_by)
			SELECT tenant_id, doc, legal_entity_id, 2026, left(doc::text, 8), type, day, currency,
				CASE type WHEN '202' THEN md5(id::text || '201')::uuid END, $2 FROM v)
		INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id, storage_location_id, quantity,
			entry_quantity, entry_uom_code, amount)
		SELECT tenant_id, doc, 1, 1, material_id, plant_id, storage_location_id, sign, 1, base_uom_code, sign * 100 FROM v`, p.Tenant.ID, p.Tenant.Human.ID)
	// The invoice difference takes the bracket's moving price to 2.75, the
	// price change back to 2.50; neither entry is this test's.
	pgtest.Unguarded(t, `INSERT INTO inventory.invoice_difference (tenant_id, id, valuation_id, supplier_invoice_id, purchase_order_id, po_item_no, amount,
			journal_entry_id, journal_entry_year, journal_entry_number, posting_date, created_by)
		SELECT v.tenant_id, gen_random_uuid(), v.id, $1, $1, 1, 100, $1, 2026, 'KR1', '2026-03-02', $2
		FROM inventory.valuation v JOIN materials.material m ON m.tenant_id = v.tenant_id AND m.id = v.material_id
		WHERE v.tenant_id = $1 AND m.description = 'Bracket'`, p.Tenant.ID, p.Tenant.Human.ID)
	pgtest.Unguarded(t, `INSERT INTO inventory.price_change (tenant_id, id, valuation_id, old_price, new_price, quantity, amount, posting_date,
			journal_entry_id, journal_entry_year, journal_entry_number, created_by)
		SELECT v.tenant_id, gen_random_uuid(), v.id, 275, 250, 4, -100, '2026-04-01', $1, 2026, 'PC1', $2
		FROM inventory.valuation v JOIN materials.material m ON m.tenant_id = v.tenant_id AND m.id = v.material_id
		WHERE v.tenant_id = $1 AND m.description = 'Bracket'`, p.Tenant.ID, p.Tenant.Human.ID)
	var revaluations int
	pgtest.Scan(t, `SELECT (SELECT count(*) FROM inventory.invoice_difference WHERE tenant_id = $1) + (SELECT count(*) FROM inventory.price_change WHERE tenant_id = $1)`,
		[]any{p.Tenant.ID}, &revaluations)
	if revaluations != 2 {
		t.Fatalf("revaluations written: got %d, want 2", revaluations)
	}
}

// places moves the stock within its plants (V550), written as documents
// alone, each netting to nothing in its plant: on 10 March one of each
// material into quality inspection (322) at its store, the steel's of
// batch S1; on 20 March one bracket and one bolt into transit to their
// own plants (351), worth 0.50 and 1.00.
func (p parity) places(t *testing.T) {
	t.Helper()
	pgtest.Unguarded(t, `WITH v AS (
			SELECT v.tenant_id, v.id, v.legal_entity_id, v.material_id, v.plant_id, s.storage_location_id, v.currency, m.base_uom_code, m.description
			FROM inventory.valuation v JOIN inventory.stock s ON s.tenant_id = v.tenant_id AND s.material_id = v.material_id AND s.plant_id = v.plant_id
			JOIN materials.material m ON m.tenant_id = v.tenant_id AND m.id = v.material_id
			WHERE v.tenant_id = $1),
		b AS (INSERT INTO inventory.batch (tenant_id, id, material_id, number, manufacture_date, created_by)
			SELECT tenant_id, md5(id::text || 'S1')::uuid, material_id, 'S1', '2026-01-01', $2 FROM v WHERE description = 'Steel'),
		k AS (SELECT v.*, k.type, k.day, md5(v.id::text || k.type)::uuid AS doc
			FROM v CROSS JOIN (VALUES ('322', DATE '2026-03-10'), ('351', DATE '2026-03-20')) k(type, day)
			WHERE k.type = '322' OR v.description <> 'Steel'),
		d AS (INSERT INTO inventory.material_document (tenant_id, id, legal_entity_id, fiscal_year, number, movement_type, posting_date, currency,
				reference, created_by)
			SELECT tenant_id, doc, legal_entity_id, 2026, left(doc::text, 8), type, day, currency, CASE type WHEN '351' THEN 'TO1' END, $2 FROM k)
		INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id, storage_location_id, quantity,
			entry_quantity, entry_uom_code, amount, batch_id, stock_type, in_transit)
		SELECT k.tenant_id, k.doc, l.no, 1, k.material_id, k.plant_id, k.storage_location_id, l.sign, 1, k.base_uom_code,
			CASE k.type WHEN '351' THEN l.sign * CASE k.description WHEN 'Bolt' THEN 100 ELSE 50 END ELSE 0 END,
			CASE k.description WHEN 'Steel' THEN md5(k.id::text || 'S1')::uuid END,
			CASE WHEN k.type = '322' AND l.no = 2 THEN 'quality_inspection' ELSE 'unrestricted' END, k.type = '351' AND l.no = 2
		FROM k CROSS JOIN (VALUES (1, -1), (2, 1)) l(no, sign)`, p.Tenant.ID, p.Tenant.Human.ID)
}

// sales writes the customer's sales documents in both companies (T91a):
// 2000's confirmed order of two items, one without an item key, billed in
// a posted document the month after, a draft order, and a confirmed order
// whose billing document is created and not posted; 1000's confirmed
// order and its posted billing document. The drafts and the document not
// posted are in no metric. Open in each company is an order delivered in
// part, past due: 2000's bracket 1125.00 (a quarter of 1500.00 delivered)
// and 1000's installation 33.00 (two thirds of 99.00); and 2000's bolts
// due in 2099, 50.00 (ADR-0044 As built, open orders).
func (p parity) sales(t *testing.T, customer uuid.UUID) {
	t.Helper()
	order := p.SalesOrder(t, p.DE, customer, "EUR", "2026-03-12", "confirmed", fixture.SalesItem{Key: "BRACKET-M8", Net: 150000}, fixture.SalesItem{Net: 23753})
	p.BillingDocument(t, order, "2026-04-01", true)
	p.SalesOrder(t, p.DE, customer, "EUR", "2026-03-13", "draft", fixture.SalesItem{Key: "DRAFT", Net: 99999})
	later := p.SalesOrder(t, p.DE, customer, "EUR", "2026-09-15", "confirmed", fixture.SalesItem{Key: "BRACKET-M8", Net: 5000})
	p.BillingDocument(t, later, "2026-09-16", false)
	us := p.SalesOrder(t, p.US, customer, "USD", "2026-02-20", "confirmed", fixture.SalesItem{Key: "INSTALL", Net: 9900})
	p.BillingDocument(t, us, "2026-02-25", true)
	p.SalesOrder(t, p.DE, customer, "EUR", "2026-03-12", "confirmed", fixture.SalesItem{Key: "BRACKET-M8", Net: 150000, Quantity: "4", Delivered: "1"})
	p.SalesOrderDue(t, p.DE, customer, "EUR", "2026-03-13", "2099-06-15", "confirmed", fixture.SalesItem{Key: "BOLT", Net: 5000, Quantity: "3", Delivered: "0"})
	p.SalesOrder(t, p.US, customer, "USD", "2026-02-21", "confirmed", fixture.SalesItem{Key: "INSTALL", Net: 9900, Quantity: "3", Delivered: "2"})
}

// snapshots keeps forecasts of both companies at lags 0, 7 and 30: 2000's
// daily snapshot of 1 March (one taken on demand that day not preferred),
// with a blocked supplier's line, one of no item and bank and a bucket's
// sum beyond the document level, and one taken on demand on 1 July; 1000's
// daily snapshot of 10 February.
func (p parity) snapshots(t *testing.T) {
	t.Helper()
	line := func(day, source, item string, amount int64, bank bool) fixture.SnapshotLine {
		return fixture.SnapshotLine{ValueDate: day, Source: source, Certainty: "expected", Item: item, Amount: amount, Bank: bank}
	}
	p.Snapshot(t, p.DE, "daily", "2026-03-01", line("2026-03-01", "payable", "OP_SUPPLIERS", -1000, true), line("2026-03-08", "payable", "OP_SUPPLIERS", -2000, true),
		line("2026-03-08", "payable_blocked", "OP_SUPPLIERS", -400, false), line("2026-03-08", "memo", "", 700, false),
		line("2026-03-31", "payment_run", "BANK_CHARGES", -300, true), line("2026-03-12", "payable", "OP_SUPPLIERS", -55, true),
		fixture.SnapshotLine{ValueDate: "2026-04-05", BucketEnd: "2026-04-11", Source: "payable", Certainty: "expected", Amount: -9999})
	p.Snapshot(t, p.DE, "on_demand", "2026-03-01", line("2026-03-01", "payable", "OP_SUPPLIERS", -1, true))
	p.Snapshot(t, p.DE, "on_demand", "2026-07-01", line("2026-07-01", "memo", "REC_CUSTOMERS", 5000, true), line("2026-07-08", "payable", "OP_SUPPLIERS", -600, true))
	p.Snapshot(t, p.US, "daily", "2026-02-10", line("2026-02-10", "payable", "OP_SUPPLIERS", -100, true), line("2026-02-17", "memo", "REC_CUSTOMERS", 250, true),
		line("2026-03-12", "payable", "OP_SUPPLIERS", -80, false))
}

// extract waits until the tenant's postings are below the snapshot
// horizon, runs its extract, and serves its store through a reader.
func (p *parity) extract(t *testing.T) {
	t.Helper()
	pgtest.Eventually(t, 5*time.Minute, func() bool { // the horizon waits for every open transaction of the cluster
		var done bool
		pgtest.Scan(t, `SELECT coalesce(max(posted_xid) < pg_snapshot_xmin(pg_current_snapshot()), true) FROM ledger.journal_entry WHERE tenant_id = $1`,
			[]any{p.Tenant.ID}, &done)
		return done
	}, "postings of tenant %s still below the snapshot horizon", p.Tenant.ID)
	objects := blobstoretest.New(t)
	pool := pgtest.Pool(t)
	x := extract.Extractor{Replica: pool.Begin, Primary: pool.Begin, Role: "erp_app", Store: objects.Store(), Cash: cashPort(t)}
	res, err := x.Run(context.Background(), p.Tenant.ID)
	if err != nil || res.Pending {
		t.Fatalf("extract: %+v, %v; want it current", res, err)
	}
	pgtest.Scan(t, `SELECT as_of FROM analytics.snapshot WHERE tenant_id = $1`, []any{p.Tenant.ID}, &p.asOf)
	r, err := reader.New(objects.Store(), t.TempDir(), currency.Seeded(), reader.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	p.r, p.objects = r, objects.Store()
	p.src = source(direct{r}, p.db)
	p.src.Now = nil
}

// queries are every metric's questions: alone, by each dimension it
// allows, by all of them, filtered by period, and, for journal metrics, in
// the parallel ledger.
func queries(m *analytics.Model, parallel uuid.UUID) map[string]analytics.Query {
	out := map[string]analytics.Query{}
	for _, met := range m.Metrics {
		dims := m.AllowedDimensions(met.Name)
		ms := []string{met.Name}
		out[met.Name] = analytics.Query{Measures: ms}
		out[met.Name+" by all"] = analytics.Query{Measures: ms, By: dims}
		for _, d := range dims {
			out[met.Name+" by "+d] = analytics.Query{Measures: ms, By: []string{d, "company"}}
		}
		out[met.Name+" in 2026 H1"] = analytics.Query{Measures: ms, By: []string{"company"}, Where: []analytics.Filter{
			{Dim: "fiscal_year", Op: "in", Values: []string{"2026", "2027"}}, {Dim: "fiscal_month", Op: "between", Values: []string{"1", "6"}}}}
		out[met.Name+" not 1000"] = analytics.Query{Measures: ms, By: []string{"fiscal_quarter"}, Where: []analytics.Filter{
			{Dim: "company", Op: "not_in", Values: []string{"1000"}}}}
		for _, date := range []string{"posting_date", "value_date"} {
			if slices.Contains(dims, date) {
				out[met.Name+" from March 10"] = analytics.Query{Measures: ms, By: []string{"company"}, Where: []analytics.Filter{
					{Dim: date, Op: ">=", Values: []string{"2026-03-10"}}}}
			}
		}
		if slices.Contains(m.BaseMetrics(met.Name), "revenue") || met.Source == "gl_lines" {
			out[met.Name+" in 2L"] = analytics.Query{Measures: ms, By: []string{"company"}, Ledger: parallel.String()}
		}
		if analytics.ReadsPlan(m, met.Name) {
			out[met.Name+" of FC"] = analytics.Query{Measures: ms, By: dims, PlanCategory: "FC"}
		}
		// The stock as at a day before any movement, as at one between the
		// fixture's issue and invoice difference of 2 March and their
		// reversal and price change of 1 April, where a path reading a
		// revaluation by any day but its posting date would differ, and as
		// at one after all of them (V549).
		if analytics.ReadsMovements(m, met.Name) {
			out[met.Name+" as at 2026"] = analytics.Query{Measures: ms, By: dims, KeyDate: "2026-01-01"}
			out[met.Name+" as at March"] = analytics.Query{Measures: ms, By: dims, KeyDate: "2026-03-15"}
			out[met.Name+" as at 2999"] = analytics.Query{Measures: ms, By: dims, KeyDate: "2999-12-31"}
		}
		// The turnover's and the coverage's look-back periods (V553): the
		// 30 days to 1 April, which open after the issue of 2 March and
		// close on its reversal; the day of the issue alone.
		if analytics.ReadsWindow(m, met.Name) {
			out[met.Name+" over 30 days to 1 April"] = analytics.Query{Measures: ms, By: dims, KeyDate: "2026-04-01", LookbackDays: 30}
			out[met.Name+" over 2 March"] = analytics.Query{Measures: ms, By: dims, KeyDate: "2026-03-02", LookbackDays: 1}
		}
	}
	for name, q := range out {
		// A plan metric's questions are of plan category PLAN, but FC's.
		if q.PlanCategory == "" && analytics.ReadsPlan(m, q.Measures[0]) {
			q.PlanCategory = "PLAN"
		}
		// A look-back period without a key date ends today, as erp-server
		// sets it (V553).
		if q.KeyDate == "" && analytics.QueryReadsWindow(m, q) {
			q.Today = time.Now().UTC().Format(time.DateOnly)
		}
		out[name] = q
	}
	return out
}

// TestParity: for the same seeded tenant, the store and the database
// return the same answer to every metric of semantic.yaml, broken down and
// filtered every way it allows, for the fiscal year starting in January
// and in July, for every company and for one; each answer names its
// source.
func TestParity(t *testing.T) {
	p := setupParity(t)
	b, err := os.ReadFile("../semantic.yaml")
	if err != nil {
		t.Fatal(err)
	}
	july, err := analytics.ParseModel([]byte(strings.Replace(string(b), "fiscal_year_start_month: 1", "fiscal_year_start_month: 7", 1)))
	if err != nil {
		t.Fatal(err)
	}
	for calendar, m := range map[string]*analytics.Model{"january": model(t), "july": july} {
		dbFacts := p.dbFacts(t, m)
		for who, pr := range map[string]analytics.Principal{"every company": {ID: "a"}, "2000": {ID: "b", Companies: []string{"2000"}}} {
			for name, q := range queries(m, p.parallel) {
				t.Run(calendar+"/"+who+"/"+name, func(t *testing.T) { p.same(t, m, dbFacts, pr, q) })
			}
		}
	}
	t.Run("a metric on the centers", func(t *testing.T) {
		// A change request's metric filtered by a center's node (T56i2):
		// the store joins the snapshots for its filter as the database
		// path reads the centers for it.
		m, err := analytics.ParseModel([]byte(strings.Replace(string(b), "metrics:\n", `metrics:
  - {name: leaf_expenses, label: Leaf expenses, description: The expenses of the cost centers at node LEAF., type: money, source: gl_lines,
     aggregate: sum, sign: 1, filter: {account_type: [expense], cost_center_node: [LEAF]}, dimensions: [company]}
`, 1)))
		if err != nil {
			t.Fatal(err)
		}
		q := analytics.Query{Measures: []string{"leaf_expenses"}, By: []string{"company"}}
		dbFacts := p.dbFacts(t, m)
		p.same(t, m, dbFacts, analytics.Principal{ID: "a"}, q)
		res, err := analytics.Execute(m, dbFacts, analytics.Principal{Companies: []string{"2000"}}, q)
		if err != nil || fmt.Sprint(res.Rows) != "[[2000 50.00]]" {
			t.Errorf("leaf expenses of 2000: got %v, %v; want CC100's 50.00", res, err)
		}
	})
	t.Run("endpoint", p.endpoint)
	t.Run("documents", p.documents)
	t.Run("permissions", p.permissions)
	t.Run("permissions in read order", p.permissionsInReadOrder)
	t.Run("metric change", p.metricChange) // last: it activates a configuration version
	t.Run("isolation", p.isolation)
	t.Run("not vacuous", func(t *testing.T) {
		m := model(t)
		dbFacts := p.dbFacts(t, m)
		for _, met := range m.Metrics {
			by := []string{"company"}
			// 1000's journal lines carry no center, so the centers' actuals
			// are 2000's alone (T56i3); 2000's stock is in two units.
			want := 2
			switch {
			case met.Name == "cost_center_actual_amount" || met.Name == "profit_center_actual_amount":
				want = 1
			case met.Name == "stock_in_transit_quantity": // a bracket and a bolt
				by, want = []string{"company", "unit"}, 2
			case met.Type == analytics.Quantity || met.Name == "range_of_coverage":
				by, want = []string{"company", "unit"}, 3
			}
			q := analytics.Query{Measures: []string{met.Name}, By: by, PlanCategory: "PLAN"}
			if analytics.ReadsWindow(m, met.Name) {
				// The 30 days to 1 April: the stock at their start after the
				// issue of 2 March, its reversal within them (V553).
				q.KeyDate, q.LookbackDays = "2026-04-01", 30
			}
			res, err := analytics.Execute(m, dbFacts, analytics.Principal{}, q)
			if err != nil || len(res.Rows) != want {
				t.Errorf("%s by company: got %v, %v; want a row for each of %d companies", met.Name, res, err, want)
			}
		}
		// Each lag's figure is of its own snapshots, a blocked supplier's
		// line and a bucket's sum left out, a snapshot on demand only
		// where its date has no daily one. 31 March's receipt was not
		// forecast a month ahead and its bank charges forecast were not
		// paid: 503.00 over 3.00, an accuracy of -166.6667; nothing
		// forecast a week ahead was paid on its day: 0.
		for metric, want := range map[string]string{"forecast_lag_0": "40.00", "forecast_lag_7": "-19.00", "forecast_lag_30": "-3.00",
			"variance_lag_30": "503.00", "absolute_variance_lag_30": "503.00", "accuracy_lag_30": "-166.6667", "accuracy_lag_7": "0.0000"} {
			res, err := analytics.Execute(m, dbFacts, analytics.Principal{Companies: []string{"2000"}}, analytics.Query{Measures: []string{metric}})
			if err != nil || len(res.Rows) != 1 || fmt.Sprint(res.Rows[0][0]) != want {
				t.Errorf("%s of 2000: got %v, %v; want %s", metric, res, err, want)
			}
		}
		// The confirmed orders' items and the posted billing document's:
		// the draft order and the document not posted are not counted.
		// What is open of the orders delivered in part, the bracket's past
		// due.
		for metric, want := range map[string]string{"order_intake": "3337.53", "billed_value": "1737.53", "billing_document_count": "1",
			"open_order_value": "1175.00", "order_backlog": "1125.00",
			// The posted documents' items, the credits' negative: 108.00 on
			// the contract's order; 40.00 less 15.00 and 5.00 off contract.
			"spend": "128.00", "spend_under_contract": "108.00", "spend_off_contract": "20.00", "off_contract_share": "0.1563",
			// The bracket's 10.00 and the steel's 0.12, as at any day after
			// they were entered (V549), received as their initial entries
			// (V552).
			"stock_value": "10.12", "stock_value_as_at": "10.12", "goods_receipt_value": "10.12"} {
			res, err := analytics.Execute(m, dbFacts, analytics.Principal{Companies: []string{"2000"}}, analytics.Query{Measures: []string{metric}})
			if err != nil {
				t.Errorf("%s of 2000: got %v, want an answer", metric, err)
				continue
			}
			if got := fmt.Sprint(res.Rows); got != "[["+want+"]]" {
				t.Errorf("%s of 2000: got %s, want [[%s]]", metric, got, want)
			}
		}
		// Where 2000's stock is held (V550): the bracket's 4 less the one in
		// quality inspection and the one in transit, at no location; the
		// steel's, of batch S1 the one in quality inspection, which its
		// unrestricted stock gave.
		for name, c := range map[string]struct {
			q    analytics.Query
			want string
		}{
			"by where it is held": {analytics.Query{Measures: []string{"stock_quantity_as_at"},
				By: []string{"material_description", "storage_location", "batch", "stock_type"}},
				"[[Bracket   in_transit 1.000000] [Bracket P1S  quality_inspection 1.000000] [Bracket P1S  unrestricted 2.000000] " +
					"[Steel P1S  unrestricted 1.234567] [Steel P1S S1 quality_inspection 1.000000] [Steel P1S S1 unrestricted -1.000000]]"},
			// The opening stock is entered on the run's day: as at 15 March
			// the bracket's issue of 2 March and the move into inspection.
			"as at 15 March, before the transit": {analytics.Query{Measures: []string{"stock_quantity_as_at"}, By: []string{"material_description", "stock_type"},
				Where: []analytics.Filter{{Dim: "material_description", Op: "in", Values: []string{"Bracket"}}}, KeyDate: "2026-03-15"},
				"[[Bracket quality_inspection 1.000000] [Bracket unrestricted -2.000000]]"},
			"in transit": {analytics.Query{Measures: []string{"stock_in_transit_quantity"}, By: []string{"plant", "material_description"}},
				"[[P1 Bracket 1.000000]]"},
		} {
			res, err := analytics.Execute(m, dbFacts, analytics.Principal{Companies: []string{"2000"}}, c.q)
			if err != nil {
				t.Errorf("%s of 2000: got %v, want an answer", name, err)
				continue
			}
			if got := fmt.Sprint(res.Rows); got != c.want {
				t.Errorf("%s of 2000: got %s, want %s", name, got, c.want)
			}
		}
		// The Dubai sale's revenue under its emirate, the other sales under
		// none.
		res, err := analytics.Execute(m, dbFacts, analytics.Principal{Companies: []string{"2000"}}, analytics.Query{Measures: []string{"revenue"}, By: []string{"tax_jurisdiction"}})
		if err != nil {
			t.Fatalf("revenue of 2000 by tax jurisdiction: got %v, want an answer", err)
		}
		if got := fmt.Sprint(res.Rows); !strings.HasSuffix(got, " [AE-DU 200.00]]") || len(res.Rows) != 2 {
			t.Errorf("revenue of 2000 by tax jurisdiction: got %s, want a row of none, then AE-DU's 200.00", got)
		}
		// The reposted expenses under CC100 and its profit center and
		// segment, the reposted revenue under PC10 and SEG1, the rest under
		// none.
		for name, c := range map[string]struct {
			metric, by, want string
		}{
			"expenses by cost center":   {"expenses", "cost_center", "[[ 70.00] [CC100 50.00]]"},
			"expenses by profit center": {"expenses", "profit_center", "[[ 70.00] [PC10 50.00]]"},
			"revenue by segment":        {"revenue", "segment", "[[ 750.25] [SEG1 25.00]]"},
			// The centers by their names and today's standard nodes (T56i2).
			"expenses by cost center name":  {"expenses", "cost_center_name", "[[ 70.00] [Cost center hundred 50.00]]"},
			"expenses by cost center node":  {"expenses", "cost_center_node", "[[ 70.00] [LEAF 50.00]]"},
			"revenue by profit center name": {"revenue", "profit_center_name", "[[ 750.25] [Profit center ten 25.00]]"},
			"revenue by profit center node": {"revenue", "profit_center_node", "[[ 750.25] [LEAF 25.00]]"},
			"revenue by segment name":       {"revenue", "segment_name", "[[ 750.25] [Segment one 25.00]]"},
		} {
			res, err := analytics.Execute(m, dbFacts, analytics.Principal{Companies: []string{"2000"}}, analytics.Query{Measures: []string{c.metric}, By: []string{c.by}})
			if err != nil {
				t.Errorf("%s of 2000: got %v, want an answer", name, err)
				continue
			}
			if got := fmt.Sprint(res.Rows); got != c.want {
				t.Errorf("%s of 2000: got %s, want %s", name, got, c.want)
			}
		}
		// The plans of 2000 by center, PLAN's and FC's apart, CC100's
		// first line replaced; the variances its actuals less them
		// (T56i3).
		for name, c := range map[string]struct {
			q    analytics.Query
			want string
		}{
			"the budget by cost center": {analytics.Query{Measures: []string{"plan_amount"}, By: []string{"cost_center"}, PlanCategory: "PLAN"},
				"[[1000 15.00] [CC100 50.00]]"},
			"the forecast by cost center": {analytics.Query{Measures: []string{"plan_amount"}, By: []string{"cost_center"}, PlanCategory: "FC"},
				"[[CC100 45.00]]"},
			"CC100's variance": {analytics.Query{Measures: []string{"cost_center_actual_amount", "plan_amount", "plan_variance"}, By: []string{"cost_center_name", "account"},
				Where: []analytics.Filter{{Dim: "cost_center", Op: "in", Values: []string{"CC100"}}}, PlanCategory: "FC"},
				"[[Cost center hundred 610000 50.00 45.00 5.00]]"},
			// A total counts the lines that carry a cost center alone, as
			// the report does: CC100's 50.00 against FC's 45.00 and
			// PLAN's 65.00.
			"the forecast's variance in total": {analytics.Query{Measures: []string{"plan_variance"}, PlanCategory: "FC"}, "[[5.00]]"},
			"the budget's variance in total":   {analytics.Query{Measures: []string{"plan_variance"}, PlanCategory: "PLAN"}, "[[-15.00]]"},
			"PC10's variance": {analytics.Query{Measures: []string{"profit_center_plan_amount", "profit_center_plan_variance"}, By: []string{"profit_center_node"},
				Where: []analytics.Filter{{Dim: "profit_center", Op: "in", Values: []string{"PC10"}}}, PlanCategory: "PLAN"},
				"[[LEAF -30.00 55.00]]"},
		} {
			res, err := analytics.Execute(m, dbFacts, analytics.Principal{Companies: []string{"2000"}}, c.q)
			if err != nil {
				t.Errorf("%s of 2000: got %v, want an answer", name, err)
				continue
			}
			if got := fmt.Sprint(res.Rows); got != c.want {
				t.Errorf("%s of 2000: got %s, want %s", name, got, c.want)
			}
		}
		// Each material's quantity in its own unit, 2000's two never added.
		// As at a day after every movement, the stock is the same (V549).
		for _, measures := range [][]string{{"stock_quantity", "stock_value"}, {"stock_quantity_as_at", "stock_value_as_at"}} {
			res, err = analytics.Execute(m, dbFacts, analytics.Principal{}, analytics.Query{Measures: measures, By: []string{"company", "plant", "material_group"}})
			if err != nil {
				t.Fatalf("%v by group: got %v, want an answer", measures, err)
			}
			if got, want := fmt.Sprint(res.Rows), "[[1000 P1 FASTENERS 3.000000 3.00] [2000 P1 BRACKETS 4.000000 10.00] [2000 P1 STEEL 1.234567 0.12]]"; got != want {
				t.Errorf("%v by group: got %s, want %s", measures, got, want)
			}
		}
		if _, err := analytics.Execute(m, dbFacts, analytics.Principal{Companies: []string{"2000"}}, analytics.Query{Measures: []string{"stock_quantity"}}); err == nil {
			t.Error("2000's stock quantity in total: got an answer, want EA and KG refused")
		}
		for ledger, want := range map[string]string{"": "120.00", p.parallel.String(): "1119.00"} {
			res, err := analytics.Execute(m, dbFacts, analytics.Principal{Companies: []string{"2000"}}, analytics.Query{Measures: []string{"expenses"}, Ledger: ledger})
			if err != nil || len(res.Rows) != 1 || fmt.Sprint(res.Rows[0][0]) != want {
				t.Errorf("expenses of 2000 in ledger %q: got %v, %v; want %s", ledger, res, err, want)
			}
		}
	})
}

// dbFacts are the database path's facts, read as the tenant's person in a
// request, as the endpoint reads them: the cash actuals are read as the
// caller, whose company access the cash context checks.
func (p parity) dbFacts(t *testing.T, m *analytics.Model) *analytics.Facts {
	t.Helper()
	var f *analytics.Facts
	if err := apitest.InRequest(t, p.Tenant, p.Tenant.Human, func(ctx context.Context) error {
		var err error
		f, err = p.db.Facts(ctx, m, p.asOf)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

// same runs q on both paths and compares the answers.
func (p parity) same(t *testing.T, m *analytics.Model, dbFacts *analytics.Facts, pr analytics.Principal, q analytics.Query) {
	t.Helper()
	want, wantErr := analytics.Execute(m, dbFacts, pr, q)
	var got *analytics.Result
	var gotErr error
	inRequest(t, p.Tenant.ID, nil, func(ctx context.Context) {
		f, err := p.src.Facts(ctx, m, pr, q, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if f.Source != analytics.SourceStore {
			t.Fatalf("facts: got %s, want the store's", f.Source)
		}
		got, gotErr = analytics.Execute(m, f, pr, q)
	})
	if fmt.Sprint(gotErr) != fmt.Sprint(wantErr) {
		t.Fatalf("error: got %v, want %v", gotErr, wantErr)
	}
	if wantErr != nil {
		return
	}
	if !reflect.DeepEqual(got.Columns, want.Columns) {
		t.Errorf("columns: got %+v, want %+v", got.Columns, want.Columns)
	}
	if !reflect.DeepEqual(got.Rows, want.Rows) {
		t.Errorf("rows: got %v, want %v", got.Rows, want.Rows)
	}
	if !reflect.DeepEqual(got.Definitions, want.Definitions) {
		t.Errorf("definitions: got %+v, want %+v", got.Definitions, want.Definitions)
	}
	if got.Source != analytics.SourceStore || !got.AsOf.Equal(p.asOf) || want.Source != analytics.SourceDatabase {
		t.Errorf("lineage: got %s as of %s and %s, want store as of %s and database", got.Source, got.AsOf, want.Source, p.asOf)
	}
}

// endpoint: erp-server's analytics endpoint answers from the store, and
// from the database when asked for data newer than the store's, alike.
func (p parity) endpoint(t *testing.T) {
	api := apitest.NewWith(t, func(c *app.Config) { c.Analytics = direct{p.r} })
	c := apitest.Client{T: t, API: api, Tenant: p.Tenant, As: p.Tenant.Human}
	q := `{"measures": ["revenue", "expenses", "invoice_count"], "by": ["company", "fiscal_quarter"], "order_by": "company"%s}`
	fromStore, _ := c.Must(200, "POST", "/v1/analytics-queries", fmt.Sprintf(q, ""), "")
	fromDB, _ := c.Must(200, "POST", "/v1/analytics-queries", fmt.Sprintf(q, `, "as_of": "2999-01-01T00:00:00Z"`), "")
	if fromStore["source"] != "store" || fromDB["source"] != "database" {
		t.Errorf("sources: got %v and %v, want store and database", fromStore["source"], fromDB["source"])
	}
	if !reflect.DeepEqual(fromStore["rows"], fromDB["rows"]) || len(fromStore["rows"].([]any)) == 0 {
		t.Errorf("rows: got %v from the store and %v from the database, want the same", fromStore["rows"], fromDB["rows"])
	}
}

// permissions: a caller lacking a permission the database path's reads
// need (the companies, the vendors' names, the accounts' names, the cash
// actuals), or barred from it by a segregation-of-duties rule in force
// (ADR-0010 As built 2026-11-02), is refused by the store exactly as by
// the database, before any dimension is named. The cash actuals name no
// vendor: a caller without partner.supplier.read reads them, and is still
// refused a query that names vendors (product owner 2026-11-02). The sales
// lines name customers and are read from the orders and the billing
// documents: a caller lacking partner.supplier.read, sales.order.read or
// sales.billing.read gets no row of them (T91a).
func (p parity) permissions(t *testing.T) {
	api := apitest.NewWith(t, func(c *app.Config) { c.Analytics = direct{p.r} })
	// Each by company too: an answer adds no two currencies together.
	queries := map[string]string{
		"accounts":         `{"measures": ["revenue"], "by": ["company", "account_name"]%s}`,
		"vendors":          `{"measures": ["invoice_count"], "by": ["company", "vendor_name"]%s}`,
		"orders":           `{"measures": ["purchase_order_value"], "by": ["company", "account_name", "vendor_name"]%s}`,
		"cash":             `{"measures": ["actual"], "by": ["company", "liquidity_item_name", "house_bank"]%s}`,
		"cash and vendors": `{"measures": ["actual", "invoice_count"], "by": ["company"]%s}`,
		"forecast":         `{"measures": ["forecast_lag_7"], "by": ["company", "liquidity_item_name", "house_bank", "flow_source", "certainty"]%s}`,
		"accuracy":         `{"measures": ["accuracy_lag_30", "variance_lag_30"], "by": ["company", "liquidity_item_name"]%s}`,
		"sales":            `{"measures": ["order_intake", "billed_value", "billing_document_count"], "by": ["company", "customer_name", "item_key"]%s}`,
		"open orders":      `{"measures": ["open_order_value", "order_backlog"], "by": ["company", "customer_name", "item_key"]%s}`,
		"spend":            `{"measures": ["spend", "off_contract_share"], "by": ["company", "vendor_name", "account_name", "cost_center", "contract"]%s}`,
		// The journal by its centers' codes reads no center; by their
		// names and nodes it reads them (T56i2).
		"center codes": `{"measures": ["expenses", "revenue"], "by": ["company", "cost_center", "profit_center", "segment"]%s}`,
		"centers":      `{"measures": ["expenses", "revenue"], "by": ["company", "cost_center_name", "profit_center_node", "segment_name"]%s}`,
		// The plans alone read no partner or account; against the journal
		// and by a center's name they read those too (T56i3).
		"plans":             `{"measures": ["profit_center_plan_amount"], "by": ["company", "profit_center"], "plan_category": "PLAN"%s}`,
		"plans and actuals": `{"measures": ["plan_amount", "plan_variance"], "by": ["company", "cost_center_name", "account"], "plan_category": "PLAN"%s}`,
		// The stock reads the valuations and the materials' groups.
		"stock": `{"measures": ["stock_value", "stock_quantity"], "by": ["company", "material", "material_group"]%s}`,
		// The stock as at a day reads the material documents and the
		// revaluations (V549).
		"stock as at": `{"measures": ["stock_value_as_at"], "by": ["company", "material"]%s}`,
	}
	// needs are the permissions of those checked each query's reads need.
	needs := map[string][]string{
		"accounts": {"tenancy.org.read", "partner.supplier.read", "ledger.account.read"}, "vendors": {"tenancy.org.read", "partner.supplier.read"},
		"orders": {"tenancy.org.read", "partner.supplier.read", "ledger.account.read"}, "cash": {"tenancy.org.read", "cash.forecast.read"},
		"cash and vendors": {"tenancy.org.read", "partner.supplier.read", "cash.forecast.read"}, "forecast": {"tenancy.org.read", "cash.forecast.read"},
		"accuracy":     {"tenancy.org.read", "cash.forecast.read"},
		"sales":        {"tenancy.org.read", "partner.supplier.read", "sales.order.read", "sales.billing.read"},
		"open orders":  {"tenancy.org.read", "partner.supplier.read", "sales.order.read"},
		"spend":        {"tenancy.org.read", "partner.supplier.read", "ledger.account.read", "procurement.contract.read", "ledger.cost_center.read"},
		"center codes": {"tenancy.org.read", "partner.supplier.read", "ledger.account.read"},
		"centers":      {"tenancy.org.read", "partner.supplier.read", "ledger.account.read", "ledger.cost_center.read"},
		"plans":        {"tenancy.org.read", "controlling.plan.read", "ledger.period.read"},
		"plans and actuals": {"tenancy.org.read", "partner.supplier.read", "ledger.account.read", "ledger.cost_center.read", "controlling.plan.read",
			"ledger.period.read"},
		"stock":       {"tenancy.org.read", "materials.material.read", "inventory.valuation.read"},
		"stock as at": {"tenancy.org.read", "materials.material.read", "inventory.stock.read", "inventory.valuation.read"},
	}
	for _, perm := range []string{"tenancy.org.read", "partner.supplier.read", "ledger.account.read", "cash.forecast.read", "sales.order.read", "sales.billing.read",
		"procurement.contract.read", "ledger.cost_center.read", "controlling.plan.read", "ledger.period.read", "materials.material.read", "inventory.valuation.read",
		"inventory.stock.read"} {
		for how, c := range map[string]struct {
			as   func(t *testing.T, perm string) pgtest.Actor
			code string
		}{"lacking": {p.lacking, "identity.permission_missing"}, "barred": {p.barred, "identity.sod_conflict"}} {
			t.Run(perm+"/"+how, func(t *testing.T) {
				cl := apitest.Client{T: t, API: api, Tenant: p.Tenant, As: c.as(t, perm)}
				for name, q := range queries {
					storeStatus, fromStore, _ := cl.Do("POST", "/v1/analytics-queries", fmt.Sprintf(q, ""), "")
					dbStatus, fromDB, _ := cl.Do("POST", "/v1/analytics-queries", fmt.Sprintf(q, `, "as_of": "2999-01-01T00:00:00Z"`), "")
					want, code := 200, ""
					if slices.Contains(needs[name], perm) {
						want, code = 403, c.code
					}
					if storeStatus != want || fromStore["code"] != nilIfEmpty(code) {
						t.Errorf("%s from the store: got %d %v, want %d %s", name, storeStatus, fromStore, want, code)
					}
					if storeStatus != dbStatus || fromStore["code"] != fromDB["code"] || fromStore["detail"] != fromDB["detail"] ||
						!reflect.DeepEqual(fromStore["rows"], fromDB["rows"]) {
						t.Errorf("%s: got %d %v from the store and %d %v from the database, want the same", name, storeStatus, fromStore, dbStatus, fromDB)
					}
					if want == 200 && (fromStore["source"] != "store" || len(fromStore["rows"].([]any)) == 0) {
						t.Errorf("%s from the store: got %v rows from %v, want the store's rows", name, fromStore["rows"], fromStore["source"])
					}
				}
			})
		}
	}
}

// permissionsInReadOrder: a caller barred from a permission the database
// path reads first and lacking one it reads later is refused for the first,
// by the store as by the database (each read is authorized before the
// next).
func (p parity) permissionsInReadOrder(t *testing.T) {
	api := apitest.NewWith(t, func(c *app.Config) { c.Analytics = direct{p.r} })
	cl := apitest.Client{T: t, API: api, Tenant: p.Tenant, As: p.barredLacking(t, "tenancy.org.read", "partner.supplier.read")}
	q := `{"measures": ["invoice_count"], "by": ["vendor_name"]%s}`
	storeStatus, fromStore, _ := cl.Do("POST", "/v1/analytics-queries", fmt.Sprintf(q, ""), "")
	dbStatus, fromDB, _ := cl.Do("POST", "/v1/analytics-queries", fmt.Sprintf(q, `, "as_of": "2999-01-01T00:00:00Z"`), "")
	if storeStatus != 403 || fromStore["code"] != "identity.sod_conflict" {
		t.Errorf("from the store: got %d %v, want 403 identity.sod_conflict", storeStatus, fromStore)
	}
	if storeStatus != dbStatus || fromStore["code"] != fromDB["code"] || fromStore["detail"] != fromDB["detail"] {
		t.Errorf("got %d %v from the store and %d %v from the database, want the same", storeStatus, fromStore, dbStatus, fromDB)
	}
}

// nilIfEmpty is code as a decoded body holds it: absent when "".
func nilIfEmpty(code string) any {
	if code == "" {
		return nil
	}
	return code
}

// barred is a person of every company holding the parity permissions and
// audit.chain.verify, which a segregation-of-duties rule in force pairs
// with perm until the test ends. No other person holds audit.chain.verify,
// so the rule bars this person alone.
func (p parity) barred(t *testing.T, perm string) pgtest.Actor {
	t.Helper()
	return p.barredLacking(t, perm, "")
}

// barredLacking is barred, lacking the parity permission lacking too.
func (p parity) barredLacking(t *testing.T, perm, lacking string) pgtest.Actor {
	t.Helper()
	a := p.person(t, lacking, nil)
	pgtest.Exec(t, `INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
		SELECT tenant_id, gen_random_uuid(), role_id, 'audit.chain.verify', current_date - 1, $2 FROM identity.principal_role WHERE tenant_id = $1 AND principal_id = $2`,
		p.Tenant.ID, a.ID)
	rule := uuid.New()
	pgtest.Exec(t, `INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
		VALUES ($1, $2, 'audit.chain.verify', $3, 'Read or verify', current_date, $4)`, p.Tenant.ID, rule, perm, a.ID)
	t.Cleanup(func() {
		pgtest.Exec(t, `DELETE FROM identity.sod_rule WHERE tenant_id = $1 AND id = $2`, p.Tenant.ID, rule)
	})
	return a
}

// lacking is a person of every company holding the parity permissions but
// perm.
func (p parity) lacking(t *testing.T, perm string) pgtest.Actor {
	t.Helper()
	return p.person(t, perm, nil)
}

// person is a person holding the parity permissions but lacking: of every
// company when companies is nil, else of those companies' legal entities.
func (p parity) person(t *testing.T, lacking string, companies []string) pgtest.Actor {
	t.Helper()
	a := pgtest.Actor{ID: uuid.Must(uuid.NewV7()), Kind: "human"}
	a.Subject = "human|" + a.ID.String()
	role := uuid.New()
	pgtest.Exec(t, `INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, all_companies, status, created_by, updated_by)
		VALUES ($1, $2, 'human', $3, $4, 'Person', $5, 'active', $2, $2)`, p.Tenant.ID, a.ID, pgtest.Issuer(t), a.Subject, companies == nil)
	pgtest.Exec(t, `INSERT INTO identity.company_access (tenant_id, id, principal_id, legal_entity_id, valid_from, created_by)
		SELECT $1, gen_random_uuid(), $2, le.id, current_date - 1, $2 FROM tenancy.legal_entity le WHERE le.tenant_id = $1 AND le.code = ANY($3)`, p.Tenant.ID, a.ID, companies)
	pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, $2, $3, 'Person', 'active', $4, $4)`,
		p.Tenant.ID, role, "person_"+a.ID.String()[24:], a.ID)
	pgtest.Exec(t, `INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
		SELECT $1, gen_random_uuid(), $2, code, current_date - 1, $3 FROM unnest($4::text[]) code WHERE code <> $5`,
		p.Tenant.ID, role, a.ID, parityPerms, lacking)
	pgtest.Exec(t, `INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by) VALUES ($1, gen_random_uuid(), $2, $3, current_date - 1, $2)`,
		p.Tenant.ID, a.ID, role)
	return a
}

// isolation: the store answers a tenant's cash actuals, forecast and
// accuracy from its own rows and a principal's from its companies' alone. Tampered with,
// it shows none of the others: the tenant's files of either dataset
// published again under another tenant's manifest give that tenant no
// rows (each row's tenant_id is the view's filter, not the key's), and a
// plan asking for a company the scope does not grant gives none of that
// company's.
func (p parity) isolation(t *testing.T) {
	ctx := context.Background()
	var key string
	pgtest.Scan(t, `SELECT manifest_key FROM analytics.snapshot WHERE tenant_id = $1`, []any{p.Tenant.ID}, &key)
	b, _, err := p.objects.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	var m extract.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for dataset, want := range map[string][]string{
		"cash_actuals":   {"1000 5500 USD", "2000 28500 EUR"},
		"cash_snapshots": {"1000 70 USD", "2000 1345 EUR"},
		// The three figures of every cell at every lag added up.
		"cash_accuracy": {"1000 20790 USD", "2000 117400 EUR"},
		// The confirmed orders' items and the posted billing documents'.
		"sales_lines": {"1000 29700 USD", "2000 507506 EUR"},
		// What is open of the orders delivered in part.
		"open_orders": {"1000 3300 USD", "2000 117500 EUR"},
		// The posted documents' items, the credits' negative.
		"spend_lines": {"1000 10800 USD", "2000 12800 EUR"},
		// Every category's current plan lines, CC100's first replaced.
		analytics.PlanLines: {"1000 -44000 USD", "2000 8000 EUR"},
		// The valuations' values, and their quantities in each unit.
		"stock_values":     {"1000 300 USD", "2000 1012 EUR"},
		"stock_quantities": {"1000 3000000 EA", "2000 4000000 EA", "2000 1234567 KG"},
		// What the documents' lines moved: the valuations' values and
		// quantities (V549), each issue netted by its reversal (V552).
		"stock_movement_values":     {"1000 300 USD", "2000 1012 EUR"},
		"stock_movement_quantities": {"1000 3000000 EA", "2000 4000000 EA", "2000 1234567 KG"},
	} {
		t.Run(dataset, func(t *testing.T) { p.isolated(t, key, m, dataset, want) })
	}
}

// isolated is isolation of one dataset, whose sums by company are want.
func (p parity) isolated(t *testing.T, key string, m extract.Manifest, dataset string, want []string) {
	t.Helper()
	ctx := context.Background()
	plan := wire.Plan{Dataset: dataset, Aggregate: "sum", By: []string{"company"}, FiscalYearStartMonth: 1}
	all := wire.Scope{AllCompanies: true, Datasets: []string{dataset}}
	query := func(t *testing.T, tenant uuid.UUID, key string, scope wire.Scope, plan wire.Plan) []string {
		t.Helper()
		res, err := p.r.Query(ctx, wire.Request{TenantID: tenant, ManifestKey: key, Scope: scope, Plan: plan})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range res.Rows {
			out = append(out, fmt.Sprintf("%s %d %s", strings.Join(r.By, "/"), r.Amount, r.Currency+r.Unit))
		}
		return out
	}
	if got := query(t, p.Tenant.ID, key, all, plan); !slices.Equal(got, want) {
		t.Fatalf("the tenant's %s by company: got %q, want %q", dataset, got, want)
	}
	t.Run("another tenant's manifest", func(t *testing.T) {
		other := uuid.New()
		if other == p.Tenant.ID {
			t.Fatal("the other tenant: got the tenant's id, want another")
		}
		ds := m.Datasets[dataset]
		ds.Files = nil
		for _, f := range m.Datasets[dataset].Files {
			content, _, err := p.objects.Get(ctx, f.Key)
			if err != nil {
				t.Fatal(err)
			}
			f.Key = strings.Replace(f.Key, "tenant="+p.Tenant.ID.String(), "tenant="+other.String(), 1)
			if err := p.objects.Put(ctx, f.Key, content, blobstore.PutOptions{}); err != nil {
				t.Fatal(err)
			}
			ds.Files = append(ds.Files, f)
		}
		if len(ds.Files) == 0 {
			t.Fatalf("%s: got no files, want the tenant's", dataset)
		}
		forged, _ := json.Marshal(extract.Manifest{TenantID: other, Datasets: map[string]extract.Dataset{dataset: ds}}) // a Manifest always marshals
		forgedKey := extract.ManifestKey(other, 1, "0123456789abcdef")
		if err := p.objects.Put(ctx, forgedKey, forged, blobstore.PutOptions{}); err != nil {
			t.Fatal(err)
		}
		if got := query(t, other, forgedKey, all, plan); len(got) != 0 {
			t.Errorf("the other tenant's %s: got %q, want none of tenant %s's", dataset, got, p.Tenant.ID)
		}
	})
	t.Run("a company not granted", func(t *testing.T) {
		only := wire.Scope{Companies: []string{"2000"}, Datasets: []string{dataset}}
		if got := query(t, p.Tenant.ID, key, only, plan); !slices.Equal(got, want[1:]) {
			t.Errorf("by company within 2000: got %q, want %q", got, want[1:])
		}
		tampered := plan
		tampered.Where = []wire.Filter{{Column: "company", Op: "in", Values: []string{"1000"}}}
		if got := query(t, p.Tenant.ID, key, only, tampered); len(got) != 0 {
			t.Errorf("company 1000 asked for within 2000: got %q, want none", got)
		}
	})
}
