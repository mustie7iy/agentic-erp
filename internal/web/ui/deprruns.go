package ui

// Depreciation runs and the asset history sheet (batch 122, lane
// deprruns; ADR-0057, ADR-0085): the lane's views, each a Go function
// that fills a ds page template inside Screen (README.md). The texts are
// the i18n keys that begin with DeprRun.

// DepreciationRunsPath is the depreciation runs' list,
// AssetHistorySheetPath the asset history sheet.
const (
	DepreciationRunsPath  = "/depreciation-runs"
	AssetHistorySheetPath = "/asset-history-sheet"
)

// DepreciationRunPath is a depreciation run's page.
func DepreciationRunPath(id string) string { return DepreciationRunsPath + "/" + id }
