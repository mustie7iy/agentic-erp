package i18n

// ConnProblems are the codes the connectors' screens (batch 123, lane
// connectors) explain in their own words, looked up before Problems: what
// createConnector, updateConnector, enableConnector and disableConnector
// answer about the adapter, the name, EBICS, the vault reference, the
// settings, a plant another active connector serves, the kind and the
// status, a form sent at another version, and a form sent again whose
// settings the client encoded in another order (a map's: the API reads
// it as other content and creates nothing).
var ConnProblems = map[string]Key{
	"integration.adapter_not_certified": ConnProblemAdapter,
	"integration.duplicate_name":        ConnProblemDuplicate,
	"integration.ebics_not_certified":   ConnProblemEbics,
	"integration.invalid_secret_ref":    ConnProblemRef,
	"integration.invalid_settings":      ConnProblemSettings,
	"integration.plant_has_wms":         ConnProblemPlantWMS,
	"integration.plant_has_tms":         ConnProblemPlantTMS,
	"integration.plant_has_gts":         ConnProblemPlantGTS,
	"integration.unknown_kind":          ConnProblemKind,
	"integration.invalid_status":        ConnProblemStatus,
	"request.version_mismatch":          ConnProblemVersion,
	"request.idempotency_key_reused":    ConnProblemSent,
}
