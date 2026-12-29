package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Requisitions: the list, a requisition with its approval, its form, its submission and cancellation, and the purchase order made from it (batch 118, lane requisitions; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Requisition.

// RequisitionsPath is the requisitions' list, NewRequisitionPath the form
// of a new one.
const (
	RequisitionsPath   = purchasingPath + "/requisitions"
	NewRequisitionPath = RequisitionsPath + "/new"
)

// RequisitionPath is a requisition's page.
func RequisitionPath(id string) string { return RequisitionsPath + "/" + id }

// The pages under a requisition, the segment after its id in their
// routes' patterns: the draft's form, its submission and its
// cancellation.
const (
	RequisitionEdit   = "edit"
	RequisitionSubmit = "submit"
	RequisitionCancel = "cancel"
)

// RequisitionEditPath is the form that changes a draft requisition.
func RequisitionEditPath(id string) string { return RequisitionPath(id) + "/" + RequisitionEdit }

// RequisitionsFor is the requisitions' list with the query.
func RequisitionsFor(q url.Values) string { return listPath(RequisitionsPath, q) }

// FieldRequisition names, in the address of the new purchase order's
// form (the lane orderform's), the approved requisition to order.
const FieldRequisition = "requisition"

// OrderRequisitionPath is the new purchase order's form for the
// requisition: the order takes a supplier, a date and prices the
// requisition does not hold, so a person gives them there.
func OrderRequisitionPath(id string) string {
	return NewPurchaseOrderPath + "?" + url.Values{FieldRequisition: {id}}.Encode()
}

// The requisition form's fields: when it is needed, the supplier
// suggested (by number), and each line's; a line's catalog item and
// material, which the form does not change, travel in FieldRequisitionKept.
const (
	FieldRequisitionNeededBy   = "needed_by"
	FieldRequisitionSupplier   = "supplier"
	FieldRequisitionText       = "pr_description"
	FieldRequisitionQuantity   = "pr_quantity"
	FieldRequisitionUnit       = "pr_unit"
	FieldRequisitionPrice      = "pr_price"
	FieldRequisitionPriceUnit  = "pr_price_unit"
	FieldRequisitionAccount    = "pr_account"
	FieldRequisitionCostCenter = "pr_cost_center"
	FieldRequisitionKept       = "pr_kept"
)

// requisitionFields are a line's fields in the form, in their order, each
// with its column's label.
var requisitionFields = []struct {
	Name  string
	Label i18n.Key
}{
	{FieldRequisitionText, i18n.RequisitionItemText}, {FieldRequisitionQuantity, i18n.RequisitionItemQuantity},
	{FieldRequisitionUnit, i18n.RequisitionItemUnit}, {FieldRequisitionPrice, i18n.RequisitionItemPrice},
	{FieldRequisitionPriceUnit, i18n.RequisitionItemPriceUnit}, {FieldRequisitionAccount, i18n.RequisitionItemAccount},
	{FieldRequisitionCostCenter, i18n.RequisitionItemCostCenter},
}

// requisitionAPIFields are the labels of a line's fields as the API names
// them in a refusal (items[i].field).
var requisitionAPIFields = map[string]i18n.Key{
	"description": i18n.RequisitionItemText, "quantity": i18n.RequisitionItemQuantity, "quantity.unit": i18n.RequisitionItemUnit,
	"unit_price": i18n.RequisitionItemPrice, "price_unit": i18n.RequisitionItemPriceUnit, "account_id": i18n.RequisitionItemAccount,
	"cost_center_id": i18n.RequisitionItemCostCenter, "account_assignment": i18n.RequisitionItemCostCenter,
	"catalog_item_id": i18n.RequisitionItemKey, "material_id": i18n.RequisitionItemKey,
}

// RequisitionFieldLabel is the label of a line's field as the API names
// it, "" for one the form does not show.
func RequisitionFieldLabel(api string) i18n.Key { return requisitionAPIFields[api] }

// RequisitionRow is a requisition in the list: its supplier's name ""
// when it suggests none or the person may not read suppliers.
type RequisitionRow struct {
	Path, Number string
	Status       Label
	Company      string
	Requester    Name
	Supplier     string
	Date         time.Time
	NeededBy     *time.Time
	Total        Money
}

// RequisitionList is the requisitions' list (listRequisitions): the
// statuses as tabs, the companies to filter by, a page of requisitions,
// the next page's path, the way to a new one for a person who may
// request, and the API's refusal.
type RequisitionList struct {
	Tabs      []StatusTab
	Status    string
	Companies []Option
	Rows      []RequisitionRow
	More      string
	New       string
	Refusal   *Refusal
	Invalid   bool
}

// RequisitionItem is a requisition's item: its catalog item's key or its
// material's number ("" for an item the requester described), what is
// needed, how much, the estimated price per PriceUnit, and the account
// and cost center it is charged to, by number and name.
type RequisitionItem struct {
	No             int32
	Key, Text      string
	Quantity, Unit string
	Price          Money
	PriceUnit      int32
	Account        string
	CostCenter     string
}

// RequisitionAction is a decision on a requisition (RequisitionSubmit,
// RequisitionCancel): a form posting the requisition's ETag as If-Match
// and its own idempotency key.
type RequisitionAction struct {
	Verb, Action, CSRF, ETag, Key string
}

// RequisitionDoc is one requisition (getRequisition): its summary, its
// items, the ways on from it, each "" when not offered (its approval
// request for a person who may read approvals, the RFQ sourcing it, the
// new purchase order's form once approved, its change while a draft),
// the requester's decisions on it (Why says why another person has
// none), what was just done and the API's refusal.
type RequisitionDoc struct {
	Number       string
	Status       Label
	Company      string
	Requester    Name
	Supplier     string
	SupplierPath string
	Currency     string
	Date         time.Time
	NeededBy     *time.Time
	Total        Money
	Created      time.Time
	Items        []RequisitionItem
	Approval     string
	Rfq          string
	RfqNumber    string
	Order        string
	Source       string // the new request for quotation's form, for an approved requisition
	Edit         string
	Actions      []RequisitionAction
	Why          i18n.Key
	Done         i18n.Key
	Refusal      *Refusal
}

// RequisitionLine is a line of the requisition form as typed: its
// fields by their names, what is wrong with each, what the API refused of
// it, and the catalog item and material it keeps.
type RequisitionLine struct {
	No      int
	Values  map[string]string
	Kept    string
	Errors  map[string]i18n.Key
	Refused []FieldRefusal
	Focus   bool
}

// RequisitionForm is the form of a new requisition or of a draft's
// change: its header as typed with what is wrong with each field (by the
// field's name), its lines, the company's accounts to suggest, the
// form's idempotency key and, for a change, the requisition's number and
// its ETag, and the API's refusal. Barred is a person who may not
// request: no form; TooLong a draft with more lines than the form takes.
type RequisitionForm struct {
	Barred, TooLong bool
	Edit            bool
	Action, Back    string
	CSRF, Key, ETag string
	Number          string
	Companies       []Option
	Company         string
	Currency        string
	NeededBy        string
	Supplier        string
	Errors          map[string]i18n.Key
	LinesError      i18n.Key
	Picks           RequisitionPicks
	Lines           []RequisitionLine
	Refusal         *Refusal
}

// RequisitionPicks are the form's pick lists (lookups.go, ADR-0087):
// the suppliers of the company, its accounts and its cost centers
// searched, the currencies listed, the units a list the lines' column
// shares. Company is the requisition's company, by its id, on a change,
// whose form has no field of it.
type RequisitionPicks struct {
	Company                                      string
	Supplier, Currency, Units, Accounts, Centers Lookup
}

// CanAdd reports whether the form takes another line.
func (f RequisitionForm) CanAdd() bool { return len(f.Lines) < MaxFormLines }
