package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// orderEntryCustomer is the number of the customer orderEntryStack sets
// up in company 2000.
const orderEntryCustomerNumber = "BP70000001"

// orderEntryReceivables gives company 2000 the customer reconciliation
// account 120000 a customer's data in the company needs.
func orderEntryReceivables(doc *config.Config) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
		CustomerReconciliation: true})
}

// orderEntryStack is the workspace in front of a configured tenant whose
// sales clerk sells for company 2000 (EUR) to customer BP70000001
// ("Northwind Traders"), set up in the company on account 120000 with
// the payment term NT30, as an approved partner change would.
func orderEntryStack(t *testing.T) (*stack, fixture.Env) {
	t.Helper()
	var env fixture.Env
	permissions := []string{permReadSalesOrders, permWriteSalesOrders, permOrderEntryPrices, permOrderEntryRecord, permReadMaterials, permReadAccounts}
	s := newStack(t, stackOptions{permissions: permissions, extend: orderEntryReceivables, seed: func(f fixture.Env) {
		env = f
		customer := f.Customer(t, orderEntryCustomerNumber, "Northwind Traders")
		pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
				created_by, updated_by)
			VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	}})
	return s, env
}

// orderEntryFormOf is the form at path as a browser holds it, with the
// header's fields set and the lines typed in place of its own.
func orderEntryFormOf(t *testing.T, b *browser, path string, header url.Values, lines ...map[string]string) url.Values {
	t.Helper()
	action, _, _ := strings.Cut(path, "?")
	v := formValues(b.get(path).page(t).form(action))
	out := url.Values{}
	for k, vs := range v {
		if _, line := orderEntryLineNames[k]; !line {
			out[k] = vs
		}
	}
	for k, vs := range header {
		out[k] = vs
	}
	for _, l := range lines {
		for _, fd := range ui.OrderEntryLineFields {
			out.Add(fd.Name, l[fd.Name])
		}
		out.Add(ui.FieldOrderEntryItemNo, l[ui.FieldOrderEntryItemNo])
	}
	return out
}

// orderEntryLineNames are the names of a line's fields.
var orderEntryLineNames = func() map[string]bool {
	out := map[string]bool{ui.FieldOrderEntryItemNo: true, ui.FieldLineRemove: true}
	for _, fd := range ui.OrderEntryLineFields {
		out[fd.Name] = true
	}
	return out
}()

// TestOrderEntryAgainstTheAPI: the clerk records a price for the service
// SERVICE and finds it in the list; then enters an order of two hours of
// it by the customer's number and the revenue account's, leaving the
// price empty, and saves it to see its prices: the change's form shows
// the API's price from the records and its net value; the quantity
// changed there, the order is saved with it. Each route calls only the
// operations its inventory lists.
func TestOrderEntryAgainstTheAPI(t *testing.T) {
	t.Parallel()
	s, f := orderEntryStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	company := url.Values{ui.FieldCompany: {f.DE.String()}}
	price := orderEntryFormOf(t, b, ui.NewSalesPricePath+"?"+company.Encode(), url.Values{ui.FieldOrderEntryKey: {"SERVICE"}, ui.FieldOrderEntryUnit: {"EA"},
		ui.FieldOrderEntryPrice: {"90.00"}, ui.FieldCurrency: {"EUR"}, ui.FieldOrderEntryFrom: {"2026-01-01"}})
	inventoried(t, "GET "+ui.NewSalesPricePath, rec.take())
	r := b.do(http.MethodPost, ui.NewSalesPricePath, price)
	if r.status != http.StatusSeeOther {
		t.Fatalf("the price: got %d, want 303: %s", r.status, r.body)
	}
	inventoried(t, "POST "+ui.NewSalesPricePath, rec.take())
	holds(t, "the prices", b.get(r.location()).page(t).mainText(), "The price was recorded.", "SERVICE", "90.00", "Every customer")
	inventoried(t, "GET "+ui.SalesPricesPath, rec.take())
	form := orderEntryFormOf(t, b, ui.NewSalesOrderPath+"?"+company.Encode(), url.Values{ui.FieldOrderEntryCustomer: {orderEntryCustomerNumber},
		ui.FieldOrderEntryDefault + ui.FieldOrderEntryAccount: {"400000"}, ui.FieldOp: {ui.OpStay}},
		map[string]string{ui.FieldOrderEntryKey: "SERVICE", ui.FieldOrderEntryDescription: "Consulting", ui.FieldOrderEntryQuantity: "2",
			ui.FieldOrderEntryUnit: "EA"})
	inventoried(t, "GET "+ui.NewSalesOrderPath, rec.take())
	r = b.do(http.MethodPost, ui.NewSalesOrderPath, form)
	id := wentTo(t, r, ui.SalesOrdersPath+"/", "/"+ui.SalesOrderEdit+"?done=saved")
	inventoried(t, "POST "+ui.NewSalesOrderPath, rec.take())
	edit := ui.SalesOrderEditPath(id.String())
	holds(t, "the order's prices", b.get(edit+"?done=saved").page(t).mainText(), "The order was saved.", "Northwind Traders", "180.00",
		"price from the price records")
	inventoried(t, "GET "+orderEntryEdit, rec.take())
	change := orderEntryFormOf(t, b, edit, url.Values{ui.FieldOrderEntryReason: {"Two more hours"}},
		map[string]string{ui.FieldOrderEntryItemNo: "1", ui.FieldOrderEntryKey: "SERVICE", ui.FieldOrderEntryDescription: "Consulting",
			ui.FieldOrderEntryQuantity: "3", ui.FieldOrderEntryUnit: "EA", ui.FieldOrderEntryPrice: "90.00", ui.FieldOrderEntryPriceUnit: "1"})
	rec.take()
	r = b.do(http.MethodPost, edit, change)
	if r.status != http.StatusSeeOther || r.location() != ui.SalesOrderPath(id.String()) {
		t.Fatalf("the change: got %d to %q, want the order: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST "+orderEntryEdit, rec.take())
	var three bool
	var source string
	pgtest.Scan(t, `SELECT quantity = 3, price_source FROM sales.sales_order_item WHERE sales_order_id = $1 AND item_no = 1`, []any{id}, &three, &source)
	if !three {
		t.Error("the order changed: got its quantity unchanged, want 3")
	}
	if source != "price_list" {
		t.Errorf("the order changed: got its price %s, want from the records", source)
	}
	if got := b.get(ui.OrderEntrySuggestionsFor(f.DE.String())); got.status != http.StatusOK {
		t.Errorf("the suggestions: got %d, want 200", got.status)
	}
	inventoried(t, "GET "+ui.OrderEntrySuggestionsPath, rec.take())
}
