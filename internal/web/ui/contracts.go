package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Purchase contracts: the list, a contract with its schedule lines and their call-off, its form, its release and termination (batch 118, lane contracts; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Contract.

// ContractsPath is the contracts' list, NewContractPath the form of a new
// one.
const (
	ContractsPath   = purchasingPath + "/contracts"
	NewContractPath = ContractsPath + "/new"
)

// A contract's decisions, under its page's path: its release, its
// termination, and the call-off of one of its schedule lines.
const (
	ContractRelease   = "release"
	ContractTerminate = "terminate"
	ContractCallOff   = "call-off"
)

// A contract's further decisions (lane scrpur): a draft's cancellation
// and its change's page, a renewal, and a new line of a scheduling
// agreement's schedule, with the field naming the line's item.
const (
	ContractCancel    = "cancel"
	ContractRenew     = "renew"
	ContractNewLine   = "new-line"
	ContractEdit      = "edit"
	FieldScheduleItem = "contract_item_no"
)

// ContractEditPath is the page that changes a draft contract.
func ContractEditPath(id string) string { return ContractPath(id) + "/" + ContractEdit }

// ContractRenewal is the form that renews a contract: the contract's
// version and currency, the last day and the target typed, and what is
// wrong with each.
type ContractRenewal struct {
	Action, CSRF, ETag, Key string
	Currency                string
	To, Target              string
	ToError, TargetError    i18n.Key
}

// ScheduleEntry is the form that enters a line of a scheduling
// agreement's schedule: the agreement's items to choose from (the one
// chosen selected), the day and the quantity typed, and what is wrong
// with each.
type ScheduleEntry struct {
	Action, CSRF, Key                   string
	Items                               []Option
	Date, Quantity                      string
	ItemError, DateError, QuantityError i18n.Key
}

// The contract form's fields besides the shared ones (FieldCompany,
// FieldSupplier, FieldCurrency, FieldValidFrom, and an item's
// FieldItemDescription, FieldItemUnit, FieldItemAccount and
// FieldItemRemove), the schedule line a call-off names, and the page of a
// contract's schedule in its address.
const (
	FieldContractKind = "kind"
	FieldValidTo      = "valid_to"
	FieldTargetValue  = "target_value"
	FieldItemKey      = "item_key"
	FieldItemPrice    = "item_price"
	FieldItemPer      = "item_price_unit"
	FieldScheduleLine = "line_no"
	FieldSchedulePage = "lines"
)

// ContractItemFields are an item's fields in the form, in the order of
// its columns.
var ContractItemFields = []string{FieldItemKey, FieldItemDescription, FieldItemPrice, FieldItemPer, FieldItemUnit, FieldItemAccount}

// ContractPath is a contract's page.
func ContractPath(id string) string { return ContractsPath + "/" + id }

// ContractFor is a contract's page, or with verb the address one of its
// decisions posts to, with the query (the page of its schedule, what was
// just done).
func ContractFor(id, verb string, q url.Values) string {
	path := ContractPath(id)
	if verb != "" {
		path += "/" + verb
	}
	return listPath(path, q)
}

// ContractsFor is the contracts' list with the query.
func ContractsFor(q url.Values) string { return listPath(ContractsPath, q) }

// ContractRow is a contract in the list: its figures are the API's, the
// value released to orders beside the target.
type ContractRow struct {
	Path     string
	Number   string
	Kind     Label
	Supplier string
	Company  string
	From, To time.Time
	Target   Money
	Consumed Money
	Status   Label
}

// ContractList is the contracts' list (listContracts): the statuses as
// tabs, the companies and kinds to filter by, a page of contracts, the
// next page's path, the way to a new contract for a person who may
// manage them, and the API's refusal.
type ContractList struct {
	Tabs      []StatusTab
	Status    string
	Kinds     []LabelOption
	Companies []Option
	Rows      []ContractRow
	More      string
	New       string
	Refusal   *Refusal
	Invalid   bool
}

// ContractItemRow is an item of a contract: its agreed price per Per of
// its unit and the account orders against it are assigned to.
type ContractItemRow struct {
	No          int32
	Key         string
	Description string
	Price       Money
	Per         int32
	Unit        string
	Account     string
}

// ContractAction is one decision on a contract as its form posts it: the
// version read as If-Match (the contract's, or the schedule line's for a
// call-off, with the line's number), the form's own idempotency key, and
// a termination's reason as typed with what is wrong with it.
type ContractAction struct {
	Action, CSRF, ETag, Key string
	Line                    int32
	Text                    string
	TextError               i18n.Key
}

// ScheduleRow is a line of a scheduling agreement's delivery schedule
// (listScheduleLines): the quantity due on a date, its value as the API
// computed it, and the purchase order it was called off as (its page,
// "" for a person who may not read orders) or the form that calls it
// off (nil when not offered).
type ScheduleRow struct {
	No, Item    int32
	Key         string
	Description string
	Date        time.Time
	Quantity    string
	Unit        string
	Amount      Money
	Status      Label
	Order       string
	OrderNumber string
	CallOff     *ContractAction
	Edit        string // the line's page, where it is changed or deleted; "" when not offered
}

// ContractPage is one contract (getContract): its header, its figures as
// the API gives them, the contracts and the RFQ it is linked to (paths,
// "" for none), its items, a scheduling agreement's schedule (a page of
// it, the next page's path, or the API's refusal), the person's
// decisions (nil when not offered), what was just done and the API's
// refusal.
type ContractPage struct {
	Number          string
	Kind            Label
	Scheduling      bool
	Status          Label
	Supplier        string
	SupplierPath    string
	Company         string
	From, To        time.Time
	Target          Money
	Consumed        Money
	RenewalOf       string
	RenewedBy       string
	Rfq             string
	RfqNumber       string
	ExpiryAlerted   *time.Time
	Items           []ContractItemRow
	Schedule        []ScheduleRow
	ScheduleMore    string
	ScheduleRefusal *Refusal
	Release         *ContractAction
	Terminate       *ContractAction
	Cancel          *ContractAction  // a draft's cancellation
	Renew           *ContractRenewal // the renewal of an active or expired contract nothing renews
	NewLine         *ScheduleEntry   // a new line of an active scheduling agreement's schedule
	Edit            string           // the page that changes a draft; "" when not offered
	Done            i18n.Key
	Refusal         *Refusal
}

// ContractLine is an item of the form as typed, by its fields' names,
// with what is wrong with each.
type ContractLine struct {
	No     int
	Values map[string]string
	Errors map[string]i18n.Key
}

// ContractForm is the new contract's form (createContract): the kinds and
// companies to choose from, the header as typed with what is wrong with
// each field by its name, the suppliers and the company's accounts it
// suggests, its items, whether it takes another, the form's idempotency
// key and the API's refusal. Barred is a person who may not manage
// contracts: no form. Edit, when set, makes it the form that changes a
// draft (updateContract).
type ContractForm struct {
	Barred     bool
	Edit       *ContractDraft
	Kinds      []LabelOption
	Companies  []Option
	Values     map[string]string
	Errors     map[string]i18n.Key
	Picks      ContractPicks
	Lines      []ContractLine
	LinesError i18n.Key
	CanAdd     bool
	CSRF       string
	Key        string
	Refusal    *Refusal
}

// ContractPicks are the form's pick lists (lookups.go, ADR-0087): the
// suppliers of the company and its accounts searched, the currencies
// listed, the units a list the items' column shares. Company is the
// draft's company, by its id, on a change, whose form has no field of it.
type ContractPicks struct {
	Company                             string
	Supplier, Currency, Units, Accounts Lookup
	Keys                                Lookup // the item keys in use, searched in the contract's company
}

// ContractDraft is the draft a contract form changes: where the form
// posts and goes back to, the draft's number and version, and what the
// change leaves as it is, shown beside the form.
type ContractDraft struct {
	Action, Back, Number, ETag string
	Kind                       Label
	Company, Supplier          string
	Currency                   string
}
