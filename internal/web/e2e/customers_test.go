package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// customers is the stack of a configured tenant whose approver reads and
// requests partners and reads and sets credit limits: the customers
// Northwind, whose first credit limit in company 2000 waits for
// approval, and Contoso, with none, both set up in company 2000 on its
// receivables account 120000 (which the fixture's chart has not).
type customers struct {
	stack
	f                  fixture.Env
	northwind, contoso uuid.UUID
}

func newCustomers(t *testing.T) customers {
	t.Helper()
	f := fixture.NewWith(t, nil, func(*config.Config) {}, "tenancy.org.read", "partner.supplier.read", "partner.supplier.create", "ledger.account.read",
		"credit.limit.read", "credit.limit.write", "sales.customer_sales_data.read", "sales.order.read", "receivables.invoice.read")
	account := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO ledger.gl_account (tenant_id, id, chart_id, number, name, account_type, reconciliation_kind, status, created_by, updated_by)
		SELECT $1, $2, chart_id, '120000', 'Trade receivables', 'asset', 'customer', 'active', $4, $4 FROM ledger.gl_account WHERE id = $3`,
		f.Tenant.ID, account, f.Account(t, "2000", "211000"), f.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO ledger.company_account (tenant_id, legal_entity_id, account_id, created_by, updated_by) VALUES ($1, $2, $3, $4, $4)`,
		f.Tenant.ID, f.DE, account, f.Tenant.Human.ID)
	c := customers{f: f, northwind: f.Customer(t, "C0001", "Northwind"), contoso: f.Customer(t, "C0002", "Contoso")}
	for _, customer := range []uuid.UUID{c.northwind, c.contoso} {
		pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
			VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, account, f.Tenant.Human.ID)
	}
	f.As(f.Approver).Must(201, "POST", "/v1/credit-limits", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "limit": {"amount": "5000.00",
		"currency": "EUR"}, "next_review_on": "2027-06-30"}`, f.DE, c.northwind), "")
	c.stack = stackFor(t, f.Tenant, f.Approver)
	return c
}

// checkCustomerPages checks the customers' list, a search finding none,
// the new customer's form, a customer with its exposure and its limit,
// the limit's page with its change waiting and the choice of a company,
// in the languages at a desktop's and a phone's width, with every check
// of TestPagesInTheBrowser and axe at zero.
func checkCustomerPages(t *testing.T, c customers, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	limit := "/customers/" + c.northwind.String() + "/credit-limit"
	paths := []string{"/customers", "/customers?name_prefix=Nobody", "/customers/new", "/customers/" + c.northwind.String(),
		limit + "?legal_entity_id=" + c.f.DE.String(), limit}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, c.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestCustomersInTheBrowser: the customer pages in English and French.
func TestCustomersInTheBrowser(t *testing.T) {
	checkCustomerPages(t, newCustomers(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestCustomersInPseudoLocalesInTheBrowser: the customer pages in both
// pseudo-locales.
func TestCustomersInPseudoLocalesInTheBrowser(t *testing.T) {
	checkCustomerPages(t, newCustomers(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestCustomerJobsInTheBrowser: the jobs as a person does them, each
// state checked by axe. At a phone's width they send the new customer's
// form with a reconciliation account the chart does not hold, which
// comes back with its error, then with the receivables account, and
// reach the customer waiting for approval. At a desktop's they ask for
// Contoso's first credit limit, typed in their locale, which waits for
// approval with its request linked.
func TestCustomerJobsInTheBrowser(t *testing.T) {
	c := newCustomers(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, c.stack)
	set := func(name, value string) chromedp.Action[chromedp.Void] {
		return chromedp.SetValue(chromedp.CSS(fmt.Sprintf(`#customer-form [name=%q]`, name)), value)
	}
	phone, pc := tab(t, browserCtx, "", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(c.url+"/customers/new"),
		chromedp.WaitVisible(chromedp.CSS("#customer-form")),
		set("name", "Fabrikam"),
		set("legal_entity_id", c.f.DE.String()),
		set("reconciliation_account", "999999"),
		set("payment_term_code", "NT30"),
		set("country_code", "DE"),
		set("reason", "Buys spare parts"),
		chromedp.Click(chromedp.CSS(`#customer-form button[type="submit"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/customers/new", "Check these fields")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone,
		set("reconciliation_account", "120000"),
		chromedp.Click(chromedp.CSS(`#customer-form button[type="submit"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "The customer was requested.")
	audit(t, phone, src, "en", "ltr", 390)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(c.url+"/customers/"+c.contoso.String()+"/credit-limit?legal_entity_id="+c.f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS("#limit-form")),
		chromedp.SetValue(chromedp.CSS("#limit-limit_amount"), "2500"),
		chromedp.Click(chromedp.CSS(`#limit-form button[type="submit"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "done=requested", "The limit was asked for.")
	audit(t, desk, src, "en", "ltr", 1280)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The form refused on its field is answered 422, the browser's to log.
		if strings.Contains(e, "status of 422") && strings.HasSuffix(e, c.url+"/customers/new") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}
