package ui

// Materials: the list, a material with its plants, units, stock,
// valuation, planning and changes, and the material changes waiting or
// decided (batch 120, lane materials; ADR-0082, ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with Material
// (MaterialForm… are the form's, materialform.go).

// MaterialsPath is the materials' list, NewMaterialPath the form of a new
// one (the lane materialform's), MaterialChangesPath the material changes.
const (
	MaterialsPath       = "/materials"
	NewMaterialPath     = MaterialsPath + "/new"
	MaterialChangesPath = MaterialsPath + "/changes"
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
