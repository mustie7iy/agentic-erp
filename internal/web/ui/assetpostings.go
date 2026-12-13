package ui

import "net/url"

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
