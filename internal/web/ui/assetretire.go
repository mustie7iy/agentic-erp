package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Asset retirements and transfers (batch 122, lane assetretire; ADR-0057,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with AssetRet, its names too: Transfer… alone would read as an
// internal order's budget transfer (IntOrder…). The lists are in
// assetretire_lists.go, a document's page in assetretire_doc.go, the
// forms in assetretire_forms.go.

// RetirementsPath is the asset retirements' list, NewRetirementPath the
// form that posts one; TransfersPath and NewTransferPath are the asset
// transfers'.
const (
	RetirementsPath   = "/asset-retirements"
	NewRetirementPath = RetirementsPath + "/new"
	TransfersPath     = "/asset-transfers"
	NewTransferPath   = TransfersPath + "/new"
)

// RetirementPath is an asset retirement's page.
func RetirementPath(id string) string { return RetirementsPath + "/" + id }

// NewRetirementFor is the form that retires an asset: the asset's page
// links to it.
func NewRetirementFor(asset string) string {
	return NewRetirementPath + "?" + url.Values{FieldAsset: {asset}}.Encode()
}

// TransferPath is an asset transfer's page.
func TransferPath(id string) string { return TransfersPath + "/" + id }

// NewTransferFor is the form that transfers an asset: the asset's page
// links to it.
func NewTransferFor(asset string) string {
	return NewTransferPath + "?" + url.Values{FieldAsset: {asset}}.Encode()
}

// AssetRetReverse is the last segment of the address that reverses a
// retirement or a transfer.
const AssetRetReverse = "reverse"

// RetirementReversePath reverses a retirement; TransferReversePath a
// transfer.
func RetirementReversePath(id string) string { return RetirementPath(id) + "/" + AssetRetReverse }

func TransferReversePath(id string) string { return TransferPath(id) + "/" + AssetRetReverse }

// RetirementsFor is the retirements' list with the query: the company,
// the asset, the status and the page; TransfersFor the transfers'.
func RetirementsFor(q url.Values) string { return listPath(RetirementsPath, q) }

func TransfersFor(q url.Values) string { return listPath(TransfersPath, q) }

// The forms' fields, as the API names them where it takes them: a
// document's kind, a sale's proceeds, the share as a percentage or a
// cost, a transfer's new cost and profit center (by code) and receiver
// (by number), the dates, the text and a reversal's reason; the
// asset's number the forms ask for first.
const (
	FieldAssetRetKind         = "kind"
	FieldAssetRetProceeds     = "proceeds"
	FieldAssetRetPercent      = "share_percent"
	FieldAssetRetCost         = "share_cost"
	FieldAssetRetCostCenter   = "cost_center"
	FieldAssetRetProfitCenter = "profit_center"
	FieldAssetRetReceiver     = "to_asset_number"
	FieldAssetRetValueDate    = "value_date"
	FieldAssetRetPostingDate  = "posting_date"
	FieldAssetRetText         = "text"
	FieldAssetRetReason       = "reason"
	FieldAssetRetNumber       = "asset_number"
)

// AssetRetAsset is an asset a page names: its number, linked to its
// page, and its description.
type AssetRetAsset struct{ Number, Description, Path string }

// AssetRetShare is how much of an asset a document took: all of it, or
// the percentage of its cost or the cost it was given.
type AssetRetShare struct {
	Full    bool
	Percent string
	Cost    *Money
}

// AssetRetRow is a retirement or a transfer in its list: the day posted,
// the company, the asset, the kind, the share (none for a center
// transfer), a retirement's proceeds, where a transfer went, and the
// status.
type AssetRetRow struct {
	Path, Company string
	Posted        time.Time
	Asset         AssetRetAsset
	Kind, Status  Label
	Share         *AssetRetShare
	Proceeds      *Money
	To            string
}

// AssetRetList is either list: by status, a company's or every one, an
// asset's or every one, with the way to the form for a person who may
// post; a filter that is not valid, or the API's refusal.
type AssetRetList struct {
	Tabs        []StatusTab
	Status, New string
	Companies   []Option
	Rows        []AssetRetRow
	More        string
	Invalid     bool
	Refusal     *Refusal
}

// AssetRetEntry is one of a document's journal entries: its ledger, its
// part (a center transfer's catch-up or main entry), its number and its
// reversal's, each linked where the person may read entries.
type AssetRetEntry struct {
	Ledger                 string
	Part                   Label
	Number, Path           string
	Reversal, ReversalPath string
}

// AssetRetGroup is what a document took in one ledger in group currency;
// Gain a retirement's alone.
type AssetRetGroup struct {
	CatchUp, Cost, Accumulated, NetBook Money
	Gain                                *Money
}

// AssetRetLedger is what a document took or moved in one ledger: the
// fraction of cost, the depreciation caught up (a transfer's on its
// date), the cost, accumulated depreciation, residual value and book
// value, a retirement's gain or loss, and the same in group currency.
type AssetRetLedger struct {
	Code, Name, Share                             string
	CatchUp, Cost, Accumulated, Residual, NetBook Money
	CatchUpDate                                   *time.Time
	Gain                                          *Money
	Group                                         AssetRetGroup
}

// AssetRetCenters are a center transfer's centers on one side: the cost
// center (none when the asset had none) and the profit center, by code
// and name, each linked where the person may open it.
type AssetRetCenters struct {
	CostCenter, CostCenterName, CostCenterPath       string
	ProfitCenter, ProfitCenterName, ProfitCenterPath string
}

// AssetRetReverseForm is a posted document's reversal: its address, the
// CSRF token, the document's ETag, the form's key, what was typed and
// what is wrong with it.
type AssetRetReverseForm struct {
	Action, CSRF, ETag, Key string
	Values                  map[string]string
	Errors                  map[string]FormSaid
}

// AssetRetDoc is a retirement's or (Transfer) a transfer's page: its
// asset, kind, status and share, a retirement's proceeds in local and
// group currency, an asset transfer's receiver and its class, a center
// transfer's centers before and after, its dates and period, its text,
// who posted it and when, what it took per ledger, its entries, its
// reversal once reversed, the reversal's form, what was just done and
// the API's refusal of the reversal.
type AssetRetDoc struct {
	Transfer                bool
	ID, Company             string
	Asset                   AssetRetAsset
	Kind, Status            Label
	Share                   *AssetRetShare
	Proceeds, ProceedsGroup *Money
	Receiver                *AssetRetAsset
	ReceiverClass           string
	From, To                *AssetRetCenters
	ProfitCenterChange      *bool
	ValueDate, Posted, At   time.Time
	Year, Period            int32
	Text                    string
	By                      Name
	Ledgers                 []AssetRetLedger
	Entries                 []AssetRetEntry
	ReversedOn              *time.Time
	ReversalReason          string
	Reverse                 *AssetRetReverseForm
	Done                    i18n.Key
	Refusal                 *Refusal
}

// AssetRetFormAsset is the asset a form is for, as its header shows it:
// its number and description, company, class and status, its centers,
// and its cost and book value in its first ledger, whose currency is the
// one the form's amounts are in.
type AssetRetFormAsset struct {
	ID                                       string
	Asset                                    AssetRetAsset
	Company, Class                           string
	Status                                   Label
	CostCenter, CostCenterPath, ProfitCenter string
	Ledger, Currency                         string
	Cost, NetBook                            *Money
}

// AssetRetPicks are the pick lists of a transfer's form (lookups.go,
// ADR-0087), each searched in the asset's company (Company, its id):
// its cost centers, its profit centers and its assets.
type AssetRetPicks struct {
	CostCenters, ProfitCenters, Assets Lookup
	Company                            string
}

// AssetRetForm is the form that retires or (Transfer) transfers the
// asset: the CSRF token and the form's own key, what was typed and what
// is wrong with it, a transfer's pick lists, the company's cost and
// profit centers suggested to a person who may not read those, and the
// API's refusal; Barred for a person who may not post (no form).
type AssetRetForm struct {
	Picks                      AssetRetPicks
	Transfer                   bool
	Asset                      AssetRetFormAsset
	CSRF, Key                  string
	Values                     map[string]string
	Errors                     map[string]FormSaid
	CostCenters, ProfitCenters []Option
	Refusal                    *Refusal
	Barred                     bool
}

// AssetRetChooser asks which asset a form is for: its company and its
// number, picked from the company's assets, and what is wrong with each.
type AssetRetChooser struct {
	Assets                    Lookup
	Transfer                  bool
	Companies                 []Option
	Number                    string
	CompanyError, NumberError i18n.Key
}
