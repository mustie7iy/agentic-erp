package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Asset acquisitions, the asset clearing account's open items and
// impairments (batch 122, lane assetpostings; ADR-0057, ADR-0085): the
// lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with
// AssetPost. ClearingItem… are the ledger's clearing (clearings.go): the
// asset clearing account's are AssetPost….

// AcquisitionsPath is the asset acquisitions' list, NewAcquisitionPath
// the form that posts one, ClearingItemsPath the asset clearing account's
// open items each acquired from, ImpairmentsPath the impairments' list
// and NewImpairmentPath the form that posts one.
const (
	AcquisitionsPath   = "/asset-acquisitions"
	NewAcquisitionPath = AcquisitionsPath + "/new"
	ClearingItemsPath  = "/asset-clearing-items"
	ImpairmentsPath    = "/asset-impairments"
	NewImpairmentPath  = ImpairmentsPath + "/new"
)

// AcquisitionPath is an asset acquisition's page.
func AcquisitionPath(id string) string { return AcquisitionsPath + "/" + id }

// NewAcquisitionFor is the form that acquires from a line of the asset
// clearing account, which it takes in FieldSource: the clearing items
// link to it.
func NewAcquisitionFor(sourceLine string) string {
	return NewAcquisitionPath + "?" + url.Values{FieldSource: {sourceLine}}.Encode()
}

// NewAcquisitionForAsset is the form that acquires an asset: the asset's
// page links to it.
func NewAcquisitionForAsset(id string) string {
	return NewAcquisitionPath + "?" + url.Values{FieldAsset: {id}}.Encode()
}

// ImpairmentPath is an impairment's page.
func ImpairmentPath(id string) string { return ImpairmentsPath + "/" + id }

// NewImpairmentFor is the form that impairs an asset: the asset's page
// links to it.
func NewImpairmentFor(asset string) string {
	return NewImpairmentPath + "?" + url.Values{FieldAsset: {asset}}.Encode()
}

// The fields of the lane's forms and filters, by their names in a form
// or an address. An acquisition's asset typed by its number is
// FieldAssetPostNumber; the asset chosen on its page is FieldAsset. The
// source line, FieldSource, is "<entry id>:<line number>"
// (AssetPostSourceOf). FieldAssetPostShow is the worklist's view: every
// line, or only those an acquisition can still take something from.
const (
	FieldAssetPostNumber    = "asset_number"
	FieldAssetPostAmount    = "amount"
	FieldAssetPostValueDate = "value_date"
	FieldAssetPostText      = "text"
	FieldAssetPostOffset    = "offset_account"
	FieldAssetPostReason    = "reason"
	FieldAssetPostKind      = "kind"
	FieldAssetPostShow      = "show"
	AssetPostShowAll        = "all"
	AssetPostReverse        = "reverse"
)

// AssetPostSourceOf is a clearing line as FieldSource names it.
func AssetPostSourceOf(entry string, line int32) string { return entry + ":" + strconv.Itoa(int(line)) }

// AssetPostAcquireFrom is the form that acquires from a clearing line
// (NewAcquisitionFor) with what the worklist knows of it: its company,
// its currency, and the asset when the line is a reversal's whose amount
// is offered to that asset alone ("" leaves each out).
func AssetPostAcquireFrom(source, company, currency, asset string) string {
	v := url.Values{FieldSource: {source}}
	for k, x := range map[string]string{FieldCompany: company, FieldCurrency: currency, FieldAsset: asset} {
		if x != "" {
			v.Set(k, x)
		}
	}
	return NewAcquisitionPath + "?" + v.Encode()
}

// AcquisitionReversePath reverses an acquisition.
func AcquisitionReversePath(id string) string { return AcquisitionPath(id) + "/" + AssetPostReverse }

// AcquisitionsFor, ClearingItemsFor and ImpairmentsFor are the lists
// with the query: their filters, view and page.
func AcquisitionsFor(q url.Values) string  { return listPath(AcquisitionsPath, q) }
func ClearingItemsFor(q url.Values) string { return listPath(ClearingItemsPath, q) }
func ImpairmentsFor(q url.Values) string   { return listPath(ImpairmentsPath, q) }

// AssetPostDoc is a document by its number, linked to its page where
// the person may open it (Path "").
type AssetPostDoc struct{ Number, Path string }

// AssetPostEntry is a posting's journal entry in one ledger, and its
// reversal's once reversed.
type AssetPostEntry struct {
	Ledger   string
	Entry    AssetPostDoc
	Reversal *AssetPostDoc
}

// AssetPostAsset is the asset a page or a form is about: its number,
// description and company, linked to its page.
type AssetPostAsset struct {
	ID, Number, Description, Company, Path string
}

// AssetPostFilters are a list's filters as the person chose them: the
// company, the posting dates, and what is wrong with a date.
type AssetPostFilters struct {
	Companies      []Option
	From, To       string
	FromErr, ToErr i18n.Key
	Asset, Status  string
}

// AssetPostAcqRow is an acquisition in the list: posted when, onto which
// asset, from which line or against which account, how much, its status.
type AssetPostAcqRow struct {
	Path, Company, Asset, AssetText, Origin string
	Posted, Valued                          time.Time
	Amount                                  Money
	Status                                  Label
}

// AssetPostAcqList is the acquisitions' list: by status, its filters, a
// page of acquisitions, the way to the worklist for a person who may
// acquire, and the API's refusal.
type AssetPostAcqList struct {
	Tabs     []StatusTab
	Filters  AssetPostFilters
	Rows     []AssetPostAcqRow
	More     string
	Worklist string
	Invalid  bool
	Refusal  *Refusal
}

