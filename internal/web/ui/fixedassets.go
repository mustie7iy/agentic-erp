package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Fixed assets (batch 122, lane fixedassets; ADR-0057, ADR-0085): the
// lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with
// FixedAsset, its names too: the stem is never assets (internal/web's
// assets.go is a guarded file). An asset's page links to the forms that
// acquire, impair, retire and transfer it (NewAcquisitionForAsset,
// NewImpairmentFor, NewRetirementFor, NewTransferFor: the postings' and
// retirements' lanes).

// FixedAssetsPath is the fixed assets' list, NewFixedAssetPath the form
// of a new one.
const (
	FixedAssetsPath   = "/fixed-assets"
	NewFixedAssetPath = FixedAssetsPath + "/new"
)

// FieldAsset is the asset a posting's form is for, by its id in the
// form's address: an asset's page links to its acquisition, impairment,
// retirement and transfer by it. Declared here once for every lane of
// the assets.
const FieldAsset = "asset"

// FixedAssetPath is a fixed asset's page.
func FixedAssetPath(id string) string { return FixedAssetsPath + "/" + id }

// The segments after an asset's id in the routes' patterns: the form
// that changes it and its cancellation (an action of its page).
const (
	FixedAssetEdit   = "edit"
	FixedAssetCancel = "cancel"
)

// FixedAssetPart is the asset's page of the segment.
func FixedAssetPart(id, segment string) string { return FixedAssetPath(id) + "/" + segment }

// FixedAssetsFor is the fixed assets' list with the query.
func FixedAssetsFor(q url.Values) string { return listPath(FixedAssetsPath, q) }

// FixedAssetStatusAll is the list's status that asks for every asset:
// the list without one opens on the active assets.
const FixedAssetStatusAll = "all"

// The views of an asset's page besides its overview (FieldFixedAssetView):
// its depreciation schedule in a ledger and fiscal year, and its
// movements.
const (
	FixedAssetViewSchedule  = "schedule"
	FixedAssetViewMovements = "movements"
)

// The fields of the lane's filters and forms besides the shared ones
// (FieldCompany, FieldStatus, FieldCostCenter, FieldLedger, FieldYear):
// an asset's class, number and description, a cost or profit center
// typed by its code, the page's view, a movement's kind and the page of
// the movements, the depreciation start, and a ledger's terms on the
// change form (FixedAssetLineField: the prefix and the ledger's place).
const (
	FieldFixedAssetClass       = "class_code"
	FieldFixedAssetNumber      = "asset_number"
	FieldFixedAssetDescription = "description"
	FieldFixedAssetCenter      = "cost_center"
	FieldFixedAssetProfit      = "profit_center"
	FieldFixedAssetView        = "view"
	FieldFixedAssetKind        = "kind"
	FieldFixedAssetMoves       = "movements_page"
	FieldFixedAssetStart       = "depreciation_start"
	FieldFixedAssetMethod      = "method_"
	FieldFixedAssetLife        = "life_"
	FieldFixedAssetFactor      = "factor_"
	FieldFixedAssetResidual    = "residual_"
	FieldFixedAssetFromYear    = "from_year_"
	FieldFixedAssetFromPeriod  = "from_period_"
)

// FixedAssetLineField is a ledger's field on the change form: the prefix
// and the ledger's place from 1.
func FixedAssetLineField(prefix string, line int) string { return prefix + strconv.Itoa(line) }

// The depreciation methods the change form offers (the API's open
// enumeration).
const (
	FixedAssetStraightLine = "straight_line"
	FixedAssetDeclining    = "declining_balance"
)

// FixedAssetRow is an asset in the list: its number, description,
// company, class and cost center, when it was capitalised (zero: not
// yet), its net book value in its first ledger (the leading one, as the
// API orders them; nil without values), and its status by the API's
// value (Status names it, State tones it).
type FixedAssetRow struct {
	Path, Number, Description, Company, Class, Center string
	Capitalised                                       time.Time
	Value                                             *Money
	Status                                            Label
	State                                             string
}

// FixedAssetFilters are the list's filters as the address names them:
// the company's and the cost center's ids, a class's code, an asset's
// number, and the status tab ("" the active assets, FixedAssetStatusAll
// every one).
type FixedAssetFilters struct {
	Company, Class, Center, Number, Status string
}

// FixedAssetList is the fixed assets' list (listAssets): its status
// tabs, the companies, the classes and the chosen company's cost centers
// to filter by, a page of assets, the next page's path, the new asset's
// form for a person who may create one, and a filter that is not valid
// or the API's refusal.
type FixedAssetList struct {
	Assets                      Lookup // the chosen company's assets, which the number's filter searches
	Tabs                        []StatusTab
	Companies, Classes, Centers []Option
	Filters                     FixedAssetFilters
	Rows                        []FixedAssetRow
	More, New                   string
	Invalid                     bool
	Refusal                     *Refusal
}

// FixedAssetAction is an action on the asset without fields of its own
// (its cancellation): the asset's ETag as If-Match and the form's own
// idempotency key.
type FixedAssetAction struct{ Action, CSRF, ETag, Key string }

// FixedAssetValues are the asset's values in one ledger, as the API gave
// them: its acquisition cost, accumulated depreciation (negative, the
// credit it is) and net book value, in the company's currency and in
// group currency.
type FixedAssetValues struct {
	Ledger                                                        string
	Cost, CostGroup, Accumulated, AccumulatedGroup, Net, NetGroup Money
}

