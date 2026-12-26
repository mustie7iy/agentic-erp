package i18n

// CatalogProblems are the problem codes the purchasing catalog's screens
// explain in their own words (lane scrpur; ADR-0052 §8).
var CatalogProblems = map[string]Key{
	"request.version_mismatch":            CatalogProblemVersion,
	"procurement.catalog_item_exists":     CatalogProblemExists,
	"procurement.catalog_item_price":      CatalogProblemPrice,
	"procurement.catalog_price_overlap":   CatalogProblemOverlap,
	"procurement.currency_mismatch":       CatalogProblemCurrency,
	"procurement.invalid_amount":          CatalogProblemAmount,
	"procurement.invalid_status":          CatalogProblemStatus,
	"procurement.invalid_validity":        CatalogProblemValidity,
	"procurement.unknown_unit":            CatalogProblemUnit,
	"procurement.unknown_currency":        CatalogProblemCurrencyUnknown,
	"procurement.supplier_not_usable":     CatalogProblemSupplier,
	"procurement.invalid_item_key":        CatalogProblemKey,
	"procurement.legal_entity_not_active": CatalogProblemCompany,
}
