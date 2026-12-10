package ui

// Customers: the list, a customer with its company data, credit exposure,
// credit limits and sales data, the form of a new one, and the form that
// sets its credit limit (batch 119, lane customers; ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with Customer.

// CustomersPath is the customers' list, NewCustomerPath the form of a new
// one.
const (
	CustomersPath   = "/customers"
	NewCustomerPath = CustomersPath + "/new"
)

// CustomerCreditLimit is the segment after a customer's id of the form
// that sets its credit limit, in its routes' patterns.
const CustomerCreditLimit = "credit-limit"

// CustomerPath is a customer's page: every Sales screen links a customer
// to it.
func CustomerPath(id string) string { return CustomersPath + "/" + id }

// CustomerCreditLimitPath is the form that sets a customer's credit limit:
// the customer's page and the credit block worklist link to it.
func CustomerCreditLimitPath(id string) string {
	return CustomerPath(id) + "/" + CustomerCreditLimit
}
