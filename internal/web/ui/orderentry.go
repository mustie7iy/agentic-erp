package ui

import (
	"net/url"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// The sales order's form: a new order and an order's change, its lines
// edited with their lookups, and the sales prices with the form of a new
// one (batch 119, lane orderentry; ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with OrderEntry.

// The form's paths are salesorders.go's (NewSalesOrderPath,
// SalesOrderEditPath), where the orders' list and an order's page link to
// them.

// SalesPricesPath is the sales prices' list, NewSalesPricePath the form of
// a new one.
const (
	SalesPricesPath   = "/sales-prices"
	NewSalesPricePath = SalesPricesPath + "/new"
)

// OrderEntrySuggestionsPath answers the forms' suggestions alone
// (customers, materials, units and plants of a company), which a form
// asks for once it has loaded (ds.Live): they are the form's aid, never
// needed to send it.
const OrderEntrySuggestionsPath = NewSalesOrderPath + "/suggestions"

// OrderEntrySuggestionsFor is the suggestions' address for a company.
func OrderEntrySuggestionsFor(company string) string {
	return listPath(OrderEntrySuggestionsPath, url.Values{FieldCompany: {company}})
}

// SalesPricesFor is the prices' list with its filters.
func SalesPricesFor(q url.Values) string { return listPath(SalesPricesPath, q) }

// The forms' fields besides FieldCompany, FieldCurrency and FieldOp: the
// order's header, each line's (one of each per line, in the lines'
// order) and the order's item each line is (FieldOrderEntryItemNo, empty
// for a line the change adds); the price's, which shares the customer,
// the item key, the unit, the price and its price unit with them; and
// the prices' list's filters.
const (
	FieldOrderEntryCustomer    = "customer"
	FieldOrderEntryBillTo      = "bill_to" // a new order's bill-to party and payer (V251), each typed as its customer is
	FieldOrderEntryPayer       = "payer"
	FieldOrderEntryRequested   = "requested_delivery_date"
	FieldOrderEntryTerm        = "payment_term_code"
	FieldOrderEntryBlock       = "delivery_block_code"
	FieldOrderEntryPlant       = "plant"
	FieldOrderEntryReason      = "reason"
	FieldOrderEntryMaterial    = "item_material"
	FieldOrderEntryKey         = "item_key"
	FieldOrderEntryDescription = "item_description"
	FieldOrderEntryQuantity    = "item_quantity"
	FieldOrderEntryUnit        = "item_unit"
	FieldOrderEntryPrice       = "item_price"
	FieldOrderEntryPriceUnit   = "item_price_unit"
	FieldOrderEntryAccount     = "item_account"
	FieldOrderEntryTaxCode     = "item_tax_code"
	FieldOrderEntryItemNo      = "item_no"
	// FieldOrderEntryDefault begins the name of a line field's default in
	// the header (default_item_account…): a line that leaves the field
	// empty takes it.
	FieldOrderEntryDefault = "default_"
	FieldOrderEntryValidOn = "valid_on"
	FieldOrderEntryFrom    = "valid_from"
	FieldOrderEntryTo      = "valid_to"
	FieldOrderEntryDone    = "done"
)

// OrderEntrySaved is FieldOrderEntryDone's value on the change's address
// the save leads to, and on the prices' list after a price is recorded.
const OrderEntrySaved = "saved"

// The ids of the forms' suggestion lists.
const (
	oeAccounts  = "orderentry-accounts"
	oeCustomers = "orderentry-customers"
	oeMaterials = "orderentry-materials"
	oeUnits     = "orderentry-units"
	oePlants    = "orderentry-plants"
	// oeUnitList is the list of units every line's unit offers to a
	// person who reads the units' pick list, drawn with the form.
	oeUnitList = "orderentry-unit-list"
	oeTaxList  = "orderentry-tax-list" // and of the company's tax codes of sales, for every line's tax code
)

// orderEntryCompany is a new order's company's field, which its searches
// send their company from.
const orderEntryCompany = "#orderentry-company"

// OrderEntryField is one field of a line: its name in the form, the API's
// name of it in a SalesItemCreate (a FieldError names it so), its
// column's label, how it is typed, the suggestions it takes, whether the
// header holds a default for it and whether a change may change it on an
// item the order already has.
type OrderEntryField struct {
	Name, API string
	Label     i18n.Key
	Numeric   bool // a quantity, a price or a count
	Text      bool // free text, not a code
	List      string
	Default   bool
	Changes   bool
}

// OrderEntryLineFields are a line's fields in the order they are typed:
// what is sold, how much and at what price, then where its revenue is
// posted and how it is taxed.
var OrderEntryLineFields = []OrderEntryField{
	{Name: FieldOrderEntryMaterial, API: "material_id", Label: i18n.OrderEntryMaterial, List: oeMaterials},
	{Name: FieldOrderEntryKey, API: "item_key", Label: i18n.OrderEntryItemKey},
	{Name: FieldOrderEntryDescription, API: "description", Label: i18n.OrderEntryDescription, Text: true},
	{Name: FieldOrderEntryQuantity, API: "quantity", Label: i18n.OrderEntryQuantity, Numeric: true, Changes: true},
	{Name: FieldOrderEntryUnit, API: "quantity.unit", Label: i18n.OrderEntryUnit, List: oeUnits},
	{Name: FieldOrderEntryPrice, API: "unit_price", Label: i18n.OrderEntryPrice, Numeric: true, Changes: true},
	{Name: FieldOrderEntryPriceUnit, API: "price_unit", Label: i18n.OrderEntryPriceUnit, Numeric: true, Changes: true},
	{Name: FieldOrderEntryAccount, API: "account_id", Label: i18n.OrderEntryAccount, List: oeAccounts, Default: true},
	{Name: FieldOrderEntryTaxCode, API: "tax_code", Label: i18n.OrderEntryTaxCode, Default: true},
}

// OrderEntryHeaderFields are the header's fields by name, with the API's
// name of each (a FieldError names it so).
var OrderEntryHeaderFields = []OrderEntryField{
	{Name: FieldCompany, API: "legal_entity_id"}, {Name: FieldOrderEntryCustomer, API: "customer_id"},
	{Name: FieldOrderEntryRequested, API: "requested_delivery_date"}, {Name: FieldCurrency, API: "currency"},
	{Name: FieldOrderEntryTerm, API: "payment_term_code"}, {Name: FieldOrderEntryPlant, API: "plant_id"},
	{Name: FieldOrderEntryReason, API: "reason"}, {Name: FieldOrderEntryBlock, API: "delivery_block_code"},
	{Name: FieldOrderEntryBillTo, API: "bill_to_id"}, {Name: FieldOrderEntryPayer, API: "payer_id"},
}

// OrderEntryLabel is the label of the line's field the API names, "" for
// one the form does not hold (the line is then said as a whole).
func OrderEntryLabel(api string) i18n.Key {
	for _, f := range OrderEntryLineFields {
		if f.API == api {
			return f.Label
		}
	}
	return ""
}

// OrderEntryLine is one line as typed: the order's item it is ("" for a
// new one; for one the order has, only its quantity and price are typed,
// the rest shown), its values by field name, what is wrong with each
// field, what the API refused of it, and, for an item the order has, its
// net value and where its price came from as the API last computed them.
type OrderEntryLine struct {
	No      int
	ItemNo  string
	Values  map[string]string
	Errors  map[string]i18n.Key
	Refused []LineRefusal
	Focus   bool
	Removed bool // an item the order has, ticked to be removed
	Net     *Money
	Source  Label
}

// OrderEntryForm is the order's form: a new order's, or an order's
// change (Edit, with the order's number, its ETag, its customer and its
// net value as the API computed it when it was last saved). Barred is the
// page of a person who may not write orders, TooLong that of an order
// with more items than the form takes: neither holds a form.
type OrderEntryForm struct {
	Barred, TooLong, Edit, Done, Changed bool
	Action, Back, CSRF, Key, ETag        string
	Number, Customer                     string
	BillTo, Payer                        string // a change's order's bill-to party and payer, kept as created (V251)
	Net                                  *Money
	Companies                            []Option
	Local                                string // the company's currency
	FilledFor                            string
	Values                               map[string]string
	Errors                               map[string]FormSaid
	Lines                                []OrderEntryLine
	LinesError                           i18n.Key
	Accounts                             []Option
	Suggest                              string // the suggestions' address, "" for none
	Refusal                              *Refusal
	Picks                                OrderEntryPicks
	Company                              string // a change's order's company, whose lists its new lines take
}

// OrderEntryPicks are the order form's pick lists (ADR-0087): the
// customers, the materials and the company's accounts searched; the
// currencies, the payment terms, the delivery blocks, the company's
// plants and its tax codes of sales listed; and the units offered to
// every line from one list.
type OrderEntryPicks struct {
	Customers, Materials, Accounts              Lookup
	Currencies, Terms, Blocks, Plants, TaxCodes Lookup
	Units                                       Lookup
	Keys                                        Lookup // the item keys in use, searched in the order's company
}

// typed reports whether a field the forms' suggestions serve (a
// customer, a material, a unit or a plant) is typed by this person, who
// may not read its list: the suggestions are then asked for.
func (p OrderEntryPicks) typed() bool {
	return !p.Customers.searched() || !p.Materials.searched() || !p.Units.searched() || !p.Plants.searched()
}

// CanAdd reports whether the form takes another line.
func (f OrderEntryForm) CanAdd() bool { return len(f.Lines) < MaxFormLines }

// OrderEntryLists are the forms' suggestions a company's lists give.
type OrderEntryLists struct {
	Customers, Materials, Units, Plants []Option
}

// SalesPriceRow is one price record of the list: what it prices, for
// whom, its price per price unit or its discount, and when it is valid.
type SalesPriceRow struct {
	ItemKey, Company string
	Customer         PartyName // a customer's number and name; empty for a price group's or a general record
	Group            string    // a price group's name; "" for a customer's or a general record
	Kind             Label
	Condition, Unit  string
	Percent          string
	Price            *Money // a price's, or a fixed amount's (Fixed)
	Fixed            bool
	PriceUnit        int32
	From, To         string // To "" for no last day
	Scaled           bool
}

// SalesPriceList is the prices' list: its filters (Companies nil when
// they could not be listed), a page of records, the next page's address,
// the way to a new price for a person who may record one, and what was
// just recorded.
type SalesPriceList struct {
	Companies        []Option
	ItemKey, ValidOn string
	Keys             Lookup // the item keys in use, searched
	Rows             []SalesPriceRow
	More, New        string
	Change, Upload   string // the ways to a mass change and an upload
	Batched          string // PriceBatchChanged or PriceBatchUploaded: a batch was just recorded
	Created, Invalid bool
	Batch            bool // the list is of one batch's records
	Refusal          *Refusal
}

// SalesPriceForm is the form of a new price: a general one or a
// customer's, of an item key per a unit in a currency, valid from a day.
// Barred is the page of a person who may not record prices.
type SalesPriceForm struct {
	Barred, Changed bool
	CSRF, Key       string
	Companies       []Option
	FilledFor       string
	Values          map[string]string
	Errors          map[string]FormSaid
	Suggest         string
	Refusal         *Refusal
	// The pick lists (ADR-0087): the customers searched within the
	// company, the currencies and the units listed.
	Customers, Currencies, Units Lookup
}
