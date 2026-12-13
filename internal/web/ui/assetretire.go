package ui

import "net/url"

// Asset retirements and transfers (batch 122, lane assetretire; ADR-0057,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with AssetRet, its names too: Transfer… alone would read as an
// internal order's budget transfer (IntOrder…).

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
