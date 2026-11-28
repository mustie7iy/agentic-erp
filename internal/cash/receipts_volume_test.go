package cash_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The receipts at the budgets' volume (ADR-0051 As built cashperf): the
// forecast budgets' data with T53l1's receipts beside it, read once and
// checked for its answers, not timed. The budget tests themselves measure
// the data they measured before the receipts (budget_test.go): at this
// volume the 3 s is not held, which waits for the product owner (tracker,
// review:batch98). Skipped with -short, as the budgets are.

// TestLiquidityForecastReceiptsAtVolume reads Maple Inc's forecast over
// TestLiquidityForecastBudget's 100,000 supplier items and 10,000 purchase
// orders with 25,000 open customer items, their holds and 10,000 sales
// orders beside them (budgetReceipts), and checks that every customer item
// and open order is counted: the receivable flows add up to the items
// collections does not hold back, the receivable_blocked flows and
// blocked_receipts to those it does, and the sales_order flows to the
// orders' open values with their tax, one flow an order.
func TestLiquidityForecastReceiptsAtVolume(t *testing.T) {
	if testing.Short() {
		t.Skip("the receipts at the budgets' volume: runs without -short")
	}
	e := setupForecast(t, withReceipts)
	e.forecastBudgetData(t)
	e.forecastOrderData(t)
	e.budgetReceipts(t, []receiptCompany{e.receiptCompany(t, "3000")}, 25000, 10000, false)
	wantReceipts(t, e.forecastOf(t, "")["currencies"].([]any), budgetReceiptsWant(25000, 10000, 1, false))
}

// TestGroupLiquidityForecastReceiptsAtVolume reads the group forecast over
// TestGroupLiquidityForecastBudget's data (20,000 supplier items in each
// of five companies, every third in USD) with 5,000 open customer items,
// every third in USD, their holds and 2,000 sales orders in each, and
// checks per currency that the five companies' receipts are all counted,
// as TestLiquidityForecastReceiptsAtVolume checks one company's.
func TestGroupLiquidityForecastReceiptsAtVolume(t *testing.T) {
	if testing.Short() {
		t.Skip("the receipts at the budgets' volume: runs without -short")
	}
	e := setupForecastOf(t, groupBudgetCompanies, func(doc *config.Config) {
		withReceipts(doc)
		groupCompanies(doc)
	})
	companies := []receiptCompany{e.receiptCompany(t, "3000")}
	for _, c := range groupBudgetCompanies {
		companies = append(companies, e.receiptCompany(t, c.Code))
	}
	items := make([]budgetCompany, len(companies))
	for i, c := range companies {
		items[i] = c.budgetCompany
	}
	e.budgetItems(t, items, 20000, true)
	e.budgetReceipts(t, companies, 5000, 2000, true)
	g, _ := e.Must(200, "GET", "/v1/group-liquidity-forecast", "", "")
	wantReceipts(t, g["currencies"].([]any), budgetReceiptsWant(5000, 2000, len(companies), true))
}

// groupCompanies adds groupBudgetCompanies to the configuration, each a
// copy of Maple Inc as the configuration has it so far.
func groupCompanies(doc *config.Config) {
	for _, c := range groupBudgetCompanies {
		co := *doc.Company("3000")
		co.Code, co.Name = c.Code, c.Name
		doc.Companies = append(doc.Companies, co)
	}
}

// receiptCompany is a company budgetReceipts writes for: the budget's
// company and its customer reconciliation and revenue accounts.
type receiptCompany struct {
	budgetCompany
	receivables, revenue uuid.UUID
}

// receiptCompany is the company of the code as the budgets and
// budgetReceipts write for it.
func (e forecastEnv) receiptCompany(t *testing.T, code string) receiptCompany {
	t.Helper()
	var le uuid.UUID
	pgtest.Scan(t, `SELECT id FROM tenancy.legal_entity WHERE tenant_id = $1 AND code = $2`, []any{e.Tenant.ID, code}, &le)
	return receiptCompany{budgetCompany: budgetCompany{le: le, payables: e.Account(t, code, "211000"), expense: e.Account(t, code, "520000")},
		receivables: e.Account(t, code, "121000"), revenue: e.Account(t, code, "400000")}
}

