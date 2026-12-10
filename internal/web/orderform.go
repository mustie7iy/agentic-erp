package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The purchase order's form: a new order and a draft's change, its lines edited with their lookups (batch 118, lane orderform; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.
//
// The form is the journal entry's (entry_form.go) for an order: a person
// types the supplier, the accounts, the cost centers, the materials, the
// plants and their storage locations as the codes and numbers they know,
// and the workspace turns each into its id before the write
// (orderform_lookup.go); the tax code, the payment terms, the currency
// and the units go to the API as typed, which refuses those it does not
// know. The form adds and multiplies nothing: an order's total is the one
// the API computed when the draft was last saved. A refusal keeps what
// was typed and says the API's reason beside the field it names.

// The permissions the form hides by, each its operation's x-permission.
// procurement.order.create is declared under the lane's own name (the
// lanes orders, requisitions, orderchanges and contracts need it too;
// the integration makes them one).
const (
	permCreateOrdersForm     = "procurement.order.create"
	permReadRequisitionsForm = "procurement.requisition.read"
	permReadMaterialsForm    = "materials.material.read"
)

// orderFormRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) orderFormRoutes(route func(string, http.HandlerFunc)) {
	edit := ui.PurchaseOrdersPath + "/{id}/" + ui.PurchaseOrderEdit
	route("GET "+ui.NewPurchaseOrderPath, s.signedIn(s.orderFormNew))
	route("POST "+ui.NewPurchaseOrderPath, s.signedIn(s.csrf(s.orderFormCreate)))
	route("GET "+ui.POFormSuggestionsPath, s.signedIn(s.orderFormSuggestions))
	route("GET "+edit, s.signedIn(s.orderFormEdit))
	route("POST "+edit, s.signedIn(s.csrf(s.orderFormSave)))
}

// orderFormScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A new order's
// form names a requisition's accounts and cost centers by their codes; a
// draft's names its accounts, cost centers, materials and purchasing
// organization so. The suggestions are a page of their own, asked once
// the form has loaded, so each page keeps to six reads. Sending a form
// looks its codes up besides.
var orderFormScreens = func() map[string][]Operation {
	order := Operation{ID: "getPurchaseOrder", HiddenBy: permReadOrders}
	orgs := Operation{ID: "listOrgUnits", HiddenBy: permReadCompanies}
	centers := Operation{ID: "listCostCenters", HiddenBy: permReadCenters}
	materials := Operation{ID: "listMaterials", HiddenBy: permReadMaterialsForm}
	lookups := []Operation{{ID: "listBusinessPartners", Lookup: true}, {ID: "listOrgUnits", Lookup: true}, {ID: "listAccounts", Lookup: true},
		{ID: "listCostCenters", Lookup: true}, {ID: "listMaterials", Lookup: true}, {ID: "listContracts", Lookup: true}}
	edit := ui.PurchaseOrdersPath + "/{id}/" + ui.PurchaseOrderEdit
	return map[string][]Operation{
		"GET " + ui.NewPurchaseOrderPath: {opMe, opCompanies, opToday, opAccounts, {ID: "getRequisition", HiddenBy: permReadRequisitionsForm}, centers},
		"POST " + ui.NewPurchaseOrderPath: append([]Operation{{ID: "createPurchaseOrder", HiddenBy: permCreateOrdersForm}, opMe, opCompanies, opToday,
			opAccounts}, lookups...),
		"GET " + ui.POFormSuggestionsPath: {opMe, opSupplier, materials, centers, {ID: "listUnitsOfMeasure", HiddenBy: permReadMaterialsForm}, orgs},
		"GET " + edit:                     {opMe, order, opAccounts, orgs, centers, materials},
		"POST " + edit:                    append([]Operation{{ID: "updatePurchaseOrder", HiddenBy: permCreateOrdersForm}, opMe, order, opAccounts}, lookups...),
	}
}()
