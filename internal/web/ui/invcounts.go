package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Physical inventory: the count documents, the counts due, a new count,
// and a count document with its counts, recounts and the posting of its
// differences (batch 120, lane invcounts; ADR-0082, ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with InvCount.
// Count… is the bank statements' (bank.go).

// CountsPath is the count documents' list, CountsDuePath the counts due,
// NewCountPath the form of a new count document.
const (
	CountsPath    = "/counts"
	CountsDuePath = CountsPath + "/due"
	NewCountPath  = CountsPath + "/new"
)

// CountPath is a count document's page: an approval of an inventory
// difference links its document to it.
func CountPath(id string) string { return CountsPath + "/" + id }

// The segments of a count document's actions after its id in the routes'
// patterns: the counts entered, the items sent for a recount (on the
// document or by a new one, as FieldOp says), and the differences posted.
const (
	InvCountEnter   = "count"
	InvCountRecount = "recount"
	InvCountPost    = "post"
)

// The values of FieldOp on the recount's form: the items recounted on
// the document itself, or handed to a new count document.
const (
	InvCountRecountHere     = "here"
	InvCountRecountDocument = "document"
)

// The fields of the lane's filters and forms besides the shared ones
// (FieldPlant, FieldMaterial, FieldStatus): the storage location by its
// id, a difference's reason by its code, the new document's materials by
// their numbers, and on a document's forms an item's counted quantity and
// reason, named by its number after the prefix (InvCountField), and the
// items chosen for a recount.
const (
	FieldInvCountLocation  = "storage_location_id"
	FieldInvCountReason    = "reason_code"
	FieldInvCountMaterials = "materials"
	FieldInvCountStockType = "stock_type"
	FieldInvCountQuantity  = "quantity_"
	FieldInvCountItemWhy   = "reason_"
	FieldInvCountItem      = "item"
)

// InvCountField is an item's field on a count document's forms: the
// prefix and the item's number.
func InvCountField(prefix string, item int32) string {
	return prefix + strconv.FormatInt(int64(item), 10)
}

// InvCountsFor is the count documents' list with the query.
func InvCountsFor(q url.Values) string { return listPath(CountsPath, q) }

// InvCountsDueFor is the counts due with the query.
func InvCountsDueFor(q url.Values) string { return listPath(CountsDuePath, q) }

// NewInvCountFor is the form of a new count document of a plant's storage
// location with its materials by number filled in: the counts due lead
// to it.
func NewInvCountFor(plant, location string, materials []string) string {
	return NewCountPath + "?" + url.Values{FieldPlant: {plant}, FieldInvCountLocation: {location}, FieldMaterial: materials}.Encode()
}

// InvCountQty is a quantity as the API gives it: a decimal string and its
// unit. The workspace neither parses nor adds quantities.
type InvCountQty struct{ Value, Unit string }

// InvCountRow is a count document in the list: its status by the API's
// value (Status names it, State tones it), its plant and storage location
// by code and name, and the value of its differences an approval was
// asked for.
type InvCountRow struct {
	Path, Number    string
	Date            time.Time
	Plant, Location string
	Items           int
	Status          Label
	State           string
	Value           *Money
}

// InvCountFilters are the list's filters as the address names them: the
// plant's and the storage location's ids, a material's number, a reason's
// code and the status; and why no document is listed for the material.
type InvCountFilters struct {
	Plant, Location, Material, Reason, Status string
	MaterialError                             i18n.Key
	Materials, Reasons                        Lookup // the pick lists the material is searched in and the reason chosen from
}

// InvCountList is the count documents' list
// (listPhysicalInventoryDocuments): its status tabs, the plants and
// storage locations to filter by, a page of documents, the next page's
// path, the new document's form for a person who may create one, and a
// filter that is not valid or the API's refusal.
type InvCountList struct {
	Tabs      []StatusTab
	Plants    []Option
	Locations []Option
	Filters   InvCountFilters
	Rows      []InvCountRow
	More      string
	New       string
	Invalid   bool
	Refusal   *Refusal
}

// InvCountDueRow is a count due (listCycleCountsDue): the material by
// number and description (its page for a person who may read
// materials), its storage location with the counts due there, its
// indicator and interval, its last posted count (and its page) and the
// day it fell due (nil: never counted, due at once).
type InvCountDueRow struct {
	Material, Description, MaterialPath string
	Location, LocationPath              string
	Indicator                           string
	Interval                            int32
	LastCount, LastCountPath            string
	LastCounted, DueOn                  *time.Time
}

