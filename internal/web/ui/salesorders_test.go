package ui

import (
	"testing"

	"github.com/a-h/templ"
)

// salesOrderComponents are the lane salesorders's screens and their parts,
// with the variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path. None yet.
func salesOrderComponents() map[string]templ.Component {
	return map[string]templ.Component{}
}

// TestSalesPaths: the addresses the Sales lanes link to each other by (a
// customer and its credit limit, a quotation, an order and its form, the
// billing of an order, a billing document, a customer invoice, an incoming
// payment, a customer's statement, a dunning run, a dispute) are the ones
// their routes are registered at.
func TestSalesPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"customer":         {CustomerPath("c1"), "/customers/c1"},
		"new customer":     {NewCustomerPath, "/customers/new"},
		"credit limit":     {CustomerCreditLimitPath("c1"), "/customers/c1/credit-limit"},
		"quotation":        {QuotationPath("q1"), "/quotations/q1"},
		"new quotation":    {NewQuotationPath, "/quotations/new"},
		"order":            {SalesOrderPath("o1"), "/sales-orders/o1"},
		"new order":        {NewSalesOrderPath, "/sales-orders/new"},
		"order's form":     {SalesOrderEditPath("o1"), "/sales-orders/o1/edit"},
		"credit blocks":    {CreditBlocksPath, "/credit-blocks"},
		"prices":           {SalesPricesPath, "/sales-prices"},
		"new price":        {NewSalesPricePath, "/sales-prices/new"},
		"billing document": {BillingDocumentPath("b1"), "/billing/b1"},
		"bill an order":    {NewBillingFor("o 1"), "/billing/new?order=o+1"},
		"invoice":          {ArInvoicePath("i1"), "/customer-invoices/i1"},
		"new invoice":      {NewArInvoicePath, "/customer-invoices/new"},
		"payment":          {ArReceiptPath("p1"), "/receipts/p1"},
		"new payment":      {NewArReceiptPath, "/receipts/new"},
		"unapplied":        {UnappliedArReceiptsPath, "/receipts/unapplied"},
		"aging":            {ReceivablesAgingPath, "/receivables/aging"},
		"statement":        {ReceivablesStatementFor("c 1"), "/receivables/statement?customer=c+1"},
		"collections":      {CollectionsPath, "/collections"},
		"dunning run":      {DunningRunPath("d1"), "/dunning/d1"},
		"dispute":          {DisputePath("x1"), "/disputes/x1"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
