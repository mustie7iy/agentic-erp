package ui

import "net/url"

// Materials: the list, a material with its plants, units, stock,
// valuation, planning and changes, and the material changes waiting or
// decided (batch 120, lane materials; ADR-0082, ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with Material
// (MaterialForm… are the form's, materialform.go).

// MaterialsPath is the materials' list, NewMaterialPath the form of a new
// one (the lane materialform's), MaterialChangesPath the material changes.
// The changes are a path of their own, not /material-changes: under
// /materials, "/material-changes/{id}" and a material's edit form
// "/materials/{id}/edit" both match /material-changes/edit, and the
// server's mux refuses two patterns neither of which is more specific.
const (
	MaterialsPath       = "/materials"
	NewMaterialPath     = MaterialsPath + "/new"
	MaterialChangesPath = "/material-changes"
)

// MaterialEdit is the segment after a material's id of the form that
// changes it (materialform.go), in its routes' patterns.
const MaterialEdit = "edit"

// MaterialPath is a material's page: a stock row, a movement's line, a
// valuation, a plan, a delivery's item and an approval of a material
// change link a material to it.
func MaterialPath(id string) string { return MaterialsPath + "/" + id }

// MaterialEditPath is the form that changes a material.
func MaterialEditPath(id string) string { return MaterialPath(id) + "/" + MaterialEdit }

// MaterialChangePath is a material change's page.
func MaterialChangePath(id string) string { return MaterialChangesPath + "/" + id }

// The query fields of the materials' pages besides the shared ones (the
// status, the plant by its id in FieldPlant, the number in FieldMaterial,
// the page's token in FieldPage): the API's own names for its filters,
// and the part of a material's page that is shown.
const (
	FieldMaterialType   = "material_type"
	FieldMaterialGroup  = "material_group"
	FieldMaterialGtin   = "gtin"
	FieldMaterialKind   = "kind"
	FieldMaterialTab    = "tab"
	MaterialChangeAll   = "all"
	MaterialConfirmPart = "confirm-not-duplicate"
)

// The parts of a material's page, each a tab: its plants and
// descriptions (the first, ""), its units, its stock, its valuation, its
// planning data and its changes.
const (
	MaterialTabUnits     = "units"
	MaterialTabStock     = "stock"
	MaterialTabValuation = "valuation"
	MaterialTabPlanning  = "planning"
	MaterialTabChanges   = "changes"
)

// MaterialChangeConfirmPath is where a material change is confirmed no
// duplicate of the similar materials it lists.
func MaterialChangeConfirmPath(id string) string {
	return MaterialChangePath(id) + "/" + MaterialConfirmPart
}

// MaterialsFor is the materials' list with the query, "" values left out.
func MaterialsFor(q url.Values) string { return listPath(MaterialsPath, q) }

// MaterialChangesFor is the material changes' list with the query.
func MaterialChangesFor(q url.Values) string { return listPath(MaterialChangesPath, q) }

// MaterialPartPath is a material's page with the query (its part and
// the part's page), "" values left out.
func MaterialPartPath(id string, q url.Values) string { return listPath(MaterialPath(id), q) }

// MaterialTabPath is a part of a material's page.
func MaterialTabPath(id, tab string) string {
	return listPath(MaterialPath(id), url.Values{FieldMaterialTab: {tab}})
}
