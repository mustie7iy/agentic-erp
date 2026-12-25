package i18n

// MaterialFormProblems are the codes the material's form (batch 120, lane
// materialform) explains in its own words, looked up before Problems:
// what createMaterial and updateMaterial answer about what the person
// typed and the material's state, and what createMaterialMassChange
// answers of the materials it names (lane scr147). A code the API ties to a field is said
// beside that field too.
var MaterialFormProblems = map[string]Key{
	"config.no_number_range":               MaterialFormProblemNumberRange,
	"materials.number_taken":               MaterialFormProblemNumberTaken,
	"materials.unknown_unit":               MaterialFormProblemUnit,
	"materials.unit_retired":               MaterialFormProblemUnitRetired,
	"materials.unknown_material_type":      MaterialFormProblemType,
	"materials.unknown_material_group":     MaterialFormProblemGroup,
	"materials.plant_invalid":              MaterialFormProblemPlant,
	"materials.duplicate_plant":            MaterialFormProblemPlantTwice,
	"materials.storage_location_invalid":   MaterialFormProblemLocation,
	"materials.duplicate_storage_location": MaterialFormProblemLocationTwice,
	"materials.base_unit_conversion":       MaterialFormProblemBaseUnit,
	"materials.duplicate_unit":             MaterialFormProblemUnitTwice,
	"materials.invalid_measures":           MaterialFormProblemMeasures,
	"materials.invalid_gtin":               MaterialFormProblemGtin,
	"materials.duplicate_gtin":             MaterialFormProblemGtinTwice,
	"materials.gtin_taken":                 MaterialFormProblemGtinTaken,
	"materials.unknown_language":           MaterialFormProblemLanguage,
	"materials.duplicate_language":         MaterialFormProblemLanguageTwice,
	"materials.duplicate_description":      MaterialFormProblemDuplicate,
	"materials.change_pending":             MaterialFormProblemPending,
	"materials.invalid_status":             MaterialFormProblemStatus,
	"materials.nothing_to_change":          MaterialFormProblemNothing,
	"materials.batch_managed_not_stocked":  MaterialFormProblemBatch,
	"materials.serial_managed_not_stocked": MaterialFormProblemSerial,
	"request.version_mismatch":             MaterialFormProblemVersion,
	"workflow.no_policy":                   MaterialFormProblemPolicy,
	// A mass change of materials (V342, lane scr147).
	"materials.material_listed_twice": MassChangeProblemTwice,
	"materials.not_at_plant":          MassChangeProblemNotAtPlant,
	"materials.unknown_plant_status":  MassChangeProblemUnknownStatus,
	"materials.invalid_plant_status":  MassChangeProblemInvalidStatus,
}
