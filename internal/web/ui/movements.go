package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Stock movements: the material documents, one with its reversal, and the
// form that posts a movement without a purchase order (batch 120, lane
// movements; ADR-0082, ADR-0085): the lane's views, each a Go function
// that fills a ds page template inside Screen (README.md). The texts are
// the i18n keys that begin with Movement. A goods receipt against a
// purchase order is Purchasing's (GoodsReceiptsPath).

// MovementsPath is the material documents' list, NewMovementPath the form
// that posts a movement of the type it takes in MovementType (561, 501,
// 201, 551, 553, 555, 311, 301, 321, 322, 343, 344, 349 or 350).
const (
	MovementsPath   = "/stock-movements"
	NewMovementPath = MovementsPath + "/new"
	MovementType    = "type"
)

// MovementPath is a material document's page: a delivery's goods issue, a
// count's posting and a sales order's delivery link a document to it.
func MovementPath(id string) string { return MovementsPath + "/" + id }

// NewMovementFor is the form that posts a movement of the type.
func NewMovementFor(movementType string) string {
	return listPath(NewMovementPath, url.Values{MovementType: {movementType}})
}

// MovementsFor are the material documents of a material (by its number)
// at a plant (by its id), either "" for every one.
func MovementsFor(material, plant string) string {
	return listPath(MovementsPath, url.Values{FieldMaterial: {material}, FieldPlant: {plant}})
}

// MovementsWith is the material documents' list with the query (its
// filters and its page).
func MovementsWith(q url.Values) string { return listPath(MovementsPath, q) }

// MovementReverse is the segment of a material document's reversal
// after its id in the route's pattern.
const MovementReverse = "reverse"

// MovementLines is the query parameter naming the page of a document's
// lines its page shows, counted from 1.
const MovementLines = "lines"

// The fields of the material documents' filters and of the movement's
// form besides FieldMaterial, FieldPlant and MovementType: the reason (a
// filter, an item's reason and a reversal's), the document's text, the
// cost center of an issue or a scrapping, where a transfer is received,
// and each line's (one of each per line, in the lines' order).
const (
	FieldMovementReason     = "reason"
	FieldMovementText       = "header_text"
	FieldMovementCenter     = "cost_center"
	FieldMovementToPlant    = "to_plant"
	FieldMovementToLocation = "to_location"
	FieldMovementMaterial   = "item_material"
	FieldMovementPlant      = "item_plant"
	FieldMovementLocation   = "item_location"
	FieldMovementQuantity   = "item_quantity"
	FieldMovementUnit       = "item_unit"
)

// MovementPostable are the movement types the form posts, in the order
// it offers them: receipts without a purchase order, issues, transfers,
// and the transfers between stock types (createMaterialDocument's
// movement_type).
var MovementPostable = []string{"561", "501", "201", "551", "553", "555", "311", "301", "321", "322", "343", "344", "349", "350"}

// MovementAsk is what a movement type asks of the form besides its
// lines: a cost center (an issue to one, a scrapping), the plant a
// transfer between plants is received at, and the storage location a
// transfer is received at.
type MovementAsk struct{ Center, ToPlant, ToLocation bool }

// MovementAsks is what the movement type asks.
func MovementAsks(movementType string) MovementAsk {
	switch movementType {
	case "201", "551", "553", "555":
		return MovementAsk{Center: true}
	case "311":
		return MovementAsk{ToLocation: true}
	case "301":
		return MovementAsk{ToPlant: true, ToLocation: true}
	}
	return MovementAsk{}
}

// MovementQuantity is a quantity as the API gives it: a decimal string,
// signed on a line (a receipt positive, an issue negative), and its unit.
// The workspace neither parses nor adds quantities.
type MovementQuantity struct{ Value, Unit string }

// MovementRow is a material document in the list: its page, number and
// movement type, whether it reverses one or is reversed, its posting
// date and company, its material (one: its number; several: how many),
// where it moved (its first line's plant and storage location), its
// first item's quantity as entered when it has one item, and its text.
type MovementRow struct {
	Path               string
	Number             string
	Movement           Label
	Reversal, Reversed bool
	Posting            time.Time
	Company            string
	Material           string
	Materials          int
	Where              string
	Quantity           *MovementQuantity
	Text               string
}

// MovementFilters are the list's filters as the address names them:
// the material by its number, the plant by its id, the movement type and
// the reason; what is wrong with the material, and the plants and types
// to choose from (nil: the plants could not be listed).
type MovementFilters struct {
	Material, Plant, Type, Reason string
	MaterialError                 i18n.Key
	Plants                        []Option
	Types                         []LabelOption
	Materials, Reasons            Lookup // the pick lists the material is searched in and the reason chosen from
}

