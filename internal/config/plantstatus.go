package config

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// PlantStatus is a status a material may have at a plant (ADR-0082 As
// built S1a5; SAP's plant-specific material status, MARC-MMSTA, and its
// per-function messages in T141, from memory): its code, its description
// and, per function, what it does to a new document of the material at
// the plant, or to a goods movement of it there (As built V330):
// BlockRefuse refuses it, "" lets it through. Warnings are
// Later, so a status refuses or leaves a function alone.
type PlantStatus struct {
	Code        string `yaml:"code" json:"code"`
	Description string `yaml:"description" json:"description"`
	// Purchasing is what the status does to a new purchase order item of
	// the material at the plant.
	Purchasing string `yaml:"purchasing,omitempty" json:"purchasing,omitempty"`
	// Sales is what it does to a new sales order item delivered from the
	// plant.
	Sales string `yaml:"sales,omitempty" json:"sales,omitempty"`
	// Planning is what it does to the planning run of the plant: a
	// refused material is left out of the run.
	Planning string `yaml:"planning,omitempty" json:"planning,omitempty"`
	// GoodsMovements is what it does to a goods movement of the material
	// at the plant from the status's valid-from day (As built V330; SAP
	// T141-DBEST, inventory management's message): a refused movement is
	// not posted, whichever document posts it, but for a reversal and a
	// count's differences.
	GoodsMovements string `yaml:"goods_movements,omitempty" json:"goods_movements,omitempty"`
}

// BlockRefuse is a plant status's refusal of a function.
const BlockRefuse = "refuse"

// The functions a plant status may block (PlantStatus.Blocks).
const (
	FunctionPurchasing = "purchasing"
	FunctionSales      = "sales"
	FunctionPlanning   = "planning"
	// FunctionGoodsMovements is a goods movement at the plant (As built
	// V330).
	FunctionGoodsMovements = "goods_movements"
)

// MaxPlantStatuses bounds the plant statuses: the document is read whole
// on each request that judges one.
const MaxPlantStatuses = 100

// Blocks reports whether the status refuses the function, one of the
// Function constants; another function it does not block.
func (s PlantStatus) Blocks(function string) bool {
	switch function {
	case FunctionPurchasing:
		return s.Purchasing == BlockRefuse
	case FunctionSales:
		return s.Sales == BlockRefuse
	case FunctionPlanning:
		return s.Planning == BlockRefuse
	case FunctionGoodsMovements:
		return s.GoodsMovements == BlockRefuse
	}
	return false
}

// functions are the functions a plant status may block, in the
// contract's order.
var functions = []string{FunctionPurchasing, FunctionSales, FunctionPlanning, FunctionGoodsMovements}

// Blocked are the functions the status refuses, in the order of the
// Function constants.
func (s PlantStatus) Blocked() []string {
	out := []string{}
	for _, f := range functions {
		if s.Blocks(f) {
			out = append(out, f)
		}
	}
	return out
}

// PlantStatus returns the configured plant status of the code, if any.
func (m Materials) PlantStatus(code string) (PlantStatus, bool) {
	i := slices.IndexFunc(m.PlantStatuses, func(s PlantStatus) bool { return s.Code == code })
	if i < 0 {
		return PlantStatus{}, false
	}
	return m.PlantStatuses[i], true
}

// plantStatuses checks the plant statuses: each a code of a material
// group's form, once, with a description of at most 60 characters, and
// each function left alone or refused (warnings are Later); at most
// MaxPlantStatuses.
func (v *validator) plantStatuses(c *Config) {
	if len(c.Materials.PlantStatuses) > MaxPlantStatuses {
		v.err("materials.plant_statuses", "at most %d plant statuses", MaxPlantStatuses)
	}
	seen := map[string]bool{}
	for i, s := range c.Materials.PlantStatuses {
		p := fmt.Sprintf("materials.plant_statuses[%s]", s.Code)
		switch {
		case !IsMaterialGroupCode(s.Code):
			p = fmt.Sprintf("materials.plant_statuses[%d]", i)
			v.err(p+".code", "must be 1-9 capital letters, digits, - or _")
		case seen[s.Code]:
			v.err(p, "duplicate plant status code")
		}
		seen[s.Code] = true
		if strings.TrimSpace(s.Description) == "" || utf8.RuneCountInString(s.Description) > 60 {
			v.err(p+".description", "is required, at most 60 characters")
		}
		for _, f := range []struct{ name, value string }{{FunctionPurchasing, s.Purchasing}, {FunctionSales, s.Sales}, {FunctionPlanning, s.Planning},
			{FunctionGoodsMovements, s.GoodsMovements}} {
			if f.value != "" && f.value != BlockRefuse {
				v.err(p+"."+f.name, "must be refuse or absent")
			}
		}
	}
}

// plantStatusTransitions checks the plant statuses against the base
// document: none is removed once activated, since materials name them at
// their plants, as a material group is never removed. What a status
// blocks may change, for every material with it at once, and so may its
// description.
func plantStatusTransitions(base, proposed *Config) []Finding {
	var out []Finding
	for _, was := range base.Materials.PlantStatuses {
		if _, ok := proposed.Materials.PlantStatus(was.Code); !ok {
			out = append(out, Finding{Severity: SevError, Path: "materials.plant_statuses[" + was.Code + "]",
				Message: "a plant status cannot be removed once activated"})
		}
	}
	return out
}
