package ui

import "net/url"

// Stock movements: the material documents, one with its reversal, and the
// form that posts a movement without a purchase order (batch 120, lane
// movements; ADR-0082, ADR-0085): the lane's views, each a Go function
// that fills a ds page template inside Screen (README.md). The texts are
// the i18n keys that begin with Movement. A goods receipt against a
// purchase order is Purchasing's (GoodsReceiptsPath).

// MovementsPath is the material documents' list, NewMovementPath the form
// that posts a movement of the type it takes in MovementType (561, 501,
// 201, 551, 311, 301, 321, 322, 343, 344, 349 or 350).
const (
	MovementsPath   = "/stock-movements"
	NewMovementPath = MovementsPath + "/new"
	MovementType    = "type"
)

// MovementPath is a material document's page: a delivery's goods issue, a
// count's posting and a sales order's delivery link a document to it.
func MovementPath(id string) string { return MovementsPath + "/" + id }

// NewMovementFor is the form that posts a movement of the type.
func NewMovementFor(movementType string) string {
	return listPath(NewMovementPath, url.Values{MovementType: {movementType}})
}

// MovementsFor are the material documents of a material (by its number)
// at a plant (by its id), either "" for every one.
func MovementsFor(material, plant string) string {
	return listPath(MovementsPath, url.Values{FieldMaterial: {material}, FieldPlant: {plant}})
}