// MovementList is the material documents' list (listMaterialDocuments):
// its filters, a page of documents, the next page's path, the form of a
// movement for a person who may post one, and the API's refusal.
type MovementList struct {
	Filters MovementFilters
	Rows    []MovementRow
	More    string
	New     string
	Invalid bool
	Refusal *Refusal
}

// MovementLine is a line of a material document: the item it stands for,
// its material (number, description and page, "" for a person who may
// not open it), plant and storage location (code and name), stock type,
// the quantity it moved in the base unit (signed) and as entered, its
// cost center's code, batch, reason (code and description) and value
// with its price difference.
type MovementLine struct {
	No, Item                           int32
	Material, Description, MaterialRef string
	Plant, Location                    string
	StockType                          Label
	InTransit                          bool
	Quantity, Entered                  MovementQuantity
	Center, Batch, Reason              string
	Amount, Difference                 *Money
}

// MovementReverseForm reverses the document: its ETag as If-Match, the
// form's own idempotency key, and the reversal's reason as typed with
// what is wrong with it.
type MovementReverseForm struct {
	Action, CSRF, ETag, Key, Reason string
	ReasonError                     i18n.Key
	Reasons                         Lookup // the movement reasons, chosen from
}

// MovementPage is one material document (getMaterialDocument): its
// facts, the pages it leads to (its journal entry, the document it
// reverses and the one that reverses it, the goods receipt it stands
// for, its audit history), its lines, the reversal's form (nil when not
// offered), what was just done and the API's refusal.
type MovementPage struct {
	Number               string
	Movement             Label
	Reversal             bool
	Company              string
	Year                 int32
	Posting              time.Time
	Text                 string
	Reason               string
	Reference            string
	By                   Name
	At                   time.Time
	Entry, EntryNumber   string
	ReversalOf, OfNumber string
	ReversedBy, ByNumber string
	Source               string
	Audit                string
	Lines                []MovementLine
	LinePages            MovementLinePages
	Reverse              *MovementReverseForm
	Done                 i18n.Key
	Refusal              *Refusal
}

// MovementLinePages place the lines shown among the document's: the
// first one's position (from 1) and how many it has, with the addresses
// of the pages before and after ("" where there is none).
type MovementLinePages struct {
	From, Total int
	Prev, Next  string
}

// MovementChoice is a movement type the form posts, offered by its name
// with the form's address for it.
type MovementChoice struct {
	Type  string
	Label Label
	Path  string
}

// MovementFormLine is a line of the movement's form as typed, by its
// fields' names, with what is wrong with each; Focus puts the cursor in
// a line just added.
type MovementFormLine struct {
	No     int
	Values map[string]string
	Errors map[string]i18n.Key
	Focus  bool
}

// MovementLists are the form's suggestions: a page of each list the
// person may read (materials, plants, storage locations, cost centers,
// units).
type MovementLists struct {
	Materials, Plants, Locations, Centers, Units []Option
}

// MovementForm is the form that posts a goods movement
// (createMaterialDocument): its type and its name, the header's values
// and the lines as typed, what is wrong with them, the suggestions, the
// form's idempotency key and the API's refusal. Barred: the person may
// not post movements, and gets no form. Without a type (Type ""), the
// page offers the types (Choices), saying so when the address named one
// it does not post (Unknown).
type MovementForm struct {
	Type       string
	Kind       Label
	Barred     bool
	Unknown    bool
	Choices    []MovementChoice
	CSRF, Key  string
	Values     map[string]string
	Errors     map[string]i18n.Key
	Lines      []MovementFormLine
	LinesError i18n.Key
	Lists      MovementLists
	Refusal    *Refusal
	Picks      MovementPicks
	Companies  []Option // the companies to choose from, of a form that picks
}

// MovementPicks are the form's pick lists (ADR-0087). On: the person
// reads the lists and has a company to read them for, so the form names
// its company first, and its plants, storage locations and cost centers
// are that company's: the plants and storage locations drop-downs (a
// storage location under its plant's code, P100/FG01), the cost center
// and the materials searched, the units and the reasons drop-downs of
// the tenant's. Off, the fields are typed, each saying so, with the
// suggestions of MovementLists.
type MovementPicks struct {
	On                                                    bool
	Materials, Plants, Locations, Centers, Units, Reasons Lookup
}

// CanAdd reports whether the form takes another line.
func (f MovementForm) CanAdd() bool { return len(f.Lines) < MaxFormLines }
