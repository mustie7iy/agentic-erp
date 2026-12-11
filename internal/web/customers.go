package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Customers: the list, a customer with its company data, credit exposure,
// credit limits and sales data, the form of a new one, and the form that sets
// its credit limit (batch 119, lane customers; ADR-0052 §2, ADR-0085). This
// file is the lane's: its routes, its inventory and the list; a customer's
// page is in customers_document.go, the new customer's form in
// customers_form.go and the credit limit's in customers_limit.go.
// routes.go and operations.go already call both and need no further change.
//
// A customer is a business partner with the customer role: the contract
// lists and requests them under the suppliers' permissions
// (partner.supplier.read, partner.supplier.create), and the list, a
// partner's master data and the new partner's form are the suppliers'
// screens' code with the role as a parameter (suppliers.go,
// suppliers_form.go, ui/suppliers*.go).

// The permissions the lane's screens hide by (advisory, ADR-0052 §7),
// each the x-permission of the operation it stands for. Another Sales
// lane may declare one of them under its own name; integration makes
// them one.
const (
	permReadCredit         = "credit.limit.read"
	permWriteCredit        = "credit.limit.write"
	permReadSalesData      = "sales.customer_sales_data.read"
	permReadCustomerOrders = "sales.order.read"
	permReadReceivables    = "receivables.invoice.read"
)

// The lane's reads, each hidden by its operation's x-permission.
var (
	opGetPartner   = Operation{ID: "getBusinessPartner", HiddenBy: permReadSuppliers}
	opExposure     = Operation{ID: "getCreditExposure", HiddenBy: permReadCredit}
	opCreditLimits = Operation{ID: "listCreditLimits", HiddenBy: permReadCredit}
)

// customerRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) customerRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.CustomersPath, s.signedIn(s.customers))
	route("GET "+ui.NewCustomerPath, s.signedIn(s.newCustomer))
	route("POST "+ui.NewCustomerPath, s.signedIn(s.csrf(s.createCustomer)))
	route("GET "+ui.CustomersPath+"/{id}", s.signedIn(s.customer))
	route("GET "+ui.CustomersPath+"/{id}/"+ui.CustomerCreditLimit, s.signedIn(s.customerLimit))
	route("POST "+ui.CustomersPath+"/{id}/"+ui.CustomerCreditLimit, s.signedIn(s.csrf(s.setCustomerLimit)))
}

// customerScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A customer's
// page makes six calls (ADR-0052 §10): the exposure of one company at a
// time, and a credit limit's changes on the credit limit's own page.
var customerScreens = func() map[string][]Operation {
	form := []Operation{opMe, opCompanies}
	limit := []Operation{opMe, opCompanies, opExposure, opCreditLimits, {ID: "listCreditLimitChanges", HiddenBy: permReadCredit}, opNames}
	return map[string][]Operation{
		"GET /customers":     {opMe, opSupplier},
		"GET /customers/new": form,
		"POST /customers/new": append([]Operation{{ID: "createBusinessPartner", HiddenBy: permCreateSuppliers}, {ID: "listAccounts", Lookup: true}},
			form...),
		"GET /customers/{id}":              {opMe, opGetPartner, opCompanies, opCreditLimits, {ID: "listCustomerSalesData", HiddenBy: permReadSalesData}, opExposure},
		"GET /customers/{id}/credit-limit": limit,
		"POST /customers/{id}/credit-limit": append([]Operation{{ID: "createCreditLimit", HiddenBy: permWriteCredit, HumanOnly: true},
			{ID: "updateCreditLimit", HiddenBy: permWriteCredit, HumanOnly: true, Write: true}}, limit...),
	}
}()

// customerPath is a customer's page.
func customerPath(id uuid.UUID) string { return ui.CustomerPath(id.String()) }

// customerListing is the customers' list's: the suppliers' list's code
// (partners) with the role customer.
var customerListing = partnerListing{role: "customer", title: i18n.CustomerTitle, refused: i18n.CustomerRefusedTitle,
	tooLong: i18n.CustomerFilterNumberInvalid, path: ui.CustomersPath, newPath: ui.NewCustomerPath, list: ui.CustomersListPath, page: customerPath,
	problems: i18n.CustomerProblems, view: ui.Customers}

// customers is the customers' list: the business partners with the role
// customer, as the query filters them.
func (s *Server) customers(w http.ResponseWriter, r *http.Request, p *person) {
	s.partners(w, r, p, customerListing)
}