// receiptTotals are a currency's receipts in the forecast: what the
// receivable, receivable_blocked and sales_order flows add up to, and how
// many sales_order flows there are.
type receiptTotals struct {
	received, held, ordered money.Minor
	orders                  int
}

// budgetReceiptsWant is what budgetReceipts' data of that many companies
// owes per currency, computed from how it is written: each company's
// item n is customer 1 + n % 200's, of 1000 + n % 997 minor units (every
// ninth a credit), in USD every third with usd; held back when the
// customer is every twentieth (its dunning block) or an invoice is every
// hundredth (its own block) or the fiftieth of every two hundred (its
// dispute case). A credit has no terms, so it is due on its document
// date, before the read date: on the read date, the first day of every
// customer's receipts, carried to its later invoices. A customer's held
// and other items are netted apart, so what each adds up to is received
// when it is a debit, and nothing when it is a credit (no later day takes
// it): customers 1 and 101, whose every invoice has a block of its own (n
// a multiple of 100), and 51, whose every invoice is disputed, have only
// their credits left unheld, which the forecast leaves out.
func budgetReceiptsWant(perCompany, orders, companies int, usd bool) map[string]receiptTotals {
	type receiving struct {
		customer int
		currency string
		held     bool
	}
	// Bound: at most 25,000 items of under 20.00 a company and five
	// companies, far inside int64, so plain sums are exact.
	owed := map[receiving]money.Minor{}
	for n := 1; n <= perCompany; n++ {
		amount := money.Minor(1000 + n%997)
		if n%9 == 0 {
			amount = -amount
		}
		k := receiving{customer: 1 + n%200, currency: "CAD"}
		if usd && n%3 == 1 {
			k.currency = "USD"
		}
		k.held = (1+n%200)%20 == 0 || amount > 0 && (n%100 == 0 || n%200 == 50)
		owed[k] += amount
	}
	want := map[string]receiptTotals{}
	for k, amount := range owed {
		w := want[k.currency]
		switch {
		case amount <= 0:
		case k.held:
			w.held += amount * money.Minor(companies)
		default:
			w.received += amount * money.Minor(companies)
		}
		want[k.currency] = w
	}
	// Bound: at most 2,000 open orders of four items under 112.00 a company
	// and five companies, far inside int64.
	w := want["CAD"]
	for n := 5; n <= orders; n += 5 {
		for i := 2; i <= 5; i++ {
			net := money.Minor(100 * (1 + (n+i)%99))
			if i == 2 {
				net += net * 13 / 100
			}
			w.ordered += net * money.Minor(companies)
		}
		w.orders += companies
	}
	want["CAD"] = w
	return want
}

