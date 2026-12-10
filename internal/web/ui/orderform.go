package ui

// The purchase order's form: a new order and a draft's change, its lines edited with their lookups (batch 118, lane orderform; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with POForm.

// The form's paths are purchaseorders.go's (NewPurchaseOrderPath,
// PurchaseOrderEditPath), where the orders' list and an order's page link
// to them.

import (
	"net/url"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// POFormSuggestionsPath answers the form's suggestions alone (suppliers,
// materials, cost centers, units, plants, storage locations and
// purchasing organizations of a company), which the form asks for once
// it has loaded (ds.Live): they are the form's aid, never needed to send
// it.
const POFormSuggestionsPath = NewPurchaseOrderPath + "/suggestions"

// POFormSuggestionsFor is the suggestions' address for a company.
func POFormSuggestionsFor(company string) string {
	return listPath(POFormSuggestionsPath, url.Values{FieldCompany: {company}})
}

// NewPurchaseOrderFor is the new order's form prefilled from a
// requisition (the requisition's page links to it).
func NewPurchaseOrderFor(requisition string) string {
	return listPath(NewPurchaseOrderPath, url.Values{FieldPORequisition: {requisition}})
}

// The order form's fields besides FieldCompany, FieldSupplier and
// FieldCurrency: its header, each line's (one of each per line, in the
// lines' order) and what a line keeps of its item without showing it
// (FieldPOLineKept: the item's number and its delivery tolerances, so a
// change of a draft sends them back as they were).
const (
	FieldPOOrderDate     = "order_date"
	FieldPOPaymentTerm   = "payment_term_code"
	FieldPOPurchasingOrg = "purchasing_org"
	FieldPOContract      = "contract"
	FieldPORequisition   = "requisition"
	FieldPOMaterial      = "item_material"
	FieldPODescription   = "item_description"
	FieldPOQuantity      = "item_quantity"
	FieldPOUnit          = "item_unit"
	FieldPOPrice         = "item_price"
	FieldPOPriceUnit     = "item_price_unit"
	FieldPOAccount       = "item_account"
	FieldPOCostCenter    = "item_cost_center"
	FieldPOTaxCode       = "item_tax_code"
	FieldPOPlant         = "item_plant"
	FieldPOLocation      = "item_storage_location"
	FieldPODelivery      = "item_delivery_date"
	FieldPOContractItem  = "item_contract_item"
	FieldPOLineKept      = "item_kept"
	// FieldPODefault begins the name of a line field's default in the
	// header (default_item_plant…): a line that leaves the field empty
	// takes it.
	FieldPODefault = "default_"
)

// OpStay saves the order and opens its form again, where the total is
// the one the API computed.
const OpStay = "stay"

// The ids of the form's suggestion lists.
const (
	poAccounts  = "poform-accounts"
	poSuppliers = "poform-suppliers"
	poMaterials = "poform-materials"
	poCenters   = "poform-centers"
	poUnits     = "poform-units"
	poPlants    = "poform-plants"
	poLocations = "poform-locations"
	poOrgs      = "poform-orgs"
)

// POFormField is one field of a line: its name in the form, the API's
// name of it in a PurchaseOrderItem (a FieldError names it so), its
// column's label, how it is typed and the suggestions it takes.
type POFormField struct {
	Name, API string
	Label     i18n.Key
	Numeric   bool // a quantity, a price or a count
	Text      bool // free text, not a code
	Date      bool
	List      string
	Default   bool // the header holds a default for it
}

// POFormLineFields are a line's fields in the order they are typed: what
// is ordered, how much and at what price first, then where it is posted
// and where and when it is delivered.
var POFormLineFields = []POFormField{
	{Name: FieldPOMaterial, API: "material_id", Label: i18n.POFormMaterial, List: poMaterials},
	{Name: FieldPODescription, API: "description", Label: i18n.POFormDescription, Text: true},
	{Name: FieldPOQuantity, API: "quantity", Label: i18n.POFormQuantity, Numeric: true},
	{Name: FieldPOUnit, API: "quantity.unit", Label: i18n.POFormUnit, List: poUnits},
	{Name: FieldPOPrice, API: "unit_price", Label: i18n.POFormPrice, Numeric: true},
	{Name: FieldPOPriceUnit, API: "price_unit", Label: i18n.POFormPriceUnit, Numeric: true},
	{Name: FieldPOAccount, API: "account_id", Label: i18n.POFormAccount, List: poAccounts, Default: true},
	{Name: FieldPOCostCenter, API: "cost_center_id", Label: i18n.POFormCostCenter, List: poCenters, Default: true},
	{Name: FieldPOTaxCode, API: "tax_code", Label: i18n.POFormTaxCode, Default: true},
	{Name: FieldPOPlant, API: "plant_id", Label: i18n.POFormPlant, List: poPlants, Default: true},
	{Name: FieldPOLocation, API: "storage_location_id", Label: i18n.POFormLocation, List: poLocations, Default: true},
	{Name: FieldPODelivery, API: "delivery_date", Label: i18n.POFormDelivery, Date: true, Default: true},
	{Name: FieldPOContractItem, API: "contract_item_no", Label: i18n.POFormContractItem, Numeric: true},
}

// POFormHeaderFields are the header's fields by name, a new order's
// company first, with the API's name of each (a FieldError names it so).
var POFormHeaderFields = []POFormField{
	{Name: FieldCompany, API: "legal_entity_id"}, {Name: FieldSupplier, API: "supplier_id"}, {Name: FieldPOOrderDate, API: "order_date"},
	{Name: FieldCurrency, API: "currency"}, {Name: FieldPOPaymentTerm, API: "payment_term_code"},
	{Name: FieldPOPurchasingOrg, API: "purchasing_org_id"}, {Name: FieldPOContract, API: "contract_id"},
}

// POFormLabel is the label of the line's field the API names, "" for one
// the form does not hold; an item's account assignment is said on its
// cost center, which decides it.
func POFormLabel(api string) i18n.Key {
	if api == "account_assignment" {
		return i18n.POFormCostCenter
	}
	for _, f := range POFormLineFields {
		if f.API == api {
			return f.Label
		}
	}
	return ""
}

// POFormSaid is what the form says of a field: a text of the catalog, or
// Refused with the API's code where the catalog explains none.
type POFormSaid struct {
	Key  i18n.Key
	Code string // the API's code, said when Key is ""
}

// POFormRefusal is a line's field the API refused (its label, "" for the
// line as a whole) and why.
type POFormRefusal struct {
	Field i18n.Key
	Why   POFormSaid
}

// POFormLine is one line as typed: its values by field name, what it
// keeps of its item, what is wrong with each field and what the API
// refused of it.
type POFormLine struct {
	No      int
	Values  map[string]string
	Kept    string
	Errors  map[string]i18n.Key
	Refused []POFormRefusal
	Focus   bool
}

// POForm is the order's form: a new order's, or a draft's change (Edit,
// with the order's number, its ETag and its total as the API computed it
// when it was last saved). Barred is the page of a person who may not
// create orders, TooLong that of a draft with more lines than the form
// takes: neither holds a form.
type POForm struct {
	Barred, TooLong, Edit, Done, Changed bool
	Action, Back, CSRF, Key, ETag        string
	Number                               string
	Total                                *Money
	Companies                            []Option
	Local                                string // the company's currency
	FilledFor, FilledOn, Requisition     string
	Values                               map[string]string
	Errors                               map[string]POFormSaid
	Lines                                []POFormLine
	LinesError                           i18n.Key
	Accounts                             []Option
	Suggest                              string // the suggestions' address, "" for none
	Focus                                bool   // a form just opened: the supplier is focused
	Refusal                              *Refusal
}

// CanAdd reports whether the form takes another line.
func (f POForm) CanAdd() bool { return len(f.Lines) < MaxFormLines }

// POFormLists are the form's suggestions a company's lists give.
type POFormLists struct {
	Suppliers, Materials, Centers, Units, Plants, Locations, Orgs []Option
}
