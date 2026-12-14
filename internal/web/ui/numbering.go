package ui

// Number ranges, configuration versions and country packs, read only
// (batch 123, lane numbering; ADR-0004, ADR-0048, ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with Numbering.

// NumberRangesPath is the number ranges' list, ConfigVersionsPath the
// configuration versions', CountryPacksPath the country packs'.
const (
	NumberRangesPath   = "/number-ranges"
	ConfigVersionsPath = "/config-versions"
	CountryPacksPath   = "/country-packs"
)

// ConfigVersionPath is a configuration version's page.
func ConfigVersionPath(id string) string { return ConfigVersionsPath + "/" + id }
