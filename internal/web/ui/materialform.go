package ui

// The material's form: a new material and a change of one, which may wait
// for approval (batch 120, lane materialform; ADR-0082, ADR-0085): the
// lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with
// MaterialForm; its addresses are NewMaterialPath and MaterialEditPath
// (materials.go). The materials' list links to the form by
// MaterialFormNew, a material's page by MaterialFormEdit.