// AssetPostSource is the clearing line an acquisition took its amount
// from: its entry and line, where it came from, and the supplier invoice
// behind it.
type AssetPostSource struct {
	Entry                        AssetPostDoc
	Line                         int32
	Context                      Label
	Invoice, Reference, Supplier string
}

// AssetPostReverseForm is the reversal of an acquisition: its address,
// the person's CSRF token, the acquisition's ETag, the form's own key,
// the reason and posting date typed and what is wrong with them.
type AssetPostReverseForm struct {
	Action, CSRF, ETag, Key string
	Reason, Date            string
	ReasonErr, DateErr      i18n.Key
}

// AssetPostAcqDoc is an acquisition's page: the asset, the dates, the
// amounts as the API wrote them in the line's, local and group currency,
// where it came from, its entries per ledger, its reversal, who posted
// it, what was just done, the reversal's form and the API's refusal.
type AssetPostAcqDoc struct {
	ID                         string
	Asset                      AssetPostAsset
	Posted, Valued, At         time.Time
	Year                       int32
	Amount, AmountLC, AmountGC Money
	Source                     *AssetPostSource
	Offset, Text               string
	Status                     Label
	Entries                    []AssetPostEntry
	ReversedOn                 *time.Time
	ReversalReason             string
	By                         Name
	Done                       i18n.Key
	Reverse                    *AssetPostReverseForm
	Refusal                    *Refusal
}

// AssetPostOffer is a reversal line's amount the asset may take off
// again, with the form that does.
type AssetPostOffer struct {
	Asset   string
	Amount  Money
	Acquire string
}

// AssetPostClearingRow is a line on an asset clearing account: posted
// when, by which entry and line, where it came from (the supplier and
// its reference, else the context that posted it), on which account,
// its amount, what acquisitions used of it and what is left, the assets
// it went onto, whether its entry was reversed, and the ways to acquire
// from it or from its reversal's line.
type AssetPostClearingRow struct {
	Posted                  time.Time
	Entry                   AssetPostDoc
	Line                    int32
	Origin, Account         string
	Context                 Label
	Amount, Used, Remaining Money
	Assets                  []AssetPostDoc
	Reversed                bool
	Acquire                 string
	Offers                  []AssetPostOffer
}

// AssetPostClearingList is the worklist: the company and fiscal year
// chosen, the company's years to choose from, what is wrong with the
// year, the view (open lines or all), a page of lines, and NoCompany
// when no company is chosen yet.
type AssetPostClearingList struct {
	Years     Lookup
	Tabs      []StatusTab
	Companies []Option
	Year      string
	YearErr   i18n.Key
	Show      string
	Rows      []AssetPostClearingRow
	More      string
	NoCompany bool
	Refusal   *Refusal
}

// AssetPostPicks are the pick lists of the acquisition's form
// (lookups.go, ADR-0087): the assets of the company chosen and the
// offset accounts of the asset's company (Company, its id), both
// searched, and the currencies, a drop-down.
type AssetPostPicks struct {
	Assets, Accounts, Currencies Lookup
	Company                      string
}

// AssetPostAcqForm is the form that posts an acquisition: from a
// clearing line (Source set; SourcePath its entry's page where the
// person may open it) onto an asset chosen on its page or picked
// by its number in a company, or onto the asset against an offset
// account. Values are what was typed by field name, Errors what is
// wrong with each; Picks the fields' lists; Accounts the offset
// accounts suggested to a person who may not read their list; Barred
// for a person who may not post acquisitions (no form).
type AssetPostAcqForm struct {
	Picks      AssetPostPicks
	CSRF, Key  string
	Source     string
	SourcePath string
	SourceLine int32
	Asset      *AssetPostAsset
	Companies  []Option
	Accounts   []Option
	Values     map[string]string
	Errors     map[string]FormSaid
	Refusal    *Refusal
	Barred     bool
}

// AssetPostImpRow is an impairment in the list: posted when, on which
// asset and ledger, a loss or a reversal, its amount and the carrying
// amounts before and after it.
type AssetPostImpRow struct {
	Path, Company, Asset, AssetText, Ledger string
	Posted                                  time.Time
	Kind                                    Label
	Amount, Before, After                   Money
}

// AssetPostImpList is the impairments' list: by kind, its filters, a page
// of impairments and the API's refusal.
type AssetPostImpList struct {
	Tabs    []StatusTab
	Filters AssetPostFilters
	Rows    []AssetPostImpRow
	More    string
	Invalid bool
	Refusal *Refusal
}

// AssetPostImpDoc is an impairment's page: the asset and ledger, a loss
// or a reversal, its dates and period, its amounts as the API wrote them,
// the carrying amounts it was measured against, its entry, who posted it
// and what was just done.
type AssetPostImpDoc struct {
	Asset                                       AssetPostAsset
	Ledger, Text                                string
	Kind                                        Label
	Posted, Valued, At                          time.Time
	Year, Period                                int32
	Amount, AmountGC, Before, After, Unimpaired Money
	Entries                                     []AssetPostEntry
	By                                          Name
	Done                                        i18n.Key
}

// AssetPostImpForm is the form that posts an impairment loss or its
// reversal on an asset in a ledger: the asset's ETag, the form's key,
// the ledgers to choose, the currencies' list, what was typed and what
// is wrong with it, the API's refusal, and Barred for a person who may
// not post (no form).
type AssetPostImpForm struct {
	Currencies      Lookup
	CSRF, ETag, Key string
	Asset           AssetPostAsset
	Ledgers         []Option
	Values          map[string]string
	Errors          map[string]FormSaid
	Refusal         *Refusal
	Barred          bool
}
