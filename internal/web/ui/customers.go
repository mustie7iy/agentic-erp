package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Customers: the list, a customer with its company data, credit exposure,
// credit limits and sales data, the form of a new one, and the form that
// sets its credit limit (batch 119, lane customers; ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with Customer. A
// customer is a business partner with the customer role: its list, its
// master data and its form are drawn by the suppliers' views with the
// role's texts (suppliers.go, suppliers_document.go, suppliers_form.go).

// CustomersPath is the customers' list, NewCustomerPath the form of a new
// one.
const (
	CustomersPath   = "/customers"
	NewCustomerPath = CustomersPath + "/new"
)

// CustomerCreditLimit is the segment after a customer's id of the form
// that sets its credit limit, in its routes' patterns.
const CustomerCreditLimit = "credit-limit"

// CustomerFilter is the query field a list of Sales documents (orders,
// customer invoices) is narrowed to one customer by, the API's own name
// for the filter; a customer's page links to its orders and invoices by
// it.
const CustomerFilter = "customer_id"

// CustomerPath is a customer's page: every Sales screen links a customer
// to it.
func CustomerPath(id string) string { return CustomersPath + "/" + id }

// CustomerCreditLimitPath is the form that sets a customer's credit limit:
// the customer's page and the credit block worklist link to it.
func CustomerCreditLimitPath(id string) string {
	return CustomerPath(id) + "/" + CustomerCreditLimit
}

// CustomerCreditLimitIn is the form that sets the customer's credit limit
// in the company.
func CustomerCreditLimitIn(id, company string) string {
	return listPath(CustomerCreditLimitPath(id), url.Values{FieldCompany: {company}})
}

// CustomerIn is the customer's page showing its credit exposure in the
// company.
func CustomerIn(id, company string) string {
	return listPath(CustomerPath(id), url.Values{FieldCompany: {company}})
}

// CustomersListPath is the customers' list with the query, "" values left
// out.
func CustomersListPath(q url.Values) string { return listPath(CustomersPath, q) }

// customerTexts are the customers' list's: the suppliers' list with the
// customers' words.
var customerTexts = partnerList{path: CustomersPath, title: i18n.CustomerTitle, lead: i18n.CustomerLead, tabs: i18n.CustomerStatusNav,
	newLabel: i18n.CustomerNew, number: i18n.CustomerNumber, empty: i18n.CustomerEmpty}

// Customers is the customers' list on the list template: the business
// partners with the role customer by status as tabs, found by the start
// of their name or by their number, each linked to its page.
func Customers(s Shell, l SupplierList) templ.Component {
	return Screen(s, partnersPage(l, customerTexts))
}