// InvCountDue is the counts due of a plant: the plants and its storage
// locations to choose, the plant and location chosen, a page of counts
// due, the next page's path, and the new count document's form for the
// page's materials of the chosen storage location (for a person who may
// create one). Ask: the count planning agent's form for the plant, "" for
// a person who may not ask it. NoPlant: there is no plant to choose.
type InvCountDue struct {
	Plants, Locations []Option
	Plant, Location   string
	NoPlant           bool
	Rows              []InvCountDueRow
	More              string
	Count             string
	Ask               string
	Invalid           bool
	Refusal           *Refusal
}

// InvCountForm is the form of a new count document
// (createPhysicalInventoryDocument): the storage locations to choose
// (each under its plant), the one chosen, the materials' numbers as
// typed, the form's idempotency key, what is wrong with what was sent
// (Unknown: the numbers no material has) and the API's refusal. Barred:
// the person may not create count documents, and gets no form.
type InvCountForm struct {
	Barred                        bool
	CSRF, Key                     string
	Locations                     []Option
	Location, Materials           string
	StockTypes                    []LabelOption // the stock types a count counts, the one chosen selected
	LocationError, MaterialsError i18n.Key
	StockTypeError                i18n.Key
	Unknown                       string
	Refusal                       *Refusal
}

// InvCountItem is an item of a count document: its material (its page
// for a person who may read materials), a batch-managed material's
// batch, the book quantity, once counted the quantity counted, the
// count's number, who counted it and its reason; once posted its
// difference, the difference's value and the material document (its
// page); and the recount document it was handed to (its page and status).
type InvCountItem struct {
	No                                  int32
	Material, Description, MaterialPath string
	Batch                               string
	StockType                           *Label // nil: unrestricted
	Book                                InvCountQty
	Counted                             *InvCountQty
	CountNo                             int32
	CountedBy                           string
	Reason                              string
	Difference                          *InvCountQty
	Value                               *Money
	Document, DocumentPath              string
	Recount, RecountPath                string
	RecountStatus                       *Label
}

// InvCountEarlier is an earlier count of an item, set aside by a recount.
type InvCountEarlier struct {
	Item, CountNo          int32
	Material               string
	Quantity               InvCountQty
	Reason                 string
	CountedBy, RecountedBy string
	CountedAt, RecountedAt time.Time
}

// InvCountLine is an item open to be counted on the entry form: its
// number, material and base unit, and the quantity and reason as typed
// with what is wrong with them.
type InvCountLine struct {
	No                         int32
	Material, Description      string
	Unit                       string
	Quantity, Reason           string
	QuantityError, ReasonError i18n.Key
}

// InvCountEntry enters counted quantities (enterPhysicalInventoryCount):
// the document's ETag as If-Match, the form's own idempotency key, the
// items open to be counted, and what is wrong with the form as a whole.
type InvCountEntry struct {
	Action, CSRF, ETag, Key string
	Lines                   []InvCountLine
	Error                   i18n.Key
	Reasons                 Lookup // the movement reasons a difference's reason is chosen from
}

// InvCountChoice is a counted item the recount's form offers.
type InvCountChoice struct {
	No                    int32
	Material, Description string
	Counted               InvCountQty
	Chosen                bool
}

// InvCountRecountForm sends counted items for a recount, on the document
// (recountPhysicalInventoryItems) or by a new one
// (createPhysicalInventoryRecountDocument).
type InvCountRecountForm struct {
	Action, CSRF, ETag, Key string
	Items                   []InvCountChoice
	Error                   i18n.Key
}

// InvCountAction is an action on the document without fields of its own:
// the differences' posting (postPhysicalInventoryDifferences).
type InvCountAction struct{ Action, CSRF, ETag, Key string }

// InvCountPage is a count document (getPhysicalInventoryDocument): its
// facts, its status (Status names it, State tones it), the document it
// recounts, the approval its differences wait for (its page for a person
// who may read approvals) and the value asked, its items and their
// earlier counts, the forms the person may use in its status (nil
// otherwise), what was just done and the API's refusal.
type InvCountPage struct {
	Number          string
	Company         string
	Date            time.Time
	Plant, Location string
	Status          Label
	State           string
	RecountOf       string
	RecountOfPath   string
	Pending         bool
	Approval        string
	ApprovalValue   *Money
	Items           []InvCountItem
	Earlier         []InvCountEarlier
	Enter           *InvCountEntry
	Recount         *InvCountRecountForm
	Post            *InvCountAction
	Done            i18n.Key
	Refusal         *Refusal
}
