package ui

import "net/url"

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
