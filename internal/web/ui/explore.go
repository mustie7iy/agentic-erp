package ui

// Explore and process maps (batch 122, lane explore; ADR-0044, ADR-0080,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with Explore. A query's rows are never summed across currencies
// (PO 2026-11-13).

// ExplorePath is the explorer of the analytics model (its documents and
// forecast pages are under it), ProcessMapsPath the process maps.
const (
	ExplorePath     = "/analytics"
	ProcessMapsPath = "/process-maps"
)
