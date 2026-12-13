package ui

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
