package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The material's form: a new material and a change of one, which may wait for
// approval (batch 120, lane materialform; ADR-0052 §2, ADR-0082, ADR-0085).
// This file is the lane's: its handlers, its routes and its inventory.
// routes.go and operations.go already call both and need no further change.
//
// A person types the material's description, units, group and measures
// and ticks the plants of its company it is kept in, with their storage
// locations; the workspace sends them as typed (createMaterial, or
// updateMaterial at the ETag the form was opened with), and the API,
// which knows the configuration's material types, groups and units,
// refuses what it does not allow, said beside the field it names. A
// change replaces the material's further descriptions, alternative units
// and base unit's measures as the form shows them, and its plants in the
// material's company; its plants in other companies are sent back as
// they are. A material whose creation or change waits for approval gets
// no form: the API would refuse every change of it but a block.

// permMaterialFormWrite is the x-permission of createMaterial and
// updateMaterial.
const permMaterialFormWrite = "materials.material.write"

// materialFormEditPattern is the change's route pattern.
const materialFormEditPattern = ui.MaterialsPath + "/{id}/" + ui.MaterialEdit

// materialFormRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) materialFormRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.NewMaterialPath, s.signedIn(s.materialFormNew))
	route("POST "+ui.NewMaterialPath, s.signedIn(s.csrf(s.materialFormCreate)))
	route("GET "+materialFormEditPattern, s.signedIn(s.materialFormEdit))
	route("POST "+materialFormEditPattern, s.signedIn(s.csrf(s.materialFormSave)))
}

// materialFormScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. Each page
// reads the company's org units (its plants and storage locations) and
// the units of measure (the units' suggestions); a new material's the
// companies besides, a change's the material.
var materialFormScreens = func() map[string][]Operation {
	orgs := Operation{ID: "listOrgUnits", HiddenBy: permReadCompanies}
	units := Operation{ID: "listUnitsOfMeasure", HiddenBy: permReadMaterials}
	material := Operation{ID: "getMaterial", HiddenBy: permReadMaterials}
	return map[string][]Operation{
		"GET " + ui.NewMaterialPath:      {opMe, opCompanies, orgs, units},
		"POST " + ui.NewMaterialPath:     {{ID: "createMaterial", HiddenBy: permMaterialFormWrite, HumanOnly: true}, opMe, opCompanies, orgs, units},
		"GET " + materialFormEditPattern: {opMe, material, orgs, units},
		"POST " + materialFormEditPattern: {{ID: "updateMaterial", HiddenBy: permMaterialFormWrite, HumanOnly: true}, opMe, material, orgs,
			units},
	}
}()
