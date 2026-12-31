package i18n

// TaxSchemeProblems are the codes the tax number schemes' forms explain in
// their own words (taxschemes.go, ADR-0088).
var TaxSchemeProblems = map[string]Key{
	"request.version_mismatch":            TaxSchemeProblemVersion,
	"partner.nothing_to_change":           TaxSchemeProblemNothing,
	"partner.tax_scheme_taken":            TaxSchemeProblemTaken,
	"partner.tax_scheme_country_mismatch": TaxSchemeProblemCountry,
	"partner.tax_scheme_default_taken":    TaxSchemeProblemDefault,
	"partner.invalid_tax_scheme_pattern":  TaxSchemeProblemPattern,
	"partner.unknown_country":             SupplierProblemUnknownCountry,
}