// FixedAssetTerms are the asset's depreciation terms in one ledger: the
// method, useful life in months, declining factor ("" for none) and
// residual value, the depreciation start (zero: the capitalisation
// date), the period depreciation is booked through ("" before the
// first), and the first day it is held for sale from (zero: it is not).
type FixedAssetTerms struct {
	Ledger         string
	Method         Label
	Life           int32
	Factor, Booked string
	Residual       Money
	Start, Held    time.Time
}

// FixedAssetEstimate is a change in estimate of the asset's terms in a
// ledger: the fiscal year and period it applies from and the terms from
// then on.
type FixedAssetEstimate struct {
	Ledger       string
	Year, Period int32
	Method       Label
	Life         int32
	Factor       string
	Residual     Money
}

// FixedAssetPeriod is one period of the schedule: its days, its planned
// and booked depreciation and the planned net book value at its end, as
// the API computed them.
type FixedAssetPeriod struct {
	Period                 int32
	Start, End             time.Time
	Planned, Booked, Value Money
}

// FixedAssetSchedule is the asset's depreciation in a ledger and fiscal
// year (getAssetSchedule): the terms in force at the year's end, its
// periods and the year's totals.
type FixedAssetSchedule struct {
	Ledger          string
	Method          Label
	Life            int32
	Factor          string
	Residual        Money
	Start           time.Time
	Periods         []FixedAssetPeriod
	Planned, Booked Money
}

// FixedAssetMovement is a movement of the asset in a ledger
// (listAssetMovements): its place in the asset's posting order, its
// kind, value and posting dates, its change of cost and accumulated
// depreciation as the API wrote them, its journal entry's number and
// page, the document it belongs to (its page by its kind, "" for a kind
// the workspace does not know), and whether it reverses another or is
// reversed.
type FixedAssetMovement struct {
	Seq                     int32
	Ledger                  string
	Kind                    Label
	Value, Posted           time.Time
	Cost, Accumulated       Money
	Number, Entry, Document string
	Reverses, Reversed      bool
}

// FixedAssetPage is an asset (getAsset) in one of its views: its facts,
// its values and terms per ledger and its changes in estimate (the
// overview), its schedule in a ledger and fiscal year, or its movements,
// each read by itself and refused in its own place; the change form,
// the cancellation and the postings' forms the person may use in its
// status ("" or nil otherwise), and what was just done or refused.
type FixedAssetPage struct {
	Years                               Lookup // the company's fiscal years a view's year is chosen from
	Number, Description, Company, Class string
	Status                              Label
	State                               string
	Center, CenterPath, Profit          string
	Capitalised                         time.Time
	Path, View                          string
	Views                               []StatusTab
	Edit                                string
	Cancel                              *FixedAssetAction
	Acquire, Impair, Retire, Transfer   string
	Documents                           FixedAssetDocuments
	Values                              []FixedAssetValues
	Terms                               []FixedAssetTerms
	Estimates                           []FixedAssetEstimate
	Ledgers                             []Option
	Kinds                               []FixedAssetChoice
	Year                                string
	YearError                           i18n.Key
	Schedule                            *FixedAssetSchedule
	ScheduleError                       *Refusal
	Movements                           []FixedAssetMovement
	MovementsMore                       string
	MovementsError                      *Refusal
	Done                                i18n.Key
	Refusal                             *Refusal
}

// FixedAssetDocuments are the lists of the asset's documents: its
// acquisitions, impairments, retirements and transfers (each list by the
// asset) and its company's depreciation runs; "" for none.
type FixedAssetDocuments struct {
	Acquisitions, Impairments, Retirements, Transfers, Runs string
}

// FixedAssetChoice is a choice of a select named in its words (a
// movement's kind).
type FixedAssetChoice struct {
	Value    string
	Label    Label
	Selected bool
}

// FixedAssetNew is the form of a new asset (createAsset): the companies
// and classes to choose, what the person typed by field and what is
// wrong with each, the form's idempotency key and the API's refusal.
// Barred: the person may not create assets, and gets no form.
type FixedAssetNew struct {
	Centers, Profits   Lookup // the chosen company's cost and profit centers, each searched
	CSRF, Key          string
	Companies, Classes []Option
	Values             map[string]string
	Errors             map[string]FormSaid
	Refusal            *Refusal
	Barred             bool
}

// FixedAssetLedger is a ledger's terms on the change form: the ledger by
// its code and name, the currency of its residual value, and the period
// it is booked through ("" before the first: its terms then change
// directly, else from a later period only).
type FixedAssetLedger struct {
	Code, Name, Currency, Booked string
}

// FixedAssetChange is the form that changes an asset (updateAsset): the
// asset it changes (its page and number), a real form with the ETag it
// was opened at and its own idempotency key, its ledgers' terms, what
// the person typed by field and what is wrong with each, and the API's
// refusal. Barred: the person may not change assets, and gets no form.
type FixedAssetChange struct {
	Fiscal                  FiscalPicks // the company's fiscal years and regular periods a change in estimate applies from
	Asset, Number           string
	Action, CSRF, ETag, Key string
	Ledgers                 []FixedAssetLedger
	Values                  map[string]string
	Errors                  map[string]FormSaid
	Refusal                 *Refusal
	Barred                  bool
}
