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
// order's for a sales order: a person picks the customer, the plant, the
// materials and the revenue accounts from their lists (ADR-0087; typed
// as the numbers and codes they know by a person who may not read a
// list), and the workspace turns each into its id before the write
// (orderentry_lookup.go); the currency, the payment terms, the delivery
// block, the units and the tax codes go to the API as chosen, held to
// their lists first. A line sent without a price is priced by the API from the price
// records of its item (422 sales.no_price when there is none). The form
// adds and multiplies nothing: an order's net value and each item's are
// the ones the API computed when the order was last saved. A refusal
// keeps what was typed and says the API's reason beside the field it
// names.

// The prices' read and write. The orders' read and write are
// salesorders.go's, the materials' lookups orderform.go's.
const (
	permOrderEntryPrices = "sales.price.read"
	permOrderEntryRecord = "sales.price.write"
)

// orderEntryEdit is the pattern of an order's change.
const orderEntryEdit = ui.SalesOrdersPath + "/{id}/" + ui.SalesOrderEdit

// orderEntryRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) orderEntryRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.NewSalesOrderPath, s.signedIn(s.orderEntryNew))
	route("POST "+ui.NewSalesOrderPath, s.signedIn(s.csrf(s.orderEntryCreate)))
	route("GET "+ui.OrderEntrySuggestionsPath, s.signedIn(s.formSuggestions))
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
// The forms' pick lists and what was picked from them are read through
// the API's lookup (opPickList, ADR-0087).
var orderEntryScreens = func() map[string][]Operation {
	order := opSalesOrder
	partners := Operation{ID: "listBusinessPartners", Lookup: true}
	lines := []Operation{{ID: "listMaterials", Lookup: true}, {ID: "listAccounts", Lookup: true}}
	return map[string][]Operation{
		"GET " + ui.NewSalesOrderPath: {opMe, opCompanies, opAccounts, opPickList},
		"POST " + ui.NewSalesOrderPath: append([]Operation{{ID: "createSalesOrder", HiddenBy: permWriteSalesOrders, HumanOnly: true}, opMe, opCompanies,
			opAccounts, partners, {ID: "listOrgUnits", Lookup: true}, opPickList}, lines...),
		"GET " + ui.OrderEntrySuggestionsPath: {opMe, opSupplier,
			{ID: "listMaterials", HiddenBy: permReadMaterials}, {ID: "listUnitsOfMeasure", HiddenBy: permReadMaterials},
			{ID: "listOrgUnits", HiddenBy: permReadCompanies}},
		"GET " + orderEntryEdit: {opMe, order, opAccounts, opPickList},
		"POST " + orderEntryEdit: append([]Operation{{ID: "changeSalesOrder", HiddenBy: permWriteSalesOrders, HumanOnly: true}, opMe, order, opAccounts,
			opPickList}, lines...),
		"GET " + ui.SalesPricesPath:   {opMe, opCompanies, {ID: "listSalesPrices", HiddenBy: permOrderEntryPrices}},
		"GET " + ui.NewSalesPricePath: {opMe, opCompanies, opToday, opPickList},
		"POST " + ui.NewSalesPricePath: {{ID: "createSalesPrice", HiddenBy: permOrderEntryRecord, HumanOnly: true}, opMe, opCompanies, opToday,
			partners, opPickList},
	}
}()
