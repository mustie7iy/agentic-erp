package ui

// The purchase order's form: a new order and a draft's change, its lines edited with their lookups (batch 118, lane orderform; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with POForm.

// The form's paths are purchaseorders.go's (NewPurchaseOrderPath,
// PurchaseOrderEditPath), where the orders' list and an order's page link
// to them.

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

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

// The ids of the lists the lines' columns share, each drawn once: the
// units, the company's tax codes of purchases, its plants and its
// storage locations.
const (
	poUnits     = "poform-units"
	poTaxCodes  = "poform-tax-codes"
	poPlants    = "poform-plants"
	poLocations = "poform-locations"
)

// POFormField is one field of a line: its name in the form, the API's
// name of it in a PurchaseOrderItem (a FieldError names it so), its
// column's label and how it is typed; its pick list is POFormPicks'.
type POFormField struct {
	Name, API string
	Label     i18n.Key
	Numeric   bool // a quantity, a price or a count
	Text      bool // free text, not a code
	Date      bool
	Default   bool // the header holds a default for it
}

// POFormLineFields are a line's fields in the order they are typed: what
// is ordered, how much and at what price first, then where it is posted
// and where and when it is delivered.
var POFormLineFields = []POFormField{
	{Name: FieldPOMaterial, API: "material_id", Label: i18n.POFormMaterial},
	{Name: FieldPODescription, API: "description", Label: i18n.POFormDescription, Text: true},
	{Name: FieldPOQuantity, API: "quantity", Label: i18n.POFormQuantity, Numeric: true},
	{Name: FieldPOUnit, API: "quantity.unit", Label: i18n.POFormUnit},
	{Name: FieldPOPrice, API: "unit_price", Label: i18n.POFormPrice, Numeric: true},
	{Name: FieldPOPriceUnit, API: "price_unit", Label: i18n.POFormPriceUnit, Numeric: true},
	{Name: FieldPOAccount, API: "account_id", Label: i18n.POFormAccount, Default: true},
	{Name: FieldPOCostCenter, API: "cost_center_id", Label: i18n.POFormCostCenter, Default: true},
	{Name: FieldPOTaxCode, API: "tax_code", Label: i18n.POFormTaxCode, Default: true},
	{Name: FieldPOPlant, API: "plant_id", Label: i18n.POFormPlant, Default: true},
	{Name: FieldPOLocation, API: "storage_location_id", Label: i18n.POFormLocation, Default: true},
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

// FormSaid is what a form with lines (the purchase order's, the sales
// order's, a sales price's) says of a field: a text of the catalog, or
// Refused with the API's code where the catalog explains none.
type FormSaid struct {
	Key  i18n.Key
	Code string // the API's code, said when Key is ""
}

// LineRefusal is a line's field the API refused (either order's form) (its label, "" for the
// line as a whole) and why.
type LineRefusal struct {
	Field i18n.Key
	Why   FormSaid
}

// POFormLine is one line as typed: its values by field name, what it
// keeps of its item, what is wrong with each field and what the API
// refused of it.
type POFormLine struct {
	No      int
	Values  map[string]string
	Kept    string
	Errors  map[string]i18n.Key
	Refused []LineRefusal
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
	Errors                               map[string]FormSaid
	Lines                                []POFormLine
	LinesError                           i18n.Key
	Picks                                POFormPicks
	Refusal                              *Refusal
}

// CanAdd reports whether the form takes another line.
func (f POForm) CanAdd() bool { return len(f.Lines) < MaxFormLines }

// POFormPicks are the form's pick lists (lookups.go, ADR-0087), all of
// the order's company: its suppliers, accounts and cost centers and the
// materials searched; the currencies, the payment terms and the
// company's purchasing organizations listed; the units, the company's
// tax codes of purchases, its plants and its storage locations (each by
// its plant's code and its own, P100/FG01) listed for a default and
// shared by the lines' columns. Company is the order's company, by its
// id, on a draft's change, whose form has no field of it.
type POFormPicks struct {
	Company                                string
	Supplier, Materials, Accounts, Centers Lookup
	Currency, Terms, Orgs                  Lookup
	Units, TaxCodes, Plants, Locations     Lookup
}

// poCompany is the selector of a new order's company, which the searches
// of the company's lists are asked with.
const poCompany = "#poform-company"

// lists are the lists the lines' columns share, each drawn once, for a
// person who reads them.
func (p POFormPicks) lists() templ.Component {
	var out []templ.Component
	for _, l := range []struct {
		list Lookup
		id   string
	}{{p.Units, poUnits}, {p.TaxCodes, poTaxCodes}, {p.Plants, poPlants}, {p.Locations, poLocations}} {
		if l.list.searched() {
			out = append(out, l.list.SharedList(l.id))
		}
	}
	return ds.Group(out...)
}

// line is the pick list of a line's field: its material searched, its
// account and cost center searched among the company's, its unit, tax
// code, plant and storage location from the column's list; none for a
// text, a quantity, a price, a date or the contract's item.
func (p POFormPicks) line(name string) *ds.Pick {
	switch name {
	case FieldPOMaterial:
		return p.Materials.Search("")
	case FieldPOAccount:
		return companySearch(p.Accounts, poCompany, p.Company)
	case FieldPOCostCenter:
		return companySearch(p.Centers, poCompany, p.Company)
	case FieldPOUnit:
		return p.Units.Shared(poUnits)
	case FieldPOTaxCode:
		return p.TaxCodes.Shared(poTaxCodes)
	case FieldPOPlant:
		return p.Plants.Shared(poPlants)
	case FieldPOLocation:
		return p.Locations.Shared(poLocations)
	}
	return nil
}

// byDefault is the pick list of a line field's default in the header,
// which holds value: the account and the cost center searched as a
// line's, the tax code, the plant and the storage location drop-downs;
// none for the delivery date.
func (p POFormPicks) byDefault(name, value string) *ds.Pick {
	switch name {
	case FieldPOTaxCode:
		return p.TaxCodes.Choose(value, true, "")
	case FieldPOPlant:
		return p.Plants.Choose(value, true, "")
	case FieldPOLocation:
		return p.Locations.Choose(value, true, "")
	}
	return p.line(name)
}