// wantReceipts checks a forecast's currencies against budgetReceiptsWant:
// per currency the receipts' flows add up as the data owes, and what
// collections holds back is summed in blocked_receipts as its flows are.
func wantReceipts(t *testing.T, currencies []any, want map[string]receiptTotals) {
	t.Helper()
	got := map[string]receiptTotals{}
	for _, c := range currencies {
		cm := c.(map[string]any)
		r := receiptsIn(t, cm)
		if blocked := minorOf(t, cm["blocked_receipts"].(map[string]any)["amount"]); blocked != r.held {
			t.Errorf("held receipts in %s: blocked_receipts %s, its receivable_blocked flows %s", cm["currency"], blocked.Plain(2), r.held.Plain(2))
		}
		if r != (receiptTotals{}) {
			got[cm["currency"].(string)] = r
		}
	}
	codes := make([]string, 0, len(got)+len(want))
	for code := range got {
		codes = append(codes, code)
	}
	for code := range want {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	for _, code := range slices.Compact(codes) {
		g, w := got[code], want[code]
		if g.received != w.received {
			t.Errorf("customer items in %s: got %s, want %s", code, g.received.Plain(2), w.received.Plain(2))
		}
		if g.held != w.held {
			t.Errorf("held customer items in %s: got %s, want %s", code, g.held.Plain(2), w.held.Plain(2))
		}
		if g.ordered != w.ordered {
			t.Errorf("open sales orders in %s: got %s, want %s", code, g.ordered.Plain(2), w.ordered.Plain(2))
		}
		if g.orders != w.orders {
			t.Errorf("sales_order flows in %s: got %d, want %d, one an open order", code, g.orders, w.orders)
		}
	}
}

// receiptsIn adds up a currency's receipts' flows over its buckets. Every
// receipt of budgetReceipts' data falls inside them: the default buckets
// end on 2027-04-16, the last open order is due about 2027-03-12 (its
// delivery 2027-02-10 plus net 30) and the last customer item about
// 2026-06-30, so beyond holds none (it holds supplier items, so it is not
// checked here); a later horizon change fails the sums, not passes them.
func receiptsIn(t *testing.T, currency map[string]any) receiptTotals {
	t.Helper()
	// Bound: the flows of budgetReceipts' data, as budgetReceiptsWant's.
	var r receiptTotals
	for _, b := range currency["buckets"].([]any) {
		for _, fl := range b.(map[string]any)["flows"].([]any) {
			fm := fl.(map[string]any)
			switch fm["source"] {
			case "receivable":
				r.received += minorOf(t, fm["amount"])
			case "receivable_blocked":
				r.held += minorOf(t, fm["amount"])
			case "sales_order":
				r.ordered += minorOf(t, fm["amount"])
				r.orders += int(fm["count"].(float64))
			}
		}
	}
	return r
}

// minorOf is an API amount of a currency of two decimals in minor units.
func minorOf(t *testing.T, v any) money.Minor {
	t.Helper()
	m, err := money.ParseAmount(v.(map[string]any)["amount"].(string), 2)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// budgetReceipts writes the receipts straight into the tables, without
// the checks a posting, a block, a case or a billing runs: 200 customers;
// in each company perCompany open customer items, spread over the
// customers and the first 107 days of the year, every ninth a credit
// without terms (a credit memo), the others invoices of net 15-74 days
// from their document date, each with its revenue line, in CAD or with usd
// every third in USD; collections holding back every twentieth customer by
// a dunning block, an invoice of every hundred items by a block of its own
// and one of every two hundred by an open dispute case; and orders
// confirmed sales orders of five items of 1.00 to 99.00, the first two
// with output tax O13, every fifth not yet billed but for its first item
// (billed by a posted document), the others billed in full by one.
func (e forecastEnv) budgetReceipts(t *testing.T, companies []receiptCompany, perCompany, orders int, usd bool) {
	t.Helper()
	les, receivables, revenues := make([]uuid.UUID, len(companies)), make([]uuid.UUID, len(companies)), make([]uuid.UUID, len(companies))
	for i, c := range companies {
		les[i], receivables[i], revenues[i] = c.le, c.receivables, c.revenue
	}
	e.exec(t, `SET session_replication_role = replica`)
	e.exec(t, `INSERT INTO partner.business_partner (tenant_id, id, number, kind, name, country_code, status, created_by, updated_by)
		SELECT $1, md5('budget customer ' || n)::uuid, 'BP7' || lpad(n::text, 7, '0'), 'organization', 'Customer ' || n, 'CA', 'active', $2, $2
		FROM generate_series(1, 200) n`, e.Tenant.ID, e.Tenant.Human.ID)
	e.exec(t, `INSERT INTO partner.partner_role (tenant_id, partner_id, role, created_by)
		SELECT $1, md5('budget customer ' || n)::uuid, 'customer', $2 FROM generate_series(1, 200) n`, e.Tenant.ID, e.Tenant.Human.ID)
	e.exec(t, `CREATE TEMP TABLE budget_receivable AS
		SELECT n, gen_random_uuid() AS id, date '2026-01-01' + (n % 107) AS day, c.k, c.le, c.receivables, c.revenue, 1 + n % 200 AS customer,
			CASE WHEN n % 9 = 0 THEN -1 ELSE 1 END * (1000 + n % 997) AS amount, CASE WHEN $5 AND n % 3 = 1 THEN 'USD' ELSE 'CAD' END AS currency
		FROM unnest($1::uuid[], $2::uuid[], $3::uuid[]) WITH ORDINALITY AS c(le, receivables, revenue, k), generate_series(1, $4) n`,
		les, receivables, revenues, perCompany, usd)
	e.exec(t, `INSERT INTO ledger.journal_entry (tenant_id, fiscal_year, id, legal_entity_id, ledger_id, fiscal_period, document_type, document_number,
			document_date, posting_date, currency_tc, currency_lc, currency_gc, rate_tc_lc, rate_lc_gc, source_context, source_document_id, posted_by)
		SELECT $1, 2026, id, le, $2, extract(month FROM day), 'DR', 'R' || k || '-' || n, day, day, currency, 'CAD', 'EUR', 1, 1, 'receivables',
			gen_random_uuid(), $3
		FROM budget_receivable`, e.Tenant.ID, e.leading, e.Tenant.Human.ID)
	e.exec(t, `INSERT INTO ledger.journal_line (tenant_id, fiscal_year, journal_entry_id, line_no, legal_entity_id, ledger_id, fiscal_period, posting_date,
			account_id, partner_id, amount_tc, amount_lc, amount_gc)
		SELECT $1, 2026, id, j, le, $2, extract(month FROM day), day, CASE WHEN j = 1 THEN receivables ELSE revenue END,
			CASE WHEN j = 1 THEN md5('budget customer ' || customer)::uuid END, CASE WHEN j = 1 THEN amount ELSE -amount END,
			CASE WHEN j = 1 THEN amount ELSE -amount END, CASE WHEN j = 1 THEN amount ELSE -amount END
		FROM budget_receivable, generate_series(1, 2) j`, e.Tenant.ID, e.leading)
	e.exec(t, `INSERT INTO ledger.open_item_terms (tenant_id, fiscal_year, journal_entry_id, line_no, payment_term_code, baseline_date, net_days)
		SELECT $1, 2026, id, 1, 'NT30', day, 15 + n % 60 FROM budget_receivable WHERE amount > 0`, e.Tenant.ID)
	e.exec(t, `INSERT INTO collections.dunning_block (tenant_id, id, legal_entity_id, customer_id, customer_number, reason, valid_to, created_by, updated_by)
		SELECT $1, gen_random_uuid(), le, md5('budget customer ' || n)::uuid, 'BP7' || lpad(n::text, 7, '0'), 'Disputed by phone', '2026-12-31', $3, $3
		FROM unnest($2::uuid[]) le, generate_series(20, 200, 20) n`, e.Tenant.ID, les, e.Tenant.Human.ID)
	e.exec(t, `INSERT INTO collections.dunning_block (tenant_id, id, legal_entity_id, customer_id, customer_number, fiscal_year, journal_entry_id, line_no,
			document_number, reason, valid_to, created_by, updated_by)
		SELECT $1, gen_random_uuid(), le, md5('budget customer ' || customer)::uuid, 'BP7' || lpad(customer::text, 7, '0'), 2026, id, 1, 'R' || k || '-' || n,
			'Promised to pay', '2026-12-31', $2, $2
		FROM budget_receivable WHERE n % 100 = 0 AND amount > 0`, e.Tenant.ID, e.Tenant.Human.ID)
	e.exec(t, `CREATE TEMP TABLE budget_dispute AS SELECT gen_random_uuid() AS case_id, * FROM budget_receivable WHERE n % 200 = 50 AND amount > 0`)
	e.exec(t, `INSERT INTO collections.dispute_case (tenant_id, id, legal_entity_id, customer_id, customer_number, fiscal_year, journal_entry_id, line_no,
			document_number, currency, disputed_amount, currency_lc, disputed_amount_lc, reason, status, created_by, updated_by)
		SELECT $1, case_id, le, md5('budget customer ' || customer)::uuid, 'BP7' || lpad(customer::text, 7, '0'), 2026, id, 1, 'R' || k || '-' || n,
			currency, amount, 'CAD', amount, 'Short delivery', 'open', $2, $2 FROM budget_dispute`, e.Tenant.ID, e.Tenant.Human.ID)
	e.exec(t, `INSERT INTO collections.dispute_case_item (tenant_id, dispute_case_id, item_no, id, fiscal_year, journal_entry_id, line_no, account_id,
			document_number, disputed_amount, disputed_amount_lc)
		SELECT $1, case_id, 1, gen_random_uuid(), 2026, id, 1, receivables, 'R' || k || '-' || n, amount, amount FROM budget_dispute`, e.Tenant.ID)
	e.exec(t, `DROP TABLE budget_receivable, budget_dispute`)
	e.budgetSalesOrders(t, les, orders)
	e.exec(t, `RESET session_replication_role`)
	e.exec(t, `ANALYZE ledger.journal_entry, ledger.journal_line, ledger.open_item_terms, collections.dunning_block, collections.dispute_case,
		collections.dispute_case_item, sales.sales_order, sales.sales_order_item, sales.billing_document, sales.billing_document_item`)
}

// budgetSalesOrders writes budgetReceipts' sales orders of each legal
// entity, in replica mode: orders of five items of the budget's customers,
// each item one unit, every order confirmed, every fifth open but for its
// first item, the others billed in full; each billed part by a posted
// billing document.
func (e forecastEnv) budgetSalesOrders(t *testing.T, les []uuid.UUID, orders int) {
	t.Helper()
	e.exec(t, `CREATE TEMP TABLE budget_order AS
		SELECT n, gen_random_uuid() AS id, gen_random_uuid() AS billing, c.le, c.k, md5('budget customer ' || (1 + n % 200))::uuid AS customer,
			date '2026-01-01' + (n % 100) AS day, n % 5 = 0 AS open, (SELECT sum(100 * (1 + (n + i) % 99)) FROM generate_series(1, 5) i) AS net
		FROM unnest($1::uuid[]) WITH ORDINALITY AS c(le, k), generate_series(1, $2) n`, les, orders)
	e.exec(t, `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, requested_delivery_date, currency,
			payment_term_code, net_amount, status, created_by, updated_by)
		SELECT $1, id, 'SB' || k || '-' || n, le, customer, day, CASE WHEN n % 2 = 0 THEN date '2026-04-17' + (n % 300) END, 'CAD', 'NT30', net, 'confirmed',
			$2, $2
		FROM budget_order`, e.Tenant.ID, e.Tenant.Human.ID)
	e.exec(t, `INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, net_amount, tax_code,
			account_id, delivered_quantity)
		SELECT $1, o.id, i, 'Goods', 1, 'EA', 100 * (1 + (n + i) % 99), 100 * (1 + (n + i) % 99), CASE WHEN i <= 2 THEN 'O13' END, a.id, 1
		FROM budget_order o CROSS JOIN generate_series(1, 5) i JOIN tenancy.legal_entity le ON le.tenant_id = $1 AND le.id = o.le
		JOIN ledger.chart_of_accounts c ON c.tenant_id = le.tenant_id AND c.code = le.code
		JOIN ledger.gl_account a ON a.chart_id = c.id AND a.number = '400000'`, e.Tenant.ID)
	e.exec(t, `INSERT INTO sales.billing_document (tenant_id, id, document_number, legal_entity_id, customer_id, sales_order_id, billing_date, currency,
			net_amount, status, posting_date, customer_invoice_id, customer_invoice_number, journal_entry_year, journal_entry_id, created_by, updated_by)
		SELECT $1, billing, 'BB' || k || '-' || n, le, customer, id, day + 5, 'CAD', CASE WHEN open THEN 100 * (1 + (n + 1) % 99) ELSE net END, 'posted', day + 5, gen_random_uuid(), 'BB' || k || '-' || n, 2026,
			gen_random_uuid(), $2, $2
		FROM budget_order`, e.Tenant.ID, e.Tenant.Human.ID)
	e.exec(t, `INSERT INTO sales.billing_document_item (tenant_id, billing_document_id, item_no, sales_order_id, order_item_no, quantity, net_amount,
			unit_price, price_unit, price_source, conditions, order_net_amount)
		SELECT $1, o.billing, i.item_no, o.id, i.item_no, i.quantity, i.net_amount, i.unit_price, i.price_unit, i.price_source, i.conditions, i.net_amount
		FROM budget_order o JOIN sales.sales_order_item i ON i.tenant_id = $1 AND i.sales_order_id = o.id WHERE NOT o.open OR i.item_no = 1`, e.Tenant.ID)
	e.exec(t, `DROP TABLE budget_order`)
}
