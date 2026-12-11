package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The sales order's form: a new order and an order's change, its lines
// edited with their lookups, and the sales prices with the form of a new
// one (batch 119, lane orderentry; ADR-0052 §2, ADR-0085). This file is the
// lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.
//
// The form is the journal entry's (entry_form.go) and the purchase
// order's for a sales order: a person types the customer, the plant, the
// materials and the revenue accounts as the numbers and codes they know,
// and the workspace turns each into its id before the write
// (orderentry_lookup.go); the currency, the payment terms, the units and
// the tax codes go to the API as typed, which refuses those it does not
// know. A line sent without a price is priced by the API from the price
// records of its item (422 sales.no_price when there is none). The form
// adds and multiplies nothing: an order's net value and each item's are
// the ones the API computed when the order was last saved. A refusal
// keeps what was typed and says the API's reason beside the field it
// names.

// The lane's permissions: the orders' read and write, the prices' read
// and write, and the materials' lookups. sales.order.read is the
// salesorders lane's too, declared here under the lane's own name for the
// integration to make one.
const (
	permOrderEntryRead      = "sales.order.read"
	permOrderEntryWrite     = "sales.order.write"
	permOrderEntryPrices    = "sales.price.read"
	permOrderEntryRecord    = "sales.price.write"
	permOrderEntryMaterials = "materials.material.read"
)

// orderEntryEdit is the pattern of an order's change.
const orderEntryEdit = ui.SalesOrdersPath + "/{id}/" + ui.SalesOrderEdit

// orderEntryRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) orderEntryRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.NewSalesOrderPath, s.signedIn(s.orderEntryNew))
	route("POST "+ui.NewSalesOrderPath, s.signedIn(s.csrf(s.orderEntryCreate)))
	route("GET "+ui.OrderEntrySuggestionsPath, s.signedIn(s.orderEntrySuggestions))
	route("GET "+orderEntryEdit, s.signedIn(s.orderEntryEditForm))
	route("POST "+orderEntryEdit, s.signedIn(s.csrf(s.orderEntrySave)))
	route("GET "+ui.SalesPricesPath, s.signedIn(s.salesPriceList))
	route("GET "+ui.NewSalesPricePath, s.signedIn(s.salesPriceNew))
	route("POST "+ui.NewSalesPricePath, s.signedIn(s.csrf(s.salesPriceCreate)))
}

// orderEntryScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. The
// suggestions are a page of their own, asked once a form has loaded, so
// each page keeps to six reads. Sending a form looks its codes up
// besides: a new order its customer, plant, materials and accounts, a
// change its new lines' materials and accounts, a price its customer.
var orderEntryScreens = func() map[string][]Operation {
	order := Operation{ID: "getSalesOrder", HiddenBy: permOrderEntryRead}
	partners := Operation{ID: "listBusinessPartners", Lookup: true}
	lines := []Operation{{ID: "listMaterials", Lookup: true}, {ID: "listAccounts", Lookup: true}}
	return map[string][]Operation{
		"GET " + ui.NewSalesOrderPath: {opMe, opCompanies, opAccounts},
		"POST " + ui.NewSalesOrderPath: append([]Operation{{ID: "createSalesOrder", HiddenBy: permOrderEntryWrite, HumanOnly: true}, opMe, opCompanies,
			opAccounts, partners, {ID: "listOrgUnits", Lookup: true}}, lines...),
		"GET " + ui.OrderEntrySuggestionsPath: {opMe, {ID: "listBusinessPartners", HiddenBy: permReadSuppliers},
			{ID: "listMaterials", HiddenBy: permOrderEntryMaterials}, {ID: "listUnitsOfMeasure", HiddenBy: permOrderEntryMaterials},
			{ID: "listOrgUnits", HiddenBy: permReadCompanies}},
		"GET " + orderEntryEdit: {opMe, order, opAccounts},
		"POST " + orderEntryEdit: append([]Operation{{ID: "changeSalesOrder", HiddenBy: permOrderEntryWrite, HumanOnly: true}, opMe, order, opAccounts},
			lines...),
		"GET " + ui.SalesPricesPath:   {opMe, opCompanies, {ID: "listSalesPrices", HiddenBy: permOrderEntryPrices}},
		"GET " + ui.NewSalesPricePath: {opMe, opCompanies, opToday},
		"POST " + ui.NewSalesPricePath: {{ID: "createSalesPrice", HiddenBy: permOrderEntryRecord, HumanOnly: true}, opMe, opCompanies, opToday,
			partners},
	}
}()
