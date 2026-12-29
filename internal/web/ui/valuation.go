package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Valuation: the materials' valuations, one with its revaluations and
// documents, its price change and change, and the form of a new one
// (batch 120, lane valuation; ADR-0082, ADR-0085): the lane's views, each
// a Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Valuation; Revaluation…
// and revaluation. are the foreign currency revaluation's.

// ValuationsPath is the valuations' list, NewValuationPath the form of a
// new one.
const (
	ValuationsPath   = "/valuations"
	NewValuationPath = ValuationsPath + "/new"
)

// ValuationPath is a material's valuation at a plant.
func ValuationPath(id string) string { return ValuationsPath + "/" + id }

// NewValuationFor is the form that values a material (by its number) at a
// plant (by its id), either "" when not known: a material's page links to
// it.
func NewValuationFor(material, plant string) string {
	return listPath(NewValuationPath, url.Values{FieldMaterial: {material}, FieldPlant: {plant}})
}

// ValuationsFor is the valuations' list as the query filters it.
func ValuationsFor(q url.Values) string { return listPath(ValuationsPath, q) }

// The actions on a valuation, each a segment after its path: a new price
// (changeMaterialPrice) and another valuation class
// (updateMaterialValuation).
const (
	ValuationPrice = "price"
	ValuationClass = "class"
)

// The valuation's fields, by the names the forms post them under; the
// material and the plant are FieldMaterial and FieldPlant.
const (
	FieldValuationClass     = "valuation_class"
	FieldValuationControl   = "price_control"
	FieldValuationPrice     = "price"
	FieldValuationPriceUnit = "price_unit"
)

// ValuationRow is a valuation as the list shows it: the material by
// number and description, the plant by code and name, the company's code,
// the class and price control, the price per its price unit, and the
// stock's quantity in the base unit and value, each as the API wrote it.
type ValuationRow struct {
	Path, Material, Description, Plant, Company, Class string
	Control                                            Label
	Price                                              Money
	PriceUnit                                          int32
	Quantity, Unit                                     string
	Value                                              Money
}

// ValuationList is the valuations' list: the material typed (its number)
// and what is wrong with it, the plants to choose from (nil: none
// offered), a page of rows and the next page's address, the way to the
// form of a new one ("" for a person who may not value), and what takes
// the table's place: a filter that is not valid, a material no number
// names, or the API's refusal.
type ValuationList struct {
	Material      string
	MaterialError i18n.Key
	Materials     Lookup // the materials' pick list, which the material is searched in
	Plants        []Option
	Rows          []ValuationRow
	More, New     string
	Invalid       bool
	Unknown       bool
	Refusal       *Refusal
}

// ValuationChange is a valuation's latest price change: the prices before
// and after, what the stock was revalued by, the day it was posted on,
// its journal entry by number and year ("" when nothing was revalued) and
// its page ("" when the person may not open it), and who made it when.
type ValuationChange struct {
	Old, New, Revalued Money
	Posting            time.Time
	Entry, EntryPath   string
	EntryYear          int32
	By                 Name
	At                 time.Time
}

// ValuationRevaluation is a change in the valuation's value that no
// goods movement made: its kind, the day it was posted on, the amount it
// added (signed, as the API wrote it), its journal entry by number and
// year with its page, the supplier invoice of an invoice difference, and
// who made it.
type ValuationRevaluation struct {
	Kind             Label
	Posting          time.Time
	Amount           Money
	Entry, EntryPath string
	EntryYear        int32
	Invoice          string
	By               Name
}

// ValuationMovement is a line of a material document that moved the
// material at the plant: the document's number and page, its movement
// type by code and name, the day it was posted on, the line's quantity and
// what it moved in value (nil before materials were valued), each signed
// as the API wrote it.
type ValuationMovement struct {
	Path, Number   string
	Line           int32
	Type, TypeName string
	Posting        time.Time
	Quantity, Unit string
	Amount         *Money
}

// ValuationAction is one of a valuation's forms: a real form with the
// valuation's ETag as If-Match and its own idempotency key, what the
// person typed and what is wrong with it; the price's in the valuation's
// currency.
type ValuationAction struct {
	Action, CSRF, ETag, Key string
	Value, Currency         string
	Error                   i18n.Key
	Classes                 Lookup // the class's: the valuation classes of the valuation's company, chosen from
}

// ValuationLinks are the pages a valuation leads to, each "" where the
// person may not open it: the material, its stock and its documents at
// the plant, and the valuation's audit history.
type ValuationLinks struct {
	Material, Stock, Movements, Audit string
	NRV                               string // the form that enters its net realisable value (lane scr147)
}

// ValuationPage is a valuation's page: what the API says of it, its
// latest price change, its revaluations and the material's documents at
// the plant a page at a time (each with the API's refusal in its place;
// the documents not shown to a person who may not read stock), its two
// actions or why there are none, the pages it leads to, what was just
// done and the API's refusal of what was asked.
type ValuationPage struct {
	Material, Description, Plant, Company, Class string
	Control                                      Label
	Price                                        Money
	PriceUnit                                    int32
	Quantity, Unit                               string
	Value                                        Money
	Last                                         *ValuationChange
	Revaluations                                 []ValuationRevaluation
	RevaluationsMore                             string
	RevaluationsError                            *Refusal
	DocumentsShown                               bool
	Documents                                    []ValuationMovement
	DocumentsMore                                string
	DocumentsError                               *Refusal
	PriceForm, ClassForm                         *ValuationAction
	Why                                          i18n.Key
	Links                                        ValuationLinks
	Done                                         i18n.Key
	Refusal                                      *Refusal
}

// ValuationForm is the form of a new valuation. Without a plant it asks
// for one first (Plants, a GET form), so that the price is typed knowing
// its currency; with one it names the plant, its company and the
// currency. It holds what was typed by field, what is wrong with each,
// and the API's refusal. Barred: the person may not value materials;
// NoPlant: there is no plant to choose; NoCurrency: the plant's company's
// currency could not be read.
type ValuationForm struct {
	CSRF, Key                 string
	Plant, PlantName, Company string
	Currency                  string
	Plants                    []Option
	Values                    map[string]string
	Errors                    map[string]FormSaid
	Refusal                   *Refusal
	Barred, NoPlant           bool
	NoCurrency                bool
	// The pick lists: the materials, searched, and the valuation classes
	// of the plant's company, chosen from.
	Materials, Classes Lookup
}
